//go:build unit

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/control/catalog/compare"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/control/catalog/quotes"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/core/money"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/modules/catalog"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/modules/pricing"
	modelpricing "github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/resources/model-pricing"
)

type priceBookTestCatalog struct {
	snapshot catalog.Snapshot
	bindings []pricing.Binding
}

func (c priceBookTestCatalog) Snapshot(context.Context, catalog.Perspective, time.Time) (catalog.Snapshot, error) {
	return c.snapshot, nil
}

func (c priceBookTestCatalog) PriceBindings(_ context.Context, p catalog.Perspective, model string, key int64, protocol, action string, at time.Time) ([]pricing.Binding, error) {
	if key != 0 && (key != 5 || p.Actor != 4 || p.Project != 2) {
		return nil, nil
	}
	return c.bindings, nil
}

func TestPriceBookReferenceNeverFundsGateway(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 11, 19, 13, 0, 0, 0, time.UTC)
	const model = "synthetic-reference-only"
	id := catalog.StableID(PlatformOpenAI, model)
	refID := "ref_pi"
	ref, err := money.NewRate("USD", "999", "input_token", "1")
	require.NoError(t, err)
	detail := catalog.Detail{
		Model:       catalog.Summary{ID: id, Model: model, Provider: PlatformOpenAI, PriceState: "priced", Input: &ref, AccessState: "allowed", RouteState: "eligible"},
		PriceSource: "pi-ai", PriceVersion: &refID,
		ReferencePrice: &catalog.Price{State: "reference", Source: "pi-ai", Input: &ref},
		Capabilities:   []catalog.Capability{{Action: "text.chat", Protocol: "openai_chat"}},
	}
	p := catalog.Perspective{Workspace: 1, Project: 2, Actor: 4}
	binding := pricing.Binding{Provider: PlatformOpenAI, Model: model, At: at, Funding: "wallet", RateMultiplier: 1}
	reader := priceBookTestCatalog{catalog.Snapshot{AsOf: at, Details: []catalog.Detail{detail}}, []pricing.Binding{binding}}
	scenario := quotes.Scenario{Input: "1000"}
	keyID := "5"

	for _, paid := range []bool{false, true} {
		name := "reference_only"
		if paid {
			name = "same_reference_with_sale_tariff"
		}
		t.Run(name, func(t *testing.T) {
			prices := &PricingService{}
			if paid {
				data, err := prices.parsePricingData([]byte(`{"openai/synthetic-reference-only":{"litellm_provider":"openai","input_cost_per_token":0.000002,"output_cost_per_token":0.000003}}`))
				require.NoError(t, err)
				prices.replacePricingData(data)
			}
			billing := NewBillingService(nil, prices)
			resolver := NewModelPricingResolver(nil, billing)
			book := NewPlatformPriceBook(resolver)
			estimate, err := (quotes.Service{Catalog: reader, Book: book}).Quote(ctx, p, quotes.Input{ModelID: id, APIKeyID: &keyID, Protocol: "openai_chat", Action: "text.chat", Scenario: &scenario})
			require.NoError(t, err)
			compared, err := (compare.Service{Catalog: reader, Book: book}).Compare(ctx, p, compare.Input{IDs: []string{id}, Scenario: &scenario})
			require.NoError(t, err)
			require.Equal(t, estimate.Result, compared.Rows[0].Quote)

			repo := &keyBudgetReceiptStub{}
			wallet := &openAIRecordUsageUserRepoStub{}
			receipts := &recordUsageReceiptFixture{
				usage: &openAIRecordUsageLogRepoStub{inserted: true}, users: wallet,
				billing: func() UsageBillingRepository { return nil },
			}
			gateway := &GatewayService{billingService: billing, resolver: resolver, usageSettlement: NewUsageSettlementService(receipts, nil, nil)}
			requestCtx, plan := captureGatewayRequestPlan(WithResolvedTargetPlatform(ctx, PlatformOpenAI), GatewayRequestSpec{ExecutionID: "pricebook-reference", APIKeyID: 5, UserID: 4, PricingAt: at}, nil, billing, nil)
			plan.settlement = NewUsageSettlementService(repo, nil, nil)
			err = plan.ReserveBudget(requestCtx, RequestBudgetEstimate{Model: model, InputTokens: 1000, OutputTokens: 0, InputOnly: true, RateMultiplier: 1})
			key := &APIKey{ID: 5}
			usageErr := gateway.RecordUsage(requestCtx, &RecordUsageInput{
				Result: &ForwardResult{RequestID: "pricebook-reference", Model: model, Usage: ClaudeUsage{InputTokens: 1000}},
				APIKey: key, User: &User{ID: 4}, Account: &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}, PricingAt: at,
			})
			require.NotNil(t, receipts.receipt)
			command, usageLog := receipts.receipt.Command, receipts.receipt.Usage
			if !paid {
				require.Error(t, err)
				require.ErrorIs(t, usageErr, ErrUsageSettlementNeedsReview)
				require.Empty(t, repo.reservations)
				require.Equal(t, pricing.Missing, estimate.Reason)
				require.Nil(t, estimate.Charge)
				require.Equal(t, PricingStateUnpriced, usageLog.PricingState)
				require.Equal(t, UsageSettlementNeedsReview, receipts.receipt.State)
				require.Zero(t, wallet.deductCalls)
				require.Zero(t, command.BalanceCost)
				require.Zero(t, command.SubscriptionCost)
				require.Zero(t, command.APIKeyQuotaCost)
				return
			}
			require.NoError(t, err)
			require.NoError(t, usageErr)
			require.Len(t, repo.reservations, 1)
			require.Equal(t, "0.00200000", estimate.Charge.String())
			require.InDelta(t, 0.002, command.BalanceCost, 1e-12)
			require.Equal(t, 1, wallet.deductCalls)
			require.InDelta(t, command.BalanceCost, wallet.lastAmount, 1e-12)
			require.InDelta(t, command.BalanceCost, repo.reservations[0].HoldAmount, 1e-12)
			require.Equal(t, *estimate.PriceVersion, optionalStringValue(usageLog.PriceCardVersion))
			require.Equal(t, *estimate.Source, optionalStringValue(usageLog.PriceSource))
		})
	}
}

