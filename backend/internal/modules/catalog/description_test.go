package catalog

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestPublicProjectionExposesConnectedFlagAndModelMetadata(t *testing.T) {
	now := time.Now().UTC()
	limit := func(v int64) *int64 { return &v }
	origin := Provenance{SourceKind: PlatformPreset, Provider: "openai", Profile: "openai-default",
		MatchRule: "exact_public_name", Trust: "reviewed", Scope: "public"}
	evidence := Observation("approved_registry", "stable", now.Add(-time.Hour), time.Time{}, now)
	input := Input{
		Registry: []RegistryModel{
			{
				Provider: "openai", Model: "catalog-model", DisplayName: "Catalog Model",
				Facts: ModelFacts{
					Facts: Facts{
						Description: "Reviewed catalog description.",
						Context:     limit(128000), ContextKind: "total", Output: limit(16384),
						Modalities: []string{"text", "image", "audio", "video"},
					},
					Evidence: evidence, Origin: origin,
				},
			},
			{
				Provider: "openai", Model: "live-model", DisplayName: "Live Model",
				Facts: ModelFacts{
					Facts: Facts{
						Description: "Live model description.",
						Context:     limit(256000), ContextKind: "input", Output: limit(32000),
						Modalities: []string{"text"},
					},
					Evidence: evidence, Origin: origin,
				},
			},
		},
		Models: []Candidate{
			{Provider: "openai", Model: "catalog-model", Offers: []Offer{{Access: true, CatalogOnly: true}}},
			{Provider: "openai", Model: "live-model", Offers: []Offer{{Access: true, Eligible: true, Published: true}}},
			{Provider: "openai", Model: "inventory-model", Offers: []Offer{{Access: true, CatalogOnly: true}}},
		},
	}
	snapshot := Project(Perspective{Workspace: 1}, input, Window{}, now)
	require.Len(t, snapshot.Details, 3)

	byModel := make(map[string]Detail, len(snapshot.Details))
	for _, detail := range snapshot.Details {
		byModel[detail.Model.Model] = detail
	}

	catalogOnly := byModel["catalog-model"].Model
	require.NotNil(t, catalogOnly.Connected)
	require.False(t, *catalogOnly.Connected)
	require.Equal(t, "catalog_only", catalogOnly.AvailabilityState)
	require.Equal(t, "openai", catalogOnly.Provider)
	require.Equal(t, "Reviewed catalog description.", catalogOnly.Description)
	require.NotNil(t, catalogOnly.Context)
	require.Equal(t, int64(128000), *catalogOnly.Context)
	require.Equal(t, "total", catalogOnly.ContextKind)
	require.NotNil(t, catalogOnly.MaxOutputTokens)
	require.Equal(t, int64(16384), *catalogOnly.MaxOutputTokens)
	require.Equal(t, []string{"audio", "image", "text", "video"}, catalogOnly.Modalities)

	live := byModel["live-model"].Model
	require.NotNil(t, live.Connected)
	require.True(t, *live.Connected)
	require.Equal(t, "live", live.AvailabilityState)
	require.Equal(t, "Live model description.", live.Description)
	require.Equal(t, "input", live.ContextKind)
	require.NotNil(t, live.MaxOutputTokens)
	require.Equal(t, int64(32000), *live.MaxOutputTokens)

	inventory := byModel["inventory-model"].Model
	require.NotNil(t, inventory.Connected)
	require.False(t, *inventory.Connected)
	require.Equal(t, "catalog_only", inventory.AvailabilityState)
	// Generated fallback description, not empty.
	require.NotEmpty(t, inventory.Description)
	require.Nil(t, inventory.Context)
	require.Empty(t, inventory.ContextKind)
	require.Nil(t, inventory.MaxOutputTokens)
}

func TestSummaryJSONExposesConnectedFalseAndOmitsUnknownMetadata(t *testing.T) {
	now := time.Now().UTC()
	input := Input{Models: []Candidate{
		{Provider: "openai", Model: "catalog-model", Offers: []Offer{{Access: true, CatalogOnly: true}}},
	}}
	detail := Project(Perspective{Workspace: 1}, input, Window{}, now).Details[0]

	body, err := json.Marshal(detail.Model)
	require.NoError(t, err)
	var raw map[string]any
	require.NoError(t, json.Unmarshal(body, &raw))
	require.Equal(t, false, raw["connected"])
	require.Equal(t, "catalog_only", raw["availability_state"])
	// A description is always present now (generated fallback), never empty.
	desc, ok := raw["description"].(string)
	require.True(t, ok)
	require.NotEmpty(t, desc)
	require.NotContains(t, raw, "context_kind")
	require.NotContains(t, raw, "max_output_tokens")
}
