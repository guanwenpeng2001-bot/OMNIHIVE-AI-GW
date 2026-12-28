package service

import (
	"context"
	"strings"
	"time"

	infraerrors "github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/errors"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/domain"
)

// ErrCompositeTargetActionUnsupported is returned when a request resolves to a
// composite route whose ordered targets all lack a verified adapter for the
// requested action. The request fails explicitly instead of silently rerouting
// to a target that cannot serve it.
var ErrCompositeTargetActionUnsupported = infraerrors.BadRequest(
	"COMPOSITE_TARGET_ACTION_UNSUPPORTED",
	"no ordered composite target implements the requested action",
)

var ErrCompositeTargetLookup = infraerrors.ServiceUnavailable("COMPOSITE_TARGET_LOOKUP_FAILED", "Composite target availability could not be verified")

type compositeTargetAdvancementKey struct{}

// WithCompositeTargetAdvancement enables ordered-target advancement for the
// current request. Only a trunk that rewrites the outbound model to the target
// it selected may enable it: on every other entry point the request body still
// carries the model of the target resolved once by the middleware, so advancing
// would pair a request model with a different target's model.
func WithCompositeTargetAdvancement(ctx context.Context) context.Context {
	if ctx == nil {
		return ctx
	}
	return context.WithValue(ctx, compositeTargetAdvancementKey{}, true)
}

func compositeTargetAdvancementEnabled(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	enabled, _ := ctx.Value(compositeTargetAdvancementKey{}).(bool)
	return enabled
}

type compositeExcludedAccountsKey struct{}

// WithCompositeExcludedAccounts records the accounts the current failover loop
// already excluded, so ordered-target resolution can advance to the next target
// once every candidate of the earlier targets is excluded. The map is read, not
// copied: the caller keeps owning it.
func WithCompositeExcludedAccounts(ctx context.Context, excluded map[int64]struct{}) context.Context {
	if ctx == nil || len(excluded) == 0 {
		return ctx
	}
	return context.WithValue(ctx, compositeExcludedAccountsKey{}, excluded)
}

func compositeExcludedAccounts(ctx context.Context) map[int64]struct{} {
	if ctx == nil {
		return nil
	}
	excluded, _ := ctx.Value(compositeExcludedAccountsKey{}).(map[int64]struct{})
	return excluded
}

type compositeExcludedPlatformsKey struct{}

// WithCompositeExcludedPlatforms records target platforms rejected for request
// compatibility during the current request so failover advances to alternate
// platforms instead of repeating the same incompatible provider.
func WithCompositeExcludedPlatforms(ctx context.Context, excluded map[string]struct{}) context.Context {
	if ctx == nil || len(excluded) == 0 {
		return ctx
	}
	return context.WithValue(ctx, compositeExcludedPlatformsKey{}, excluded)
}

func compositeExcludedPlatforms(ctx context.Context) map[string]struct{} {
	if ctx == nil {
		return nil
	}
	excluded, _ := ctx.Value(compositeExcludedPlatformsKey{}).(map[string]struct{})
	return excluded
}

type compositeStickySessionKey struct{}

// WithCompositeStickySession passes the request's sticky session key into
// composite target resolution so an active conversation stays pinned to its
// warm channel and account across turns instead of jumping back to target 0.
func WithCompositeStickySession(ctx context.Context, sessionHash string) context.Context {
	if ctx == nil || strings.TrimSpace(sessionHash) == "" {
		return ctx
	}
	return context.WithValue(ctx, compositeStickySessionKey{}, strings.TrimSpace(sessionHash))
}

func compositePlatformExcluded(ctx context.Context, platform string) bool {
	if platform == "" {
		return false
	}
	excluded := compositeExcludedPlatforms(ctx)
	if len(excluded) == 0 {
		return false
	}
	_, skip := excluded[platform]
	return skip
}

