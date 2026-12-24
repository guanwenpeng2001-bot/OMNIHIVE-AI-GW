package service

import (
	"context"
	"strings"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/core/money"
	"github.com/tidwall/gjson"
)

// Some transports carry the model in a path or binary envelope. Record the
// exact model already validated by the native sender, scoped to this attempt.
type nativeLaneKey struct{}
type nativeLaneModel struct {
	accountID       int64
	platform, model string
}

func withNativeLaneModel(ctx context.Context, a *Account, model string) context.Context {
	return context.WithValue(ctx, nativeLaneKey{}, nativeLaneModel{a.ID, a.Platform, strings.TrimSpace(model)})
}

type requestLanePricing struct {
	model, provider string
	resolved        *ResolvedPricing
	resolver        *ModelPricingResolver
	amount          *money.Money
	multiplier      float64
	longContext     *bool
	version         string
}

func publicModelPricingPlatform(platform string) bool {
	return platform == PlatformKilo || platform == PlatformOpenCodeGo || platform == PlatformOpenRouter
}

func (p *GatewayRequestPlan) RequiresLanePricing() bool {
	if p == nil || p.store == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return publicModelPricingPlatform(p.budgetPlatform)
}

// Bind the tariff before recording a dispatch attempt, using the wire model.
func (p *GatewayRequestPlan) admitPublicModelLane(ctx context.Context, accountID int64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if playgroundPriceFromContext(ctx) != nil {
		return nil
	}
	platform, _ := ResolvedTargetPlatformFromContext(ctx)
	if platform == "" {
		platform = p.budgetPlatform
	}
	composite := p.budgetEstimate != nil && p.budgetEstimate.Group != nil && p.budgetEstimate.Group.Platform == PlatformComposite
	if !publicModelPricingPlatform(platform) && !composite && !p.deferredLaneAdmission {
		p.selectedPrice.Store(nil)
		return nil
	}
	if p.catalogRepo == nil || p.billing == nil || p.budgetEstimate == nil {
		return ErrModelPricingUnavailable
	}
	account, err := p.catalogRepo.GetByID(ctx, accountID)
	if err != nil {
		return err
	}
	if account == nil || platform != "" && platform != PlatformComposite && account.Platform != platform {
		return ErrModelPricingUnavailable
	}
	platform = account.Platform
	ctx = WithResolvedTargetPlatform(ctx, platform)
	var model string
	if native, ok := ctx.Value(nativeLaneKey{}).(nativeLaneModel); ok {
		if native.accountID != accountID || native.platform != platform || (platform != PlatformCursor && platform != PlatformGemini && platform != PlatformAntigravity) {
			return ErrModelPricingUnavailable
		}
		model = native.model
	} else {
		wire, _ := ctx.Value(tpmWireKey{}).(tpmWireRequest)
		model = strings.TrimSpace(gjson.GetBytes(wire.body, "model").String())
		if model == "" {
			return ErrModelPricingUnavailable
		}
		model = strings.TrimSpace(account.GetMappedModel(model))
	}
	if model == "" {
		return ErrModelPricingUnavailable
	}

	estimate := translatedChatEstimate(ctx, accountID, *p.budgetEstimate)
	if estimate.CacheCreationTokens == 0 {
		if wire, ok := ctx.Value(tpmWireKey{}).(tpmWireRequest); ok && len(wire.body) > 0 && wireBodyHasCacheControl(wire.body) {
			input, _, _ := NormalizeBudgetEstimateBounds(estimate)
			estimate.CacheCreationTokens = input
		}
	}
	estimate.Model = model
	resolver := NewModelPricingResolver(p.channels, p.billing)
	_, _, base := NormalizeBudgetEstimateBounds(estimate)
	key := &APIKey{Group: estimate.Group}
	multiplier, _ := computePeakAwareMultipliers(key, p.budgetBaseMultiplier(ctx, estimate.Group, base), p.spec.PricingAt)
	lane := requestLanePricing{provider: platform, resolver: resolver, multiplier: multiplier, longContext: openAILongContextBillingGate(account)}
	var resolved *ResolvedPricing
	var amount *money.Money
	if publicModelLane(account) {
		if account.IsOpenCodeZenFree() && !zenFreeModelAllowed(account, model) || account.IsKiloFree() && !verifiedKiloFreeTariff(account, model) {
			return ErrModelPricingUnavailable
		}
		resolved = newOfficialFreeTariff(platform)
		free, err := money.NewMoney("USD", "0")
		if err != nil {
			return err
		}
		amount = &free
	} else if account.IsOpenRouterFreeModel(model) {
		if !verifiedOpenRouterFreeTariff(account, model) {
			return ErrModelPricingUnavailable
		}
		resolved = newOfficialFreeTariff(platform)
		free, err := money.NewMoney("USD", "0")
		if err != nil {
			return err
		}
		amount = &free
		lane.model = model
	} else {
		if composite {
			model = p.compositeLanePriceModel(ctx, resolver, estimate.Group, model)
			estimate.Model = model
		}
		resolved = resolver.Resolve(ctx, PricingInput{Model: model, Provider: platform, Group: estimate.Group, GroupID: pricingGroupID(&APIKey{Group: estimate.Group})})
		if resolved.pricingErr != nil || resolved.Mode != BillingModeToken {
			return ErrModelPricingUnavailable
		}
		lane.model, lane.resolved = model, resolved
		amount = p.estimateBudgetHoldForLane(ctx, estimate, &lane)
		if amount == nil || publicModelPricingPlatform(platform) && amount.Amount().Compare(money.Amount{}) <= 0 {
			return ErrModelPricingUnavailable
		}
	}

	previous := p.selectedPrice.Load()
	var upgradedCeiling *money.Money
	if p.budgetAdmitted && previous != nil && amount.Amount().Compare(previous.amount.Amount()) > 0 {
		upgraded, err := p.admitCompositeLaneUpgrade(ctx, estimate, composite, lane, previous, amount)
		if err != nil {
			return err
		}
		upgradedCeiling = upgraded
	}
	if !p.budgetAdmitted {
		laneAmount := amount
		if composite && amount.Amount().Compare(money.Amount{}) > 0 {
			if ceilingAmount := p.compositePaidCeiling(ctx, *p.budgetEstimate, lane, amount); ceilingAmount != nil && ceilingAmount.Amount().Compare(amount.Amount()) > 0 {
				amount = ceilingAmount
			}
		}
		estimate.frozenJob, estimate.frozenAmount = true, amount
		if err := p.reserveBudgetLocked(ctx, estimate); err != nil {
			if amount.Amount().Compare(laneAmount.Amount()) > 0 && p.budgetHold == nil && p.projectHold == nil {
				amount = laneAmount
				estimate.frozenJob, estimate.frozenAmount = true, amount
				if fallbackErr := p.reserveBudgetLocked(ctx, estimate); fallbackErr != nil {
					return fallbackErr
				}
			} else {
				return err
			}
		}
	}
	// A paid-to-free switch can still reuse the original paid ceiling.
	ceiling := amount
	if previous != nil && upgradedCeiling == nil {
		ceiling = previous.amount
	}
	if upgradedCeiling != nil {
		ceiling = upgradedCeiling
	}
	lane.model, lane.resolved, lane.amount = model, resolved, ceiling
	_, lane.version = pricingEvaluationIdentity(resolved, CostInput{Provider: platform, Model: model, Group: estimate.Group, PricingAt: p.spec.PricingAt,
		RateMultiplier: multiplier, ServiceTier: estimate.ServiceTier, ReasoningEffort: estimate.ReasoningEffort, LongContextBillingEnabled: lane.longContext})
	p.selectedPrice.Store(&lane)
	return nil
}

