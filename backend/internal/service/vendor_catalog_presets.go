package service

import (
	"maps"
	"slices"
	"strings"
)

// SupplementPlatformPresets extends the administrator's candidate picker only.
// A provider listing is neither a credential discovery nor an adapter binding.
func (s *VendorCatalogSyncService) SupplementPlatformPresets(presets []PlatformModelPreset) {
	if s == nil || s.cfg == nil || !s.cfg.Gateway.VendorCatalogSyncEnabled {
		return
	}
	s.mu.Lock()
	providers, media := s.lastSnapshot, s.lastV2
	s.mu.Unlock()
	for i := range presets {
		p := &presets[i]
		profile := p.ProviderProfile
		if profile == "native" {
			profile = p.Platform
			if p.Platform == PlatformHunyuan {
				profile = "tencent-tokenhub"
			}
		}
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
		for _, source := range profiles {
			for _, id := range slices.Sorted(maps.Keys(media[source].Models)) {
				model := media[source].Models[id]
				if kind := vendorCatalogTask(model.Type); kind != "" {
					add(id, model.Name, model.Status, kind, model.Modalities)
				}
			}
			for _, id := range slices.Sorted(maps.Keys(providers[source].Models)) {
				model := providers[source].Models[id]
				add(id, model.Name, model.Status, "", model.Modalities)
			}
		}
	}
}