// hasAlternateCompositePlatform reports whether the composite route still has
// at least one enabled, action-compatible, non-excluded target on a different
// platform than currentPlatform.
func hasAlternateCompositePlatform(ctx context.Context, currentPlatform string) bool {
	if currentPlatform == "" {
		return false
	}
	targets, ok := CompositeRouteTargetsFromContext(ctx)
	if !ok || len(targets) < 2 {
		return false
	}
	action := gatewayRequiredAction(ctx)
	for _, target := range targets {
		if !target.Enabled || target.TargetPlatform == "" || target.TargetPlatform == currentPlatform {
			continue
		}
		if compositePlatformExcluded(ctx, target.TargetPlatform) {
			continue
		}
		if !compositeTargetActionImplemented(target, action) {
			continue
		}
		return true
	}
	return false
}

// compositeTargetActionImplemented reports whether one target platform has a
// verified adapter for the request action. An unknown action is not gated here:
// the gateway admission decides those requests.
func compositeTargetActionImplemented(target CompositeRouteTarget, action string) bool {
	action = strings.TrimSpace(action)
	if action == "" {
		return true
	}
	descriptor := domain.PlatformAction(domain.ActionIdentity{
		Platform:          target.TargetPlatform,
		HostedAccountType: target.AccountType,
	}, action)
	return descriptor.Status == domain.ActionImplemented
}

// compositeTargetActionGatedTargets keeps the declared order but drops targets
// that cannot serve the request action. A non-empty action with no remaining
// target is an explicit error rather than a silent single-target fallback.
func compositeTargetActionGatedTargets(targets []CompositeRouteTarget, action string) ([]CompositeRouteTarget, error) {
	if len(targets) == 0 {
		return nil, nil
	}
	gated := make([]CompositeRouteTarget, 0, len(targets))
	for _, target := range targets {
		if compositeTargetActionImplemented(target, action) {
			gated = append(gated, target)
		}
	}
	if len(gated) == 0 && strings.TrimSpace(action) != "" {
		return nil, ErrCompositeTargetActionUnsupported
	}
	return gated, nil
}

// compositeTargetUpstreamModel resolves the model a target forwards upstream.
// An empty target model keeps the legacy "use the requested model" meaning.
func compositeTargetUpstreamModel(target CompositeRouteTarget, requestedModel string) string {
	if model := strings.TrimSpace(target.UpstreamModel); model != "" {
		return model
	}
	return strings.TrimSpace(requestedModel)
}

// compositeTargetLoadDenominator applies the target's scheduling weight to an
// account's load denominator. Weight shapes how much traffic a target attracts;
// the hard concurrency cap stays the account's own Concurrency and is never
// scaled by weight.
func compositeTargetLoadDenominator(base, weight int) int {
	if weight <= 0 || weight == CompositeTargetDefaultWeight {
		return base
	}
	scaled := (base*weight + CompositeTargetDefaultWeight/2) / CompositeTargetDefaultWeight
	if scaled < 1 {
		scaled = 1
	}
	return scaled
}

// CompositeTargetForAttempt resolves the ordered target the next selection
// attempt should use for a request whose composite decision already sits on the
// context. Server trunks that receive the platform as a parameter use it so
// cross-platform fallback follows the same declared order as the scheduler.
// The caller must put the already-excluded accounts on the context with
// WithCompositeExcludedAccounts and enable advancement with
// WithCompositeTargetAdvancement; without it ok=false, so the caller keeps the
// target already resolved for the request.
func (s *GatewayService) CompositeTargetForAttempt(ctx context.Context, groupID *int64) (CompositeRouteTarget, bool, error) {
	gated, publicModel, err := compositeGatedTargetsForAttempt(ctx)
	if err != nil || len(gated) == 0 {
		return CompositeRouteTarget{}, false, err
	}
	if !compositeTargetAdvancementEnabled(ctx) {
		return CompositeRouteTarget{}, false, nil
	}
	ordered := s.orderCompositeTargetsForSticky(ctx, groupID, reserveLastCompositeTarget(ctx, gated), publicModel)
	target, ok := compositeWalkTargets(ctx, ordered, func(walkCtx context.Context, candidate CompositeRouteTarget) bool {
		decision := CompositeRouteDecision{
			Matched:        true,
			PublicModel:    publicModel,
			TargetPlatform: candidate.TargetPlatform,
			AccountType:    candidate.AccountType,
			Targets:        gated,
		}
		return s.compositeTargetHasCandidate(walkCtx, groupID, decision, candidate, publicModel)
	})
	return target, ok, nil
}