// admitCompositeLaneUpgrade lets a request move to a costlier configured target
// on a composite route: from a free lane to a paid one, or between paid lanes
// when the new wire is priced above the first quote (for example when the
// Anthropic transport carries cache_control markers the first lane did not).
// The new lane must pass the same balance admission it would face if it had
// been selected first. Keys with an active period budget or project hold keep
// their original ceiling: an existing hold cannot be raised in place.
func (p *GatewayRequestPlan) admitCompositeLaneUpgrade(ctx context.Context, estimate RequestBudgetEstimate, composite bool, lane requestLanePricing, previous *requestLanePricing, amount *money.Money) (*money.Money, error) {
	if !composite || estimate.Group == nil || previous == nil || previous.amount == nil || amount == nil ||
		amount.Amount().Compare(previous.amount.Amount()) <= 0 ||
		!estimate.SkipKeyBudget || p.budgetHold != nil || p.projectHold != nil {
		return nil, ErrAPIKeyBudgetUnavailable
	}
	ceiling := amount
	if candidate := p.compositePaidCeiling(ctx, estimate, lane, amount); candidate != nil && candidate.Amount().Compare(amount.Amount()) > 0 {
		ceiling = candidate
	}
	if err := p.checkSkipKeyBudgetBalance(ctx, estimate, ceiling); err != nil {
		if ceiling.Amount().Compare(amount.Amount()) > 0 {
			if fallbackErr := p.checkSkipKeyBudgetBalance(ctx, estimate, amount); fallbackErr != nil {
				return nil, fallbackErr
			}
			return amount, nil
		}
		return nil, err
	}
	return ceiling, nil
}

func (p *GatewayRequestPlan) checkSkipKeyBudgetBalance(ctx context.Context, estimate RequestBudgetEstimate, amount *money.Money) error {
	if amount == nil {
		return nil
	}
	if p.balanceBudgetCheck != nil {
		return p.balanceBudgetCheck(ctx, amount)
	}
	if estimate.SkipBalanceHold {
		return nil
	}
	payer := p.spec.UserID
	if p.store != nil && p.execution.Scope.FundingUserID > 0 {
		payer = p.execution.Scope.FundingUserID
	}
	return p.requestBalanceCache().checkBalanceUpperBound(ctx, payer, amount)
}

