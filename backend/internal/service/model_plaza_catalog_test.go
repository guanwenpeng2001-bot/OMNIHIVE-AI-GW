//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestVendorCatalogRoutePublishesScopedRelayBinding(t *testing.T) {
	const model = "deepseek-flash"
	entries := map[string]*PlazaModel{PlatformDeepseek: {Name: model, Platform: PlatformDeepseek, CatalogOnly: true}}
	add := func(platform, name string) *PlazaModel {
		if entries[platform] == nil {
			entries[platform] = &PlazaModel{Name: name, Platform: platform, CatalogOnly: true}
		}
		return entries[platform]
	}
	binding := PlazaCatalogBinding{Identity: domain.ActionIdentity{Platform: PlatformWorkBuddy}}
	publishVendorCatalogRoute(model, &Channel{ID: 12}, []PlazaCatalogBinding{binding}, add)
	require.True(t, entries[PlatformDeepseek].CatalogOnly)
	live := entries[PlatformWorkBuddy]
	require.False(t, live.CatalogOnly)
	require.Len(t, live.CatalogOffers, 1)
	require.Equal(t, []PlazaCatalogBinding{binding}, live.CatalogOffers[0].Bindings)
}

func catalogFixtureContext() context.Context {
	return WithModelRegistrySnapshot(context.Background(), &ModelRegistrySnapshot{presets: []PlatformModelPreset{
		{Platform: PlatformOpenAI, Models: []PlatformPresetModel{{ID: "live"}, {ID: "image-only", TaskType: "image_generation"}}},
		{Platform: PlatformGrok, Models: []PlatformPresetModel{{ID: "video-only", TaskType: "video_generation"}}},
		{Platform: PlatformGemini, Models: []PlatformPresetModel{{ID: "embedding-only", TaskType: "embedding"}}},
		{Platform: PlatformAnthropic, Models: []PlatformPresetModel{{ID: "unconfigured"}}},
	}})
}

func catalogGroupModels(groups []PlazaGroup) map[int64]map[PlazaModelIdentity]PlazaModel {
	out := map[int64]map[PlazaModelIdentity]PlazaModel{}
	for _, group := range groups {
		out[group.ID] = map[PlazaModelIdentity]PlazaModel{}
		for _, model := range group.Models {
			out[group.ID][PlazaModelIdentity{Platform: model.Platform, Name: model.Name}] = model
		}
	}
	return out
}

func TestModelPlazaConfiguredPlatformInventory(t *testing.T) {
	ctx := catalogFixtureContext()
	channel := plazaPricedChannel(1, "priced", []int64{10}, PlatformOpenAI, "live")
	service := newPlazaService([]Channel{channel}, []Group{{ID: 10, Platform: PlatformOpenAI}}, nil)
	legacy, err := service.ListVisibleGroups(ctx, nil, false)
	require.NoError(t, err)
	require.Len(t, legacy[0].Models, 1)
	full, err := service.ListPublicCatalogGroups(ctx)
	require.NoError(t, err)
	require.Len(t, full, 1)
	require.Len(t, full[0].Models, 2)
	models := catalogGroupModels(full)[10]
	require.False(t, models[PlazaModelIdentity{PlatformOpenAI, "live"}].CatalogOnly)
	require.Equal(t, legacy[0].Models[0].Pricing, models[PlazaModelIdentity{PlatformOpenAI, "live"}].Pricing)
	inventory := models[PlazaModelIdentity{PlatformOpenAI, "image-only"}]
	require.True(t, inventory.CatalogOnly)
	require.Nil(t, inventory.Pricing)
	require.Empty(t, inventory.CatalogBindings)

	t.Run("no groups means no platforms", func(t *testing.T) {
		empty, err := newPlazaService([]Channel{channel}, nil, nil).ListPublicCatalogGroups(ctx)
		require.NoError(t, err)
		require.Empty(t, empty)
	})
	t.Run("group alone configures platform", func(t *testing.T) {
		full, err := newPlazaService(nil, []Group{{ID: 10, Platform: PlatformOpenAI}}, nil).ListPublicCatalogGroups(ctx)
		require.NoError(t, err)
		require.Len(t, full[0].Models, 2)
		for _, model := range full[0].Models {
			require.True(t, model.CatalogOnly)
		}
	})
	t.Run("OAuth group configures its complete platform", func(t *testing.T) {
		full, err := newPlazaService(nil, []Group{{ID: 10, Platform: PlatformOpenAI, AccountType: AccountTypeOAuth}}, nil).ListPublicCatalogGroups(ctx)
		require.NoError(t, err)
		require.Len(t, full, 1)
		require.Len(t, full[0].Models, 2)
	})
	t.Run("exclusive group is not public", func(t *testing.T) {
		full, err := newPlazaService([]Channel{channel}, []Group{{ID: 10, Platform: PlatformOpenAI, IsExclusive: true}}, nil).ListPublicCatalogGroups(ctx)
		require.NoError(t, err)
		require.Empty(t, full)
	})
	t.Run("allowlist restricts offers not inventory", func(t *testing.T) {
		group := Group{ID: 10, Platform: PlatformOpenAI}
		group.ModelAllowlist.Enabled, group.ModelAllowlist.Models = true, []string{"live"}
		full, err := newPlazaService([]Channel{channel}, []Group{group}, nil).ListPublicCatalogGroups(ctx)
		require.NoError(t, err)
		require.Len(t, full[0].Models, 2)
	})
}

