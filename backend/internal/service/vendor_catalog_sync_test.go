package service

import (
	"context"
	"slices"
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
	antigravityIdx := slices.Index(spec.RelayPriority, "antigravity")
	cursorIdx := slices.Index(spec.RelayPriority, "cursor")
	require.GreaterOrEqual(t, antigravityIdx, 0, "default relay_priority must include antigravity")
	require.GreaterOrEqual(t, cursorIdx, 0, "default relay_priority must include cursor")
	require.Less(t, antigravityIdx, cursorIdx, "antigravity must rank ahead of cursor in relay_priority")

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

func diffVendorRoutes(desired []CompositeRouteInput, existing []CompositeModelRoute) vendorSyncRouteOp {
	ops, _ := planVendorGroupRoutes(VendorGroupPlan{Routes: desired}, existing, GroupModelAllowlist{}, false)
	return ops
}

func TestVendorCatalogSyncReconcilesLegacyExactRoutes(t *testing.T) {
	want, err := normalizeCompositeRouteInput(CompositeRouteInput{
		PublicModel: "deepseek-flash", Aliases: []string{"deepseek-v4.1-flash"},
		MatchType: CompositeRouteMatchExact, Endpoint: CompositeRouteEndpointAny, Priority: 100, Enabled: true,
		Notes: vendorCatalogManagedRoute, Targets: singleCompositeRouteTarget(PlatformDeepseek, "", "deepseek-flash"),
	})
	require.NoError(t, err)
	legacy := CompositeModelRoute{ID: 1, PublicModel: "deepseek-v4.1-flash", MatchType: want.MatchType, Endpoint: want.Endpoint,
		Enabled: true, Priority: want.Priority, TargetPlatform: want.TargetPlatform, UpstreamModel: want.UpstreamModel}
	existing := []CompositeModelRoute{
		legacy,
		{ID: 2, PublicModel: "deepseek-", MatchType: CompositeRouteMatchPrefix, Endpoint: CompositeRouteEndpointAny},
		{ID: 3, PublicModel: "deepseek-flash", MatchType: CompositeRouteMatchExact, Endpoint: CompositeRouteEndpointMessages},
	}
	ops := diffVendorRoutes([]CompositeRouteInput{want}, existing)
	require.Equal(t, []CompositeRouteInput{want}, ops.create)
	require.Equal(t, existing[:1], ops.remove)
	require.Empty(t, ops.update)

	ops, _ = planVendorGroupRoutes(VendorGroupPlan{Routes: []CompositeRouteInput{want}}, existing, GroupModelAllowlist{}, true)
	require.Empty(t, ops.remove, "a key may only grant the legacy name")
	require.Len(t, ops.create, 1)
	require.Empty(t, ops.create[0].Aliases)

	legacy.UpstreamModel = "contracted-flash"
	ops = diffVendorRoutes([]CompositeRouteInput{want}, []CompositeModelRoute{legacy})
	require.Empty(t, ops.remove)
	require.Len(t, ops.create, 1)
	require.Empty(t, ops.create[0].Aliases)
}

func TestVendorCatalogSyncPreservesManualRoutes(t *testing.T) {
	ctx := context.Background()
	const groupID = 42
	manual := CompositeModelRoute{
		ID: 1, GroupID: groupID, PublicModel: "deepseek-v4.1-flash",
		MatchType: CompositeRouteMatchExact, Endpoint: CompositeRouteEndpointAny,
		Enabled: true, Priority: 23, Notes: "Pinned to the contracted relay",
		TargetPlatform: PlatformWorkBuddy, UpstreamModel: "contracted-flash",
	}
	unmarked := manual
	unmarked.ID, unmarked.PublicModel, unmarked.Notes, unmarked.Priority = 2, "local-manual", "", 100
	excluded := unmarked
	excluded.ID, excluded.PublicModel, excluded.Enabled = 3, "deepseek-v4-pro", false
	obsolete := unmarked
	obsolete.ID, obsolete.PublicModel, obsolete.Notes = 4, "catalog-retired", vendorCatalogManagedRoute
	excludedAlias := unmarked
	excludedAlias.ID, excludedAlias.PublicModel = 5, "deepseek/deepseek-v4.1-flash"
	excludedAlias.TargetPlatform, excludedAlias.UpstreamModel = PlatformDeepseek, "deepseek-flash"

	group := Group{
		ID: groupID, Name: "deepseek", Platform: PlatformComposite,
		ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{manual.PublicModel, unmarked.PublicModel, obsolete.PublicModel, "private-*", "operator-added"}},
	}
	input := vendorCatalogPlanInput{
		Spec: VendorCatalogSpec{Vendors: []VendorCatalogEntry{{
			Slug: "deepseek", ModelsDevProviders: []string{"deepseek"}, NativePlatform: PlatformDeepseek,
		}}},
		Registry: map[string]vendorModelsDevProvider{
			"deepseek": {Models: map[string]vendorModelsDevModel{
				"deepseek-flash": {ID: "deepseek-flash"}, "deepseek-v4-pro": {ID: "deepseek-v4-pro"},
			}},
		},
		ExistingGroups: []Group{group},
		ExistingRoutes: map[int64][]CompositeModelRoute{groupID: {manual, unmarked, excluded, obsolete, excludedAlias}},
	}
	plan := BuildVendorCatalogSyncPlan(input)
	require.Len(t, plan.VendorGroups, 1)
	diff := plan.GroupDiffs[0]
	require.Equal(t, []string{"deepseek-flash"}, diff.AddedModels)
	require.Empty(t, diff.UpdatedModels)
	require.Equal(t, []string{obsolete.PublicModel}, diff.RemovedModels)

	repo := &vendorSyncRouteTestRepo{compositeRouteRepoStub: compositeRouteRepoStub{routes: slices.Clone(input.ExistingRoutes[groupID])}}
	admin := &vendorSyncGroupTestAdmin{group: group}
	sync := &VendorCatalogSyncService{adminSvc: admin, compositeRouteRepo: repo}
	_, err := sync.applyVendorGroup(ctx, plan.VendorGroups[0], diff, plan.routeOps[0])
	require.NoError(t, err)
	require.Equal(t, diff.AddedModels, repo.created)
	require.Equal(t, diff.RemovedModels, repo.deleted)
	require.Contains(t, repo.routes, manual)
	require.Contains(t, repo.routes, unmarked)
	require.Contains(t, repo.routes, excluded)
	require.Contains(t, repo.routes, excludedAlias)
	require.False(t, admin.group.ModelAllowlist.Allows(excluded.PublicModel))
	require.False(t, admin.group.ModelAllowlist.Allows(excludedAlias.PublicModel))
	require.False(t, admin.group.ModelAllowlist.Allows(obsolete.PublicModel))
	require.True(t, admin.group.ModelAllowlist.Allows("private-model"))
	require.True(t, admin.group.ModelAllowlist.Allows("operator-added"))
	for _, route := range repo.routes {
		if route.PublicModel == "deepseek-flash" {
			require.NotContains(t, route.Aliases, manual.PublicModel)
			require.NotContains(t, route.Aliases, excludedAlias.PublicModel)
		}
	}
	resolver := NewCompositeRouteResolver(repo)
	for _, saved := range []CompositeModelRoute{manual, unmarked} {
		require.True(t, admin.group.ModelAllowlist.Allows(saved.PublicModel))
		decision, err := resolver.Resolve(ctx, groupID, saved.PublicModel, CompositeRouteEndpointChatCompletions)
		require.NoError(t, err)
		require.Equal(t, CompositeRouteSourceExplicit, decision.Source)
		require.NotNil(t, decision.Route)
		require.Equal(t, saved.ID, decision.Route.ID)
		require.Equal(t, saved.UpstreamModel, decision.UpstreamModel)
	}
	input.ExistingRoutes[groupID] = repo.routes
	input.ExistingGroups[0] = admin.group
	repeat := BuildVendorCatalogSyncPlan(input).GroupDiffs[0]
	require.False(t, repeat.UpdateGroup)
	require.Zero(t, repeat.RoutesAdded+repeat.RoutesUpdated+repeat.RoutesRemoved)
}

