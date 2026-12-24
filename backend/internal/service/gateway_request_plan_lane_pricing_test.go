//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/config"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/core/money"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/core/scope"
	"github.com/stretchr/testify/require"
)

func TestGatewayBudgetBindsFreeTariffToSelectedAccount(t *testing.T) {
	const model = "kilo-auto/free"
	free := freeAccount(PlatformKilo, KiloAccountModeFree)
	paid := freeAccount(PlatformKilo, KiloAccountModeAPIKey)
	price := 1.0
	group := &Group{ID: 7, Platform: PlatformKilo, RateMultiplier: 1,
		ModelPricing: []ChannelModelPricing{{Models: []string{model}, InputPrice: &price, OutputPrice: &price}}}
	plan := NewGatewayRequestPlan(GatewayRequestSpec{Model: model, UserID: 1, APIKeyID: 2, ExecutionID: "test"})
	plan.billing = NewBillingService(&config.Config{}, nil)
	plan.catalogRepo = &mockAccountRepoForPlatform{accountsByID: map[int64]*Account{1: free, 2: paid}}
	plan.budgetPlatform = PlatformKilo
	plan.budgetEstimate = &RequestBudgetEstimate{Group: group, InputTokens: 1, OutputTokens: 1, SkipKeyBudget: true}

	ctx := withTPMWire(WithGatewayRequestPlan(t.Context(), plan), []byte(`{"model":"kilo-auto/free"}`), "/chat/completions")
	require.NoError(t, plan.admitPublicModelLane(ctx, 1))
	require.ErrorIs(t, plan.admitPublicModelLane(ctx, 2), ErrAPIKeyBudgetUnavailable)
	require.True(t, plan.Record())
	cost, err := plan.billing.CalculateCostUnified(CostInput{Ctx: ctx, Model: model, RateMultiplier: 1,
		Tokens: UsageTokens{InputTokens: 1, OutputTokens: 1, CacheReadTokens: 1}})
	require.NoError(t, err)
	require.Equal(t, PricingStateFree, cost.PricingState)
	require.Zero(t, cost.ActualCost)
	require.False(t, verifiedKiloFreeTariff(free, "unverified/free"))
}

func TestGatewayBudgetAdmitsOpenRouterFreeTariff(t *testing.T) {
	const model = "baidu/ernie-5.5-flash-preview:free"
	account := &Account{ID: 16, Platform: PlatformOpenRouter, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "key"}}
	free := true
	account.Extra = map[string]any{UpstreamModelCatalogExtraKey: &AccountModelCatalogSnapshot{Complete: true, SourceKind: "live", DiscoveredModels: []string{model}}}
	account.SetUpstreamModelMetadataSnapshot(UpstreamModelMetadataSnapshot{Models: map[string]UpstreamModelMetadata{model: {ID: model, Free: &free}}})
	group := &Group{ID: 10, Platform: PlatformOpenRouter, RateMultiplier: 1}
	plan := NewGatewayRequestPlan(GatewayRequestSpec{Model: model, UserID: 1, APIKeyID: 2, ExecutionID: "test-openrouter-free"})
	plan.billing = NewBillingService(&config.Config{}, nil)
	plan.catalogRepo = &mockAccountRepoForPlatform{accountsByID: map[int64]*Account{16: account}}
	plan.budgetPlatform = PlatformOpenRouter
	plan.budgetEstimate = &RequestBudgetEstimate{Group: group, InputTokens: 1, OutputTokens: 1, SkipKeyBudget: true}
	ctx := withTPMWire(WithGatewayRequestPlan(context.Background(), plan), []byte(`{"model":"baidu/ernie-5.5-flash-preview:free"}`), "/chat/completions")
	require.NoError(t, plan.admitPublicModelLane(ctx, 16))
	lane := plan.selectedPrice.Load()
	require.NotNil(t, lane)
	require.Equal(t, "official_free:openrouter", lane.resolved.Source)
	require.Equal(t, 0, lane.amount.Amount().Compare(money.Amount{}))

	account.Extra[UpstreamModelCatalogStateExtraKey] = AccountModelCatalogState{IdentityRevision: 1}
	require.ErrorIs(t, plan.admitPublicModelLane(ctx, 16), ErrModelPricingUnavailable, "stale discovery cannot establish a free tariff")
}

