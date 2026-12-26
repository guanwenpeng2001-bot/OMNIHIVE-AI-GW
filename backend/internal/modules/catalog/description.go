package catalog

import (
	"fmt"
	"strings"
)

// vendorDisplayNames maps catalog provider slugs to a human-readable vendor
// used in generated descriptions. Unknown providers fall back to the raw slug.
var vendorDisplayNames = map[string]string{
	"anthropic":   "Anthropic",
	"openai":      "OpenAI",
	"codex":       "OpenAI Codex",
	"google":      "Google",
	"gemini":      "Google Gemini",
	"antigravity": "Google Antigravity",
	"deepseek":    "DeepSeek",
	"zhipu":       "Zhipu",
	"glm":         "Zhipu GLM",
	"moonshot":    "Moonshot Kimi",
	"kimi":        "Moonshot Kimi",
	"minimax":     "MiniMax",
	"xai":         "xAI Grok",
	"grok":        "xAI Grok",
	"qwen":        "Alibaba Qwen",
	"mistral":     "Mistral",
	"ollama":      "Ollama",
	"cursor":      "Cursor",
	"workbuddy":   "WorkBuddy",
	"commandcode": "Command Code",
	"opencode":    "OpenCode",
	"stepfun":     "StepFun",
	"hunyuan":     "Tencent Hunyuan",
}

// curatedModelDescriptions carries hand-written, factual one-line descriptions
// for flagship families. Generated fallbacks cover everything else.
var curatedModelDescriptions = map[string]string{
	"claude-opus-5":       "Anthropic Claude Opus 5 flagship reasoning model for the hardest coding and analysis work",
	"claude-sonnet-5":     "Anthropic Claude Sonnet 5 balanced model for coding, agents and general work",
	"claude-haiku-5":      "Anthropic Claude Haiku 5 fast, low-latency model for high-volume tasks",
	"gpt-6.2-astra":       "OpenAI GPT-6.2 Astra flagship multimodal model",
	"gpt-5.5":             "OpenAI GPT-5.5 general-purpose multimodal model",
	"gemini-4-neon":       "Google Gemini 4 Neon frontier reasoning model",
	"gemini-4-carbon":     "Google Gemini 4 Carbon frontier model for complex coding",
	"gemini-4-hydrogen":   "Google Gemini 4 Hydrogen high-throughput model",
	"gemini-helium":       "Google Gemini Helium fast, high-volume model",
	"deepseek-v4-pro":     "DeepSeek V4 Pro flagship reasoning model",
	"deepseek-v4.1-flash": "DeepSeek V4.1 Flash fast reasoning model",
	"glm-5":               "Zhipu GLM-5 frontier general-purpose model",
	"kimi-k3":             "Moonshot Kimi K3 frontier reasoning model",
	"minimax-m4":          "MiniMax M4 frontier multimodal model",
	"grok-4":              "xAI Grok 4 frontier model",
}

// modelDescription resolves a one-line description: explicit catalog text first,
// then a curated entry, then a generated fallback composed from the provider
// and observed capabilities so the plaza never shows an empty description.
func modelDescription(provider, model, displayName string, f Facts) string {
	if f.Description != "" {
		return f.Description
	}
	family := modelFamily(model)
	if curated := curatedModelDescriptions[family]; curated != "" {
		return curated
	}
	return generateModelDescription(provider, model, displayName, f)
}

func modelFamily(model string) string {
	model = strings.TrimSpace(model)
	if i := strings.IndexByte(model, '/'); i >= 0 {
		model = model[i+1:]
	}
	// Drop a known tier suffix so family-level curated entries match all tiers.
	for _, suffix := range []string{"-high", "-low", "-medium", "-xhigh", "-tiered", "-thinking"} {
		if strings.HasSuffix(model, suffix) {
			return strings.TrimSuffix(model, suffix)
		}
	}
	return model
}

func generateModelDescription(provider, model, displayName string, f Facts) string {
	name := strings.TrimSpace(displayName)
	if name == "" {
		name = strings.TrimSpace(model)
		if i := strings.IndexByte(name, '/'); i >= 0 {
			name = name[i+1:]
		}
	}
	vendor := vendorDisplayNames[strings.ToLower(strings.TrimSpace(provider))]
	if vendor == "" {
		vendor = strings.TrimSpace(provider)
	}
	var caps []string
	if f.Context != nil && *f.Context > 0 {
		caps = append(caps, humanContextTokens(*f.Context))
	}
	if f.Vision != nil && *f.Vision {
		caps = append(caps, "vision")
	}
	if f.Reasoning != nil && *f.Reasoning {
		caps = append(caps, "reasoning")
	}
	if f.Tools != nil && *f.Tools {
		caps = append(caps, "tool use")
	}
	if f.Cache != nil && *f.Cache {
		caps = append(caps, "prompt caching")
	}
	if len(caps) == 0 {
		return fmt.Sprintf("%s %s model", vendor, name)
	}
	return fmt.Sprintf("%s %s model with %s", vendor, name, strings.Join(caps, ", "))
}

func humanContextTokens(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.0fM context", float64(n)/1_000_000)
	case n >= 1000:
		return fmt.Sprintf("%.0fK context", float64(n)/1000)
	default:
		return fmt.Sprintf("%d-token context", n)
	}
}
