package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFreeCatalogSelectionFollowsVerifiedLiveEvidence(t *testing.T) {
	const id = "z-ai/glm-5.3:free"
	const paid = "z-ai/glm-5.3"
	const fake = "z-ai/glm-5.4:free"
	free, charge := true, false
	snapshot := &AccountModelCatalogSnapshot{Complete: true, SourceKind: "live", DiscoveredModels: []string{id, paid, fake}}
	for _, name := range snapshot.DiscoveredModels {
		snapshot.EligibleModels = append(snapshot.EligibleModels, AccountCatalogModel{ID: name, Endpoints: []string{"chat_completions"}})
	}
	a := Account{ID: 7, Platform: PlatformOpenRouter, Type: AccountTypeAPIKey, Status: StatusActive,
		Extra: map[string]any{UpstreamModelCatalogExtraKey: snapshot,
			UpstreamModelCatalogStateExtraKey: AccountModelCatalogState{Result: "succeeded"},
			UpstreamModelAllowlistExtraKey:    AccountModelAllowlist{Enabled: true, Models: []string{"old:free"}}}}
	a.SetUpstreamModelMetadataSnapshot(UpstreamModelMetadataSnapshot{Models: map[string]UpstreamModelMetadata{
		id: {ID: id, Free: &free}, paid: {ID: paid, Free: &charge}, fake: {ID: fake, Free: &charge},
	}})
	require.Equal(t, []string{id}, verifiedFreeCatalogModels(&a))
	accounts := []Account{a}
	svc := &VendorCatalogSyncService{}
	preview := &VendorCatalogSyncResult{DryRun: true}
	require.NoError(t, svc.syncFreeSelections(t.Context(), accounts, preview))
	require.Zero(t, preview.FreeSelectionsUpdated)
	a.Extra[UpstreamModelAllowlistExtraKey] = AccountModelAllowlist{Enabled: true, FollowFreeCatalog: true, ConfirmedBy: 1, Models: []string{"old:free"}}
	require.NoError(t, svc.syncFreeSelections(t.Context(), accounts, preview))
	require.Equal(t, 1, preview.FreeSelectionsUpdated)
	require.Equal(t, []string{id}, AccountModelSelectionView(&accounts[0]).Models)
	require.Equal(t, []string{"old:free"}, AccountModelSelectionView(&a).Models)
	require.NoError(t, svc.syncFreeSelections(t.Context(), accounts, preview))
	require.Equal(t, 1, preview.FreeSelectionsUpdated)
	fixed, err := ResolveLockedModelSelection(&accounts[0], ModelSelectionCommand{Mode: ModelSelectionRestricted, Models: []string{id}})
	require.NoError(t, err)
	require.False(t, fixed.Scope.FollowFreeCatalog)
	accounts[0].Extra[UpstreamModelCatalogExtraKey] = &AccountModelCatalogSnapshot{Complete: true, SourceKind: "live", DiscoveredModels: []string{paid}, EligibleModels: []AccountCatalogModel{{ID: paid, Endpoints: []string{"chat_completions"}}}}
	require.NoError(t, svc.syncFreeSelections(t.Context(), accounts, preview))
	require.True(t, accounts[0].ModelSelectionDeniesAll())
	accounts[0].Extra[UpstreamModelCatalogExtraKey] = snapshot
	require.NoError(t, svc.syncFreeSelections(t.Context(), accounts, preview))
	require.Equal(t, []string{id}, AccountModelSelectionView(&accounts[0]).Models)
	a.Extra[UpstreamModelCatalogExtraKey] = &AccountModelCatalogSnapshot{Complete: false, SourceKind: "live"}
	require.Empty(t, verifiedFreeCatalogModels(&a))
}

func TestPublisherInventoryDoesNotGrantPaidOrVoiceAccess(t *testing.T) {
	const paid = "krea/k3-edit"
	const voice = "fish-audio/s3-pro:free"
	free := true
	a := Account{ID: 9, Platform: PlatformOpenRouter, Type: AccountTypeAPIKey, Status: StatusActive,
		Extra: map[string]any{UpstreamModelAllowlistExtraKey: AccountModelAllowlist{Enabled: true, Models: []string{voice}},
			UpstreamModelCatalogExtraKey: &AccountModelCatalogSnapshot{Complete: true, SourceKind: "live", DiscoveredModels: []string{paid, voice},
				EligibleModels: []AccountCatalogModel{{ID: paid, Endpoints: []string{"images"}}, {ID: voice, Endpoints: []string{"chat_completions"}}}}}}
	a.SetUpstreamModelMetadataSnapshot(UpstreamModelMetadataSnapshot{Models: map[string]UpstreamModelMetadata{
		paid: {ID: paid, OutputModalities: []string{"image"}}, voice: {ID: voice, Free: &free},
	}})
	spec := VendorCatalogSpec{Vendors: []VendorCatalogEntry{
		{Slug: "krea", OpenRouterPublishers: []string{"krea"}}, {Slug: "fish-audio", OpenRouterPublishers: []string{"fish-audio"}},
	}}
	plan := BuildVendorCatalogSyncPlan(vendorCatalogPlanInput{Accounts: []Account{a}, Spec: spec})
	require.Len(t, plan.AggregateGroup.Routes, 2)
	for _, route := range plan.AggregateGroup.Routes {
		require.False(t, route.Enabled)
		require.NotContains(t, route.PublicModel, ":free")
	}
}
