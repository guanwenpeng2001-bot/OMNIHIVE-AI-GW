package service

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/domain"
)

// SupplementPlatformPresets extends the administrator's candidate picker only.
// A provider listing is neither a credential discovery nor an adapter binding.
func (s *VendorCatalogSyncService) SupplementPlatformPresets(presets []PlatformModelPreset) []PlatformModelPreset {
	if s == nil || s.cfg == nil || !s.cfg.Gateway.VendorCatalogSyncEnabled {
		return presets
	}
	s.mu.Lock()
	providers, media, updated := s.lastSnapshot, s.lastV2, s.lastFetchedAt
	s.mu.Unlock()
	seenProfiles := make(map[string]bool)
	for _, p := range presets {
		seenProfiles[p.Platform+"/"+p.ProviderProfile] = true
	}
	// Compatible platforms do not all have a compiled preset. Use only known
	// profile mappings; never infer a provider from a user-entered hostname.
	for _, provider := range domain.CompatibleProviders() {
		for _, mode := range provider.Modes {
			profile := mode.CapabilityProfile
			if seenProfiles[provider.ID+"/"+profile] {
				continue
			}
			source := vendorPresetSource(provider.ID, profile)
			if len(providers[source].Models)+len(media[source].Models) == 0 {
				continue
			}
			seenProfiles[provider.ID+"/"+profile] = true
			presets = append(presets, PlatformModelPreset{Platform: provider.ID, ProviderProfile: profile,
				Revision: updated.UTC().Format(time.RFC3339), CheckedAt: updated.UTC().Format(time.RFC3339),
				CoverageStatus: "partial", SourceRefs: []string{"https://models.dev/api.json"}, Models: []PlatformPresetModel{}})
		}
	}
	// This channel can have a live public catalog without a bundled preset.
	// Publish candidates only; account selections and tariffs remain separate.
	if !seenProfiles[PlatformOpenRouter+"/"+PlatformOpenRouter] && len(providers[PlatformOpenRouter].Models)+len(media[PlatformOpenRouter].Models) > 0 {
		presets = append(presets, PlatformModelPreset{Platform: PlatformOpenRouter, ProviderProfile: PlatformOpenRouter,
			Revision: updated.UTC().Format(time.RFC3339), CheckedAt: updated.UTC().Format(time.RFC3339), CoverageStatus: "partial",
			SourceRefs: []string{"https://models.dev/api.json"}, Models: []PlatformPresetModel{}})
	}
	for i := range presets {
		p := &presets[i]
		profile := vendorPresetSource(p.Platform, p.ProviderProfile)
		profiles := []string{profile}
		if p.Platform == PlatformKimi && profile == "kimi-for-coding" {
			profiles = []string{"kimi-code-plan-global", "kimi-code-plan-cn"}
		}
		seen := make(map[string]bool, len(p.Models))
		for _, model := range p.Models {
			seen[strings.ToLower(model.ID)] = true
		}
		add := func(id, name, status, kind string, modes modelsDevModalities) {
			key := strings.ToLower(id)
			if seen[key] || len(id) > 200 || strings.EqualFold(status, "deprecated") || shouldSkipAccountRelayModel(id) {
				return
			}
			seen[key] = true
			if name == "" {
				name = id
			}
			p.Models = append(p.Models, PlatformPresetModel{ID: id, DisplayName: name, TaskType: kind,
				InputModalities: slices.Clone(modes.Input), OutputModalities: slices.Clone(modes.Output),
				Methods: []string{}, FieldSources: map[string]string{"display_name": "models.dev"}})
		}
		mediaProfiles := slices.Clone(profiles)
		switch p.Platform {
		case PlatformGrok:
			mediaProfiles = append(mediaProfiles, "xai")
		case PlatformOpenAI:
			mediaProfiles = append(mediaProfiles, "openai")
		case PlatformGemini:
			mediaProfiles = append(mediaProfiles, "google")
		}
		for _, source := range mediaProfiles {
			for _, id := range slices.Sorted(maps.Keys(media[source].Models)) {
				model := media[source].Models[id]
				if kind := vendorCatalogTask(model.Type); kind != "" {
					add(id, model.Name, model.Status, kind, model.Modalities)
				}
			}
		}
		for _, source := range profiles {
			for _, id := range slices.Sorted(maps.Keys(providers[source].Models)) {
				model := providers[source].Models[id]
				add(id, model.Name, model.Status, "", model.Modalities)
			}
		}
	}
	return presets
}

func vendorPresetSource(platform, profile string) string {
	if profile == "native" && platform == PlatformHunyuan {
		return "tencent-tokenhub"
	}
	if profile == "native" || profile == platform+"_payg" {
		return platform
	}
	return profile
}
