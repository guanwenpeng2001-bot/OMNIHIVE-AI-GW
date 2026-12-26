package service

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

func antigravityLiveTestModels() []string {
	return []string{
		"claude-opus-5-5-high",
		"gemini-2.5-flash",
		"gemini-3-flash",
		"gemini-3.8-flash-tiered",
		"gemini-4-carbon-high",
		"gemini-4-hydrogen-high",
		"gemini-4-hydrogen-sonar",
		"gemini-4-neon-high",
		"gemini-4-neon-low",
	}
}

// antigravityLiveTestAccount builds an Antigravity account whose live catalog
// only exposes generate_content endpoints, matching the CLI discovery shape.
func antigravityLiveTestAccount(id int64, discovered, allowed []string, mapping map[string]any) Account {
	snapshot := &AccountModelCatalogSnapshot{
		Revision:         4,
		Complete:         true,
		SourceKind:       "live",
		DiscoveryScope:   "account",
		DiscoveredModels: append([]string(nil), discovered...),
	}
	for _, model := range discovered {
		snapshot.EligibleModels = append(snapshot.EligibleModels, AccountCatalogModel{
			ID:                 model,
			Endpoints:          []string{"generate_content"},
			EvidenceKind:       "native_account_catalog",
			EvidenceObservedAt: "2026-12-26T00:00:00Z",
		})
	}
	credentials := map[string]any{"project_id": "project", "plan_type": "ultra"}
	if mapping != nil {
		credentials["model_mapping"] = mapping
	}
	extra := map[string]any{UpstreamModelCatalogExtraKey: snapshot}
	if allowed != nil {
		extra[UpstreamModelAllowlistExtraKey] = AccountModelAllowlist{Enabled: true, Models: append([]string(nil), allowed...)}
	}
	return Account{
		ID: id, Name: "agy-live", Platform: PlatformAntigravity, Type: AccountTypeOAuth,
		Status: StatusActive, Schedulable: true, Credentials: credentials, Extra: extra,
	}
}

func antigravityTargetsForModel(routes []CompositeRouteInput, model string) []string {
	var targets []string
	for _, route := range routes {
		if route.PublicModel != model {
			continue
		}
		for _, target := range route.Targets {
			if target.TargetPlatform == PlatformAntigravity {
				targets = append(targets, target.UpstreamModel)
			}
		}
	}
	return targets
}

func allAntigravityTargets(routes []CompositeRouteInput) map[string][]string {
	out := make(map[string][]string)
	for _, route := range routes {
		for _, target := range route.Targets {
			if target.TargetPlatform == PlatformAntigravity {
				out[route.PublicModel] = append(out[route.PublicModel], target.UpstreamModel)
			}
		}
	}
	return out
}