func TestPriceBookProviderOwnersOverridesAndFallback(t *testing.T) {
	service := newPricingServiceWithOverride(t, `{
		"shared": {"input_cost_per_token": 100},
		"openai/shared": {"output_cost_per_token": null},
		"anthropic/shared": {"input_cost_per_token": 4},
		"unowned": {"litellm_provider":"openai", "input_cost_per_token": 100}
	}`)
	data, _, err := service.buildPricingData([]byte(`{
		"shared": {"litellm_provider":"openai", "input_cost_per_token":1,"output_cost_per_token":2},
		"anthropic/shared": {"litellm_provider":"anthropic", "input_cost_per_token":3,"output_cost_per_token":5},
		"ambiguous": {"litellm_provider":"openai", "input_cost_per_token":1},
		"Ambiguous": {"litellm_provider":"openai", "input_cost_per_token":3}
	}`))
	require.NoError(t, err)
	service.replacePricingData(data)
	resolver := NewModelPricingResolver(nil, NewBillingService(nil, service))
	ctx := context.Background()
	oa := resolver.Resolve(ctx, PricingInput{Provider: PlatformOpenAI, Model: "shared"})
	require.Equal(t, PricingSourceLiteLLM, oa.Source)
	require.Equal(t, float64(1), oa.BasePricing.InputPricePerToken)
	require.False(t, oa.BasePricing.TokenPricePresence["output"])
	an := resolver.Resolve(ctx, PricingInput{Provider: PlatformAnthropic, Model: "shared"})
	require.Equal(t, float64(4), an.BasePricing.InputPricePerToken)
	require.Equal(t, float64(5), an.BasePricing.OutputPricePerToken)
	require.Nil(t, resolver.Resolve(ctx, PricingInput{Provider: PlatformOpenRouter, Model: "shared"}).BasePricing)
	require.Nil(t, resolver.Resolve(ctx, PricingInput{Provider: PlatformOpenAI, Model: "unowned"}).BasePricing)
	require.ErrorIs(t, resolver.Resolve(ctx, PricingInput{Provider: PlatformOpenAI, Model: "ambiguous"}).pricingErr, pricing.ErrAmbiguous)

	book := NewPlatformPriceBook(resolver)
	operator := &Group{ID: 5, Platform: PlatformOpenAI, ModelPricing: []ChannelModelPricing{{Models: []string{"ambiguous"}, InputPrice: priceFactNumber(2)}}}
	override, err := book.ResolveForGroup(ctx, pricing.Binding{GroupID: 5, Provider: PlatformOpenAI, Model: "ambiguous", At: time.Now(), RateMultiplier: 1}, operator)
	require.NoError(t, err)
	scenario := quotes.Scenario{Input: "10"}
	usage, err := scenario.Usage()
	require.NoError(t, err)
	price, err := override.Evaluate(scenario.PriceScenario(usage))
	require.NoError(t, err)
	require.Equal(t, "20.00000000", price.Charge.String())

	group := &Group{ID: 3, Platform: PlatformAnthropic, ModelPricing: []ChannelModelPricing{{Models: []string{"claude-sonnet-4"}, InputPrice: priceFactNumber(0)}}}
	tariff, err := book.ResolveForGroup(ctx, pricing.Binding{GroupID: 3, Provider: PlatformAnthropic, Model: "claude-sonnet-4", At: time.Now(), RateMultiplier: 1}, group)
	require.NoError(t, err)
	d := tariff.Describe()
	require.Equal(t, PricingSourceGroup, d.Source)
	require.Equal(t, PricingSourceStaticFallback, d.BaseSource)
	require.Equal(t, PricingSourceGroup, d.Rates[0].Origin)
	require.Equal(t, "0", d.Rates[0].Rate.Amount().String())
	require.Equal(t, PricingSourceStaticFallback, d.Rates[1].Origin)

	// A provider-scoped partial card keeps its own rates even if the outbound
	// model has a complete compatibility tariff.
	partial, err := book.Describe(ctx, pricing.Binding{Provider: PlatformOpenAI, Model: "shared",
		WireModel: "gpt-5.2", At: time.Now(), RateMultiplier: 1})
	require.NoError(t, err)
	require.Equal(t, pricing.Partial, partial.Outcome)
	require.Equal(t, PricingSourceLiteLLM, partial.Source)
	require.Len(t, partial.Rates, 1)
	require.Equal(t, "input", partial.Rates[0].Kind)
}

