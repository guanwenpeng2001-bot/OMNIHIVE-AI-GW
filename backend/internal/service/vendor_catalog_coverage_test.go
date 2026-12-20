package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestVendorCatalogPreservesDormantRoutesWithoutAuthorizingTraffic(t *testing.T) {
	past := time.Unix(1, 0)
	const name = "kimi-k2.8-preview"
	accounts := []Account{
		{ID: 10, Platform: PlatformWorkBuddy, Status: StatusError, Schedulable: false, Extra: map[string]any{
			UpstreamModelCatalogStateExtraKey: AccountModelCatalogState{Result: "credentials_invalid", IdentityRevision: 4},
			UpstreamModelCatalogExtraKey: &AccountModelCatalogSnapshot{SourceKind: "live", Complete: true, IdentityRevision: 4,
				DiscoveredModels: []string{name}, EligibleModels: []AccountCatalogModel{{ID: name, Endpoints: []string{"chat_completions"}}}},
		}},
		{ID: 11, Platform: PlatformCursor, Status: StatusActive, Schedulable: true, AutoPauseOnExpired: true, ExpiresAt: &past,
			Credentials: map[string]any{"model_mapping": map[string]string{name: name}}},
	}
	plan := BuildVendorCatalogSyncPlan(vendorCatalogPlanInput{Spec: VendorCatalogSpec{Vendors: []VendorCatalogEntry{{Slug: "moonshot"}}}, Accounts: accounts})
	require.Len(t, plan.VendorGroups, 1)
	require.Len(t, plan.AggregateGroup.Routes, 1)
	require.Equal(t, name, plan.AggregateGroup.Routes[0].PublicModel)
	require.Len(t, plan.AggregateGroup.Routes[0].Targets, 2)
	require.Equal(t, plan.VendorGroups[0].Routes[0].Targets, plan.AggregateGroup.Routes[0].Targets)
	changes := planAccountGroupBindings(accounts, plan.VendorGroups, map[string]int64{"moonshot": 5}, 2, "omni-all")
	require.Len(t, changes, 2)
	for _, change := range changes {
		require.Equal(t, []int64{2, 5}, change.DesiredIDs)
	}
	require.False(t, accounts[0].IsSchedulable())
	require.False(t, accounts[1].IsSchedulable())
	require.Nil(t, accounts[0].EffectiveUpstreamModelCatalog())
	accounts[0].Extra[UpstreamModelCatalogStateExtraKey] = AccountModelCatalogState{Result: "credentials_invalid", IdentityRevision: 5}
	require.Nil(t, routingInventory(&accounts[0]), "another identity cannot inherit the old catalog")
}

func TestVendorCatalogKeepsAllVerifiedLanesUnderOnePublicModel(t *testing.T) {
	const id = "nemotron-3.5-lightning"
	const wire = "nvidia/" + id + ":free"
	free := true
	makeAccount := func(platform, name string) Account {
		account := Account{Platform: platform, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
			Credentials: map[string]any{"account_mode": AccountModeZenFree},
			Extra: map[string]any{UpstreamModelCatalogExtraKey: &AccountModelCatalogSnapshot{
				Complete: true, SourceKind: "live", DiscoveredModels: []string{name},
				EligibleModels: []AccountCatalogModel{{ID: name, Endpoints: []string{CompositeRouteEndpointChatCompletions}}},
			}},
		}
		if platform != PlatformOpenCodeGo {
			account.Credentials = map[string]any{}
		}
		account.SetUpstreamModelMetadataSnapshot(UpstreamModelMetadataSnapshot{Models: map[string]UpstreamModelMetadata{name: {ID: name, Free: &free}}})
		return account
	}
	spec, err := LoadDefaultVendorCatalogSpec()
	require.NoError(t, err)
	input := vendorCatalogPlanInput{
		Spec: spec, Registry: map[string]vendorModelsDevProvider{
			"openrouter": {Models: map[string]vendorModelsDevModel{"nvidia/" + id: {ID: "nvidia/" + id}}},
		},
		Accounts: []Account{makeAccount(PlatformKilo, wire), makeAccount(PlatformOpenRouter, wire), makeAccount(PlatformOpenCodeGo, id+"-free")},
	}
	plan := BuildVendorCatalogSyncPlan(input)
	var targets []CompositeRouteTarget
	for _, group := range plan.VendorGroups {
		if group.Slug != "nvidia" {
			continue
		}
		require.Len(t, group.Routes, 1)
		route := group.Routes[0]
		require.Equal(t, id, route.PublicModel)
		require.NotContains(t, route.Aliases, wire)
		require.NotContains(t, group.Allowlist.Models, id+"-free")
		targets = route.Targets
	}
	require.Len(t, targets, 3)
	require.Equal(t, PlatformOpenRouter, targets[0].TargetPlatform)
	require.Equal(t, wire, targets[0].UpstreamModel)
	require.Equal(t, PlatformKilo, targets[1].TargetPlatform)
	require.Equal(t, wire, targets[1].UpstreamModel)
	require.Equal(t, PlatformOpenCodeGo, targets[2].TargetPlatform)
	require.Equal(t, id+"-free", targets[2].UpstreamModel)
	var aggregateTargets []CompositeRouteTarget
	for _, route := range plan.AggregateGroup.Routes {
		if route.PublicModel == id {
			aggregateTargets = route.Targets
		}
	}
	require.Equal(t, targets, aggregateTargets)

	for i := range input.Accounts {
		input.Accounts[i].Extra[UpstreamModelAllowlistExtraKey] = AccountModelAllowlist{Enabled: true, Models: []string{"unrelated"}}
	}
	index := buildServedRelayIndex(input.Accounts, spec.RelayEquivalences)
	require.Empty(t, index["nvidia\x00"+id], "do not turn excluded free models into fallback targets")
}