func TestGatewayBudgetPricesOpenRouterMappedWireModel(t *testing.T) {
	const alias = "promo:free"
	const wireModel = "openai/gpt-5"
	account := &Account{ID: 16, Platform: PlatformOpenRouter, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "key", "model_mapping": map[string]string{alias: wireModel}}}
	group := &Group{ID: 10, Platform: PlatformOpenRouter, RateMultiplier: 1, ModelPricing: []ChannelModelPricing{{Platform: PlatformOpenRouter, Models: []string{wireModel}, BillingMode: BillingModeToken, InputPrice: priceFactNumber(1e-6), OutputPrice: priceFactNumber(1e-6)}}}
	plan := NewGatewayRequestPlan(GatewayRequestSpec{Model: alias, UserID: 1, APIKeyID: 2, ExecutionID: "openrouter-mapped-paid"})
	plan.billing = NewBillingService(&config.Config{}, nil)
	plan.catalogRepo = &mockAccountRepoForPlatform{accountsByID: map[int64]*Account{16: account}}
	plan.budgetPlatform = PlatformOpenRouter
	plan.budgetEstimate = &RequestBudgetEstimate{Group: group, InputTokens: 1, OutputTokens: 1, SkipKeyBudget: true}
	ctx := withTPMWire(WithGatewayRequestPlan(context.Background(), plan), []byte(`{"model":"promo:free"}`), "/chat/completions")
	require.NoError(t, plan.admitPublicModelLane(ctx, 16))
	lane := plan.selectedPrice.Load()
	require.NotNil(t, lane)
	require.Equal(t, wireModel, lane.model)
	require.NotEqual(t, "free_lane", lane.resolved.baseSource)
	require.Equal(t, "0.00000400", lane.amount.String())

	account.Credentials["model_mapping"] = map[string]string{alias: "vendor/free-model:free"}
	require.ErrorIs(t, plan.admitPublicModelLane(ctx, 16), ErrModelPricingUnavailable, "a free suffix without current discovered free metadata is unpriced")
}

func TestCompositeLaneUsesAccountBoundNativeModel(t *testing.T) {
	for _, platform := range []string{PlatformCursor, PlatformGemini, PlatformAntigravity} {
		const model = "grok-4.7"
		a := &Account{ID: 4, Platform: platform, Type: AccountTypeOAuth}
		group := &Group{ID: 7, Platform: PlatformComposite, RateMultiplier: 1, ModelPricing: []ChannelModelPricing{{Platform: platform, Models: []string{model}, BillingMode: BillingModeToken, InputPrice: priceFactNumber(1e-6), OutputPrice: priceFactNumber(2e-6)}}}
		plan := NewGatewayRequestPlan(GatewayRequestSpec{Model: model, UserID: 1, APIKeyID: 2, ExecutionID: "native-budget"})
		plan.billing = NewBillingService(&config.Config{}, nil)
		plan.catalogRepo = &mockAccountRepoForPlatform{accountsByID: map[int64]*Account{4: a, 5: {ID: 5, Platform: platform}}}
		plan.budgetPlatform = PlatformComposite
		plan.budgetEstimate = &RequestBudgetEstimate{Group: group, InputTokens: 2, OutputTokens: 10, SkipKeyBudget: true}
		ctx := withTPMWire(WithGatewayRequestPlan(t.Context(), plan), []byte{0, 0, 1, 2}, "/agent.v1.AgentService/Run")
		require.ErrorIs(t, plan.admitPublicModelLane(ctx, 4), ErrModelPricingUnavailable)
		ctx = withNativeLaneModel(ctx, a, model)
		require.ErrorIs(t, plan.admitPublicModelLane(ctx, 5), ErrModelPricingUnavailable)
		require.NoError(t, plan.admitPublicModelLane(ctx, 4))
		require.Equal(t, model, plan.selectedPrice.Load().model)
		require.Equal(t, platform, plan.selectedPrice.Load().provider)
	}
}