// CompositeTargetForAttempt is the OpenAI trunk counterpart: it walks the same
// declared order using the OpenAI schedulable-account listing.
func (s *OpenAIGatewayService) CompositeTargetForAttempt(ctx context.Context, groupID *int64) (CompositeRouteTarget, bool, error) {
	gated, publicModel, err := compositeGatedTargetsForAttempt(ctx)
	if err != nil || len(gated) == 0 {
		return CompositeRouteTarget{}, false, err
	}
	if !compositeTargetAdvancementEnabled(ctx) {
		return CompositeRouteTarget{}, false, nil
	}
	if len(gated) == 1 {
		return gated[0], true, nil
	}

	var lookupErr error
	for _, target := range s.orderCompositeTargetsForSticky(ctx, groupID, reserveLastCompositeTarget(ctx, gated), publicModel) {
		ok, err := s.compositeTargetHasCandidate(ctx, groupID, target, publicModel)
		if err != nil {
			lookupErr = err
			continue
		}
		if ok {
			return target, true, nil
		}
	}
	if lookupErr != nil {
		return CompositeRouteTarget{}, false, lookupErr
	}
	return gated[len(gated)-1], true, nil
}

// compositeGatedTargetsForAttempt returns the action-gated ordered targets of the
// current request plus the public model used for candidate model checks.
func compositeGatedTargetsForAttempt(ctx context.Context) ([]CompositeRouteTarget, string, error) {
	targets, ok := CompositeRouteTargetsFromContext(ctx)
	if !ok {
		return nil, "", nil
	}
	gated, err := compositeTargetActionGatedTargets(targets, gatewayRequiredAction(ctx))
	if err != nil {
		return nil, "", err
	}
	return gated, compositeRequestPublicModel(ctx, CompositeRouteDecision{}), nil
}

// compositeWalkTargets returns the first target with a candidate; when every
// target is exhausted the last one is returned so the existing "no available
// account" handling still applies.
func compositeWalkTargets(ctx context.Context, targets []CompositeRouteTarget, hasCandidate func(context.Context, CompositeRouteTarget) bool) (CompositeRouteTarget, bool) {
	if len(targets) == 0 {
		return CompositeRouteTarget{}, false
	}
	if len(targets) == 1 {
		return targets[0], true
	}
	for _, target := range targets {
		if hasCandidate(ctx, target) {
			return target, true
		}
	}
	return targets[len(targets)-1], true
}

// compositeTargetHasCandidate is the OpenAI trunk candidate check.
func (s *OpenAIGatewayService) compositeTargetHasCandidate(ctx context.Context, groupID *int64, target CompositeRouteTarget, requestedModel string) (bool, error) {
	if compositePlatformExcluded(ctx, target.TargetPlatform) {
		return false, nil
	}
	targetCtx := WithCompositeRouteDecision(ctx, CompositeRouteDecision{
		Matched:        true,
		PublicModel:    requestedModel,
		TargetPlatform: target.TargetPlatform,
		AccountType:    target.AccountType,
		UpstreamModel:  compositeTargetUpstreamModel(target, requestedModel),
		SelectedTarget: &target,
	})
	accounts, err := s.listSchedulableAccounts(targetCtx, groupID, target.TargetPlatform)
	if err != nil {
		return false, ErrCompositeTargetLookup
	}
	scheduler := &defaultOpenAIAccountScheduler{service: s}
	model := compositeTargetForwardModel(targetCtx, &target, ChannelMappingResult{}, requestedModel, s.channelService, groupID)
	req := OpenAIAccountScheduleRequest{
		Platform: target.TargetPlatform, GroupID: groupID,
		RequestedModel: model, RequiredTransport: OpenAIUpstreamTransportAny,
		RequirePrivacySet: s.openAIGroupRequiresPrivacySet(ctx, groupID),
		ExcludedIDs:       compositeExcludedAccounts(ctx),
	}
	if forwardModel, ok := openAIForwardModelFromContext(ctx); ok {
		req.RequireCompact = forwardModel.useCompactModelMapping
	}
	targetCtx = WithOpenAIForwardModel(targetCtx, model, req.RequireCompact)
	if plan := GatewayRequestPlanFromContext(ctx); plan != nil && plan.Snapshot().Protocol == "chat_completions" {
		req.RequiredCapability = OpenAIEndpointCapabilityChatCompletions
	}
	if target.TargetPlatform == PlatformGrok {
		now := time.Now()
		accounts = filterGrokTeamModelRateLimitedAccounts(accounts, model, now)
		accounts = filterGrokModelQuotaBlockedAccounts(accounts, model, now)
	}
	var lookupErr error
	for index := range accounts {
		account := &accounts[index]
		if scheduler.loadCandidateFailureReason(targetCtx, account, req, nil) != "" {
			continue
		}
		if !accountAllowedByHostedRequest(targetCtx, account) {
			continue
		}
		if !account.IsSchedulableForModelWithContext(targetCtx, model) {
			continue
		}
		parent, err := loadCatalogCredentialAccount(targetCtx, s.accountRepo, account)
		if err != nil {
			lookupErr = ErrCompositeTargetLookup
			continue
		}
		if !AccountSupportsResolvedModel(targetCtx, account, requestedModel, AccountModelBindingOptions{Endpoint: openAICompatiblePlanCatalogEndpoint(targetCtx, account), CredentialAccount: parent}) {
			continue
		}
		return true, nil
	}
	return false, lookupErr
}

