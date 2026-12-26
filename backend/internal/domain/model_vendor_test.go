package domain

import "testing"

func TestPublicModelVendorFirstPartySlugs(t *testing.T) {
	t.Parallel()

	cases := []struct {
		id, platform, want string
	}{
		{"deepseek-v4-pro", PlatformDeepseek, "deepseek"},
		{"deepseek/deepseek-chat", PlatformOpenRouter, "deepseek"},
		{"kimi-k2", PlatformKimi, "moonshot"},
		{"moonshot-v1-8k", "", "moonshot"},
		{"moonshot/kimi-k2", PlatformOpenRouter, "moonshot"},
		{"glm-4.6", PlatformZhipu, "zhipu"},
		{"zhipu/glm-4.6", PlatformKilo, "zhipu"},
		{"bigmodel/glm-4-plus", "", "zhipu"},
		{"qwen-max", PlatformQianwen, "alibaba"},
		{"qwen3-coder", "", "alibaba"},
		{"qwen2.5-72b", "", "alibaba"},
		{"dashscope/qwen-plus", PlatformOpenRouter, "alibaba"},
		{"qwq-32b", "", "alibaba"},
		{"claude-opus-4-8", PlatformAnthropic, "anthropic"},
		{"anthropic/claude-sonnet-4-5", PlatformOpenRouter, "anthropic"},
		{"anthropic.claude-3-5-sonnet", PlatformBedrock, "anthropic"},
		{"gpt-5.5", PlatformOpenAI, "openai"},
		{"openai/gpt-4o", PlatformKilo, "openai"},
		{"o3-mini", "", "openai"},
		{"text-embedding-3-large", PlatformOpenAI, "openai"},
		{"gemini-2.5-pro", PlatformGemini, "google"},
		{"models/gemini-2.5-flash", PlatformAntigravity, "google"},
		{"google/gemma-3", PlatformOpenRouter, "google"},
		{"grok-4", PlatformGrok, "xai"},
		{"x-ai/grok-3", PlatformOpenRouter, "xai"},
		{"hunyuan-turbos", PlatformHunyuan, "tencent"},
		{"hy-3", "", "tencent"},
		{"tencent/hy-video-1.5", "", "tencent"},
		{"ernie-4.0", PlatformQianfan, "baidu"},
		{"doubao-pro-32k", PlatformVolcengine, "bytedance"},
		{"mistral-large", PlatformMistral, "mistral"},
		{"voxtral-small-2507", "", "mistral"},
		{"minimax-m2", PlatformMiniMax, "minimax"},
		{"abab6.5s", "", "minimax"},
		{"k3.1-pro", "", "moonshot"},
		{"zai-glm-5-3", PlatformMistral, "zhipu"},
		{"seed-2.0-lite", "", "bytedance"},
		{"bytedance-seed/seed-2-1-turbo", PlatformOpenRouter, "bytedance"},
		{"mimo-v2.6-pro", "mimo", "xiaomi"},
		{"step-5", "stepfun_api", "stepfun"},
		{"stepaudio-3-chat", "", "stepfun"},
		{"nemotron-3.5-super-vl", "nvidia", "nvidia"},
		{"llama-3.1-nemotron-safety-guard-8b-v3", "", "nvidia"},
		{"deepseek-r1-distill-llama-70b", "", "deepseek"},
		{"ling-3.1-flash", "bailing", "ant"},
		{"inclusionai/ling-3.0-flash", PlatformOpenRouter, "ant"},
		{"antdigital/ling-3.2-air", PlatformQianwen, "ant"},
		{"longcat-2.5", "longcat", "meituan"},
		{"nova-2-pro-v1", "", "amazon"},
		{"amazon/nova-lite-v1", PlatformOpenRouter, "amazon"},
		{"amazon.nova-canvas-v1:0", "bedrock", "amazon"},
		{"amazon.titan-embed-text-v2:0", "bedrock", "amazon"},
		{"llama-4-maverick", "", "meta"},
		{"meta-llama/llama-3.3-70b-instruct", PlatformOpenRouter, "meta"},
		{"muse-spark-1.3", "", "meta"},
		{"command-a-03-2025", "", "cohere"},
		{"c4ai-aya-expanse-32b", "", "cohere"},
		{"sonar-pro", "", "perplexity"},
		{"perplexity/sonar-deep-research", PlatformOpenRouter, "perplexity"},
		{"solar-pro4", "", "upstage"},
		{"mercury-2.5", "", "inception"},
		{"trinity-large", "", "arcee"},
		{"lfm-2.5-24b-a2b", "", "liquid"},
		{"fugu-ultra-v2", "", "sakana"},
		{"tc-code-latest", PlatformHunyuan, "tencent"},
		{"deep-research-preview-04-2026", PlatformGemini, "google"},
		{"sora-2", PlatformOpenAI, "openai"},
		{"gpt-image-2.6-sunburst", PlatformOpenAI, "openai"},
		{"text-embedding-v4", PlatformQianwen, "alibaba"},
		{"wan3.0-video", PlatformQianwen, "alibaba"},
		{"cogvideox-3", PlatformZhipu, "zhipu"},
		{"embedding-3", PlatformZhipu, "zhipu"},
		{"image-01", PlatformMiniMax, "minimax"},
		{"speech-2.8-hd", PlatformMiniMax, "minimax"},
		{"seedance-2.5-flash", PlatformVolcengine, "bytedance"},
		{"black-forest-labs/flux-2-pro", PlatformOpenRouter, "black-forest-labs"},
		{"kling-4.0", "", "klingai"},
		{"eleven_v4", "", "elevenlabs"},
		{"pplx-embed-v1-4b", "", "perplexity"},
	}
	for _, tc := range cases {
		if got := PublicModelVendor(tc.id, tc.platform); got != tc.want {
			t.Errorf("PublicModelVendor(%q, %q) = %q, want %q", tc.id, tc.platform, got, tc.want)
		}
	}
}

func TestPublicModelVendorHidesRelaysAndUnknowns(t *testing.T) {
	t.Parallel()

	relays := []string{
		PlatformOpenRouter, PlatformKilo, PlatformWorkBuddy, PlatformOpenCodeGo,
		PlatformCursor, PlatformCommandCode, PlatformComposite, PlatformAntigravity,
		"openrouter", "kilo", "workbuddy", "opencode_go", "cursor", "commandcode", "composite",
	}
	for _, platform := range relays {
		if got := PublicModelVendor("custom-relay-model", platform); got != "omnihive" {
			t.Errorf("relay platform %q leaked as %q", platform, got)
		}
	}
	if got := PublicModelVendor("openrouter/auto", PlatformOpenRouter); got != "omnihive" {
		t.Errorf("relay-prefixed id leaked as %q", got)
	}
	if got := PublicModelVendor("kilo-auto/free", PlatformKilo); got != "omnihive" {
		t.Errorf("aggregator id leaked as %q", got)
	}
	if got := PublicModelVendor("", ""); got != "omnihive" {
		t.Errorf("empty input = %q, want omnihive", got)
	}
	if got := PublicModelVendor("  GPT-5 ", PlatformComposite); got != "openai" {
		t.Errorf("case and space normalization = %q, want openai", got)
	}
	if got := PublicModelVendor("qwenchilla", ""); got != "omnihive" {
		t.Errorf("unrelated qwen prefix = %q, want omnihive", got)
	}
}
