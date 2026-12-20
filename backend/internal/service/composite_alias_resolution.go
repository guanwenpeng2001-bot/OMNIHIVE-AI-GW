package service

import (
	"context"
	"strings"
)

// Official API short names and channel coding-plan aliases that map to the same
// canonical model. DeepSeek API documents `deepseek-flash` as DeepSeek-V4.1-Flash-1214;
// Kimi Code Plan documents `k3` / `k3.1-pro` for `kimi-k3` / `kimi-k3.1-pro`.
var compositeKnownModelFamilies = map[string]string{
	"deepseek-flash":     "deepseek-v4.1-flash",
	"k3":                 "kimi-k3",
	"k3.1-pro":           "kimi-k3.1-pro",
	"kimi-k3-1":          "kimi-k3.1-pro",
	"k3.1-pro-highspeed": "kimi-k3.1-pro-highspeed",
	"glm-5p3":            "glm-5.3",
	"glm-5p3-flash":      "glm-5.3-flash",
	"hy4std":             "hy4",
	"hy4flash":           "hy4-flash",
}

var compositePublisherPrefixes = map[string]string{
	"deepseek":          "deepseek-",
	"qwen":              "qwen",
	"alibaba":           "qwen",
	"moonshotai":        "kimi-",
	"moonshot":          "kimi-",
	"kimi":              "kimi-",
	"zai-org":           "glm-",
	"z-ai":              "glm-",
	"zhipu":             "glm-",
	"minimaxai":         "minimax-",
	"minimax":           "minimax-",
	"anthropic":         "claude-",
	"openai":            "gpt-",
	"google":            "gemini-",
	"x-ai":              "grok-",
	"xai":               "grok-",
	"tencent":           "hy",
	"xiaomi":            "mimo-",
	"stepfun":           "step-",
	"stepfun-ai":        "step-",
	"bytedance":         "doubao-",
	"bytedance-seed":    "seed-",
	"nvidia":            "nemotron-",
	"inclusionai":       "ling-",
	"antdigital":        "ling-",
	"bailing":           "ling-",
	"meituan":           "longcat-",
	"amazon":            "nova-",
	"baidu":             "ernie-",
	"meta-llama":        "llama-",
	"meta":              "muse-",
	"mistralai":         "mistral-",
	"mistral":           "mistral-",
	"cohere":            "command-",
	"perplexity":        "sonar",
	"upstage":           "solar-",
	"inception":         "mercury",
	"liquid":            "lfm-",
	"sakana":            "fugu-",
	"black-forest-labs": "flux",
	"klingai":           "kling-",
	"elevenlabs":        "eleven",
	"recraft":           "recraft-",
	"assemblyai":        "assemblyai-",
	"baai":              "bge-",
}

// Only remove a known publisher prefix when the model name independently
// identifies the same family. Keep versions, dates, speed and price suffixes.
func compositeFamilyKey(model string) string {
	name := strings.ToLower(strings.TrimSpace(model))
	if canonical, ok := compositeKnownModelFamilies[name]; ok {
		return canonical
	}
	if publisher, id, qualified := strings.Cut(name, "/"); qualified && !strings.Contains(id, "/") {
		family := compositePublisherPrefixes[publisher]
		if family != "" && (id == family || (strings.HasPrefix(id, family) && len(id) > len(family))) {
			name = id
		}
	}
	if canonical, ok := compositeKnownModelFamilies[name]; ok {
		return canonical
	}
	if strings.HasPrefix(name, "claude-") {
		name = strings.ReplaceAll(name, ".", "-")
	}
	return name
}

// An explicit alias is not a wildcard. Only the selected public spelling may
// carry publisher/case variants, never a private account mapping or bare suffix.
func compositeAliasMatches(route CompositeModelRoute, model string) bool {
	if len(route.Aliases) == 0 || route.MatchType != CompositeRouteMatchExact {
		return false
	}
	for _, alias := range route.Aliases {
		if strings.EqualFold(alias, model) && compositeFamilyKey(alias) == compositeFamilyKey(route.PublicModel) {
			return true
		}
	}
	return false
}

type aliasRequestKey struct{}
type aliasRequest struct{ canonical, requested string }

// Carry the client's spelling separately from the canonical scheduling key.
func aliasRequestFromContext(ctx context.Context) (aliasRequest, bool) {
	if ctx == nil {
		return aliasRequest{}, false
	}
	req, ok := ctx.Value(aliasRequestKey{}).(aliasRequest)
	return req, ok
}

// Price an alias route by the actual serving target. Prefer an observed
// upstream model over the first target stored at ingress after failover.
func servedAliasModel(ctx context.Context, account *Account, upstream string) string {
	req, ok := aliasRequestFromContext(ctx)
	if !ok || account == nil {
		return ""
	}
	if model := strings.TrimSpace(upstream); model != "" {
		return model
	}
	if target, ok := ActiveCompositeTargetFromContext(ctx); ok && target.TargetPlatform == account.Platform {
		return compositeTargetUpstreamModel(target, req.canonical)
	}
	return ""
}

// WithCompositeUsageContext copies only routing facts into the independent
// usage worker context. Do not retain client cancellation or auth material.
func WithCompositeUsageContext(base, parent context.Context) context.Context {
	req, ok := aliasRequestFromContext(parent)
	if !ok {
		return base
	}
	base = context.WithValue(base, aliasRequestKey{}, req)
	if target, ok := ActiveCompositeTargetFromContext(parent); ok {
		base = WithResolvedTargetPlatform(base, target.TargetPlatform)
		base = WithCompositeSelectedTarget(base, &target)
	}
	return base
}