func TestPriceBookFreeConflictAndSnapshotReplay(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 11, 19, 13, 0, 0, 0, time.UTC)
	billing := NewBillingService(nil, nil)
	book := NewPlatformPriceBook(NewModelPricingResolver(nil, billing))
	model := "configured-free"
	group := &Group{ID: 2, Platform: PlatformOpenAI, ModelPricing: []ChannelModelPricing{{Models: []string{model}, InputPrice: priceFactNumber(0), OutputPrice: priceFactNumber(0)}}}
	binding := pricing.Binding{Provider: PlatformOpenAI, Model: model, GroupID: 2, At: at, RateMultiplier: 1}
	tariff, err := book.ResolveForGroup(ctx, binding, group)
	require.NoError(t, err)
	*group.ModelPricing[0].InputPrice = 5
	scenario := quotes.Scenario{Input: "10"}
	usage, err := scenario.Usage()
	require.NoError(t, err)
	result, err := tariff.Evaluate(scenario.PriceScenario(usage))
	require.NoError(t, err)
	require.Equal(t, "free", result.State)
	require.Equal(t, "0.00000000", result.Charge.String())

	const receipt = `{"model":"retired-model","mode":"token","source":"fallback","price_card_version":"migration-245-original","tokens":{"InputTokens":13},"token_prices":{"InputPricePerToken":0.00001},"rate_multiplier":2,"time_multiplier":1,"reasoning_multiplier":1,"charged_amount":0.00026}`
	replayed, err := RecalculatePricingSnapshot(receipt)
	require.NoError(t, err)
	require.Equal(t, "migration-245-original", replayed.PriceCardVersion)
	require.Equal(t, "fallback", replayed.PriceSource)
	require.InDelta(t, 0.00026, replayed.ActualCost, 1e-12)

	late := at.Add(time.Hour)
	v := pricing.Version{ID: "migration-296-original", Source: "published", Currency: "USD", EffectiveFrom: at, EffectiveUntil: &late}
	rate, err := money.NewRate("USD", "0.01", "input_token", "1")
	require.NoError(t, err)
	v.Rules = []pricing.Rule{{Kind: "input", Rate: rate}}
	reference := v
	reference.ID, reference.Source = "ref_migration", "reference"
	version, err := pricing.ResolveExact([]pricing.Version{v, reference}, at)
	require.NoError(t, err)
	result, err = pricing.NewExactTariff(*version, at).Evaluate(scenario.PriceScenario(usage))
	require.NoError(t, err)
	require.Equal(t, "migration-296-original", *result.PriceVersion)
	require.Equal(t, "0.10000000", result.Charge.String())
	after, err := pricing.ResolveExact([]pricing.Version{v, reference}, late)
	require.NoError(t, err)
	require.Nil(t, after)
}