type configuredPlazaAccounts struct {
	*visiblePolicyAccountRepo
	configured      []Account
	configuredReads int
}

func (r *configuredPlazaAccounts) ListConfiguredModelCatalogAccountsForGroups(context.Context, []int64) ([]Account, error) {
	r.configuredReads++
	return r.configured, nil
}

type publicPlazaMemberships struct {
	*configuredPlazaAccounts
	read func(context.Context, []int64) ([]Account, error)
}

func (r *publicPlazaMemberships) ListPublicCatalogAccountMemberships(ctx context.Context, groupIDs []int64) ([]Account, error) {
	return r.read(ctx, groupIDs)
}

func TestModelPlazaPublicConfiguredMemberships(t *testing.T) {
	ctx := domain.WithWorkspaceScope(catalogFixtureContext(), 5)
	account := catalogEvidenceAccount(7, PlatformGrok, "private-discovered")
	account.WorkspaceID, account.GroupIDs, account.Schedulable = 5, []int64{10}, false
	full := &configuredPlazaAccounts{visiblePolicyAccountRepo: &visiblePolicyAccountRepo{}, configured: []Account{account}}
	membershipReads := 0
	repository := &publicPlazaMemberships{configuredPlazaAccounts: full, read: func(ctx context.Context, ids []int64) ([]Account, error) {
		membershipReads++
		require.Equal(t, []int64{10, 20}, ids)
		workspaceID, scoped := domain.WorkspaceScope(ctx)
		require.True(t, scoped)
		require.Equal(t, int64(5), workspaceID)
		return []Account{
			{ID: 7, Platform: PlatformGrok, Type: AccountTypeAPIKey, Status: StatusActive, WorkspaceID: 5, GroupIDs: []int64{10, 20}},
			{ID: 8, Platform: PlatformGemini, Type: AccountTypeOAuth, Status: StatusActive, WorkspaceID: 5, GroupIDs: []int64{20}},
			{ID: 9, Platform: PlatformAnthropic, Type: AccountTypeOAuth, Status: "disabled", WorkspaceID: 5, GroupIDs: []int64{20}},
		}, nil
	}}
	plaza := newPlazaService(nil, []Group{
		{ID: 20, Platform: PlatformComposite, AccountType: AccountTypeOAuth},
		{ID: 10, Platform: PlatformComposite},
		{ID: 30, Platform: PlatformComposite, IsExclusive: true},
	}, nil)
	plaza.resolver = &ModelPricingResolver{channelService: &ChannelService{visibleModels: &VisibleModelResolver{gateway: &GatewayService{accountRepo: repository}}}}

	groups, err := plaza.ListPublicCatalogGroups(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, membershipReads)
	require.Zero(t, full.configuredReads)
	models := catalogGroupModels(groups)
	require.Len(t, models, 2)
	require.Len(t, models[10], 1)
	require.True(t, models[10][PlazaModelIdentity{PlatformGrok, "video-only"}].CatalogOnly)
	require.Len(t, models[20], 1)
	require.True(t, models[20][PlazaModelIdentity{PlatformGemini, "embedding-only"}].CatalogOnly)

	selection := PlazaCatalogSelection{Groups: map[int64]bool{10: true}, Accounts: map[int64]domain.ActionIdentity{7: {Platform: PlatformGrok}}}
	groups, err = plaza.ListProjectCatalogGroups(ctx, nil, false, selection)
	require.NoError(t, err)
	require.Equal(t, 1, membershipReads)
	require.Equal(t, 1, full.configuredReads)
	require.Contains(t, catalogGroupModels(groups)[10], PlazaModelIdentity{PlatformGrok, "private-discovered"})
}