// RemainingCompositeTargets returns the later, action-compatible targets after
// authoritative selection exhausts the current one, before any upstream send.
func RemainingCompositeTargets(ctx context.Context) (context.Context, bool) {
	selected, ok := compositeSelectedTargetFromContext(ctx)
	if !ok {
		return ctx, false
	}
	targets, _, err := compositeGatedTargetsForAttempt(ctx)
	if err == nil {
		for i, target := range targets {
			if target == selected && i+1 < len(targets) {
				if _, saved := ctx.Value(initialCompositeRouteTargetsKey{}).([]CompositeRouteTarget); !saved {
					ctx = context.WithValue(ctx, initialCompositeRouteTargetsKey{}, append([]CompositeRouteTarget(nil), targets...))
				}
				return WithCompositeRouteTargets(ctx, targets[i+1:]), true
			}
		}
	}
	return ctx, false
}

// CompositeTargetForwardModel returns the input to account mapping. Planned
// composite requests use the frozen channel configuration for this target.
// The supplied mapping remains the fallback for callers without that plan.
func CompositeTargetForwardModel(ctx context.Context, target *CompositeRouteTarget, mapping ChannelMappingResult, requestedModel string) string {
	channels, groupID := plannedCompositeTargetChannels(ctx)
	return compositeTargetForwardModel(ctx, target, mapping, requestedModel, channels, groupID)
}

func plannedCompositeTargetChannels(ctx context.Context) (*ChannelService, *int64) {
	if _, known := CompositeRouteSourceFromContext(ctx); known {
		if plan := GatewayRequestPlanFromContext(ctx); plan != nil && plan.spec.BillingGroupID > 0 {
			return plan.channels, &plan.spec.BillingGroupID
		}
	}
	return nil, nil
}

func explicitCompositeTargetModel(ctx context.Context, target CompositeRouteTarget, publicModel string) string {
	model := strings.TrimSpace(target.UpstreamModel)
	source, _ := CompositeRouteSourceFromContext(ctx)
	if model == publicModel && (source == CompositeRouteSourceAccount || source == CompositeRouteSourceDetector) {
		return ""
	}
	return model
}

func compositeTargetForwardModel(ctx context.Context, target *CompositeRouteTarget, mapping ChannelMappingResult, requestedModel string, channels *ChannelService, groupID *int64) string {
	if target != nil {
		if publicModel, ok := RequestedPublicModelFromContext(ctx); ok {
			requestedModel = publicModel
		}
		if model := explicitCompositeTargetModel(ctx, *target, requestedModel); model != "" {
			return model
		}
		if channels != nil && groupID != nil {
			targetCtx := WithResolvedTargetPlatform(ctx, target.TargetPlatform)
			mapping, _ = resolveChannelMappingAndRestriction(targetCtx, channels, groupID, requestedModel)
		}
	}
	if mapping.Mapped {
		if model := strings.TrimSpace(mapping.MappedModel); model != "" {
			return model
		}
	}
	return requestedModel
}

