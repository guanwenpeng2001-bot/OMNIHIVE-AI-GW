package service

import (
	"testing"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/config"
	"github.com/stretchr/testify/require"
)

func TestVendorCatalogPlatformCandidatesAreSeparateFromAccountEvidence(t *testing.T) {
	cfg := &config.Config{}
	catalog := &VendorCatalogSyncService{
		cfg: cfg,
		lastSnapshot: map[string]vendorModelsDevProvider{
			"kimi-code-plan-cn": {Models: map[string]vendorModelsDevModel{"k3.1-pro": {}}},
			"moonshotai":        {Models: map[string]vendorModelsDevModel{"kimi-k3": {}}},
		},
		lastV2: map[string]vendorModelsDevV2Provider{
			"openai": {Models: map[string]vendorModelsDevV2Model{
				"image-old":  {Type: "image", Status: "deprecated"},
				"speech-new": {Type: "speech"},
				"video-new":  {Type: "video"},
			}},
		},
	}
	presets := []PlatformModelPreset{
		{Platform: PlatformOpenAI, ProviderProfile: "openai"},
		{Platform: PlatformKimi, ProviderProfile: "kimi-for-coding"},
		{Platform: PlatformKimi, ProviderProfile: "moonshotai"},
	}
	presets = catalog.SupplementPlatformPresets(presets)
	require.Empty(t, presets[0].Models)
	cfg.Gateway.VendorCatalogSyncEnabled = true
	presets = catalog.SupplementPlatformPresets(presets)
	presets = catalog.SupplementPlatformPresets(presets)
	require.Len(t, presets[0].Models, 2)
	require.Equal(t, "speech", presets[0].Models[0].TaskType)
	require.Empty(t, presets[0].Models[0].Methods)
	require.Equal(t, "video", presets[0].Models[1].TaskType)
	require.Len(t, presets[1].Models, 1)
	require.Equal(t, "k3.1-pro", presets[1].Models[0].ID)
	require.Len(t, presets[2].Models, 1)
	require.Equal(t, "kimi-k3", presets[2].Models[0].ID)
}

func TestPlatformPresetsAddOpenRouterWithoutEmbeddedProfile(t *testing.T) {
	cfg := &config.Config{}
	cfg.Gateway.VendorCatalogSyncEnabled = true
	s := &VendorCatalogSyncService{cfg: cfg, lastSnapshot: map[string]vendorModelsDevProvider{PlatformOpenRouter: {Models: map[string]vendorModelsDevModel{"google/gemini-example": {}}}}, lastV2: map[string]vendorModelsDevV2Provider{PlatformOpenRouter: {Models: map[string]vendorModelsDevV2Model{"vendor/video": {Type: "video"}}}}}
	presets := s.SupplementPlatformPresets(nil)
	presets = s.SupplementPlatformPresets(presets)
	require.Len(t, presets, 1)
	require.Equal(t, PlatformOpenRouter, presets[0].Platform)
	require.Len(t, presets[0].Models, 2)
	require.Equal(t, "video", presets[0].Models[0].TaskType)
	require.Empty(t, presets[0].Models[0].Methods)
}
