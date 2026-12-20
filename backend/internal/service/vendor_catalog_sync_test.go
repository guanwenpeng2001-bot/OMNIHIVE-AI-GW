package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func vendorCostPtr(v float64) *float64 { return &v }

func TestLoadDefaultVendorCatalogSpecValid(t *testing.T) {
	t.Parallel()

	spec, err := LoadDefaultVendorCatalogSpec()
	require.NoError(t, err)
	require.NotEmpty(t, spec.Vendors)
	require.NotEmpty(t, spec.RelayPriority)

	seen := make(map[string]struct{}, len(spec.Vendors))
	for _, v := range spec.Vendors {
		require.NotEmpty(t, v.Slug)
		require.NotEmpty(t, v.DisplayName)
		_, dup := seen[v.Slug]
		require.False(t, dup, "duplicate vendor slug %q", v.Slug)
		seen[v.Slug] = struct{}{}
		if v.NativePlatform != "" {
			require.True(t, isAcceptedVendorTargetPlatform(v.NativePlatform),
				"vendor %q native_platform %q must be accepted concrete platform", v.Slug, v.NativePlatform)
		}
	}
}

func TestVendorCatalogSyncPlanOfficialFilterTargetOrderAndIdempotency(t *testing.T) {
	t.Parallel()

	spec, err := LoadDefaultVendorCatalogSpec()
	require.NoError(t, err)

	registry := map[string]vendorModelsDevProvider{
		"deepseek": {
			ID: "deepseek",
			Models: map[string]vendorModelsDevModel{
				"deepseek-flash": {
					ID:     "deepseek-flash",
					Status: "",
					Cost:   &vendorModelsDevCost{Input: vendorCostPtr(0.15), Output: vendorCostPtr(0.6), CacheRead: vendorCostPtr(0.003)},
				},
				"deepseek-v4-pro": {
					ID:     "deepseek-v4-pro",
					Status: "",
					Cost:   &vendorModelsDevCost{Input: vendorCostPtr(1.0), Output: vendorCostPtr(3.0)},
				},
				"deepseek-old": {
					ID:     "deepseek-old",
					Status: "deprecated",
				},
			},
		},
		"alibaba": {
			ID: "alibaba",
			Models: map[string]vendorModelsDevModel{
				"qwen4-max":     {ID: "qwen4-max", Cost: &vendorModelsDevCost{Input: vendorCostPtr(0.4), Output: vendorCostPtr(1.2)}},
				"kimi-k3.1-pro": {ID: "kimi-k3.1-pro"}, // resold third-party model, must be excluded from alibaba
				"glm-5.3":       {ID: "glm-5.3"},       // resold third-party model, must be excluded from alibaba
			},
		},
		"anthropic": {
			ID: "anthropic",
			Models: map[string]vendorModelsDevModel{
				"claude-opus-4-6": {ID: "claude-opus-4-6", Cost: &vendorModelsDevCost{Input: vendorCostPtr(5.0), Output: vendorCostPtr(25.0)}},
			},
		},
		"nvidia": {
			ID: "nvidia",
			Models: map[string]vendorModelsDevModel{
				"nvidia/nemotron-3.5-super-vl-120b-a12b": {ID: "nvidia/nemotron-3.5-super-vl-120b-a12b"},
				"nvidia/active-speaker-detection":        {ID: "nvidia/active-speaker-detection"}, // not a nemotron family model
				"qwen/qwen-image":                        {ID: "qwen/qwen-image"},                 // resold third-party
			},
		},
		"moonshotai": {
			ID: "moonshotai",
			Models: map[string]vendorModelsDevModel{
				"kimi-k3":       {ID: "kimi-k3", Cost: &vendorModelsDevCost{Input: vendorCostPtr(0.6), Output: vendorCostPtr(2.5)}},
				"kimi-k3.1-pro": {ID: "kimi-k3.1-pro", Cost: &vendorModelsDevCost{Input: vendorCostPtr(1.0), Output: vendorCostPtr(3.0)}},
			},
		},
		"perplexity": {
			ID: "perplexity",
			Models: map[string]vendorModelsDevModel{
				"xai/grok-4.7": {ID: "xai/grok-4.7"}, // resold third-party, must NOT enter perplexity
			},
		},
		"openrouter": {
			ID: "openrouter",
			Models: map[string]vendorModelsDevModel{
				"deepseek/deepseek-v4.1-flash":      {ID: "deepseek/deepseek-v4.1-flash"},
				"deepseek/deepseek-v4.1-flash:free": {ID: "deepseek/deepseek-v4.1-flash:free"}, // skipped :free
				"deepseek/deepseek-chat":            {ID: "deepseek/deepseek-chat", Cost: &vendorModelsDevCost{Input: vendorCostPtr(0.2), Output: vendorCostPtr(0.4)}},
				"anthropic/claude-opus-4.6":         {ID: "anthropic/claude-opus-4.6"}, // folds into claude-opus-4-6 aliases
				"perplexity/sonar-pro":              {ID: "perplexity/sonar-pro", Cost: &vendorModelsDevCost{Input: vendorCostPtr(3.0), Output: vendorCostPtr(15.0)}},
				"meta-llama/llama-4-maverick":       {ID: "meta-llama/llama-4-maverick"},
			},
		},
	}

	// Active relay accounts: commandcode serves deepseek/deepseek-v4.1-flash; workbuddy serves deepseek-v4.1-flash;
	// cursor serves glm-5p3 (equivalence -> glm-5.3).
	accounts := []Account{
		{
			ID:       10,
			Name:     "wb-1",
			Platform: PlatformWorkBuddy,
			Status:   StatusActive,
			Credentials: map[string]any{
				"model_mapping": map[string]any{
					"deepseek-v4.1-flash": "deepseek-v4.1-flash",
					"qwen4-max":           "qwen4-max",
					"kimi-k3-1":           "kimi-k3-1",
				},
			},
		},
		{
			ID:       11,
			Name:     "cc-1",
			Platform: PlatformCommandCode,
			Status:   StatusActive,
			Credentials: map[string]any{
				"model_mapping": map[string]any{
					"deepseek/deepseek-v4.1-flash": "deepseek/deepseek-v4.1-flash",
				},
			},
		},
		{
			ID:       12,
			Name:     "cur-1",
			Platform: PlatformCursor,
			Status:   StatusActive,
			Credentials: map[string]any{
				"model_mapping": map[string]any{
					"glm-5p3": "glm-5p3",
				},
			},
		},
		{
			ID:       13,
			Name:     "kimi-coding",
			Platform: PlatformKimi,
			Status:   StatusActive,
			Credentials: map[string]any{
				"model_mapping": map[string]any{
					"k3":       "k3",
					"k3.1-pro": "k3.1-pro",
				},
			},
		},
	}

	labs := map[string]vendorModelsDevModel{
		"moonshotai/kimi-k2":                 {ID: "kimi-k2"},
		"moonshotai/kimi-k2-0905":            {ID: "kimi-k2-0905"}, // dated snapshot stays distinct
		"moonshotai/kimi-k2.5":               {ID: "kimi-k2.5"},
		"anthropic/claude-opus-4-5":          {ID: "claude-opus-4-5"},
		"anthropic/claude-opus-4-5-20251101": {ID: "claude-opus-4-5-20251101"}, // dated snapshot stays distinct
	}

	v2Registry := map[string]vendorModelsDevV2Provider{
		"openai": {
			ID: "openai",
			Models: map[string]vendorModelsDevV2Model{
				"gpt-image-2.6-sunburst": {ID: "gpt-image-2.6-sunburst", Type: "image"},
				"text-embedding-3-large": {ID: "text-embedding-3-large", Type: "embedding"},
				"whisper-1":              {ID: "whisper-1", Type: "transcription", Status: "deprecated"},
			},
		},
		"xai": {
			ID: "xai",
			Models: map[string]vendorModelsDevV2Model{
				"grok-imagine-video": {ID: "grok-imagine-video", Type: "video"},
				"grok-tts":           {ID: "grok-tts", Type: "speech"},
			},
		},
		"klingai": {
			ID: "klingai",
			Models: map[string]vendorModelsDevV2Model{
				"kling-4.0": {ID: "kling-4.0", Type: "video"},
			},
		},
		"openrouter": {
			ID: "openrouter",
			Models: map[string]vendorModelsDevV2Model{
				"black-forest-labs/flux-2-pro": {ID: "black-forest-labs/flux-2-pro", Type: "image"},
			},
		},
	}

	// Existing channel already has pricing for deepseek/deepseek-v4-pro; must NOT be overwritten.
	existingChannel := &Channel{
		ID:       1,
		Name:     "OmniHive-All",
		Status:   StatusActive,
		GroupIDs: []int64{2},
		ModelPricing: []ChannelModelPricing{
			{
				Platform:    PlatformDeepseek,
				Models:      []string{"deepseek-v4-pro"},
				BillingMode: BillingModeToken,
				InputPrice:  vendorCostPtr(0.000009),
				OutputPrice: vendorCostPtr(0.000019),
			},
		},
	}

	// Also add glm-5.3 to zhipuai so cursor equivalence glm-5p3 matches.
	registry["zhipuai"] = vendorModelsDevProvider{
		ID: "zhipuai",
		Models: map[string]vendorModelsDevModel{
			"glm-5.3": {ID: "glm-5.3"},
		},
	}

	plan := BuildVendorCatalogSyncPlan(vendorCatalogPlanInput{
		Spec:               spec,
		Registry:           registry,
		Labs:               labs,
		V2Registry:         v2Registry,
		AggregateGroupName: "omni-all",
		Accounts:           accounts,
		AggregateChannel:   existingChannel,
	})

	bySlug := make(map[string]VendorGroupPlan, len(plan.VendorGroups))
	for _, g := range plan.VendorGroups {
		bySlug[g.Slug] = g
	}

	// DeepSeek uses the current first-party catalog and folds relay spellings into aliases.
	ds := bySlug["deepseek"]
	require.Equal(t, PlatformDeepseek, ds.NativePlatform)
	dsByModel := make(map[string]CompositeRouteInput, len(ds.Routes))
	for _, r := range ds.Routes {
		dsByModel[r.PublicModel] = r
	}
	require.Contains(t, dsByModel, "deepseek-flash")
	require.Contains(t, dsByModel, "deepseek-v4-pro")
	require.NotContains(t, dsByModel, "deepseek-chat")
	require.NotContains(t, dsByModel, "deepseek-old")
	require.NotContains(t, dsByModel, "deepseek-v4.1-flash") // folded as alias on deepseek-flash

	flashRoute := dsByModel["deepseek-flash"]
	require.Len(t, flashRoute.Targets, 4)
	require.Equal(t, PlatformOpenRouter, flashRoute.Targets[3].TargetPlatform)
	require.Equal(t, PlatformDeepseek, flashRoute.Targets[0].TargetPlatform)
	require.Equal(t, "deepseek-flash", flashRoute.Targets[0].UpstreamModel)
	require.Equal(t, PlatformWorkBuddy, flashRoute.Targets[1].TargetPlatform) // priority: workbuddy before commandcode
	require.Equal(t, "deepseek-v4.1-flash", flashRoute.Targets[1].UpstreamModel)
	require.Equal(t, PlatformCommandCode, flashRoute.Targets[2].TargetPlatform)
	require.Equal(t, "deepseek/deepseek-v4.1-flash", flashRoute.Targets[2].UpstreamModel)
	require.Contains(t, flashRoute.Aliases, "deepseek-v4.1-flash")
	require.Contains(t, flashRoute.Aliases, "deepseek/deepseek-v4.1-flash")

	// 2. Alibaba: reseller third-party models filtered out.
	ali := bySlug["alibaba"]
	require.Len(t, ali.Routes, 1)
	require.Equal(t, "qwen4-max", ali.Routes[0].PublicModel)

	// 3. Anthropic: AllowMessagesDispatch enabled; claude-opus-4.6 folded into claude-opus-4-6 aliases,
	// while dated lab snapshots stay distinct.
	anth := bySlug["anthropic"]
	require.True(t, anth.AllowMessagesDispatch)
	anthByModel := make(map[string]CompositeRouteInput, len(anth.Routes))
	for _, r := range anth.Routes {
		anthByModel[r.PublicModel] = r
	}
	require.Len(t, anthByModel, 3)
	require.Contains(t, anthByModel, "claude-opus-4-6")
	require.Contains(t, anthByModel, "claude-opus-4-5")
	require.Contains(t, anthByModel, "claude-opus-4-5-20251101")
	require.Contains(t, anthByModel["claude-opus-4-6"].Aliases, "claude-opus-4.6")
	require.Contains(t, anthByModel["claude-opus-4-6"].Aliases, "anthropic/claude-opus-4.6")

	// 4. NVIDIA: keeps Nemotron with native nvidia/ upstream; drops non-nemotron and resold qwen.
	nv := bySlug["nvidia"]
	require.Len(t, nv.Routes, 1)
	require.Equal(t, "nemotron-3.5-super-vl-120b-a12b", nv.Routes[0].PublicModel)
	require.Equal(t, "nvidia", nv.Routes[0].Targets[0].TargetPlatform)
	require.Equal(t, "nvidia/nemotron-3.5-super-vl-120b-a12b", nv.Routes[0].Targets[0].UpstreamModel)
	require.Contains(t, nv.Routes[0].Aliases, "nvidia/nemotron-3.5-super-vl-120b-a12b")

	// 5. Zhipu: cursor glm-5p3 matched via relay_equivalences.
	zp := bySlug["zhipu"]
	require.Len(t, zp.Routes, 1)
	require.Equal(t, "glm-5.3", zp.Routes[0].PublicModel)
	require.Len(t, zp.Routes[0].Targets, 2)
	require.Equal(t, PlatformZhipu, zp.Routes[0].Targets[0].TargetPlatform)
	require.Equal(t, PlatformCursor, zp.Routes[0].Targets[1].TargetPlatform)
	require.Equal(t, "glm-5p3", zp.Routes[0].Targets[1].UpstreamModel)

	// 6. Perplexity & Meta (no native platform, no active relay): get openrouter placeholder target.
	pplx := bySlug["perplexity"]
	require.Len(t, pplx.Routes, 1)
	require.Equal(t, "sonar-pro", pplx.Routes[0].PublicModel)
	require.Equal(t, PlatformOpenRouter, pplx.Routes[0].Targets[0].TargetPlatform)
	require.Equal(t, "perplexity/sonar-pro", pplx.Routes[0].Targets[0].UpstreamModel)

	meta := bySlug["meta"]
	require.Len(t, meta.Routes, 1)
	require.Equal(t, "llama-4-maverick", meta.Routes[0].PublicModel)
	require.Equal(t, PlatformOpenRouter, meta.Routes[0].Targets[0].TargetPlatform)
	require.Equal(t, "meta-llama/llama-4-maverick", meta.Routes[0].Targets[0].UpstreamModel)

	// 7. Moonshot lab roster + Kimi Coding Plan alternate spelling + WorkBuddy relay match; OpenAI supplement present.
	require.Contains(t, bySlug, "moonshot")
	msByModel := make(map[string]CompositeRouteInput, len(bySlug["moonshot"].Routes))
	for _, r := range bySlug["moonshot"].Routes {
		msByModel[r.PublicModel] = r
	}
	require.Contains(t, msByModel, "kimi-k2")
	require.Contains(t, msByModel, "kimi-k2-0905")
	require.Contains(t, msByModel, "kimi-k2.5")
	require.Contains(t, msByModel, "kimi-k3")
	require.Contains(t, msByModel, "kimi-k3.1-pro")
	// Plan selectors and service tiers are not synonyms for a pinned release.
	for _, id := range []string{"kimi-for-coding", "kimi-for-coding-highspeed"} {
		require.Contains(t, msByModel, id)
		require.Equal(t, PlatformKimi, msByModel[id].TargetPlatform)
		require.Equal(t, id, msByModel[id].UpstreamModel)
	}
	require.NotContains(t, msByModel, "k3")
	k3Route := msByModel["kimi-k3"]
	require.Len(t, k3Route.Targets, 2)
	require.Equal(t, PlatformKimi, k3Route.Targets[0].TargetPlatform)
	require.Equal(t, "kimi-k3", k3Route.Targets[0].UpstreamModel)
	require.Equal(t, PlatformKimi, k3Route.Targets[1].TargetPlatform)
	require.Equal(t, "k3", k3Route.Targets[1].UpstreamModel)
	require.Contains(t, k3Route.Aliases, "k3")
	k31Route := msByModel["kimi-k3.1-pro"]
	require.Len(t, k31Route.Targets, 3)
	require.Equal(t, PlatformKimi, k31Route.Targets[0].TargetPlatform)
	require.Equal(t, "kimi-k3.1-pro", k31Route.Targets[0].UpstreamModel)
	require.Equal(t, PlatformKimi, k31Route.Targets[1].TargetPlatform)
	require.Equal(t, "k3.1-pro", k31Route.Targets[1].UpstreamModel)
	require.Equal(t, PlatformWorkBuddy, k31Route.Targets[2].TargetPlatform)
	require.Equal(t, "kimi-k3-1", k31Route.Targets[2].UpstreamModel)
	require.Contains(t, k31Route.Aliases, "k3.1-pro")
	require.Contains(t, k31Route.Aliases, "kimi-k3-1")
	require.Contains(t, bySlug, "openai")
	oaiByModel := make(map[string]CompositeRouteInput, len(bySlug["openai"].Routes))
	for _, r := range bySlug["openai"].Routes {
		oaiByModel[r.PublicModel] = r
	}
	require.Contains(t, oaiByModel, "gpt-image-2.6-sunburst")
	require.False(t, oaiByModel["gpt-image-2.6-sunburst"].Enabled, "supplemental inventory is not a callable route")
	require.Equal(t, vendorCatalogManagedRoute+": image", oaiByModel["gpt-image-2.6-sunburst"].Notes)
	require.Contains(t, oaiByModel, "text-embedding-3-large")
	require.False(t, oaiByModel["text-embedding-3-large"].Enabled)
	require.NotContains(t, oaiByModel, "whisper-1") // deprecated in v2 fixture
	require.Contains(t, bySlug, "xai")
	var buildFast bool
	for _, route := range bySlug["xai"].Routes {
		if route.PublicModel == "grok-4.7-build-fast" {
			buildFast = route.Enabled && route.TargetPlatform == PlatformGrok && route.UpstreamModel == route.PublicModel
		}
	}
	require.True(t, buildFast)
	require.Contains(t, bySlug, "klingai")
	require.Contains(t, bySlug, "black-forest-labs")

	// 8. Pricing backfill excludes already-existing deepseek/deepseek-v4-pro, includes deepseek/deepseek-flash.
	priceKeys := make(map[string]VendorPricingCandidate)
	for _, p := range plan.PricingAdditions {
		priceKeys[p.Platform+"/"+p.Model] = p
	}
	require.NotContains(t, priceKeys, "deepseek/deepseek-v4-pro")
	require.Contains(t, priceKeys, "deepseek/deepseek-flash")
	require.InDelta(t, 0.15/1e6, *priceKeys["deepseek/deepseek-flash"].InputPrice, 1e-12)
	require.InDelta(t, 0.6/1e6, *priceKeys["deepseek/deepseek-flash"].OutputPrice, 1e-12)

	// 9. Aggregate group is union and every single route passes compositeRouteFromInput validation.
	require.True(t, plan.AggregateGroup.IsAggregate)
	require.True(t, plan.AggregateGroup.AllowMessagesDispatch)
	for _, r := range plan.AggregateGroup.Routes {
		_, err := compositeRouteFromInput(2, r)
		require.NoError(t, err, "aggregate route %q must validate cleanly", r.PublicModel)
	}

	// 10. Idempotency: feeding the planned groups & routes back produces 0 route changes and 0 group updates.
	var existingGroups []Group
	existingRoutes := make(map[int64][]CompositeModelRoute)
	nextGID := int64(100)
	nextRID := int64(1000)
	allPlans := append(append([]VendorGroupPlan(nil), plan.VendorGroups...), plan.AggregateGroup)
	for _, gp := range allPlans {
		gid := nextGID
		nextGID++
		existingGroups = append(existingGroups, Group{
			ID:                    gid,
			Name:                  gp.Slug,
			Description:           gp.Description,
			Platform:              PlatformComposite,
			AllowMessagesDispatch: gp.AllowMessagesDispatch,
			ModelAllowlist:        gp.Allowlist,
		})
		for _, ri := range gp.Routes {
			rid := nextRID
			nextRID++
			existingRoutes[gid] = append(existingRoutes[gid], CompositeModelRoute{
				ID:             rid,
				GroupID:        gid,
				PublicModel:    ri.PublicModel,
				Aliases:        ri.Aliases,
				MatchType:      ri.MatchType,
				TargetPlatform: ri.TargetPlatform,
				UpstreamModel:  ri.UpstreamModel,
				Endpoint:       ri.Endpoint,
				Priority:       ri.Priority,
				Notes:          ri.Notes,
				Enabled:        ri.Enabled,
				Targets:        ri.Targets,
			})
		}
	}

	secondPlan := BuildVendorCatalogSyncPlan(vendorCatalogPlanInput{
		Spec:               spec,
		Registry:           registry,
		Labs:               labs,
		V2Registry:         v2Registry,
		AggregateGroupName: "omni-all",
		Accounts:           accounts,
		ExistingGroups:     existingGroups,
		ExistingRoutes:     existingRoutes,
		AggregateChannel:   existingChannel,
	})
	for _, gd := range secondPlan.GroupDiffs {
		require.False(t, gd.CreateGroup, "group %q should already exist", gd.Name)
		require.False(t, gd.UpdateGroup, "group %q should not need update", gd.Name)
		require.Zero(t, gd.RoutesAdded, "group %q should add 0 routes", gd.Name)
		require.Zero(t, gd.RoutesUpdated, "group %q should update 0 routes", gd.Name)
		require.Zero(t, gd.RoutesRemoved, "group %q should remove 0 routes", gd.Name)
	}
}

