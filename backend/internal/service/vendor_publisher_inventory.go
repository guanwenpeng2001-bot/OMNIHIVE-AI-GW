package service

import (
	"slices"
	"strings"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/domain"
)

// A provider-wide public catalog may describe models outside the account's
// selection. Only the separate scoped indexes can turn them into live targets.
func publisherInventory(accounts []Account, spec VendorCatalogSpec) map[string]map[string]vendorOfficialModel {
	publishers := map[string]string{}
	for _, v := range spec.Vendors {
		for _, publisher := range v.OpenRouterPublishers {
			publishers[publisher] = v.Slug
		}
	}
	out := map[string]map[string]vendorOfficialModel{}
	for i := range accounts {
		a := &accounts[i]
		if a.Platform != PlatformOpenRouter || a.IsShadow() || a.ModelSelectionDeniesAll() {
			continue
		}
		catalog := a.GetUpstreamModelCatalog()
		if catalog == nil || !catalog.Complete || catalog.SourceKind != "live" || !modelCatalogIdentityMatches(a, nil, catalog) {
			continue
		}
		metadata := a.GetUpstreamModelMetadataSnapshot()
		if metadata == nil {
			continue
		}
		for _, raw := range catalog.DiscoveredModels {
			m, ok := metadata.Models[raw]
			if !ok || shouldSkipAccountRelayModel(raw) || len(raw) > 200 {
				continue
			}
			name := strings.ToLower(raw)
			if m.Free != nil && *m.Free {
				name = strings.TrimSuffix(name, ":free")
			}
			pub, bare, ok := strings.Cut(name, "/")
			slug := publishers[pub]
			if !ok || slug == "" || slug == "deepseek" || bare == "" || strings.ContainsAny(bare, "/:") || domain.PublicModelVendor(name, "") != slug {
				continue
			}
			if domain.PublicModelVendor(bare, "") == slug {
				name = bare
			}
			key := canonicalCatalogDedupKey(name, slug, spec.RelayEquivalences)
			if out[slug] == nil {
				out[slug] = map[string]vendorOfficialModel{}
			}
			task := publisherModelTask(pub, bare, m.OutputModalities)
			prev, exists := out[slug][key]
			if exists && (prev.task != "" && (task == "" || prev.task < task) || prev.task == task && prev.canonical <= name) {
				continue
			}
			out[slug][key] = vendorOfficialModel{canonical: name, familyKey: compositeFamilyKey(name), dedupKey: key, task: task, inventoryOnly: task != ""}
		}
	}
	return out
}

func publisherModelTask(publisher, bare string, outputs []string) string {
	if publisher == "fish-audio" {
		if strings.HasPrefix(bare, "transcribe-") {
			return "transcription"
		}
		return "speech"
	}
	for _, task := range []string{"embedding", "rerank", "speech", "transcription", "image", "video", "decision"} {
		if slices.Contains(outputs, task) || slices.Contains(outputs, task+"s") {
			return task
		}
	}
	return ""
}

func appendPublisherInventory(models []vendorOfficialModel, extra map[string]vendorOfficialModel) []vendorOfficialModel {
	for _, model := range models {
		delete(extra, model.dedupKey)
	}
	for _, model := range extra {
		models = append(models, model)
	}
	return models
}