func TestVendorCatalogSyncPreservesExplicitRoutePolicy(t *testing.T) {
	target := singleCompositeRouteTarget(PlatformDeepseek, "", "deepseek-flash")[0]
	want := CompositeRouteInput{
		PublicModel: "deepseek-flash", MatchType: CompositeRouteMatchExact, Endpoint: CompositeRouteEndpointAny,
		Enabled: true, Priority: 100, Notes: vendorCatalogManagedRoute, Targets: []CompositeRouteTarget{target},
	}
	current := CompositeModelRoute{
		ID: 1, PublicModel: want.PublicModel, MatchType: want.MatchType, Endpoint: want.Endpoint,
		Priority: 17, Notes: vendorCatalogManagedRoute + ": disabled by operator", Targets: want.Targets,
	}
	t.Run("operator note and disabled state", func(t *testing.T) {
		ops := diffVendorRoutes([]CompositeRouteInput{want}, []CompositeModelRoute{current})
		require.Empty(t, ops.create)
		require.Empty(t, ops.remove)
		require.Empty(t, ops.update)
	})
	t.Run("operator target and priority on retired route", func(t *testing.T) {
		saved := current
		saved.PublicModel, saved.Notes = "local-lane", vendorCatalogManagedRoute
		saved.Targets = slices.Clone(saved.Targets)
		saved.Targets[0].Region = "eu-west"
		saved.Targets[0].SchedulingWeight = 37
		ops := diffVendorRoutes([]CompositeRouteInput{want}, []CompositeModelRoute{saved})
		require.Empty(t, ops.remove)
	})
	t.Run("operator target absent from refresh", func(t *testing.T) {
		saved := current
		saved.Notes = vendorCatalogManagedRoute
		saved.Targets = singleCompositeRouteTarget(PlatformWorkBuddy, "", "pinned-model")
		saved.Targets[0].Region = "eu-west"
		ops := diffVendorRoutes([]CompositeRouteInput{want}, []CompositeModelRoute{saved})
		require.Empty(t, ops.create)
		require.Empty(t, ops.remove)
		require.Empty(t, ops.update)
	})
	t.Run("manual alias reserves catalog name", func(t *testing.T) {
		saved := current
		saved.PublicModel, saved.Notes = "deepseek-v4.1-flash", "Routed by operator"
		saved.Aliases = []string{want.PublicModel}
		saved.Enabled = true
		ops := diffVendorRoutes([]CompositeRouteInput{want}, []CompositeModelRoute{saved})
		require.Empty(t, ops.create)
		require.Empty(t, ops.remove)
		require.Empty(t, ops.update)
	})
	t.Run("endpoint policy reserves its name from catalog aliases", func(t *testing.T) {
		saved := CompositeModelRoute{ID: 1, PublicModel: "deepseek-v4.1-flash",
			MatchType: CompositeRouteMatchExact, Endpoint: CompositeRouteEndpointMessages, Enabled: true}
		desired := want
		desired.Aliases = []string{saved.PublicModel}
		ops := diffVendorRoutes([]CompositeRouteInput{desired}, []CompositeModelRoute{saved})
		require.Len(t, ops.create, 1)
		require.Empty(t, ops.create[0].Aliases)
		require.Empty(t, ops.remove)
	})

	t.Run("legacy single target retains its account scope", func(t *testing.T) {
		saved := current
		saved.Notes = vendorCatalogManagedRoute
		saved.PublicModel = "claude-sonnet"
		saved.TargetPlatform, saved.UpstreamModel, saved.AccountType = PlatformAnthropic, "claude-sonnet", AccountTypeBedrock
		saved.Targets = nil
		desired := want
		desired.PublicModel = saved.PublicModel
		desired.Targets = singleCompositeRouteTarget(saved.TargetPlatform, "", saved.UpstreamModel)
		ops := diffVendorRoutes([]CompositeRouteInput{desired}, []CompositeModelRoute{saved})
		require.Len(t, ops.update, 1)
		persisted, err := compositeRouteFromInput(1, ops.update[0].input)
		require.NoError(t, err)
		require.Equal(t, saved.AccountType, persisted.AccountType)
		require.Equal(t, saved.AccountType, persisted.Targets[0].AccountType)
	})

	t.Run("managed inventory still opens and closes", func(t *testing.T) {
		saved := current
		saved.Notes = vendorCatalogManagedRoute + ": image"
		available := want
		available.Notes = saved.Notes
		available.Targets = singleCompositeRouteTarget(PlatformOpenRouter, "", "vendor/deepseek-flash")
		unavailable := available
		unavailable.Enabled = false
		for _, desired := range []CompositeRouteInput{available, unavailable} {
			ops := diffVendorRoutes([]CompositeRouteInput{desired}, []CompositeModelRoute{saved})
			require.Len(t, ops.update, 1)
			updated := ops.update[0].input
			require.Equal(t, desired.Enabled, updated.Enabled)
			require.Equal(t, saved.Priority, updated.Priority)
			persisted, err := compositeRouteFromInput(1, updated)
			require.NoError(t, err)
			saved = *persisted
		}
	})
}