func TestVendorCatalogAntigravityTargetsOnlyFromLiveCatalog(t *testing.T) {
	spec := VendorCatalogSpec{
		RelayPriority: []string{"antigravity", "cursor"},
		Vendors: []VendorCatalogEntry{{
			Slug:               "google",
			DisplayName:        "Google",
			ModelsDevProviders: []string{"google"},
		}},
	}
	registry := map[string]vendorModelsDevProvider{
		"google": {
			ID: "google",
			Models: map[string]vendorModelsDevModel{
				"gemini-2.5-flash":        {ID: "gemini-2.5-flash"},
				"gemini-3-flash":          {ID: "gemini-3-flash"},
				"gemini-3.5-flash":        {ID: "gemini-3.5-flash"},
				"gemini-3.6-flash":        {ID: "gemini-3.6-flash"},
				"gemini-3.7-flash":        {ID: "gemini-3.7-flash"},
				"gemini-3.8-flash":        {ID: "gemini-3.8-flash"},
				"gemini-3.8-flash-high":   {ID: "gemini-3.8-flash-high"},
				"gemini-4-carbon":         {ID: "gemini-4-carbon"},
				"gemini-4-hydrogen-sonar": {ID: "gemini-4-hydrogen-sonar"},
				"gemini-4-neon":           {ID: "gemini-4-neon"},
				"gemini-4-neon-high":      {ID: "gemini-4-neon-high"},
			},
		},
	}
	live := antigravityLiveTestModels()
	// Stale allowlist entries mirror production: the live catalog no longer
	// lists the retired bare/tiered IDs.
	allowed := append(append([]string(nil), live...),
		"gemini-3.5-flash",
		"gemini-3.6-flash",
		"gemini-3.7-flash",
		"gemini-3.8-flash",
		"gemini-3.8-flash-high",
		"gemini-3.8-flash-low",
		"gemini-3.8-flash-medium",
	)
	mapping := map[string]any{
		// The stored mapping still points gemini-3.8-flash at retired -low.
		"gemini-3.8-flash":        "gemini-3.8-flash-low",
		"gemini-3.8-flash-low":    "gemini-3.8-flash-low",
		"gemini-3.8-flash-high":   "gemini-3.8-flash-high",
		"gemini-3.8-flash-medium": "gemini-3.8-flash-medium",
		"gemini-3.6-flash":        "gemini-3.6-flash",
		"gemini-3.7-flash":        "gemini-3.7-flash",
		"gemini-3.5-flash":        "gemini-3.5-flash",
		"gemini-2.5-flash":        "gemini-2.5-flash",
		"gemini-3-flash":          "gemini-3-flash",
		"gemini-4-neon-high":      "gemini-4-neon-high",
		"gemini-4-carbon-high":    "gemini-4-carbon-high",
		"gemini-4-hydrogen-high":  "gemini-4-hydrogen-high",
		"gemini-4-hydrogen-sonar": "gemini-4-hydrogen-sonar",
		"claude-opus-5-5-high":    "claude-opus-5-5-high",
	}
	accounts := []Account{
		antigravityLiveTestAccount(18, live, allowed, mapping),
		{
			ID: 6, Name: "cursor", Platform: PlatformCursor, Status: StatusActive, Schedulable: true,
			Credentials: map[string]any{"model_mapping": map[string]any{"gemini-3.5-flash": "gemini-3.5-flash"}},
		},
	}
	plan := BuildVendorCatalogSyncPlan(vendorCatalogPlanInput{
		Spec: spec, Registry: registry, Accounts: accounts,
	})
	require.Len(t, plan.VendorGroups, 1)
	routes := plan.VendorGroups[0].Routes
	byModel := make(map[string]CompositeRouteInput, len(routes))
	for _, route := range routes {
		byModel[route.PublicModel] = route
	}

	require.Equal(t, []string{"gemini-3.8-flash-tiered"}, antigravityTargetsForModel(routes, "gemini-3.8-flash"),
		"bare gemini-3.8-flash must use the served tiered wire id")
	require.Equal(t, []string{"gemini-4-neon-high"}, antigravityTargetsForModel(routes, "gemini-4-neon"),
		"bare gemini-4-neon family must use the served high tier")
	require.Equal(t, []string{"gemini-4-carbon-high"}, antigravityTargetsForModel(routes, "gemini-4-carbon"))
	require.Equal(t, []string{"gemini-2.5-flash"}, antigravityTargetsForModel(routes, "gemini-2.5-flash"))
	require.Equal(t, []string{"gemini-4-hydrogen-sonar"}, antigravityTargetsForModel(routes, "gemini-4-hydrogen-sonar"))
	require.Equal(t, []string{"gemini-4-neon-high"}, antigravityTargetsForModel(routes, "gemini-4-neon-high"))

	// Models absent from the live catalog get no Antigravity target and stay as
	// disabled inventory when no other platform serves them.
	for _, absent := range []string{"gemini-3.6-flash", "gemini-3.7-flash", "gemini-3.8-flash-high"} {
		require.Empty(t, antigravityTargetsForModel(routes, absent), absent)
		route, ok := byModel[absent]
		require.True(t, ok, "route %s should stay in vendor inventory", absent)
		require.False(t, route.Enabled, "route %s should stay disabled inventory", absent)
	}

	// A model absent from Antigravity still falls through to another platform.
	require.Empty(t, antigravityTargetsForModel(routes, "gemini-3.5-flash"))
	fallthroughRoute, ok := byModel["gemini-3.5-flash"]
	require.True(t, ok)
	require.True(t, fallthroughRoute.Enabled)
	require.False(t, slices.ContainsFunc(fallthroughRoute.Targets, func(target CompositeRouteTarget) bool {
		return target.TargetPlatform == PlatformAntigravity
	}))
	require.True(t, slices.ContainsFunc(fallthroughRoute.Targets, func(target CompositeRouteTarget) bool {
		return target.TargetPlatform == PlatformCursor
	}))

	// Invariant: every Antigravity target uses a wire id from the live catalog.
	liveSet := make(map[string]bool, len(live))
	for _, id := range live {
		liveSet[id] = true
	}
	for model, targets := range allAntigravityTargets(routes) {
		for _, upstream := range targets {
			require.True(t, liveSet[upstream], "model %s has non-live Antigravity upstream %s", model, upstream)
		}
	}
}