func (p *GatewayRequestPlan) compositeLanePriceModel(ctx context.Context, resolver *ModelPricingResolver, group *Group, outbound string) string {
	if p.channels == nil {
		return outbound
	}
	mapping := p.channels.ResolveChannelMapping(ctx, group.ID, p.spec.Model)
	var model string
	switch mapping.BillingModelSource {
	case BillingModelSourceRequested:
		model = p.spec.Model
	case BillingModelSourceChannelMapped:
		model = mapping.MappedModel
	}
	if model != "" && model != outbound && resolver.configuredForKey(ctx, model, &APIKey{Group: group}) != nil {
		return model
	}
	return outbound
}

func newOfficialFreeTariff(platform string) *ResolvedPricing {
	price := &ModelPricing{SupportsCacheBreakdown: true, TokenPricePresence: map[string]bool{
		"input": true, "output": true, "cache_read": true, "cache_write": true, "cache_write_1h": true,
		"image_input": true, "image_output": true, "image_cache_read": true,
	}}
	return &ResolvedPricing{Mode: BillingModeToken, BasePricing: price, Source: "official_free:" + platform, baseSource: "free_lane"}
}

func verifiedKiloFreeTariff(account *Account, model string) bool {
	if !kiloFreeModelAllowed(account, model) {
		return false
	}
	if catalog := account.GetUpstreamModelCatalog(); catalog != nil && catalog.Complete &&
		catalog.IdentityRevision == account.ModelCatalogBaseline().IdentityRevision {
		return true
	}
	// A suffix alone does not establish eligibility for the zero tariff.
	for _, supported := range kiloFreeModelIDs {
		if supported == model {
			return true
		}
	}
	return false
}

func selectedRequestLanePricing(ctx context.Context) *requestLanePricing {
	if plan := GatewayRequestPlanFromContext(ctx); plan != nil && plan.usage.Load() {
		return plan.selectedPrice.Load()
	}
	return nil
}

// Reserve at most one completion, using the highest configured token quote
// for this route, so a costlier fallback cannot strand an admitted paid call.
// Free starts keep their zero ceiling. Rebinding still validates the concrete
// account and final wire model before every send; only the served rate settles.
func (p *GatewayRequestPlan) compositePaidCeiling(ctx context.Context, estimate RequestBudgetEstimate, lane requestLanePricing, ceiling *money.Money) *money.Money {
	targets, ok := CompositeRouteTargetsFromContext(ctx)
	if !ok || len(targets) < 2 || estimate.Group == nil || lane.resolver == nil {
		return ceiling
	}
	for _, target := range targets {
		if !target.Enabled || target.TargetPlatform == "" || target.UpstreamModel == "" || compositePlatformExcluded(ctx, target.TargetPlatform) || target.TargetPlatform == lane.provider && target.UpstreamModel == lane.model || !compositeTargetActionImplemented(target, gatewayRequiredAction(ctx)) {
			continue
		}
		if publicModelPricingPlatform(target.TargetPlatform) && (strings.HasSuffix(target.UpstreamModel, ":free") || strings.HasSuffix(target.UpstreamModel, "-free")) {
			continue
		}
		targetCtx := WithResolvedTargetPlatform(ctx, target.TargetPlatform)
		model := p.compositeLanePriceModel(targetCtx, lane.resolver, estimate.Group, target.UpstreamModel)
		resolved := lane.resolver.configuredForKey(targetCtx, model, &APIKey{Group: estimate.Group})
		if resolved == nil || resolved.pricingErr != nil || resolved.Mode != BillingModeToken {
			continue
		}
		fallback := requestLanePricing{model: model, provider: target.TargetPlatform, resolved: resolved, resolver: lane.resolver, multiplier: lane.multiplier}
		targetEstimate := estimate
		targetEstimate.Model = model
		if compositeTargetDropsCacheControl(p.spec.Protocol, target) {
			targetEstimate.CacheCreationTokens = 0
		}
		cost := p.estimateBudgetHoldForLane(targetCtx, targetEstimate, &fallback)
		if cost == nil && targetEstimate.CacheCreationTokens > 0 {
			// A fallback target without cache_write pricing may still serve this
			// route once its transport drops or strips cache_control; include its
			// input-rate quote so failover is not stranded below the ceiling.
			targetEstimate.CacheCreationTokens = 0
			cost = p.estimateBudgetHoldForLane(targetCtx, targetEstimate, &fallback)
		}
		if cost != nil && cost.Amount().Compare(ceiling.Amount()) > 0 {
			ceiling = cost
		}
	}
	return ceiling
}
