//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/config"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/core/money"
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