func TestVendorCatalogAntigravityRequiresLiveCatalog(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Account)
	}{
		{"missing snapshot", func(account *Account) {
			delete(account.Extra, UpstreamModelCatalogExtraKey)
		}},
		{"incomplete snapshot", func(account *Account) {
			account.Extra[UpstreamModelCatalogExtraKey].(*AccountModelCatalogSnapshot).Complete = false
		}},
		{"non-live source", func(account *Account) {
			account.Extra[UpstreamModelCatalogExtraKey].(*AccountModelCatalogSnapshot).SourceKind = "discovery"
		}},
		{"empty discovered catalog", func(account *Account) {
			snapshot := account.Extra[UpstreamModelCatalogExtraKey].(*AccountModelCatalogSnapshot)
			snapshot.DiscoveredModels = nil
			snapshot.EligibleModels = nil
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			live := antigravityLiveTestModels()
			allowed := append(append([]string(nil), live...), "gemini-3.8-flash", "gemini-3.8-flash-low")
			account := antigravityLiveTestAccount(18, live, allowed, map[string]any{
				"gemini-3.8-flash":     "gemini-3.8-flash-low",
				"gemini-3.8-flash-low": "gemini-3.8-flash-low",
				"gemini-4-neon-high":   "gemini-4-neon-high",
			})
			tc.mutate(&account)
			idx := buildServedRelayIndex([]Account{account}, nil)
			for key, platforms := range idx {
				require.NotContains(t, platforms, PlatformAntigravity, "unexpected Antigravity target for %s", key)
			}
		})
	}
}

func TestVendorCatalogAntigravityHonorsAccountAllowlist(t *testing.T) {
	live := []string{"gemini-3.8-flash-tiered", "gemini-4-neon-high"}
	// The allowlist selects the bare name and the neon tier, but omits the
	// tiered 3.8 wire id; the catalog still lists tiered as discovered.
	allowed := []string{"gemini-3.8-flash", "gemini-4-neon-high"}
	account := antigravityLiveTestAccount(18, live, allowed, map[string]any{
		"gemini-3.8-flash": "gemini-3.8-flash-low",
	})
	idx := buildServedRelayIndex([]Account{account}, nil)

	byKey := make(map[string][]string)
	for key, platforms := range idx {
		if names := platforms[PlatformAntigravity]; len(names) > 0 {
			byKey[key] = append([]string(nil), names...)
		}
	}
	require.Equal(t, []string{"gemini-4-neon-high"}, byKey["google\x00gemini-4-neon-high"])
	require.Equal(t, []string{"gemini-4-neon-high"}, byKey["google\x00gemini-4-neon"])
	require.Empty(t, byKey["google\x00gemini-3.8-flash-tiered"],
		"an account allowlist exclusion must block the tiered target")
	require.NotContains(t, byKey["google\x00gemini-3.8-flash"], "gemini-3.8-flash-low",
		"a configured mapping target absent from the live catalog must not be advertised")
	require.NotContains(t, byKey["google\x00gemini-3.8-flash"], "gemini-3.8-flash-tiered")
}

func TestVendorCatalogKeepsNonAntigravityRelayBehavior(t *testing.T) {
	accounts := []Account{
		{
			ID: 10, Name: "wb-1", Platform: PlatformWorkBuddy, Status: StatusActive, Schedulable: true,
			Credentials: map[string]any{"model_mapping": map[string]any{
				"deepseek-v4.1-flash": "deepseek-v4.1-flash",
				"legacy-mapped":       "legacy-mapped",
			}},
			Extra: map[string]any{
				UpstreamModelCatalogExtraKey: &AccountModelCatalogSnapshot{
					Complete:         true,
					SourceKind:       "live",
					DiscoveredModels: []string{"deepseek-v4.1-flash"},
					EligibleModels:   []AccountCatalogModel{{ID: "deepseek-v4.1-flash", Endpoints: []string{"chat_completions"}}},
				},
			},
		},
	}
	idx := buildServedRelayIndex(accounts, nil)
	got := make(map[string]bool)
	for _, platforms := range idx {
		for _, spellings := range platforms {
			for _, spelling := range spellings {
				got[spelling] = true
			}
		}
		require.NotContains(t, platforms, PlatformAntigravity)
	}
	require.True(t, got["deepseek-v4.1-flash"])
	require.True(t, got["legacy-mapped"], "configured mappings remain indexable when no live catalog entry exists")
}
