package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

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