type catalogPricingAccountReader struct {
	accounts map[int64]*Account
	reads    int
}

func (r *catalogPricingAccountReader) GetByID(_ context.Context, id int64) (*Account, error) {
	r.reads++
	account := r.accounts[id]
	if account == nil {
		return nil, ErrAccountNotFound
	}
	return account, nil
}

func TestCatalogPricingReadsAccountOncePerSnapshot(t *testing.T) {
	const model = "vendor/model:free"
	free := true
	account := catalogEvidenceAccount(1, PlatformOpenRouter, model)
	account.Extra[UpstreamModelCatalogExtraKey].(*AccountModelCatalogSnapshot).SourceKind = "live"
	account.SetUpstreamModelMetadataSnapshot(UpstreamModelMetadataSnapshot{Models: map[string]UpstreamModelMetadata{
		model: {ID: model, Free: &free},
	}})
	other := catalogEvidenceAccount(2, PlatformOpenRouter, model)
	repo := &catalogPricingAccountReader{accounts: map[int64]*Account{1: &account, 2: &other}}
	book := NewPlatformPriceBook(NewModelPricingResolver(nil, NewBillingService(nil, NewPricingService(nil, nil))), repo)
	plaza := &ModelPlazaService{}
	at := time.Now()
	snapshot := func() context.Context {
		ctx, err := plaza.FreezeCatalogRead(WithCatalogReadTime(t.Context(), at))
		require.NoError(t, err)
		return ctx
	}
	price := func(ctx context.Context, accountID int64, wire string) string {
		t.Helper()
		description, err := book.Describe(ctx, pricing.Binding{
			Provider: PlatformOpenRouter, Model: model, WireModel: wire, AccountID: accountID, RateMultiplier: 1, At: at,
		})
		require.NoError(t, err)
		return description.BaseSource
	}

	ctx := snapshot()
	require.Equal(t, "free_lane", price(ctx, 1, model))
	require.NotEqual(t, "free_lane", price(ctx, 1, "another:free"))
	require.NotEqual(t, "free_lane", price(ctx, 2, model))
	require.Equal(t, "free_lane", price(ctx, 1, model))
	require.Equal(t, 2, repo.reads)

	replacement := catalogEvidenceAccount(1, PlatformOpenRouter, model)
	repo.accounts[1] = &replacement
	require.NotEqual(t, "free_lane", price(snapshot(), 1, model))
	require.Equal(t, 3, repo.reads)
}

