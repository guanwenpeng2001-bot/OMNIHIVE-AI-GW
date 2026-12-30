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

func TestAnthropicToResponsesResponsePreservesThinkingSignature(t *testing.T) {
	out := AnthropicToResponsesResponse(&AnthropicResponse{
		ID:    "msg_sig",
		Model: "claude-sonnet-4-5",
		Content: []AnthropicContentBlock{
			{Type: "thinking", Thinking: "plan", Signature: "enc-claude-1"},
			{Type: "text", Text: "done"},
		},
	})
	require.GreaterOrEqual(t, len(out.Output), 2)
	require.Equal(t, "reasoning", out.Output[0].Type)
	require.Equal(t, "enc-claude-1", out.Output[0].EncryptedContent)
	require.Equal(t, "plan", out.Output[0].Summary[0].Text)
}

func TestAnthropicToResponsesResponseKeepsSignatureOnlyThinking(t *testing.T) {
	out := AnthropicToResponsesResponse(&AnthropicResponse{
		ID:    "msg_sig_only",
		Model: "claude-sonnet-4-5",
		Content: []AnthropicContentBlock{
			{Type: "thinking", Signature: "enc-only"},
			{Type: "text", Text: "done"},
		},
	})
	require.Equal(t, "reasoning", out.Output[0].Type)
	require.Equal(t, "enc-only", out.Output[0].EncryptedContent)
}

func TestAnthropicEventToResponsesPreservesSignatureDelta(t *testing.T) {
	state := NewAnthropicEventToResponsesState()
	index := 0
	AnthropicEventToResponsesEvents(&AnthropicStreamEvent{
		Type:    "message_start",
		Message: &AnthropicResponse{ID: "msg_stream_sig", Model: "claude-sonnet-4-5"},
	}, state)
	AnthropicEventToResponsesEvents(&AnthropicStreamEvent{
		Type:         "content_block_start",
		Index:        &index,
		ContentBlock: &AnthropicContentBlock{Type: "thinking"},
	}, state)
	AnthropicEventToResponsesEvents(&AnthropicStreamEvent{
		Type:  "content_block_delta",
		Index: &index,
		Delta: &AnthropicDelta{Type: "thinking_delta", Thinking: "plan"},
	}, state)
	AnthropicEventToResponsesEvents(&AnthropicStreamEvent{
		Type:  "content_block_delta",
		Index: &index,
		Delta: &AnthropicDelta{Type: "signature_delta", Signature: "enc-stream-1"},
	}, state)
	events := AnthropicEventToResponsesEvents(&AnthropicStreamEvent{
		Type:  "content_block_stop",
		Index: &index,
	}, state)

	var done *ResponsesOutput
	for i := range events {
		if events[i].Type == "response.output_item.done" && events[i].Item != nil {
			done = events[i].Item
		}
	}
	require.NotNil(t, done)
	require.Equal(t, "reasoning", done.Type)
	require.Equal(t, "enc-stream-1", done.EncryptedContent)
	require.Equal(t, "plan", done.Summary[0].Text)
}
