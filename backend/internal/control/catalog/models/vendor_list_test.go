package models

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/modules/catalog"
)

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
