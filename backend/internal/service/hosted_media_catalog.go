package service

import (
	"slices"
	"strings"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/xai"
)

// OAuth chat listings do not enumerate dedicated generation APIs. Keep these
// adapter candidates separate from the IDs observed on the live list.
func hostedMediaCandidates(a *Account) []string {
	if a == nil || a.IsShadow() {
		return nil
	}
	switch {
	case a.IsGrokOAuth():
		eligible, reason := a.GrokMediaGenerationEligibility()
		if !eligible || (reason != "eligible" && reason != "override_enabled") {
			return nil
		}
		return []string{xai.DefaultImagineImageFastModel, xai.DefaultImagineImageQualityModel, xai.DefaultImagineImage20Model,
			xai.DefaultImagineVideoModel, xai.DefaultImagineVideo15Model, xai.DefaultImagineVideo15LiteModel}
	case a.IsOpenAIOAuth() && a.SupportsOpenAIImageCapability(OpenAIImagesCapabilityNative):
		return []string{"gpt-image-1.5", "gpt-image-2", "gpt-image-2.5-flare", "gpt-image-2.5-sunburst"}
	}
	return nil
}

func generationTask(id string) string {
	name := strings.ToLower(strings.TrimSpace(id))
	switch {
	case strings.HasPrefix(name, "grok-imagine-video"), strings.HasPrefix(name, "sora-"), strings.HasPrefix(name, "veo-"):
		return "video"
	case strings.HasPrefix(name, "grok-imagine-image"), IsGPTImageGenerationModel(name), strings.HasPrefix(name, "imagen-"), strings.HasPrefix(name, "dall-e-"):
		return "image"
	}
	return ""
}

func addHostedMediaCandidates(a *Account, c *UpstreamModelCatalog) {
	if c.CatalogSource != "live" || len(c.DiscoveredModels) == 0 {
		return
	}
	for _, id := range hostedMediaCandidates(a) {
		if slices.Contains(c.DiscoveredModels, id) {
			continue
		}
		task := generationTask(id)
		if task == "" || !platformActionAdapterBound(a, task+".generate") {
			continue
		}
		if c.Metadata == nil {
			c.Metadata = map[string]UpstreamModelMetadata{}
		}
		c.CandidateModels = append(c.CandidateModels, id)
		c.Metadata[id] = UpstreamModelMetadata{ID: id, DisplayName: id, Category: task, TaskType: task + "_generation", InputModalities: []string{"text"}, OutputModalities: []string{task}}
	}
	c.CandidateModels = dedupeAndSortModelIDs(c.CandidateModels)
}

// A model supplied by the hosted adapter must still have an explicit account
// selection or live provider evidence. Enforce the media permission on every read.
func selectedHostedMedia(a *Account, id string) bool {
	if !slices.Contains(hostedMediaCandidates(a), id) || !slices.Contains(configuredConcreteModelIDs(a), id) {
		return false
	}
	return platformActionAdapterBound(a, generationTask(id)+".generate")
}