func TestPriceBookProductionFreeLanesAndAntigravityVariant(t *testing.T) {
	at := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	zen := freeAccount(PlatformOpenCodeGo, AccountModeZenFree)
	zen.Extra = map[string]any{UpstreamModelCatalogExtraKey: &AccountModelCatalogSnapshot{Complete: true, DiscoveredModels: []string{"beam-free"}}}
	free := true
	zen.SetUpstreamModelMetadataSnapshot(UpstreamModelMetadataSnapshot{Models: map[string]UpstreamModelMetadata{"beam-free": {ID: "beam-free", Free: &free}}})
	openRouter := &Account{ID: 16, Platform: PlatformOpenRouter, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "key"}}
	openRouter.Extra = map[string]any{UpstreamModelCatalogExtraKey: &AccountModelCatalogSnapshot{Complete: true, SourceKind: "live", DiscoveredModels: []string{"baidu/ernie-5.5-flash-preview:free"}}}
	openRouter.SetUpstreamModelMetadataSnapshot(UpstreamModelMetadataSnapshot{Models: map[string]UpstreamModelMetadata{"baidu/ernie-5.5-flash-preview:free": {ID: "baidu/ernie-5.5-flash-preview:free", Free: &free}}})
	repo := &mockAccountRepoForPlatform{accountsByID: map[int64]*Account{11: zen, 16: openRouter}}
	prices := NewPricingService(nil, nil)
	data, err := prices.parsePricingData([]byte(`{"claude-opus-5":{"litellm_provider":"anthropic","input_cost_per_token":0.000005,"output_cost_per_token":0.000025}}`))
	require.NoError(t, err)
	prices.replacePricingData(data)
	book := NewPlatformPriceBook(NewModelPricingResolver(nil, NewBillingService(nil, prices)), repo)
	for _, test := range []struct {
		name, provider, model string
		accountID             int64
		charge                string
	}{
		{name: "antigravity tier uses base card", provider: PlatformAntigravity, model: "claude-opus-5-5-high", charge: "0.03000000"},
		{name: "antigravity Gemini tier uses base card", provider: PlatformAntigravity, model: "gemini-3.6-flash-high", charge: "0.00900000"},
		{name: "opencode zen free lane", provider: PlatformOpenCodeGo, model: "beam-free", accountID: 11, charge: "0.00000000"},
		{name: "openrouter free lane", provider: PlatformOpenRouter, model: "baidu/ernie-5.5-flash-preview:free", accountID: 16, charge: "0.00000000"},
	} {
		t.Run(test.name, func(t *testing.T) {
			input, err := money.NewQuantity("input_token", "1000")
			require.NoError(t, err)
			output, err := money.NewQuantity("output_token", "1000")
			require.NoError(t, err)
			tariff, err := book.Resolve(context.Background(), pricing.Binding{Provider: test.provider, Model: test.model, WireModel: test.model, AccountID: test.accountID, RateMultiplier: 1, At: at})
			require.NoError(t, err)
			description := tariff.Describe()
			require.Equal(t, pricing.Available, description.Outcome)
			if test.accountID != 0 {
				require.Equal(t, "free_lane", description.BaseSource)
			}
			result, err := tariff.Evaluate(pricing.Scenario{Usage: pricing.Usage{Dimensions: []pricing.Dimension{
				{Kind: "input", Quantity: input},
				{Kind: "output", Quantity: output},
			}}})
			require.NoError(t, err)
			require.Equal(t, test.charge, result.Charge.String())
		})
	}
}

func TestPriceBookMissingProviderDoesNotTakeUnqualifiedCard(t *testing.T) {
	prices := &PricingService{pricingData: map[string]*LiteLLMModelPricing{"unowned-model": {InputCostPerToken: 9}}}
	billing := NewBillingService(nil, prices)
	_, err := billing.calculateCostWithServiceTierPolicy("unowned-model", UsageTokens{InputTokens: 1}, 1, "", true)
	require.NoError(t, err)
	_, err = billing.CalculateCostUnified(CostInput{Provider: PlatformOpenAI, Model: "unowned-model", Tokens: UsageTokens{InputTokens: 1}, RateMultiplier: 1})
	require.True(t, errors.Is(err, ErrModelPricingUnavailable))
}

