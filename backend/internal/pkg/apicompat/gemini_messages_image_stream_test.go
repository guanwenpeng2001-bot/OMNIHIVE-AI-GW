package apicompat

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGeminiMessagesStreamKeepsGeneratedImages(t *testing.T) {
	var texts []string
	stream := NewGeminiMessagesStream(func(event string, raw any) {
		if event != "content_block_delta" {
			return
		}
		payload, ok := raw.(map[string]any)
		require.True(t, ok)
		delta, ok := payload["delta"].(map[string]any)
		require.True(t, ok)
		if text, ok := delta["text"].(string); ok {
			texts = append(texts, text)
		}
	}, func() {}, func(map[string]any) string { return "call" }, func(map[string]any, string, string, map[string]bool) error { return nil })

	require.NoError(t, stream.Observe(map[string]any{
		"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{
			map[string]any{"inlineData": map[string]any{"mimeType": "image/png", "data": "aW1hZ2U="}},
		}}}},
	}, func() {}))
	require.NoError(t, stream.Observe(map[string]any{
		"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{
			map[string]any{"fileData": map[string]any{"mimeType": "image/png", "fileUri": "https://example.com/img.png"}},
		}}, "finishReason": "STOP"}},
	}, func() {}))
	require.Equal(t, []string{"![image](data:image/png;base64,aW1hZ2U=)", "![image](https://example.com/img.png)"}, texts)
}