func TestTranslatedChatCacheHintOnlyAppliesToActualWire(t *testing.T) {
	original := RequestBudgetEstimate{InputTokens: 32768, OutputTokens: 4096, CacheCreationTokens: 32000}
	ctx := context.WithValue(t.Context(), translatedChatKey{}, int64(7))
	for _, tc := range []struct {
		id         int64
		path, body string
		want       int
	}{
		{7, "/v1/chat/completions", `{"model":"m","messages":[]}`, 0},
		{7, "/v1/chat/completions", `{"model":"m","messages":[{"role":"user","content":"explain cache_control in Anthropic"}]}`, 0},
		{7, "/v1/responses", `{"model":"m","input":[]}`, 0},
		{7, "/v1/responses", `{"model":"m","input":[{"cache_control":{"type":"ephemeral"}}]}`, 32000},
		{7, "/v1/messages", `{"model":"m"}`, 32000},
		{8, "/v1/chat/completions", `{"model":"m"}`, 32000},
		{7, "/v1/chat/completions", `{"messages":[{"cache_control":{"type":"ephemeral"}}]}`, 32000},
		{7, "/v1/chat/completions", `{`, 32000},
	} {
		got := translatedChatEstimate(withTPMWire(ctx, []byte(tc.body), tc.path), tc.id, original)
		require.Equal(t, tc.want, got.CacheCreationTokens)
		require.Equal(t, original.InputTokens, got.InputTokens)
		require.Equal(t, original.OutputTokens, got.OutputTokens)
	}
	strippedCtx := context.WithValue(t.Context(), strippedCacheControlKey{}, int64(7))
	require.Equal(t, 0, translatedChatEstimate(withTPMWire(strippedCtx, []byte(`{"model":"m","messages":[{"role":"user","content":"cache_control text"}]}`), "/v1/messages"), 7, original).CacheCreationTokens)
	require.Equal(t, 32000, translatedChatEstimate(withTPMWire(strippedCtx, []byte(`{"model":"m","cache_control":{"type":"ephemeral"}}`), "/v1/messages"), 7, original).CacheCreationTokens)
	require.Equal(t, 32000, translatedChatEstimate(withTPMWire(strippedCtx, []byte(`{"model":"m"}`), "/v1/messages"), 8, original).CacheCreationTokens)
	for _, platform := range []string{PlatformCursor, PlatformGemini, PlatformAntigravity} {
		nativeCtx := withNativeLaneModel(t.Context(), &Account{ID: 7, Platform: platform}, "m")
		require.Equal(t, 0, translatedChatEstimate(nativeCtx, 7, original).CacheCreationTokens)
		require.Equal(t, 32000, translatedChatEstimate(nativeCtx, 8, original).CacheCreationTokens)
	}
	require.Equal(t, 32000, original.CacheCreationTokens)
}

func TestCompositePaidCeilingSupportsMoreExpensiveFallback(t *testing.T) {
	const model = "deepseek-flash"
	relay := &Account{ID: 42, Platform: PlatformWorkBuddy, Type: AccountTypeOAuth}
	official := &Account{ID: 43, Platform: PlatformDeepseek, Type: AccountTypeAPIKey}
	group := &Group{ID: 7, Platform: PlatformComposite, RateMultiplier: 1, ModelPricing: []ChannelModelPricing{
		{Platform: relay.Platform, Models: []string{model}, BillingMode: BillingModeToken, InputPrice: priceFactNumber(1e-6), OutputPrice: priceFactNumber(1e-6)},
		{Platform: official.Platform, Models: []string{model}, BillingMode: BillingModeToken, InputPrice: priceFactNumber(3e-6), OutputPrice: priceFactNumber(3e-6)},
	}}
	plan := NewGatewayRequestPlan(GatewayRequestSpec{Model: model, UserID: 1, APIKeyID: 2, ExecutionID: "fallback-budget"})
	plan.billing = NewBillingService(&config.Config{}, nil)
	plan.catalogRepo = &mockAccountRepoForPlatform{accountsByID: map[int64]*Account{42: relay, 43: official}}
	plan.budgetPlatform = PlatformComposite
	plan.budgetEstimate = &RequestBudgetEstimate{Group: group, InputTokens: 1000, OutputTokens: 1000, SkipKeyBudget: true}
	ctx := withTPMWire(WithGatewayRequestPlan(t.Context(), plan), []byte(`{"model":"deepseek-flash"}`), "/chat/completions")
	ctx = WithCompositeRouteTargets(ctx, []CompositeRouteTarget{{TargetPlatform: relay.Platform, UpstreamModel: model, Enabled: true}, {TargetPlatform: official.Platform, UpstreamModel: model, Enabled: true}})
	require.NoError(t, plan.admitPublicModelLane(WithResolvedTargetPlatform(ctx, relay.Platform), 42))
	require.Equal(t, relay.Platform, plan.selectedPrice.Load().provider)
	require.NoError(t, plan.admitPublicModelLane(WithResolvedTargetPlatform(ctx, official.Platform), 43))
	require.Equal(t, official.Platform, plan.selectedPrice.Load().provider)
}