// WithCompositeTargetSelectionContext re-points the composite decision on the
// context at one ordered target and applies its affinity TTL, so a trunk that
// receives the platform as a parameter schedules and binds the session for
// exactly that target.
func WithCompositeTargetSelectionContext(ctx context.Context, target CompositeRouteTarget) context.Context {
	targets, _ := CompositeRouteTargetsFromContext(ctx)
	publicModel := compositeRequestPublicModel(ctx, CompositeRouteDecision{})
	decision := CompositeRouteDecision{
		Matched:        true,
		PublicModel:    publicModel,
		TargetPlatform: target.TargetPlatform,
		AccountType:    target.AccountType,
		UpstreamModel:  compositeTargetUpstreamModel(target, publicModel),
		Targets:        targets,
		SelectedTarget: &target,
	}
	return WithCompositeTargetStickyTTL(WithCompositeRouteDecision(ctx, decision))
}

// ActiveCompositeTargetFromContext returns the ordered target the current
// selection attempt is using: the pinned selected target, otherwise the target
// matching the platform resolved for the request, otherwise the first declared
// target.
func ActiveCompositeTargetFromContext(ctx context.Context) (CompositeRouteTarget, bool) {
	if pinned, ok := compositeSelectedTargetFromContext(ctx); ok {
		return pinned, true
	}
	targets, ok := CompositeRouteTargetsFromContext(ctx)
	if !ok {
		return CompositeRouteTarget{}, false
	}
	if platform, ok := ResolvedTargetPlatformFromContext(ctx); ok {
		for _, target := range targets {
			if target.TargetPlatform == platform {
				return target, true
			}
		}
	}
	return targets[0], true
}

// compositeRequestPublicModel prefers the public model recorded for the request.
func compositeRequestPublicModel(ctx context.Context, decision CompositeRouteDecision) string {
	if model, ok := RequestedPublicModelFromContext(ctx); ok {
		return model
	}
	return decision.PublicModel
}

// compositeDecisionForTarget re-points a decision at one ordered target while
// keeping the full ordered list for downstream handlers. The chosen target is
// pinned on the decision so same-platform targets stay distinguishable.
func (s *GatewayService) compositeDecisionForTarget(ctx context.Context, groupID *int64, decision CompositeRouteDecision, target CompositeRouteTarget, requestedModel string) CompositeRouteDecision {
	decision.TargetPlatform = target.TargetPlatform
	decision.AccountType = target.AccountType
	decision.Targets = append([]CompositeRouteTarget(nil), decision.Targets...)
	selected := target
	decision.SelectedTarget = &selected
	targetCtx := WithCompositeRouteDecision(ctx, decision)
	decision.UpstreamModel = compositeTargetForwardModel(targetCtx, &target, ChannelMappingResult{}, requestedModel, s.channelService, groupID)
	return decision
}

// compositeTargetHasCandidate reports whether one target still has an account
// that is not excluded, satisfies the target constraints and can serve the
// target model. It reuses the existing schedulable-account listing and model
// selection checks instead of building a parallel resolution chain.
func (s *GatewayService) compositeTargetHasCandidate(ctx context.Context, groupID *int64, decision CompositeRouteDecision, target CompositeRouteTarget, requestedModel string) bool {
	if compositePlatformExcluded(ctx, target.TargetPlatform) {
		return false
	}
	targetDecision := s.compositeDecisionForTarget(ctx, groupID, decision, target, requestedModel)
	targetCtx := WithCompositeRouteDecision(ctx, targetDecision)
	model := targetDecision.UpstreamModel
	forward, _ := openAIForwardModelFromContext(ctx)
	targetCtx = WithOpenAIForwardModel(targetCtx, model, forward.useCompactModelMapping)
	accounts, _, err := s.listSchedulableAccounts(targetCtx, groupID, target.TargetPlatform, false)
	if err != nil {
		return false
	}
	excluded := compositeExcludedAccounts(ctx)
	for index := range accounts {
		account := &accounts[index]
		if _, skip := excluded[account.ID]; skip {
			continue
		}
		if !s.isAccountSchedulableForModelSelection(targetCtx, account, model) {
			continue
		}
		parent, err := loadCatalogCredentialAccount(targetCtx, s.accountRepo, account)
		if err != nil || !AccountSupportsResolvedModel(targetCtx, account, requestedModel, AccountModelBindingOptions{Endpoint: gatewaySelectionCatalogEndpoint(targetCtx, account), CredentialAccount: parent}) {
			continue
		}
		return true
	}
	return false
}