func TestVendorCatalogSyncReconcilesLegacyExactRoutes(t *testing.T) {
	desired := []CompositeRouteInput{{PublicModel: "deepseek-flash", Aliases: []string{"deepseek-v4.1-flash"}}}
	existing := []CompositeModelRoute{
		{ID: 1, PublicModel: "deepseek-v4.1-flash", MatchType: CompositeRouteMatchExact, Endpoint: CompositeRouteEndpointAny},
		{ID: 2, PublicModel: "deepseek-", MatchType: CompositeRouteMatchPrefix, Endpoint: CompositeRouteEndpointAny},
		{ID: 3, PublicModel: "deepseek-flash", MatchType: CompositeRouteMatchExact, Endpoint: CompositeRouteEndpointMessages},
	}
	ops := diffVendorRoutes(desired, existing)
	require.Equal(t, desired, ops.create)
	require.Equal(t, existing[:1], ops.remove)
	require.Empty(t, ops.update)
}

func TestPlanAccountGroupBindingsPreservesUnmanagedGroups(t *testing.T) {
	t.Parallel()

	vendorPlans := []VendorGroupPlan{
		{Slug: "deepseek", TargetPlatforms: map[string]struct{}{PlatformDeepseek: {}, PlatformWorkBuddy: {}}},
		{Slug: "openai", TargetPlatforms: map[string]struct{}{PlatformOpenAI: {}}},
	}
	managedIDs := map[string]int64{"deepseek": 4, "openai": 3}

	accounts := []Account{
		{ID: 1, Name: "wb", Platform: PlatformWorkBuddy, Status: StatusActive, GroupIDs: []int64{99, 3}},
		{ID: 2, Name: "oai", Platform: PlatformOpenAI, Status: StatusActive, GroupIDs: []int64{3, 2}},
	}

	changes := planAccountGroupBindings(accounts, vendorPlans, managedIDs, 2, "omni-all")
	require.Len(t, changes, 1)
	require.Equal(t, int64(1), changes[0].AccountID)
	require.Equal(t, []string{"deepseek", "omni-all"}, changes[0].AddedGroups)
	require.Equal(t, []int64{99, 3, 2, 4}, changes[0].DesiredIDs)
}