func TestVendorCatalogVerifiedMediaAndMixedCaseAliases(t *testing.T) {
	const wire = "nvidia/nemotron-3.5-embed-1b:free"
	const voice = "heygen/heygen-voice-1-turbo:free"
	free := true
	account := Account{Platform: PlatformOpenRouter, Type: AccountTypeAPIKey, Status: StatusActive,
		Extra: map[string]any{UpstreamModelCatalogExtraKey: &AccountModelCatalogSnapshot{
			Complete: true, SourceKind: "live", DiscoveredModels: []string{wire, voice},
			EligibleModels: []AccountCatalogModel{{ID: wire, Endpoints: []string{"embeddings"}}, {ID: voice, Endpoints: []string{"chat_completions"}}},
		}},
	}
	account.SetUpstreamModelMetadataSnapshot(UpstreamModelMetadataSnapshot{Models: map[string]UpstreamModelMetadata{
		wire: {ID: wire, Free: &free}, voice: {ID: voice, Free: &free},
	}})
	spec, err := LoadDefaultVendorCatalogSpec()
	require.NoError(t, err)
	plan := BuildVendorCatalogSyncPlan(vendorCatalogPlanInput{Spec: spec, Accounts: []Account{account},
		Registry: map[string]vendorModelsDevProvider{"openrouter": {Models: map[string]vendorModelsDevModel{"moonshotai/Kimi-K3": {}}}},
		V2Registry: map[string]vendorModelsDevV2Provider{"openrouter": {Models: map[string]vendorModelsDevV2Model{
			"nvidia/nemotron-3.5-embed-1b": {Type: "embedding"}, "heygen/heygen-voice-1-turbo": {Type: "speech"},
		}}},
	})
	stored, err := normalizeGroupModelAllowlist(plan.AggregateGroup.Allowlist)
	require.NoError(t, err)
	require.Equal(t, plan.AggregateGroup.Allowlist, stored)
	found := map[string]bool{}
	for _, route := range plan.AggregateGroup.Routes {
		if route.UpstreamModel == wire || route.UpstreamModel == voice {
			found[route.UpstreamModel] = route.Enabled
		}
	}
	require.Equal(t, map[string]bool{wire: true, voice: false}, found)
}

func TestVendorCatalogIndexesBothSelectedAndDiscoveredNames(t *testing.T) {
	account := Account{Platform: PlatformWorkBuddy, Status: StatusActive,
		Credentials: map[string]any{"model_mapping": map[string]any{"glm-5.3": "glm-5.3"}},
		Extra: map[string]any{UpstreamModelCatalogExtraKey: &AccountModelCatalogSnapshot{
			Complete: true, SourceKind: "live", DiscoveredModels: []string{"kimi-k2.8-preview"},
			EligibleModels: []AccountCatalogModel{{ID: "kimi-k2.8-preview", Endpoints: []string{CompositeRouteEndpointChatCompletions}}},
		}},
	}
	index := buildServedRelayIndex([]Account{account}, nil)
	require.Contains(t, index["zhipu\x00glm-5.3"][PlatformWorkBuddy], "glm-5.3")
	require.Contains(t, index["moonshot\x00kimi-k2.8-preview"][PlatformWorkBuddy], "kimi-k2.8-preview")
	require.Empty(t, index["moonshot\x00kimi-k2.8"])
}

