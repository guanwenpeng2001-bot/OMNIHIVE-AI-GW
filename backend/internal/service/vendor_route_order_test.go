package service

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVendorSyncRetainsSavedOrderAcrossReconciliation(t *testing.T) {
	for _, groupID := range []int64{2, 4, 99} {
		native := CompositeRouteTarget{Enabled: true, TargetPlatform: PlatformDeepseek, UpstreamModel: "deepseek-flash"}
		paid := CompositeRouteTarget{Enabled: true, TargetPlatform: PlatformWorkBuddy, UpstreamModel: "deepseek-v4.1-flash"}
		regional := CompositeRouteTarget{Enabled: true, TargetPlatform: PlatformWorkBuddy, UpstreamModel: "deepseek-v4.1-flash-sg"}
		newcomer := CompositeRouteTarget{Enabled: true, TargetPlatform: PlatformCommandCode, UpstreamModel: "deepseek/deepseek-v4.1-flash"}
		current := CompositeModelRoute{ID: 10, GroupID: groupID, PublicModel: "deepseek-flash", MatchType: CompositeRouteMatchExact, Endpoint: CompositeRouteEndpointAny, Enabled: true, Notes: vendorCatalogManagedRoute, Priority: 17, Targets: []CompositeRouteTarget{regional, paid, native}}
		current.Targets[0].SchedulingWeight = 55
		current.Targets[0].AffinityTTLSeconds = 120
		current.Targets[1].Enabled = false
		desired := CompositeRouteInput{PublicModel: current.PublicModel, MatchType: current.MatchType, Endpoint: current.Endpoint, Enabled: true, Notes: current.Notes, Priority: 100, Targets: []CompositeRouteTarget{native, paid, regional}}
		ops := diffVendorRoutes([]CompositeRouteInput{desired}, []CompositeModelRoute{current})
		require.Empty(t, ops.update, "saved manual ordering alone is never drift")
		desired.Targets = append(desired.Targets, newcomer)
		ops = diffVendorRoutes([]CompositeRouteInput{desired}, []CompositeModelRoute{current})
		require.Len(t, ops.update, 1)
		got := ops.update[0].input
		require.Equal(t, 17, got.Priority)
		require.Equal(t, regional.UpstreamModel, got.UpstreamModel)
		require.Equal(t, PlatformWorkBuddy, got.TargetPlatform)
		require.Equal(t, 55, got.Targets[0].SchedulingWeight)
		require.Equal(t, 120, got.Targets[0].AffinityTTLSeconds)
		require.False(t, got.Targets[1].Enabled)
		require.Equal(t, PlatformCommandCode, got.Targets[2].TargetPlatform)
		require.Equal(t, PlatformDeepseek, got.Targets[3].TargetPlatform)
		for i, target := range got.Targets {
			require.Equal(t, i, target.Position)
		}
		current.Targets = slices.Clone(got.Targets)
		ops = diffVendorRoutes([]CompositeRouteInput{desired}, []CompositeModelRoute{current})
		require.Empty(t, ops.update)
		desired.Targets = []CompositeRouteTarget{native, newcomer}
		got = preserveVendorTargetOrder(current, desired)
		require.Len(t, got.Targets, 2)
		require.Equal(t, PlatformCommandCode, got.TargetPlatform)
		require.Equal(t, PlatformDeepseek, got.Targets[1].TargetPlatform)
	}
}

func TestRelayFirstDefaultsAndExplicitOverrides(t *testing.T) {
	for _, native := range []string{PlatformDeepseek, PlatformKimi, PlatformOpenAI, PlatformAnthropic, PlatformGrok} {
		official := CompositeRouteTarget{TargetPlatform: native, UpstreamModel: "public", Enabled: true}
		relay := CompositeRouteTarget{TargetPlatform: PlatformCommandCode, UpstreamModel: "vendor/public", Enabled: true}
		desired := relayFirstRoute(CompositeRouteInput{PublicModel: "public", Enabled: true, TargetPlatform: native, Targets: []CompositeRouteTarget{official, relay}}, native)
		require.Equal(t, PlatformCommandCode, desired.TargetPlatform)
		require.Equal(t, native, desired.Targets[1].TargetPlatform)
		saved := CompositeModelRoute{Targets: []CompositeRouteTarget{official}, Notes: vendorCatalogManagedRoute}
		require.Equal(t, PlatformCommandCode, preserveVendorTargetOrder(saved, desired).TargetPlatform)
		saved.Targets = append(saved.Targets, relay)
		require.Equal(t, native, preserveVendorTargetOrder(saved, desired).TargetPlatform)
	}
}