// selectCompositeDecisionTarget walks the ordered targets and returns the first
// one that still has a candidate. A single target keeps the existing selection
// path untouched (including its wait-queue behavior); when every target is
// exhausted the last one is returned so the existing "no available account"
// handling still applies. Walking requires WithCompositeTargetAdvancement: the
// declared order is only meaningful for a caller that also sends the selected
// target's upstream model.
func (s *GatewayService) selectCompositeDecisionTarget(ctx context.Context, groupID *int64, decision CompositeRouteDecision, requestedModel, action string) (CompositeRouteDecision, error) {
	if !compositeTargetAdvancementEnabled(ctx) {
		// 只有能在本次尝试内改写模型的主干才推进目标：其它入口的请求体仍带着中间件
		// 解析出的目标模型，推进会把请求模型与另一个目标的目标模型错配。这些入口保持
		// 既有单目标语义，动作由既有的账号级动作证据与分派检查把关。
		return decision, nil
	}
	targets, err := compositeTargetActionGatedTargets(decision.Targets, action)
	if err != nil {
		return decision, err
	}
	if len(targets) == 0 {
		return decision, nil
	}
	decision.Targets = targets
	publicModel := compositeRequestPublicModel(ctx, decision)
	if len(targets) == 1 {
		return s.compositeDecisionForTarget(ctx, groupID, decision, targets[0], publicModel), nil
	}
	for _, target := range s.orderCompositeTargetsForSticky(ctx, groupID, reserveLastCompositeTarget(ctx, targets), publicModel) {
		if s.compositeTargetHasCandidate(ctx, groupID, decision, target, publicModel) {
			return s.compositeDecisionForTarget(ctx, groupID, decision, target, publicModel), nil
		}
	}
	return s.compositeDecisionForTarget(ctx, groupID, decision, targets[len(targets)-1], publicModel), nil
}

// Conversation affinity for composite routes.
//
// The declared target order decides where a new conversation starts and which
// target is tried next when the current one cannot serve. Once a conversation
// has been served by a target, later turns of the same conversation try that
// target first for as long as its account can still take the request: moving a
// conversation between accounts or platforms discards the upstream prompt
// cache and the whole history is billed again as uncached input. The binding
// is the same sticky-session record account selection uses, so it expires with
// it, and a conversation whose target becomes unavailable falls back to the
// declared order.
func compositeStickySession(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	hash, _ := ctx.Value(compositeStickySessionKey{}).(string)
	return hash
}

func compositeReservingFinalTarget(ctx context.Context, targets []CompositeRouteTarget) bool {
	if len(targets) < 2 || len(compositeExcludedAccounts(ctx)) == 0 {
		return false
	}
	budget := AttemptDecisionBudget(ctx)
	return budget.Number > 0 && budget.Remaining == 1
}

func preferStickyCompositeTarget(ctx context.Context, targets []CompositeRouteTarget, account *Account, publicModel string, channels *ChannelService, groupID *int64) []CompositeRouteTarget {
	if len(targets) < 2 || account == nil || !account.IsSchedulable() || compositePlatformExcluded(ctx, account.Platform) {
		return targets
	}
	for i, target := range targets {
		if !target.Enabled || target.TargetPlatform != account.Platform || !compositeTargetAllowsAccount(target, account) {
			continue
		}
		model := compositeTargetForwardModel(ctx, &target, ChannelMappingResult{}, publicModel, channels, groupID)
		if !account.IsSchedulableForModelWithContext(ctx, model) {
			continue
		}
		if i == 0 {
			return targets
		}
		reordered := make([]CompositeRouteTarget, 0, len(targets))
		reordered = append(reordered, targets[i])
		reordered = append(reordered, targets[:i]...)
		reordered = append(reordered, targets[i+1:]...)
		return reordered
	}
	return targets
}