func TestPriceBookSaleImporterRejectsReferenceDocument(t *testing.T) {
	s := &PricingService{}
	_, err := s.parsePricingData(modelpricing.PiSupplementJSON())
	require.Error(t, err)
	prices, err := s.parsePricingData([]byte(`{
		"openai/reference-candidate":{"source":"pi-ai","litellm_provider":"openai","input_cost_per_token":99},
		"openai/paid-candidate":{"litellm_provider":"openai","input_cost_per_token":1}
	}`))
	require.NoError(t, err)
	require.NotContains(t, prices, "openai/reference-candidate")
	require.Contains(t, prices, "openai/paid-candidate")
}

func TestPriceBookGPT62NameDoesNotTransferTariffOwnership(t *testing.T) {
	source := &PricingService{}
	cards, err := source.parsePricingData([]byte(`{
		"gpt-6.2-sol":{"litellm_provider":"openai","input_cost_per_token":0.000002},
		"anthropic/gpt-6.2-sol":{"litellm_provider":"anthropic","input_cost_per_token":0.000007}
	}`))
	require.NoError(t, err)
	source.replacePricingData(cards)
	billing := NewBillingService(nil, source)
	input := CostInput{Provider: "other-provider", Model: "gpt-6.2-sol", Tokens: UsageTokens{InputTokens: 1000}, RateMultiplier: 1, ServiceTier: "ultrafast"}
	cost, err := billing.CalculateCostUnified(input)
	require.ErrorIs(t, err, ErrModelPricingUnavailable)
	require.Zero(t, cost.ActualCost)

	input.Provider = PlatformAnthropic
	cost, err = billing.CalculateCostUnified(input)
	require.NoError(t, err)
	require.InDelta(t, 0.014, cost.ActualCost, 1e-12)
}

func TestPriceBookBareAndPrefixedPriceCardsKeepTheirRates(t *testing.T) {
	source := newPricingServiceWithOverride(t, `{
		"gemini-2.5-pro":{"cache_creation_input_token_cost":0.000002},
		"openai/deleted-card":{"input_cost_per_token":null}
	}`)
	data, _, err := source.buildPricingData([]byte(`{
		"gemini-2.5-pro":{"litellm_provider":"gemini","input_cost_per_token":0.000001},
		"gemini/gemini-2.5-pro":{"litellm_provider":"gemini","input_cost_per_token":0.000003},
		"deleted-card":{"litellm_provider":"openai","input_cost_per_token":0.000004}
	}`))
	require.NoError(t, err)
	source.replacePricingData(data)
	billing := NewBillingService(nil, source)
	at := time.Now()
	bare, err := billing.getProviderModelPricingAt(PlatformGemini, "gemini-2.5-pro", at)
	require.NoError(t, err)
	require.InDelta(t, 0.000002, bare.CacheCreationPricePerToken, 1e-12)
	prefixed, err := billing.getProviderModelPricingAt(PlatformGemini, "gemini/gemini-2.5-pro", at)
	require.NoError(t, err)
	require.False(t, prefixed.hasTokenPrice("cache_write", prefixed.CacheCreationPricePerToken))
	_, err = billing.getProviderModelPricingAt(PlatformOpenAI, "deleted-card", at)
	require.ErrorIs(t, err, ErrModelPricingUnavailable)
}