func TestCompositePaidCeilingFallsBackToLaneQuoteWhenBalanceLimited(t *testing.T) {
	const model = "deepseek-flash"
	relay := &Account{ID: 42, Platform: PlatformWorkBuddy, Type: AccountTypeOAuth}
	official := &Account{ID: 43, Platform: PlatformDeepseek, Type: AccountTypeAPIKey}
	group := &Group{ID: 7, Platform: PlatformComposite, RateMultiplier: 1, ModelPricing: []ChannelModelPricing{
		{Platform: relay.Platform, Models: []string{model}, BillingMode: BillingModeToken, InputPrice: priceFactNumber(1e-6), OutputPrice: priceFactNumber(1e-6)},
		{Platform: official.Platform, Models: []string{model}, BillingMode: BillingModeToken, InputPrice: priceFactNumber(5e-6), OutputPrice: priceFactNumber(5e-6)},
	}}
	limit, err := money.NewMoney("USD", "0.005")
	require.NoError(t, err)
	plan := NewGatewayRequestPlan(GatewayRequestSpec{Model: model, UserID: 1, APIKeyID: 2, ExecutionID: "low-balance-relay"})
	plan.billing = NewBillingService(&config.Config{}, nil)
	plan.catalogRepo = &mockAccountRepoForPlatform{accountsByID: map[int64]*Account{42: relay, 43: official}}
	plan.budgetPlatform = PlatformComposite
	plan.budgetEstimate = &RequestBudgetEstimate{Group: group, InputTokens: 1000, OutputTokens: 1000, SkipKeyBudget: true}
	plan.balanceBudgetCheck = func(_ context.Context, amount *money.Money) error {
		if amount != nil && amount.Amount().Compare(limit.Amount()) > 0 {
			return ErrAPIKeyBudgetUnavailable
		}
		return nil
	}
	ctx := withTPMWire(WithGatewayRequestPlan(t.Context(), plan), []byte(`{"model":"deepseek-flash"}`), "/chat/completions")
	ctx = WithCompositeRouteTargets(ctx, []CompositeRouteTarget{
		{TargetPlatform: relay.Platform, UpstreamModel: model, Enabled: true},
		{TargetPlatform: official.Platform, UpstreamModel: model, Enabled: true},
	})
	// Primary relay ($0.002) is admitted even though official fallback ($0.010) exceeds the $0.005 limit.
	require.NoError(t, plan.admitPublicModelLane(WithResolvedTargetPlatform(ctx, relay.Platform), 42))
	require.Equal(t, relay.Platform, plan.selectedPrice.Load().provider)
	// Failover to the unaffordable official fallback must still be rejected without bypassing budget.
	require.ErrorIs(t, plan.admitPublicModelLane(WithResolvedTargetPlatform(ctx, official.Platform), 43), ErrAPIKeyBudgetUnavailable)
}

