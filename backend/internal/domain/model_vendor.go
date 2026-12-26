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

// Official API short names and channel coding-plan aliases that map to the same
// canonical model. DeepSeek API documents `deepseek-flash` as DeepSeek-V4.1-Flash-1214;
// Kimi Code Plan documents `k3` / `k3.1-pro` for `kimi-k3` / `kimi-k3.1-pro`.
var publicModelAliases = map[string]string{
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

// CanonicalPublicAlias recognizes reviewed alternative names, not context,
// price, release or speed variants. Both catalog cards and routing use it.
func CanonicalPublicAlias(name string) (string, bool) {
	canonical, ok := publicModelAliases[strings.ToLower(strings.TrimSpace(name))]
	return canonical, ok
}

// PublicVendorModelKey identifies equivalent display names within one vendor.
// Keep unrelated namespaces and service variants distinct.
func PublicVendorModelKey(id, vendor string) string {
	name := strings.ToLower(strings.TrimSpace(id))
	name = strings.TrimPrefix(name, "models/")
	if publisher, bare, ok := strings.Cut(name, "/"); ok && !strings.Contains(bare, "/") {
		if maker, known := publicVendorFromPublisher(publisher); known && maker == vendor {
			name = bare
		}
	}
	if canonical, known := CanonicalPublicAlias(name); known && PublicModelVendor(canonical, "") == vendor {
		return canonical
	}
	if vendor == "anthropic" && strings.HasPrefix(name, "claude-") {
		return strings.ReplaceAll(name, ".", "-")
	}
	return name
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
	case PlatformKimi, "moonshot", "moonshotai":
		return "moonshot", true
	case PlatformZhipu, "glm", "bigmodel", "zhipuai", "zai", "z-ai":
		return "zhipu", true
	case PlatformDeepseek:
		return "deepseek", true
	case PlatformQianwen, "alibaba", "dashscope", "qwen", "qwencloud", "qwencloud_maas_token", "qwencloud_token":
		return "alibaba", true
	case PlatformHunyuan, "tencent", "tokenhub":
		return "tencent", true
	case PlatformQianfan, "baidu", "ernie":
		return "baidu", true
	case PlatformVolcengine, "bytedance", "doubao", "ark", "byteplus":
		return "bytedance", true
	case PlatformMistral, "mistralai":
		return "mistral", true
	case PlatformMiniMax, "minimax-ai", "minimaxai", "hailuo":
		return "minimax", true
	case "xiaomi", "mimo", "mimo_token_cn", "mimo_token_sg", "mimo_token_eu":
		return "xiaomi", true
	case "stepfun", "stepfun_api", "stepfun_api_intl", "stepfun_plan", "stepfun_plan_intl":
		return "stepfun", true
	case "nvidia":
		return "nvidia", true
	case "ant", "bailing", "inclusionai":
		return "ant", true
	case "meituan", "longcat":
		return "meituan", true
	case "amazon", "meta", "cohere", "perplexity", "upstage", "inception", "arcee", "liquid", "sakana":
		return strings.ToLower(strings.TrimSpace(platform)), true
	default:
		return "", false
	}
}

