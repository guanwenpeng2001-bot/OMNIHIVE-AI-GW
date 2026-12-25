package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestCatalogFactsIncludePresetDescription(t *testing.T) {
	now := time.Now().UTC()
	snapshot := &ModelRegistrySnapshot{presets: []PlatformModelPreset{{
		Platform: PlatformOpenAI, ProviderProfile: "openai-default", CheckedAt: now.Format(time.RFC3339Nano),
		Models: []PlatformPresetModel{{
			ID: "described-model", DisplayName: "Described", Description: "  Reviewed preset description.  ",
			TaskType: "chat", Lifecycle: "active", Methods: []string{"chat_completions"},
		}, {
			ID: "silent-model", DisplayName: "Silent", TaskType: "chat", Lifecycle: "active",
			Methods: []string{"chat_completions"},
		}},
	}}}
	facts := snapshot.CatalogFacts(now)
	require.Len(t, facts, 2)
	byModel := make(map[string]string, len(facts))
	for _, fact := range facts {
		byModel[fact.Model] = fact.Facts.Description
	}
	require.Equal(t, "Reviewed preset description.", byModel["described-model"])
	require.Empty(t, byModel["silent-model"])
}

func TestBindingCatalogFactsExposeAuthoritativeDescription(t *testing.T) {
	now := time.Now().UTC()
	metadata := UpstreamModelMetadata{
		ID: "described-model", ProviderProfile: "openai-default", Description: "  Upstream description.  ",
		ContextWindow: 128000, ContextLimitKind: "total", MaxOutputTokens: 16384,
	}
	stampCapabilityEvidence(&metadata, "upstream", "body-hash", "openai-default", "described-model", "native_id", "verified")
	binding := PlazaCatalogBinding{Metadata: metadata, EvidenceObservedAt: now.Format(time.RFC3339Nano)}

	facts := binding.CatalogModelFacts(now.Add(time.Minute), now)
	require.Len(t, facts, 1)
	require.Equal(t, "Upstream description.", facts[0].Description)
	require.Equal(t, int64(128000), *facts[0].Context)
	require.Equal(t, int64(16384), *facts[0].Output)

	withOrigins := binding.CatalogFieldFacts(now.Add(time.Minute), now)
	require.Len(t, withOrigins, 1)
	require.Equal(t, "Upstream description.", withOrigins[0].Description)
	require.Contains(t, withOrigins[0].FieldOrigins, "description")
}