func TestCompositePaidCeilingHandlesTranslatedNullCacheWriteFallback(t *testing.T) {
	const model = "deepseek-flash"
	relay := &Account{ID: 42, Platform: PlatformWorkBuddy, Type: AccountTypeOAuth}
	official := &Account{ID: 43, Platform: PlatformDeepseek, Type: AccountTypeAPIKey}
	// Both platforms lack cache_write_price, while inbound /v1/messages carried cache_control.
	group := &Group{ID: 7, Platform: PlatformComposite, RateMultiplier: 1, ModelPricing: []ChannelModelPricing{
		{Platform: relay.Platform, Models: []string{model}, BillingMode: BillingModeToken, InputPrice: priceFactNumber(1e-6), OutputPrice: priceFactNumber(1e-6)},
		{Platform: official.Platform, Models: []string{model}, BillingMode: BillingModeToken, InputPrice: priceFactNumber(3e-6), OutputPrice: priceFactNumber(3e-6)},
	}}
	plan := NewGatewayRequestPlan(GatewayRequestSpec{Model: model, Protocol: "anthropic", UserID: 1, APIKeyID: 2, ExecutionID: "fallback-null-cw"})
	plan.billing = NewBillingService(&config.Config{}, nil)
	plan.catalogRepo = &mockAccountRepoForPlatform{accountsByID: map[int64]*Account{42: relay, 43: official}}
	plan.budgetPlatform = PlatformComposite
	plan.budgetEstimate = &RequestBudgetEstimate{Group: group, InputTokens: 1000, OutputTokens: 1000, CacheCreationTokens: 1000, SkipKeyBudget: true}

	baseCtx := WithGatewayRequestPlan(t.Context(), plan)
	baseCtx = WithCompositeRouteTargets(baseCtx, []CompositeRouteTarget{
		{TargetPlatform: relay.Platform, UpstreamModel: model, Enabled: true},
		{TargetPlatform: official.Platform, UpstreamModel: model, Enabled: true},
	})
	// Primary translated attempt (relay) reserves ceiling covering the costlier official fallback.
	relayCtx := context.WithValue(withTPMWire(WithResolvedTargetPlatform(baseCtx, relay.Platform), []byte(`{"model":"deepseek-flash","messages":[]}`), "/v1/chat/completions"), translatedChatKey{}, relay.ID)
	require.NoError(t, plan.admitPublicModelLane(relayCtx, relay.ID))
	require.Equal(t, "0.00600000", plan.selectedPrice.Load().amount.String())

	// Failover to official translated attempt succeeds within the reserved ceiling.
	officialCtx := context.WithValue(withTPMWire(WithResolvedTargetPlatform(baseCtx, official.Platform), []byte(`{"model":"deepseek-flash","messages":[]}`), "/v1/chat/completions"), translatedChatKey{}, official.ID)
	require.NoError(t, plan.admitPublicModelLane(officialCtx, official.ID))
	require.Equal(t, official.Platform, plan.selectedPrice.Load().provider)
}

func TestDirectGroupDeferredCacheAdmissionClearsTranslatedWire(t *testing.T) {
	const model = "minimax-m4"
	account := &Account{ID: 55, Platform: PlatformWorkBuddy, Type: AccountTypeOAuth}
	group := &Group{ID: 12, Platform: PlatformWorkBuddy, RateMultiplier: 1, ModelPricing: []ChannelModelPricing{
		{Platform: PlatformWorkBuddy, Models: []string{model}, BillingMode: BillingModeToken, InputPrice: priceFactNumber(1e-6), OutputPrice: priceFactNumber(2e-6)},
	}}
	plan := NewGatewayRequestPlan(GatewayRequestSpec{Model: model, Protocol: "anthropic", UserID: 1, APIKeyID: 2, ExecutionID: "direct-wb"})
	plan.billing = NewBillingService(&config.Config{}, nil)
	plan.catalogRepo = &mockAccountRepoForPlatform{accountsByID: map[int64]*Account{55: account}}
	plan.budgetPlatform = PlatformWorkBuddy
	plan.deferredLaneAdmission = true
	plan.budgetEstimate = &RequestBudgetEstimate{Group: group, InputTokens: 1000, OutputTokens: 1000, CacheCreationTokens: 1000, SkipKeyBudget: true}

	ctx := withTPMWire(WithGatewayRequestPlan(t.Context(), plan), []byte(`{"model":"minimax-m4","messages":[]}`), "/v1/chat/completions")
	ctx = context.WithValue(ctx, translatedChatKey{}, account.ID)
	require.NoError(t, plan.admitPublicModelLane(ctx, account.ID))
	require.True(t, plan.BudgetAdmitted())
	require.Equal(t, "0.00300000", plan.selectedPrice.Load().amount.String())
}

