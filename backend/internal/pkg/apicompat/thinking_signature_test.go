package apicompat

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAnthropicThinkingBlockAlwaysMarshalsSignatureField(t *testing.T) {
	t.Run("unsigned thinking block emits empty signature", func(t *testing.T) {
		raw, err := json.Marshal(AnthropicContentBlock{
			Type:     "thinking",
			Thinking: "reasoning text",
		})
		require.NoError(t, err)

		var obj map[string]any
		require.NoError(t, json.Unmarshal(raw, &obj))
		require.Equal(t, "thinking", obj["type"])
		require.Equal(t, "reasoning text", obj["thinking"])
		sig, exists := obj["signature"]
		require.True(t, exists, "thinking block must include signature field for strict Anthropic SDKs")
		require.Equal(t, "", sig)
	})

	t.Run("signed thinking block preserves signature", func(t *testing.T) {
		raw, err := json.Marshal(AnthropicContentBlock{
			Type:      "thinking",
			Thinking:  "reasoning text",
			Signature: "opaque-sig-123",
		})
		require.NoError(t, err)

		var obj map[string]any
		require.NoError(t, json.Unmarshal(raw, &obj))
		require.Equal(t, "opaque-sig-123", obj["signature"])
	})

	t.Run("gemini stream start thinking block emits empty signature", func(t *testing.T) {
		var starts []map[string]any
		stream := NewGeminiMessagesStream(func(event string, raw any) {
			if event == "content_block_start" {
				if e, ok := raw.(map[string]any); ok {
					if cb, ok := e["content_block"].(map[string]any); ok {
						starts = append(starts, cb)
					}
				}
			}
		}, func() {}, func(map[string]any) string { return "call" }, func(map[string]any, string, string, map[string]bool) error { return nil })

		frame := map[string]any{
			"candidates": []any{map[string]any{
				"content":      map[string]any{"parts": []any{map[string]any{"text": "step 1", "thought": true}}},
				"finishReason": "STOP",
			}},
		}
		require.NoError(t, stream.Observe(frame, func() {}))
		require.NoError(t, stream.Finish(1, 1, 0))
		require.Len(t, starts, 1)
		require.Equal(t, "thinking", starts[0]["type"])
		sig, exists := starts[0]["signature"]
		require.True(t, exists)
		require.Equal(t, "", sig)
	})

	t.Run("gemini sync thinking block emits empty signature when unsigned", func(t *testing.T) {
		reply := map[string]any{
			"candidates": []any{map[string]any{
				"content":      map[string]any{"parts": []any{map[string]any{"text": "plan", "thought": true}}},
				"finishReason": "STOP",
			}},
		}
		out := GeminiToMessages(reply, "gemini-test", "msg_1", false, func(map[string]any) string { return "call" }, nil)
		blocks, ok := out["content"].([]any)
		require.True(t, ok)
		require.Len(t, blocks, 1)
		block, ok := blocks[0].(map[string]any)
		require.True(t, ok)
		sig, exists := block["signature"]
		require.True(t, exists)
		require.Equal(t, "", sig)
	})
}