func TestVendorCatalogSyncKeepsAliasWithDisabledEndpoint(t *testing.T) {
	const alias = "deepseek-v4.1-flash"
	input := vendorSyncTestInput("deepseek", PlatformDeepseek, "deepseek-flash")
	managed := BuildVendorCatalogSyncPlan(input).VendorGroups[0].Routes[0]
	disabled := vendorSyncManualRoute("DEEPSEEK-V4.1-FLASH", CompositeRouteEndpointMessages, false)
	group, repo := vendorSyncTestGroup(t, "deepseek", GroupModelAllowlist{Enabled: true, Models: []string{managed.PublicModel, alias}}, managed, disabled)
	ctx := context.Background()
	resolver := NewCompositeRouteResolver(repo)

	before, err := resolver.Resolve(ctx, group.ID, alias, CompositeRouteEndpointChatCompletions)
	require.NoError(t, err)
	require.Equal(t, CompositeRouteSourceExplicit, before.Source)

	diff := applyVendorSyncTestPlan(t, input, group, repo)
	require.Empty(t, diff.UpdatedModels)
	require.True(t, group.ModelAllowlist.Allows(alias))
	after, err := resolver.Resolve(ctx, group.ID, alias, CompositeRouteEndpointChatCompletions)
	require.NoError(t, err)
	require.Equal(t, before, after)
	require.False(t, repo.routes[1].Enabled)
}

