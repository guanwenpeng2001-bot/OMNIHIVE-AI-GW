//go:build unit

package antigravity

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStreamingProcessorTerminalUsage(t *testing.T) {
	p := NewStreamingProcessor("gemini-4-neon")
	content := p.ProcessLine(`data: {"candidates":[{"content":{"parts":[{"text":"hello"}]},"finishReason":"MAX_TOKENS"}],"usageMetadata":{"promptTokenCount":8}}`)
	require.Contains(t, string(content), `"text":"hello"`)
	require.NotContains(t, string(content), "event: message_stop")
	require.True(t, p.HasFinishReason())
	require.Empty(t, p.ProcessLine(`data: {"usageMetadata":{"thoughtsTokenCount":2,"cachedContentTokenCount":5}}`))
	require.Empty(t, p.ProcessLine(`data: {"candidates":[{"content":{"parts":[{"text":"late"}]},"finishReason":"STOP"}]}`))

	terminal, usage := p.Finish()
	require.Contains(t, string(terminal), `"stop_reason":"max_tokens"`)
	require.Contains(t, string(terminal), `"input_tokens":3`)
	require.Contains(t, string(terminal), `"output_tokens":2`)
	require.Contains(t, string(terminal), `"cache_read_input_tokens":5`)
	require.Equal(t, 1, strings.Count(string(terminal), "event: message_stop"))
	require.Empty(t, p.ProcessLine(`data: {"usageMetadata":{"candidatesTokenCount":99}}`))
	repeated, same := p.Finish()
	require.Empty(t, repeated)
	require.Equal(t, usage, same)
}

// Gemini usageMetadata 只有 cachedContentTokenCount（缓存命中），没有缓存写入的 token 类别：
// 两条转换路径产出的 Claude usage 中 cache_creation_input_tokens 恒为 0，缓存命中计入
// cache_read_input_tokens 并从 input_tokens 中扣除。
func TestGeminiUsageMapping_NoCacheCreationTokens(t *testing.T) {
	const geminiBody = `{"candidates":[{"content":{"parts":[{"text":"hi"}],"role":"model"},"finishReason":"STOP"}],` +
		`"usageMetadata":{"promptTokenCount":100,"candidatesTokenCount":20,"cachedContentTokenCount":30,"thoughtsTokenCount":5}}`

	t.Run("non-stream", func(t *testing.T) {
		_, usage, err := TransformGeminiToClaude([]byte(geminiBody), "gemini-3.1-pro-preview")
		require.NoError(t, err)
		require.NotNil(t, usage)
		require.Equal(t, 70, usage.InputTokens)
		require.Equal(t, 25, usage.OutputTokens)
		require.Equal(t, 30, usage.CacheReadInputTokens)
		require.Zero(t, usage.CacheCreationInputTokens)
	})

	t.Run("stream", func(t *testing.T) {
		p := NewStreamingProcessor("gemini-3.1-pro-preview")
		out := p.ProcessLine(`data: {"response":` + geminiBody + `}`)
		require.True(t, strings.Contains(string(out), `"message_start"`))
		require.NotContains(t, string(out), `"cache_creation_input_tokens"`, "message_start 的 usage 不应携带缓存写入分项")
		_, usage := p.Finish()
		require.NotNil(t, usage)
		require.Equal(t, 70, usage.InputTokens)
		require.Equal(t, 30, usage.CacheReadInputTokens)
		require.Zero(t, usage.CacheCreationInputTokens)
	})

	t.Run("zero prompt recovered from total", func(t *testing.T) {
		_, usage, err := TransformGeminiToClaude([]byte(`{"candidates":[{"content":{"parts":[{"text":"desk"}],"role":"model"},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":0,"candidatesTokenCount":1258,"thoughtsTokenCount":178,"totalTokenCount":1947}}`), "gemini-3.1-pro-preview")
		require.NoError(t, err)
		require.NotNil(t, usage)
		require.Equal(t, 511, usage.InputTokens)
		require.Equal(t, 1436, usage.OutputTokens)

		p := NewStreamingProcessor("gemini-3.1-pro-preview")
		p.ProcessLine(`data: {"candidates":[{"content":{"parts":[{"text":"desk"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":0,"candidatesTokenCount":1258,"thoughtsTokenCount":178,"totalTokenCount":1947}}`)
		_, streamUsage := p.Finish()
		require.Equal(t, 511, streamUsage.InputTokens)
		require.Equal(t, 1436, streamUsage.OutputTokens)
	})

	t.Run("cache reported before prompt", func(t *testing.T) {
		p := NewStreamingProcessor("gemini-4-neon")
		start := p.ProcessLine(`data: {"usageMetadata":{"cachedContentTokenCount":5}}`)
		require.Contains(t, string(start), `"input_tokens":0`)
		require.Contains(t, string(start), `"cache_read_input_tokens":5`)
		p.ProcessLine(`data: {"usageMetadata":{"promptTokenCount":8}}`)
		end, usage := p.Finish()
		require.Contains(t, string(end), `"input_tokens":3`)
		require.Equal(t, 3, usage.InputTokens)
		require.Equal(t, 5, usage.CacheReadInputTokens)
	})
}