func TestVendorRelaySpellingsAreScopedToObservedPlatform(t *testing.T) {
	makeAccount := func(platform string, names ...string) Account {
		snapshot := &AccountModelCatalogSnapshot{Complete: true, SourceKind: "live", DiscoveredModels: names}
		for _, name := range names {
			snapshot.EligibleModels = append(snapshot.EligibleModels, AccountCatalogModel{ID: name, Endpoints: []string{CompositeRouteEndpointChatCompletions}})
		}
		return Account{Platform: platform, Type: AccountTypeAPIKey, Extra: map[string]any{UpstreamModelCatalogExtraKey: snapshot}}
	}
	index := buildServedRelayIndex([]Account{
		makeAccount(PlatformWorkBuddy, "deepseek-v4.1-flash-sg", "hy4flash-free"),
		makeAccount(PlatformCommandCode, "recursive/flint-v1.1:free", "deepseek/deepseek-v4.1-flash-fast"),
		makeAccount(PlatformCursor, "deepseek-v41-flash-1017"),
	}, nil)
	require.Equal(t, []string{"deepseek-v4.1-flash-sg"}, index["deepseek\x00deepseek-v4.1-flash"][PlatformWorkBuddy])
	require.Empty(t, index["deepseek\x00deepseek-v4.1-flash"][PlatformCommandCode])
	require.Empty(t, index["deepseek\x00deepseek-v4.1-flash"][PlatformCursor])
	require.Equal(t, []string{"hy4flash-free"}, index["tencent\x00hy4-flash"][PlatformWorkBuddy])
	require.Equal(t, []string{"recursive/flint-v1.1:free"}, index["recursive\x00flint-v1.1"][PlatformCommandCode])
}

func TestRelayPriceCandidatesKeepProviderAndFreeTariffs(t *testing.T) {
	price := 1e-6
	group := VendorGroupPlan{NativePlatform: PlatformKimi, PricingCandidates: []VendorPricingCandidate{{Platform: PlatformKimi, Model: "kimi-k3.1-pro", InputPrice: &price, OutputPrice: &price}}, Routes: []CompositeRouteInput{{Enabled: true, Notes: vendorCatalogManagedRoute, TargetPlatform: PlatformKimi, UpstreamModel: "kimi-k3.1-pro", Targets: []CompositeRouteTarget{
		{Enabled: true, TargetPlatform: PlatformWorkBuddy, UpstreamModel: "kimi-k3-1"},
		{Enabled: true, TargetPlatform: PlatformCommandCode, UpstreamModel: "moonshotai/Kimi-K3.1-Pro"},
		{Enabled: true, TargetPlatform: PlatformKilo, UpstreamModel: "moonshotai/kimi-k3.1-pro:free"},
		{Enabled: true, TargetPlatform: PlatformOpenCodeGo, UpstreamModel: "kimi-k3.1-pro-free"},
	}}}}
	rows := relayPriceCandidates(group)
	require.Len(t, rows, 1)
	require.Equal(t, "kimi-k3-1", rows[0].Model)
	require.Equal(t, PlatformWorkBuddy, rows[0].Platform)
	require.Equal(t, price, *rows[0].InputPrice)
}

func TestCompiledCatalogAllowlistMatchesAdmission(t *testing.T) {
	for _, list := range []GroupModelAllowlist{{}, {Enabled: true}, {Enabled: true, Models: []string{"  KIMI-K3 ", "claude-*", "gemini-2.5-flash", "gpt-5.4"}}, {Enabled: true, Models: []string{"*"}}} {
		allowed := list.compileForCatalog()
		for _, id := range []string{"", "  ", "Kimi-K3", "private", "models/gemini-2.5-flash", "claude-opus-5-5-thinking", "gpt-5.4-high"} {
			require.Equal(t, list.Allows(id), allowed(id), id)
		}
	}
}

func TestInvalidWorkBuddySessionCannotBeRestoredBySelection(t *testing.T) {
	a := &Account{ID: 45, Platform: PlatformWorkBuddy, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, Extra: map[string]any{
		UpstreamModelAllowlistExtraKey:    AccountModelAllowlist{Enabled: true, Models: []string{"glm-5.4"}},
		UpstreamModelCatalogStateExtraKey: AccountModelCatalogState{Result: "credentials_invalid"},
		UpstreamModelCatalogExtraKey:      &AccountModelCatalogSnapshot{Complete: true, SourceKind: "live", DiscoveredModels: []string{"glm-5.4"}, EligibleModels: []AccountCatalogModel{{ID: "glm-5.4", EvidenceKind: "native_account_catalog", Endpoints: []string{"chat_completions"}}}},
	}}
	require.NotNil(t, routingInventory(a))
	require.False(t, ResolveAccountModelBinding(t.Context(), a, "glm-5.4", AccountModelBindingOptions{Endpoint: "chat_completions"}).Supported)
	a.Extra[UpstreamModelCatalogStateExtraKey] = AccountModelCatalogState{Result: "succeeded"}
	require.True(t, catalogAccountEnabled(a))
}