func TestPriceBookQuoteConflictDoesNotChooseOffer(t *testing.T) {
	at := time.Date(2026, 11, 19, 13, 0, 0, 0, time.UTC)
	id := catalog.StableID(PlatformOpenAI, "shared")
	data := []byte(`{
		"openai/shared":{"litellm_provider":"openai","input_cost_per_token":1},
		"anthropic/shared":{"litellm_provider":"anthropic","input_cost_per_token":5}
	}`)
	prices := &PricingService{}
	cards, err := prices.parsePricingData(data)
	require.NoError(t, err)
	prices.replacePricingData(cards)
	resolver := NewModelPricingResolver(nil, NewBillingService(nil, prices))
	d := catalog.Detail{Model: catalog.Summary{ID: id, AccessState: "allowed", RouteState: "eligible"}}
	scenario := quotes.Scenario{Input: "3"}
	usage, err := scenario.Usage()
	require.NoError(t, err)
	reader := priceBookTestCatalog{bindings: []pricing.Binding{
		{Provider: PlatformOpenAI, Model: "shared", RateMultiplier: 1},
		{Provider: PlatformAnthropic, Model: "shared", RateMultiplier: 1},
	}}
	service := quotes.Service{Book: NewPlatformPriceBook(resolver), Bindings: reader}
	result, err := service.EstimateFor(t.Context(), catalog.Perspective{Workspace: 1}, d, 0, "", "", scenario.PriceScenario(usage), at, at)
	require.NoError(t, err)
	require.Equal(t, pricing.Conflict, result.Reason)
	require.Nil(t, result.Charge)

	reader.bindings[0].Provider, reader.bindings[1].Provider = PlatformKilo, PlatformOpenRouter
	result, err = service.EstimateFor(t.Context(), catalog.Perspective{Workspace: 1}, d, 0, "", "", scenario.PriceScenario(usage), at, at)
	require.NoError(t, err)
	require.Equal(t, pricing.Missing, result.Reason)
	require.Nil(t, result.Charge)
}

func TestPriceBookCompositeDispatchKeepsSuccessfulTariffAndCeiling(t *testing.T) {
	const model = "composite-price-fixture"
	group := &Group{ID: 2, Platform: PlatformComposite, RateMultiplier: 1, ModelPricing: []ChannelModelPricing{
		{Platform: PlatformAnthropic, Models: []string{model}, InputPrice: priceFactNumber(5), OutputPrice: priceFactNumber(5)},
		{Platform: PlatformOpenAI, Models: []string{model}, InputPrice: priceFactNumber(2), OutputPrice: priceFactNumber(2)},
	}}
	at := time.Date(2026, 11, 19, 13, 0, 0, 0, time.UTC)
	plan := NewGatewayRequestPlan(GatewayRequestSpec{Model: model, ExecutionID: "composite-price", UserID: 1, APIKeyID: 2, PricingAt: at})
	plan.billing = NewBillingService(nil, nil)
	plan.catalogRepo = &mockAccountRepoForPlatform{accountsByID: map[int64]*Account{
		1: {ID: 1, Platform: PlatformAnthropic},
		2: {ID: 2, Platform: PlatformOpenAI},
	}}
	plan.budgetEstimate = &RequestBudgetEstimate{Group: group, InputTokens: 1, OutputTokens: 1, SkipKeyBudget: true, RateMultiplier: 1}
	plan.budgetPlatform = PlatformComposite
	ctx := withTPMWire(WithGatewayRequestPlan(t.Context(), plan), []byte(`{"model":"composite-price-fixture"}`), "/chat/completions")
	require.NoError(t, plan.admitPublicModelLane(ctx, 1))
	require.Equal(t, "10.00000000", plan.selectedPrice.Load().amount.String())
	require.NoError(t, plan.admitPublicModelLane(ctx, 2))
	lane := plan.selectedPrice.Load()
	require.Equal(t, PlatformOpenAI, lane.provider)
	require.Equal(t, "10.00000000", lane.amount.String())
	require.True(t, plan.Record())
	cost, err := plan.billing.CalculateCostUnified(CostInput{Ctx: ctx, Model: "upstream-response-alias", Group: group, RateMultiplier: 99,
		Tokens: UsageTokens{InputTokens: 1, OutputTokens: 1}})
	require.NoError(t, err)
	require.Equal(t, float64(4), cost.ActualCost)
	require.Equal(t, PricingSourceGroup, cost.PriceSource)
	require.Equal(t, lane.version, cost.PriceCardVersion)
}