func (s *GatewayService) orderCompositeTargetsForSticky(ctx context.Context, groupID *int64, targets []CompositeRouteTarget, publicModel string) []CompositeRouteTarget {
	if s == nil || len(targets) < 2 || compositeReservingFinalTarget(ctx, targets) {
		return targets
	}
	sessionHash := compositeStickySession(ctx)
	if sessionHash == "" {
		return targets
	}
	stickyAccountID := prefetchedStickyAccountIDFromContext(ctx, groupID)
	if stickyAccountID <= 0 && s.cache != nil {
		if id, err := s.cache.GetSessionAccountID(ctx, derefGroupID(groupID), sessionHash); err == nil && id > 0 {
			stickyAccountID = id
		} else if !strings.HasPrefix(sessionHash, "gemini:") && compositeTargetsContainPlatform(targets, PlatformGemini) {
			if id, err := s.cache.GetSessionAccountID(ctx, derefGroupID(groupID), "gemini:"+sessionHash); err == nil && id > 0 {
				stickyAccountID = id
			}
		}
	}
	if stickyAccountID <= 0 {
		return targets
	}
	if _, excluded := compositeExcludedAccounts(ctx)[stickyAccountID]; excluded {
		return targets
	}
	if s.accountRepo == nil {
		return targets
	}
	account, err := s.accountRepo.GetByID(ctx, stickyAccountID)
	if err != nil || account == nil {
		return targets
	}
	return preferStickyCompositeTarget(ctx, targets, account, publicModel, s.channelService, groupID)
}

func (s *OpenAIGatewayService) orderCompositeTargetsForSticky(ctx context.Context, groupID *int64, targets []CompositeRouteTarget, publicModel string) []CompositeRouteTarget {
	if s == nil || len(targets) < 2 || compositeReservingFinalTarget(ctx, targets) {
		return targets
	}
	sessionHash := compositeStickySession(ctx)
	if sessionHash == "" || s.cache == nil {
		return targets
	}
	stickyAccountID, err := s.getStickySessionAccountID(ctx, groupID, sessionHash)
	if err != nil || stickyAccountID <= 0 {
		return targets
	}
	if _, excluded := compositeExcludedAccounts(ctx)[stickyAccountID]; excluded {
		return targets
	}
	account, err := s.getSchedulableAccount(ctx, stickyAccountID)
	if err != nil || account == nil {
		return targets
	}
	return preferStickyCompositeTarget(ctx, targets, account, publicModel, s.channelService, groupID)
}

func compositeTargetsContainPlatform(targets []CompositeRouteTarget, platform string) bool {
	for _, target := range targets {
		if target.Enabled && target.TargetPlatform == platform {
			return true
		}
	}
	return false
}

// The final dispatch opportunity belongs to the configured fallback block at
// the tail of the route. If that platform has no eligible candidate, keep
// trying earlier candidates in order. Do not change the first attempt or
// broaden the original attempt budget.
func reserveLastCompositeTarget(ctx context.Context, targets []CompositeRouteTarget) []CompositeRouteTarget {
	if len(targets) < 2 || len(compositeExcludedAccounts(ctx)) == 0 {
		return targets
	}
	budget := AttemptDecisionBudget(ctx)
	if budget.Number == 0 || budget.Remaining != 1 {
		return targets
	}
	firstPlatform := ""
	for _, target := range targets {
		if !compositePlatformExcluded(ctx, target.TargetPlatform) {
			firstPlatform = target.TargetPlatform
			break
		}
	}
	lastIdx := -1
	for i := len(targets) - 1; i >= 0; i-- {
		if !compositePlatformExcluded(ctx, targets[i].TargetPlatform) {
			lastIdx = i
			break
		}
	}
	if lastIdx <= 0 || targets[lastIdx].TargetPlatform == firstPlatform {
		return targets
	}
	lastPlatform := targets[lastIdx].TargetPlatform
	start := lastIdx
	for start > 0 && targets[start-1].TargetPlatform == lastPlatform {
		start--
	}
	reordered := make([]CompositeRouteTarget, 0, len(targets))
	reordered = append(reordered, targets[start:lastIdx+1]...)
	reordered = append(reordered, targets[:start]...)
	reordered = append(reordered, targets[lastIdx+1:]...)
	return reordered
}