func publicVendorFromPublisher(publisher string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(publisher)) {
	case "anthropic":
		return "anthropic", true
	case "openai":
		return "openai", true
	case "google":
		return "google", true
	case "x-ai", "xai":
		return "xai", true
	case "deepseek":
		return "deepseek", true
	case "moonshot", "moonshotai", "kimi":
		return "moonshot", true
	case "zhipu", "zhipuai", "zai", "z-ai", "zai-org", "bigmodel":
		return "zhipu", true
	case "alibaba", "qwen", "dashscope":
		return "alibaba", true
	case "minimax", "minimaxai", "minimax-ai":
		return "minimax", true
	case "mistral", "mistralai":
		return "mistral", true
	case "tencent", "hunyuan":
		return "tencent", true
	case "bytedance", "bytedance-seed", "volcengine", "byteplus":
		return "bytedance", true
	case "xiaomi", "mimo":
		return "xiaomi", true
	case "stepfun", "stepfun-ai":
		return "stepfun", true
	case "nvidia":
		return "nvidia", true
	case "ant", "antdigital", "bailing", "inclusionai":
		return "ant", true
	case "meituan", "longcat":
		return "meituan", true
	case "amazon":
		return "amazon", true
	case "baidu":
		return "baidu", true
	case "meta", "meta-llama":
		return "meta", true
	case "cohere":
		return "cohere", true
	case "perplexity":
		return "perplexity", true
	case "upstage":
		return "upstage", true
	case "inception":
		return "inception", true
	case "arcee", "arcee-ai":
		return "arcee", true
	case "liquid":
		return "liquid", true
	case "sakana":
		return "sakana", true
	case "ibm-granite":
		return "ibm", true
	case "nousresearch":
		return "nous-research", true
	case "rekaai":
		return "reka", true
	case "thinkingmachines":
		return "thinking-machines", true
	case "baseten", "canopylabs", "celeris", "cloudflare", "cognitivecomputations", "gryphe", "hexgrad", "intfloat", "jaredpalmer", "krea", "langchain", "levanto", "mongodb", "moondream", "nace-ai", "ornith", "parallel", "recursive", "respan", "sao10k", "sentence-transformers", "sesame", "sourceful", "speechify", "subquadratic", "tbc", "thedrummer", "thenlper", "tngtech", "togethercomputer", "typesafe":
		return strings.ToLower(strings.TrimSpace(publisher)), true
	case "aion-labs", "assemblyai", "baai", "black-forest-labs", "deepgram", "elevenlabs", "elorian", "fireworks", "fish-audio", "heygen", "inference-net", "juice", "klingai", "kt", "microsoft", "morph", "motif-technologies", "nex-agi", "particle-ai", "perceptron", "prime-intellect", "prism-ml", "radixark", "recraft", "reflection", "relace", "ricursiveai", "runway", "scaledown", "writer":
		return strings.ToLower(strings.TrimSpace(publisher)), true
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
		if vendor, ok := publicVendorFromPublisher(head); ok {
			return vendor, true
		}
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
	case hasVendorPrefix(name, "flint-v", "flint-40b"):
		return "recursive", true
	case hasVendorPrefix(name, "subq-savant-"):
		return "subquadratic", true
	case hasVendorPrefix(name, "ornith-"):
		return "ornith", true
	case hasVendorPrefix(name, "deepseek-"):
		return "deepseek", true
	case hasVendorPrefix(name, "nemotron-", "nvidia-nemotron-", "magpie-tts-") || strings.Contains(name, "-nemotron-"):
		return "nvidia", true
	case hasVendorPrefix(name, "anthropic.claude-", "claude-"):
		return "anthropic", true
	case hasVendorPrefix(name, "text-embedding-v"):
		return "alibaba", true
	case hasVendorPrefix(name, "gpt-", "chatgpt-", "codex-", "text-embedding-", "text-moderation-", "omni-moderation-", "dall-e-", "gpt-image-", "sora-", "tts-", "whisper-") || hasOpenAISeriesName(name):
		return "openai", true
	case hasVendorPrefix(name, "gemini-", "gemma-", "learnlm-", "veo-", "imagen-", "deep-research-"):
		return "google", true
	case name == "grok" || hasVendorPrefix(name, "grok-"):
		return "xai", true
	case name == "k3" || name == "k3-256k" || hasVendorPrefix(name, "k3.", "kimi-", "moonshot-"):
		return "moonshot", true
	case name == "embedding-2" || name == "embedding-3" || hasVendorPrefix(name, "glm-", "zai-glm-", "cogview-", "cogvideox-"):
		return "zhipu", true
	case hasQwenFamilyName(name) || hasVendorPrefix(name, "wanx", "wan2.", "wan3.", "happywan", "happyhorse-", "z-image", "tongyi-"):
		return "alibaba", true
	case hasVendorPrefix(name, "mimo-"):
		return "xiaomi", true
	case hasVendorPrefix(name, "step-", "stepfun-", "stepaudio-"):
		return "stepfun", true
	case hasVendorPrefix(name, "llama-", "llama3", "llama4", "muse-"):
		return "meta", true
	case hasVendorPrefix(name, "ling-", "ring-", "bailing-", "ming-"):
		return "ant", true
	case hasVendorPrefix(name, "longcat-"):
		return "meituan", true
	case name == "tc-code" || hasVendorPrefix(name, "hunyuan-", "hy-", "tc-code-", "kinfra-") || (len(name) > 2 && name[:2] == "hy" && name[2] >= '0' && name[2] <= '9'):
		return "tencent", true
	case hasVendorPrefix(name, "ernie-", "qianfan-"):
		return "baidu", true
	case hasVendorPrefix(name, "doubao-", "skylark-", "seed-", "dola-seed-", "seedance-", "seedream-", "dreamina-", "coze-", "ui-tars-"):
		return "bytedance", true
	case hasVendorPrefix(name, "mistral-", "mixtral-", "codestral-", "pixtral-", "ministral-", "voxtral-", "devstral-", "magistral-", "open-mistral-", "open-mixtral-"):
		return "mistral", true
	case name == "image-01" || hasVendorPrefix(name, "minimax-", "abab5", "abab6", "abab7", "hailuo-", "image-01-", "speech-02-", "speech-2."):
		return "minimax", true
	case hasVendorPrefix(name, "nova-", "titan-", "ergo-", "amazon.nova-", "amazon.titan-"):
		return "amazon", true
	case hasVendorPrefix(name, "command-", "c4ai-aya-", "tiny-aya-", "aya-", "north-", "cohere-transcribe-", "embed-v4", "embed-v5", "embed-english-", "embed-multilingual-"):
		return "cohere", true
	case name == "sonar" || name == "r1-1776" || hasVendorPrefix(name, "sonar-", "r1-1776-", "pplx-embed-"):
		return "perplexity", true
	case hasVendorPrefix(name, "flux-", "flux.", "flux_"):
		return "black-forest-labs", true
	case hasVendorPrefix(name, "kling-"):
		return "klingai", true
	case hasVendorPrefix(name, "eleven_", "eleven-"):
		return "elevenlabs", true
	case hasVendorPrefix(name, "recraft-"):
		return "recraft", true
	case hasVendorPrefix(name, "assemblyai-"):
		return "assemblyai", true
	case hasVendorPrefix(name, "bge-"):
		return "baai", true
	case hasVendorPrefix(name, "morph-"):
		return "morph", true
	case hasVendorPrefix(name, "solar-"):
		return "upstage", true
	case name == "mercury" || hasVendorPrefix(name, "mercury-"):
		return "inception", true
	case hasVendorPrefix(name, "arcee-", "trinity-", "virtuoso-"):
		return "arcee", true
	case hasVendorPrefix(name, "lfm-", "lfm2", "lfm3"):
		return "liquid", true
	case hasVendorPrefix(name, "sakana-", "fugu-"):
		return "sakana", true
	case hasVendorPrefix(name, "granite-"):
		return "ibm", true
	case hasVendorPrefix(name, "hermes-"):
		return "nous-research", true
	case hasVendorPrefix(name, "reka-"):
		return "reka", true
	case name == "inkling" || hasVendorPrefix(name, "inkling-"):
		return "thinking-machines", true
	case hasVendorPrefix(name, "palmyra-"):
		return "writer", true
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