func TestCompositeFreeStartCanFailOverToPaidLane(t *testing.T) {
	const (
		publicModel = "deepseek-flash"
		freeModel   = "deepseek-v4.1-flash-free"
	)
	free := freeAccount(PlatformOpenCodeGo, AccountModeZenFree)
	free.ID = 11
	official := &Account{ID: 1, Platform: PlatformDeepseek, Type: AccountTypeAPIKey}
	group := &Group{ID: 4, Platform: PlatformComposite, RateMultiplier: 1, ModelPricing: []ChannelModelPricing{
		{Platform: official.Platform, Models: []string{publicModel}, BillingMode: BillingModeToken, InputPrice: priceFactNumber(3e-6), OutputPrice: priceFactNumber(3e-6)},
	}}
	plan := NewGatewayRequestPlan(GatewayRequestSpec{Model: publicModel, UserID: 1, APIKeyID: 2, ExecutionID: "free-to-paid"})
	plan.billing = NewBillingService(&config.Config{}, nil)
	plan.catalogRepo = &mockAccountRepoForPlatform{accountsByID: map[int64]*Account{free.ID: free, official.ID: official}}
	plan.budgetPlatform = PlatformComposite
	plan.budgetEstimate = &RequestBudgetEstimate{Group: group, InputTokens: 1000, OutputTokens: 1000, SkipKeyBudget: true}
	// Production wiring attaches a project-budget coordinator to every request;
	// without a persisted project hold it must not block the paid failover.
	plan.projectBudget = noHoldProjectBudgetCoordinator{}
	baseCtx := WithGatewayRequestPlan(t.Context(), plan)
	baseCtx = WithCompositeRouteTargets(baseCtx, []CompositeRouteTarget{
		{TargetPlatform: PlatformOpenCodeGo, UpstreamModel: freeModel, Enabled: true},
		{TargetPlatform: PlatformDeepseek, UpstreamModel: publicModel, Enabled: true},
	})

	freeCtx := withTPMWire(WithResolvedTargetPlatform(baseCtx, free.Platform), []byte(`{"model":"deepseek-v4.1-flash-free"}`), "/v1/chat/completions")
	require.NoError(t, plan.admitPublicModelLane(freeCtx, free.ID))
	require.Equal(t, "0.00000000", plan.selectedPrice.Load().amount.String())

	paidCtx := withTPMWire(WithResolvedTargetPlatform(baseCtx, official.Platform), []byte(`{"model":"deepseek-flash"}`), "/v1/chat/completions")
	require.NoError(t, plan.admitPublicModelLane(paidCtx, official.ID))
	require.Equal(t, official.Platform, plan.selectedPrice.Load().provider)
	require.Equal(t, "0.00600000", plan.selectedPrice.Load().amount.String())
}

func TestCompositeFreeStartPaidUpgradeHonorsBalanceCheck(t *testing.T) {
	const (
		publicModel = "deepseek-flash"
		freeModel   = "deepseek-v4.1-flash-free"
	)
	free := freeAccount(PlatformOpenCodeGo, AccountModeZenFree)
	free.ID = 11
	official := &Account{ID: 1, Platform: PlatformDeepseek, Type: AccountTypeAPIKey}
	group := &Group{ID: 4, Platform: PlatformComposite, RateMultiplier: 1, ModelPricing: []ChannelModelPricing{
		{Platform: official.Platform, Models: []string{publicModel}, BillingMode: BillingModeToken, InputPrice: priceFactNumber(3e-6), OutputPrice: priceFactNumber(3e-6)},
	}}
	plan := NewGatewayRequestPlan(GatewayRequestSpec{Model: publicModel, UserID: 1, APIKeyID: 2, ExecutionID: "free-to-paid-balance"})
	plan.billing = NewBillingService(&config.Config{}, nil)
	plan.catalogRepo = &mockAccountRepoForPlatform{accountsByID: map[int64]*Account{free.ID: free, official.ID: official}}
	plan.budgetPlatform = PlatformComposite
	plan.budgetEstimate = &RequestBudgetEstimate{Group: group, InputTokens: 1000, OutputTokens: 1000, SkipKeyBudget: true}
	plan.balanceBudgetCheck = func(_ context.Context, amount *money.Money) error {
		if amount != nil && amount.Amount().Compare(money.Amount{}) > 0 {
			return ErrAPIKeyBudgetInsufficientBalance
		}
		return nil
	}
	baseCtx := WithGatewayRequestPlan(t.Context(), plan)
	baseCtx = WithCompositeRouteTargets(baseCtx, []CompositeRouteTarget{
		{TargetPlatform: PlatformOpenCodeGo, UpstreamModel: freeModel, Enabled: true},
		{TargetPlatform: PlatformDeepseek, UpstreamModel: publicModel, Enabled: true},
	})

	freeCtx := withTPMWire(WithResolvedTargetPlatform(baseCtx, free.Platform), []byte(`{"model":"deepseek-v4.1-flash-free"}`), "/v1/chat/completions")
	require.NoError(t, plan.admitPublicModelLane(freeCtx, free.ID))

	paidCtx := withTPMWire(WithResolvedTargetPlatform(baseCtx, official.Platform), []byte(`{"model":"deepseek-flash"}`), "/v1/chat/completions")
	require.ErrorIs(t, plan.admitPublicModelLane(paidCtx, official.ID), ErrAPIKeyBudgetInsufficientBalance)
}