func TestModelPlazaCompositeConfiguredPlatformsAndProjectIsolation(t *testing.T) {
	ctx := catalogFixtureContext()
	channels := []Channel{
		plazaPricedChannel(1, "openai", []int64{10}, PlatformOpenAI, "live"),
		plazaPricedChannel(2, "outsider", []int64{11}, PlatformAnthropic, "unconfigured"),
		plazaPricedChannel(3, "inactive", []int64{10}, PlatformAnthropic, "unconfigured"),
	}
	channels[2].Status = "disabled"
	account := catalogEvidenceAccount(7, PlatformGrok, "private-discovered")
	account.GroupIDs, account.Schedulable = []int64{10}, false
	account.Credentials["model_mapping"] = map[string]any{"public-alias": "private-target"}
	metadata := UpstreamModelMetadata{ID: "private-discovered", ProviderProfile: "grok", TaskType: "video_generation", OutputModalities: []string{"video"}}
	stampCapabilityEvidence(&metadata, "upstream", "fixture", "grok", metadata.ID, "native_id", "verified")
	account.SetUpstreamModelMetadataSnapshot(UpstreamModelMetadataSnapshot{Models: map[string]UpstreamModelMetadata{metadata.ID: metadata}})
	account.Extra[UpstreamModelCatalogExtraKey] = AccountModelCatalogSnapshot{Complete: true, DiscoveredModels: []string{"private-discovered", "private-target"}}
	other := catalogEvidenceAccount(8, PlatformGemini, "embedding-only")
	other.GroupIDs = []int64{11}
	repository := &configuredPlazaAccounts{visiblePolicyAccountRepo: &visiblePolicyAccountRepo{}, configured: []Account{account, other}}
	service := newPlazaService(channels, []Group{{ID: 10, Platform: PlatformComposite}}, nil)
	service.resolver = &ModelPricingResolver{channelService: &ChannelService{visibleModels: &VisibleModelResolver{gateway: &GatewayService{accountRepo: repository}}}}
	full, err := service.ListPublicCatalogGroups(ctx)
	require.NoError(t, err)
	models := catalogGroupModels(full)[10]
	require.Len(t, models, 3)
	require.Contains(t, models, PlazaModelIdentity{PlatformGrok, "video-only"})
	require.NotContains(t, models, PlazaModelIdentity{PlatformGrok, "private-discovered"})
	for _, model := range models {
		require.True(t, model.CatalogOnly)
	}
	selection := PlazaCatalogSelection{Groups: map[int64]bool{10: true}, Channels: map[int64]bool{}, Accounts: map[int64]domain.ActionIdentity{}}
	full, err = service.ListProjectCatalogGroups(ctx, nil, false, selection)
	require.NoError(t, err)
	require.Empty(t, full)
	selection.Accounts[7] = domain.ActionIdentity{Platform: PlatformGrok}
	full, err = service.ListProjectCatalogGroups(ctx, nil, false, selection)
	require.NoError(t, err)
	models = catalogGroupModels(full)[10]
	require.Contains(t, models, PlazaModelIdentity{PlatformGrok, "video-only"})
	require.Contains(t, models, PlazaModelIdentity{PlatformGrok, "private-discovered"})
	require.NotContains(t, models, PlazaModelIdentity{PlatformGrok, "private-target"})
	require.Len(t, models, 2)
	observation := models[PlazaModelIdentity{PlatformGrok, "private-discovered"}]
	require.True(t, observation.CatalogOnly)
	require.Empty(t, observation.CatalogBindings)
	require.Len(t, observation.CatalogObservations, 1)
	require.Equal(t, "video_generation", observation.CatalogObservations[0].Metadata.TaskType)
}

func TestCatalogConnectionRequiresAnEligibleEndpoint(t *testing.T) {
	b := []PlazaCatalogBinding{{AccountModelBinding: AccountModelBinding{Supported: true, Endpoint: CompositeRouteEndpointChatCompletions}}}
	require.True(t, vendorBindingConnected("", b))
	require.False(t, vendorBindingConnected("speech", b))
	require.False(t, vendorBindingConnected("embedding", b))
	b[0].Endpoint = CompositeRouteEndpointEmbeddings
	require.True(t, vendorBindingConnected("embedding", b))
	b[0].Supported = false
	require.False(t, vendorBindingConnected("embedding", b))
}