func TestVendorCatalogSyncClosesInventoryWithDisabledAliasReservation(t *testing.T) {
	const model = "gpt-image-1"
	input := vendorSyncTestInput("openai", PlatformOpenAI, model)
	input.Accounts = []Account{{
		ID: 7, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive,
		Extra: map[string]any{UpstreamModelCatalogExtraKey: &AccountModelCatalogSnapshot{
			SourceKind: "live", Complete: true, DiscoveredModels: []string{model},
			EligibleModels: []AccountCatalogModel{{ID: model, Endpoints: []string{"images"}}},
		}},
	}}
	managed := BuildVendorCatalogSyncPlan(input).VendorGroups[0].Routes[0]
	require.True(t, managed.Enabled)
	managed.Priority = 17
	managed.Targets[0].SchedulingWeight = 37
	disabled := vendorSyncManualRoute("openai/"+model, CompositeRouteEndpointImages, false)
	disabled.Aliases = []string{"GPT-IMAGE-1"}
	group, repo := vendorSyncTestGroup(t, "openai", GroupModelAllowlist{}, managed, disabled)

	available := input
	input.Accounts = nil
	diff := applyVendorSyncTestPlan(t, input, group, repo)
	require.Equal(t, []string{model}, diff.UpdatedModels)
	require.False(t, repo.routes[0].Enabled)
	require.Equal(t, 17, repo.routes[0].Priority)
	require.Equal(t, managed.Targets, repo.routes[0].Targets)
	require.False(t, repo.routes[1].Enabled)
	decision, err := NewCompositeRouteResolver(repo).Resolve(context.Background(), group.ID, model, CompositeRouteEndpointImages)
	require.NoError(t, err)
	require.Nil(t, decision.Route)

	repo.updated = nil
	applyVendorSyncTestPlan(t, available, group, repo)
	require.True(t, repo.routes[0].Enabled)
	require.Equal(t, managed.Targets, repo.routes[0].Targets)
}