func TestPriceBookBudgetFreezesActorRateForBothUsageAdapters(t *testing.T) {
	plan := NewGatewayRequestPlan(GatewayRequestSpec{UserID: 4, BillingGroupID: 10})
	plan.billing = NewBillingService(nil, nil)
	plan.budgetRate = func(context.Context, int64, int64, float64) float64 { return 1.75 }
	ctx := WithGatewayRequestPlan(t.Context(), plan)
	group := &Group{ID: 10, RateMultiplier: 1}
	require.Equal(t, 1.75, plan.budgetBaseMultiplier(ctx, group, 1))
	group.RateMultiplier = 3
	require.Equal(t, 1.75, (&GatewayService{}).ResolveUserGroupRateMultiplier(ctx, 4, 10, group.RateMultiplier))
	require.Equal(t, 1.75, (&OpenAIGatewayService{}).ResolveUserGroupRateMultiplier(ctx, 4, 10, group.RateMultiplier))
	require.Equal(t, 3.0, (&GatewayService{}).ResolveUserGroupRateMultiplier(ctx, 5, 10, group.RateMultiplier))
}

func TestAntigravityCompoundTierUsesGeminiBaseCard(t *testing.T) {
	bases := []string{"gemini-4-neon", "gemini-4-carbon", "gemini-4-hydrogen", "gemini-helium"}
	data := make(map[string]*LiteLLMModelPricing)
	for i, base := range bases {
		data[base] = &LiteLLMModelPricing{LiteLLMProvider: PlatformGemini, InputCostPerToken: float64(i+1) / 1e6}
	}
	data["gemini-3.8-flash"] = &LiteLLMModelPricing{LiteLLMProvider: PlatformGemini, InputCostPerToken: 9e-6}
	index := buildProviderPriceIndex(data)

	for _, base := range bases {
		for _, suffix := range []string{"-high", "-tiered-high", "-tiered-xhigh"} {
			model := base + suffix
			t.Run(model, func(t *testing.T) {
				card, err := index.lookup(PlatformAntigravity, model, false)
				require.NoError(t, err)
				require.NotNil(t, card)
				require.Same(t, data[base], card)
			})
		}
	}

	const tier = "gemini-4-neon-tiered-high"
	for _, tc := range []struct {
		provider, model string
		exact           bool
	}{
		{provider: PlatformAntigravity, model: tier, exact: true},
		{provider: PlatformGemini, model: tier},
		{provider: PlatformOpenRouter, model: tier},
		{provider: PlatformAntigravity, model: "gemini-4-neon-tiered-medium"},
		{provider: PlatformAntigravity, model: "gemini-4-neon-unknown-tiered-high"},
		{provider: PlatformAntigravity, model: "gemini-3.8-flash-tiered-high"},
	} {
		t.Run(tc.provider+"/"+tc.model, func(t *testing.T) {
			card, err := index.lookup(tc.provider, tc.model, tc.exact)
			require.NoError(t, err)
			require.Nil(t, card)
		})
	}

	t.Run("exact tier cards take precedence", func(t *testing.T) {
		geminiTier := &LiteLLMModelPricing{LiteLLMProvider: PlatformGemini, InputCostPerToken: 5e-6}
		data[tier] = geminiTier
		card, err := buildProviderPriceIndex(data).lookup(PlatformAntigravity, tier, false)
		require.NoError(t, err)
		require.Same(t, geminiTier, card)

		hostTier := &LiteLLMModelPricing{LiteLLMProvider: PlatformAntigravity, InputCostPerToken: 6e-6}
		data[PlatformAntigravity+"/"+tier] = hostTier
		card, err = buildProviderPriceIndex(data).lookup(PlatformAntigravity, tier, false)
		require.NoError(t, err)
		require.Same(t, hostTier, card)
	})
}
