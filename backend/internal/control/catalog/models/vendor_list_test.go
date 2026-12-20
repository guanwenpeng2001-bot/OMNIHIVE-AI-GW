package models

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/modules/catalog"
)

func TestPublicVendorListPrefersCanonicalKimiNameAndAvailableOffer(t *testing.T) {
	card := func(provider, id, state string) catalog.Detail {
		return catalog.Detail{Model: catalog.Summary{ID: catalog.StableID(provider, id), Model: id, Provider: provider,
			Vendor: "moonshot", AvailabilityState: state, Availability: &catalog.Availability{State: "requires_scope"}}}
	}
	short := card("kimi", "k3", "live")
	canonical := card("kimi", "kimi-k3", "live")
	relay := card("workbuddy", "kimi-k3.1-pro", "live")
	inventory := card("kimi", "k3.1-pro", "catalog_only")
	require.Equal(t, []catalog.Detail{canonical, relay}, collapseVendorModels([]catalog.Detail{short, canonical, inventory, relay}))
}

func TestVendorListFiltersAndPreservesLiveRepresentative(t *testing.T) {
	card := func(provider, model, state string) catalog.Detail {
		return catalog.Detail{Model: catalog.Summary{
			ID: catalog.StableID(provider, model), Provider: provider, Model: model, Vendor: "deepseek",
			Availability: &catalog.Availability{State: state},
		}}
	}
	primary := card("deepseek", "deepseek-flash", "catalog_only")
	relay := card("workbuddy", "deepseek/deepseek-v4.1-flash", "live")
	distinct := card("openrouter", "deepseek/deepseek-v4.1-flash:free", "live")
	filter, _, err := filters(url.Values{"vendor": {"deepseek"}, "q": {"deepseek"}}, catalog.Perspective{})
	require.NoError(t, err)
	require.True(t, filter.matches(relay))
	other, _, err := filters(url.Values{"vendor": {"google"}}, catalog.Perspective{})
	require.NoError(t, err)
	require.False(t, other.matches(relay))
	require.Equal(t, []catalog.Detail{relay, distinct}, collapseVendorModels([]catalog.Detail{primary, relay, distinct}))
}

func TestVendorListReasoningLevelsAndMediaFilters(t *testing.T) {
	item := func(name string) catalog.Detail {
		return catalog.Detail{Model: catalog.Summary{Model: name, Vendor: "anthropic", AvailabilityState: "live", CapabilityTags: []string{"image_input"}}}
	}
	base := item("claude-opus-5-5")
	other := item("claude-opus-5-5-preview")
	require.Equal(t, []catalog.Detail{base, other}, collapseVendorModels([]catalog.Detail{item("claude-opus-5-5-high"), base, item("claude-opus-5-5-low"), other}))
	for _, key := range []string{"image_input", "image_generation"} {
		f, _, err := filters(url.Values{"modality": {key}}, catalog.Perspective{})
		require.NoError(t, err)
		require.Equal(t, key == "image_input", f.matches(base))
	}
}