func TestVendorCatalogSyncPreservesManualAdmission(t *testing.T) {
	const model = "deepseek-flash"
	input := vendorSyncTestInput("deepseek", PlatformDeepseek, model)
	endpoint := vendorSyncManualRoute(model, CompositeRouteEndpointMessages, true)
	prefix := vendorSyncManualRoute("private-", CompositeRouteEndpointAny, true)
	prefix.MatchType = CompositeRouteMatchPrefix

	for _, tt := range []struct {
		name        string
		group       string
		allowlist   GroupModelAllowlist
		route       CompositeRouteInput
		request     string
		admitted    bool
		addsCatalog bool
	}{
		{"denied vendor endpoint", "deepseek", GroupModelAllowlist{Enabled: true, Models: []string{"private-*"}}, endpoint, model, false, false},
		{"denied aggregate endpoint", "omni-all", GroupModelAllowlist{Enabled: true, Models: []string{"private-*"}}, endpoint, model, false, false},
		{"admitted endpoint", "deepseek", GroupModelAllowlist{Enabled: true, Models: []string{model}}, endpoint, model, true, true},
		{"unrestricted prefix", "deepseek", GroupModelAllowlist{}, prefix, "private-7", true, true},
		{"restricted prefix", "deepseek", GroupModelAllowlist{Enabled: true, Models: []string{"private-"}}, prefix, "private-7", false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			group, repo := vendorSyncTestGroup(t, tt.group, tt.allowlist, tt.route)
			require.Equal(t, tt.admitted, group.ModelAllowlist.Allows(tt.request))

			diff := applyVendorSyncTestPlan(t, input, group, repo)
			if tt.addsCatalog {
				require.Equal(t, []string{model}, diff.AddedModels)
			} else {
				require.Empty(t, diff.AddedModels)
			}
			require.Equal(t, tt.admitted, group.ModelAllowlist.Allows(tt.request))
			decision, err := NewCompositeRouteResolver(repo).Resolve(context.Background(), group.ID, tt.request, tt.route.Endpoint)
			require.NoError(t, err)
			require.NotNil(t, decision.Route)
			require.EqualValues(t, 1, decision.Route.ID)
			require.Equal(t, PlatformWorkBuddy, decision.TargetPlatform)
			require.Equal(t, "contracted", decision.UpstreamModel)
		})
	}
}

func vendorSyncTestInput(slug, platform, model string) vendorCatalogPlanInput {
	return vendorCatalogPlanInput{
		Spec: VendorCatalogSpec{Vendors: []VendorCatalogEntry{{
			Slug: slug, NativePlatform: platform, ModelsDevProviders: []string{slug}, OpenRouterPrefix: slug,
		}}},
		Registry:   map[string]vendorModelsDevProvider{slug: {Models: map[string]vendorModelsDevModel{model: {ID: model}}}},
		RelayFirst: true,
	}
}

func vendorSyncManualRoute(name, endpoint string, enabled bool) CompositeRouteInput {
	return CompositeRouteInput{
		PublicModel: name, MatchType: CompositeRouteMatchExact, Endpoint: endpoint, Enabled: enabled,
		Notes: "operator", Priority: 100, TargetPlatform: PlatformWorkBuddy, UpstreamModel: "contracted",
	}
}

