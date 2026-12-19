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
		{"minimax-m2", PlatformMiniMax, "minimax"},
		{"abab6.5s", "", "minimax"},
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
