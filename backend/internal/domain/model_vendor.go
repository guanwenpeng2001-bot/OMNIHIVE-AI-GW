package domain

import "strings"

const publicVendorFallback = "omnihive"

// PublicModelVendor is the first-party maker shown on public model list and
// detail responses. It is display only: routing, account selection and model ID
// matching keep their own platform values.
//
// Bare family names and provider-prefixed names both map to a lowercase slug.
// Relay, gateway and aggregator names never appear. Unknown names fall back to
// omnihive rather than echoing an internal platform.
func PublicModelVendor(id, platform string) string {
	if vendor, ok := publicVendorFromModelID(id); ok {
		return vendor
	}
	if vendor, ok := publicVendorFromPlatform(platform); ok {
		return vendor
	}
	return publicVendorFallback
}

func publicVendorFromPlatform(platform string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case PlatformAnthropic, "claude":
		return "anthropic", true
	case PlatformOpenAI, "chatgpt":
		return "openai", true
	case PlatformGemini, "google", "google-ai-studio":
		return "google", true
	case PlatformGrok, "xai", "x-ai":
		return "xai", true
	case PlatformKimi, "moonshot":
		return "moonshot", true
	case PlatformZhipu, "glm", "bigmodel":
		return "zhipu", true
	case PlatformDeepseek:
		return "deepseek", true
	case PlatformQianwen, "alibaba", "dashscope", "qwen":
		return "alibaba", true
	case PlatformHunyuan, "tencent", "tokenhub":
		return "tencent", true
	case PlatformQianfan, "baidu", "ernie":
		return "baidu", true
	case PlatformVolcengine, "bytedance", "doubao", "ark":
		return "bytedance", true
	case PlatformMistral:
		return "mistral", true
	case PlatformMiniMax, "minimax-ai", "hailuo":
		return "minimax", true
	default:
		return "", false
	}
}

func publicVendorFromModelID(id string) (string, bool) {
	normalized := strings.ToLower(strings.TrimSpace(id))
	normalized = strings.TrimPrefix(normalized, "models/")
	for {
		slash := strings.IndexByte(normalized, '/')
		if slash <= 0 {
			break
		}
		head := strings.TrimSpace(normalized[:slash])
		rest := strings.TrimPrefix(strings.TrimSpace(normalized[slash+1:]), "models/")
		if vendor, ok := publicVendorFromPrefix(head); ok {
			return vendor, true
		}
		if rest == "" || rest == normalized {
			break
		}
		normalized = rest
	}
	return publicVendorFromPrefix(normalized)
}

func publicVendorFromPrefix(name string) (string, bool) {
	switch {
	case hasVendorPrefix(name, "anthropic.claude-", "claude-"):
		return "anthropic", true
	case hasVendorPrefix(name, "gpt-", "chatgpt-", "codex-", "text-embedding-", "text-moderation-", "omni-moderation-", "dall-e-", "gpt-image-", "tts-", "whisper-") || hasOpenAISeriesName(name):
		return "openai", true
	case hasVendorPrefix(name, "gemini-", "gemma-", "learnlm-", "veo-", "imagen-"):
		return "google", true
	case name == "grok" || hasVendorPrefix(name, "grok-"):
		return "xai", true
	case name == "k3" || name == "k3-256k" || hasVendorPrefix(name, "kimi-", "moonshot-"):
		return "moonshot", true
	case hasVendorPrefix(name, "glm-"):
		return "zhipu", true
	case hasVendorPrefix(name, "deepseek-"):
		return "deepseek", true
	case hasQwenFamilyName(name):
		return "alibaba", true
	case hasVendorPrefix(name, "mimo-"):
		return "xiaomi", true
	case hasVendorPrefix(name, "step-", "stepfun-"):
		return "stepfun", true
	case hasVendorPrefix(name, "llama-", "llama3", "llama4"):
		return "meta", true
	case hasVendorPrefix(name, "nemotron-", "nvidia-nemotron-"):
		return "nvidia", true
	case hasVendorPrefix(name, "ling-", "ring-"):
		return "inclusionai", true
	case hasVendorPrefix(name, "hunyuan-", "hy-") || (len(name) > 2 && name[:2] == "hy" && name[2] >= '0' && name[2] <= '9'):
		return "tencent", true
	case hasVendorPrefix(name, "ernie-", "qianfan-"):
		return "baidu", true
	case hasVendorPrefix(name, "doubao-", "skylark-"):
		return "bytedance", true
	case hasVendorPrefix(name, "mistral-", "mixtral-", "codestral-", "pixtral-", "ministral-"):
		return "mistral", true
	case hasVendorPrefix(name, "minimax-", "abab5", "abab6", "abab7"):
		return "minimax", true
	default:
		return "", false
	}
}

func hasQwenFamilyName(name string) bool {
	if hasVendorPrefix(name, "qwq-", "qvq-") {
		return true
	}
	if name == "qwen" || strings.HasPrefix(name, "qwen-") || strings.HasPrefix(name, "qwen.") {
		return true
	}
	rest, ok := strings.CutPrefix(name, "qwen")
	return ok && rest != "" && rest[0] >= '0' && rest[0] <= '9'
}

func hasVendorPrefix(name string, prefixes ...string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func hasOpenAISeriesName(name string) bool {
	for _, prefix := range []string{"o1", "o3", "o4", "o5"} {
		if name == prefix || strings.HasPrefix(name, prefix+"-") {
			return true
		}
	}
	return false
}