type noHoldProjectBudgetCoordinator struct{}

func (noHoldProjectBudgetCoordinator) ReserveProjectBudget(context.Context, scope.Authorized, string, *money.Money) (bool, error) {
	return false, nil
}

func (noHoldProjectBudgetCoordinator) ReleaseProjectBudget(context.Context, scope.Authorized, string) error {
	return nil
}

func TestCompositePaidLaneUpgradeRechecksBalance(t *testing.T) {
	const model = "claude-sonnet-5-5"
	first := &Account{ID: 7, Platform: PlatformCursor, Type: AccountTypeOAuth}
	claude := &Account{ID: 10, Platform: PlatformAnthropic, Type: AccountTypeAPIKey}
	price := func(platform string) ChannelModelPricing {
		return ChannelModelPricing{Platform: platform, Models: []string{model}, BillingMode: BillingModeToken,
			InputPrice: priceFactNumber(2e-6), OutputPrice: priceFactNumber(1e-5), CacheReadPrice: priceFactNumber(1e-7), CacheWritePrice: priceFactNumber(2.5e-6)}
	}
	group := &Group{ID: 2, Platform: PlatformComposite, RateMultiplier: 1, ModelPricing: []ChannelModelPricing{price(first.Platform), price(claude.Platform)}}
	hold, err := money.NewMoney("USD", "0.00264")
	require.NoError(t, err)

	for _, tc := range []struct {
		name      string
		limit     string
		keyBudget bool
		wantErr   error
	}{
		{name: "affordable", limit: "1"},
		{name: "balance covers only the first lane", limit: "0.00264", wantErr: ErrAPIKeyBudgetInsufficientBalance},
		{name: "existing key hold is not raised", limit: "1", keyBudget: true, wantErr: ErrAPIKeyBudgetUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			limit, err := money.NewMoney("USD", tc.limit)
			require.NoError(t, err)
			plan := NewGatewayRequestPlan(GatewayRequestSpec{Model: model, UserID: 1, APIKeyID: 2, ExecutionID: "paid-to-cached"})
			plan.billing = NewBillingService(&config.Config{}, nil)
			plan.catalogRepo = &mockAccountRepoForPlatform{accountsByID: map[int64]*Account{first.ID: first, claude.ID: claude}}
			plan.budgetPlatform = PlatformComposite
			plan.budgetEstimate = &RequestBudgetEstimate{Group: group, InputTokens: 1000, OutputTokens: 64, SkipKeyBudget: true}
			plan.balanceBudgetCheck = func(_ context.Context, amount *money.Money) error {
				if amount.Amount().Compare(limit.Amount()) > 0 {
					return ErrAPIKeyBudgetInsufficientBalance
				}
				return nil
			}
			ctx := WithCompositeRouteTargets(WithGatewayRequestPlan(t.Context(), plan), []CompositeRouteTarget{
				{TargetPlatform: first.Platform, UpstreamModel: model, Enabled: true},
				{TargetPlatform: claude.Platform, UpstreamModel: model, Enabled: true},
			})
			require.NoError(t, plan.admitPublicModelLane(withTPMWire(WithResolvedTargetPlatform(ctx, first.Platform), []byte(`{"model":"claude-sonnet-5-5"}`), "/v1/chat/completions"), first.ID))
			require.Zero(t, plan.selectedPrice.Load().amount.Amount().Compare(hold.Amount()))
			if tc.keyBudget {
				plan.budgetEstimate.SkipKeyBudget = false
			}

			cached := []byte(`{"model":"claude-sonnet-5-5","system":[{"type":"text","text":"x","cache_control":{"type":"ephemeral"}}],"messages":[]}`)
			err = plan.admitPublicModelLane(withTPMWire(WithResolvedTargetPlatform(ctx, claude.Platform), cached, "/v1/messages"), claude.ID)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, claude.Platform, plan.selectedPrice.Load().provider)
			require.Equal(t, "0.00314000", plan.selectedPrice.Load().amount.String())
		})
	}
}