func vendorSyncTestGroup(t *testing.T, name string, allowlist GroupModelAllowlist, inputs ...CompositeRouteInput) (*Group, *vendorSyncRouteTestRepo) {
	t.Helper()
	group := &Group{ID: 42, Name: name, Platform: PlatformComposite, AllowMessagesDispatch: true, ModelAllowlist: allowlist}
	repo := &vendorSyncRouteTestRepo{}
	for i, input := range inputs {
		route, err := compositeRouteFromInput(group.ID, input)
		require.NoError(t, err)
		route.ID = int64(i + 1)
		repo.routes = append(repo.routes, *route)
	}
	return group, repo
}

func applyVendorSyncTestPlan(t *testing.T, input vendorCatalogPlanInput, group *Group, repo *vendorSyncRouteTestRepo) VendorGroupDiff {
	t.Helper()
	input.ExistingGroups = []Group{*group}
	input.ExistingRoutes = map[int64][]CompositeModelRoute{group.ID: repo.routes}
	preview := BuildVendorCatalogSyncPlan(input)
	i := slices.IndexFunc(preview.GroupDiffs, func(diff VendorGroupDiff) bool { return diff.GroupID == group.ID })
	require.NotEqual(t, -1, i)
	diff := preview.GroupDiffs[i]
	plannedGroup := preview.AggregateGroup
	if !diff.IsAggregate {
		plannedGroup = preview.VendorGroups[i]
	}

	admin := &vendorSyncGroupTestAdmin{group: *group}
	svc := &VendorCatalogSyncService{adminSvc: admin, compositeRouteRepo: repo}
	_, err := svc.applyVendorGroup(context.Background(), plannedGroup, diff, preview.routeOps[i])
	require.NoError(t, err)
	require.Equal(t, diff.AddedModels, repo.created)
	require.Equal(t, diff.UpdatedModels, repo.updated)
	require.Equal(t, diff.RemovedModels, repo.deleted)
	require.Equal(t, diff.UpdateGroup, admin.updated)
	require.Equal(t, plannedGroup.Allowlist, admin.group.ModelAllowlist)

	*group = admin.group
	input.ExistingGroups[0] = *group
	input.ExistingRoutes[group.ID] = repo.routes
	replay := BuildVendorCatalogSyncPlan(input).GroupDiffs[i]
	require.Empty(t, replay.AddedModels)
	require.Empty(t, replay.UpdatedModels)
	require.Empty(t, replay.RemovedModels)
	require.False(t, replay.CreateGroup)
	require.False(t, replay.UpdateGroup)
	return diff
}

type vendorSyncRouteTestRepo struct {
	compositeRouteRepoStub
	created []string
	updated []string
	deleted []string
}

func (r *vendorSyncRouteTestRepo) Create(_ context.Context, route *CompositeModelRoute) error {
	route.ID = 100 + int64(len(r.created))
	r.created = append(r.created, route.PublicModel)
	r.routes = append(r.routes, *route)
	return nil
}

func (r *vendorSyncRouteTestRepo) Update(_ context.Context, route *CompositeModelRoute) error {
	for i := range r.routes {
		if r.routes[i].ID == route.ID {
			r.routes[i] = *route
			r.updated = append(r.updated, route.PublicModel)
			return nil
		}
	}
	return ErrCompositeRouteNotFound
}

func (r *vendorSyncRouteTestRepo) Delete(_ context.Context, id int64) error {
	for _, route := range r.routes {
		if route.ID == id {
			r.deleted = append(r.deleted, route.PublicModel)
		}
	}
	r.routes = slices.DeleteFunc(r.routes, func(route CompositeModelRoute) bool { return route.ID == id })
	return nil
}

type vendorSyncGroupTestAdmin struct {
	AdminService
	group   Group
	updated bool
}

func (a *vendorSyncGroupTestAdmin) UpdateGroup(_ context.Context, _ int64, input *UpdateGroupInput) (*Group, error) {
	a.updated = true
	a.group.ModelAllowlist = *input.ModelAllowlist
	return &a.group, nil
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
