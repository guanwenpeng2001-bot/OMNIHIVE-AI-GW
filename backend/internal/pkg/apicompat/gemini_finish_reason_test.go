package apicompat

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGeminiFinishReasonToMessagesStopReason(t *testing.T) {
	tests := []struct {
		reason string
		want   string
	}{
		{reason: "STOP", want: "end_turn"},
		{reason: "MAX_TOKENS", want: "max_tokens"},
		{reason: "SAFETY", want: "refusal"},
		{reason: "PROHIBITED_CONTENT", want: "refusal"},
		{reason: "RECITATION", want: "refusal"},
		{reason: "BLOCKLIST", want: "refusal"},
		{reason: "SPII", want: "refusal"},
		{reason: "OTHER", want: "end_turn"},
		{reason: "MALFORMED_FUNCTION_CALL", want: "end_turn"},
	}
	for _, tt := range tests {
		t.Run(tt.reason, func(t *testing.T) {
			require.Equal(t, tt.want, GeminiFinishReasonToMessagesStopReason(tt.reason))
		})
	}
}

func TestGeminiToMessagesMapsSafetyAndPromptBlockToRefusal(t *testing.T) {
	id := func(map[string]any) string { return "call" }

	safety := GeminiToMessages(map[string]any{
		"candidates": []any{map[string]any{
			"content":      map[string]any{"parts": []any{map[string]any{"text": "I can"}}},
			"finishReason": "SAFETY",
		}},
	}, "gemini", "msg", false, id, nil)
	require.Equal(t, "refusal", safety["stop_reason"])

	blocked := GeminiToMessages(map[string]any{
		"promptFeedback": map[string]any{"blockReason": "PROHIBITED_CONTENT"},
	}, "gemini", "msg", false, id, nil)
	require.Equal(t, "refusal", blocked["stop_reason"])
}

func TestGeminiMessagesStreamSafetyBecomesRefusal(t *testing.T) {
	var stopReason string
	stream := NewGeminiMessagesStream(func(event string, data any) {
		if event != "message_delta" {
			return
		}
		payload, _ := data.(map[string]any)
		delta, _ := payload["delta"].(map[string]any)
		stopReason, _ = delta["stop_reason"].(string)
	}, func() {}, func(map[string]any) string { return "call" }, func(map[string]any, string, string, map[string]bool) error { return nil })
	stream.Start("msg", "gemini")
	require.NoError(t, stream.Observe(map[string]any{
		"candidates": []any{map[string]any{
			"content":      map[string]any{"parts": []any{map[string]any{"text": "I can"}}},
			"finishReason": "SAFETY",
		}},
	}, func() {}))
	require.NoError(t, stream.Finish(9, 2, 0))
	require.Equal(t, "refusal", stopReason)
}

func TestGeminiMessagesStreamMalformedWithoutContentErrors(t *testing.T) {
	var events []string
	stream := NewGeminiMessagesStream(func(event string, _ any) {
		events = append(events, event)
	}, func() {}, func(map[string]any) string { return "call" }, func(map[string]any, string, string, map[string]bool) error { return nil })
	stream.Start("msg", "gemini")
	require.NoError(t, stream.Observe(map[string]any{
		"candidates": []any{map[string]any{
			"content":      map[string]any{"parts": []any{}},
			"finishReason": "MALFORMED_FUNCTION_CALL",
		}},
	}, func() {}))
	err := stream.Finish(9, 0, 0)
	require.EqualError(t, err, "upstream returned MALFORMED_FUNCTION_CALL")
	require.Contains(t, events, "error")
	require.NotContains(t, events, "message_stop")
}

func TestAnthropicRefusalMapsToResponsesContentFilter(t *testing.T) {
	reason := "refusal"
	out := AnthropicToResponsesResponse(&AnthropicResponse{
		ID:         "msg",
		Model:      "gemini",
		StopReason: &reason,
		Content:    []AnthropicContentBlock{{Type: "text", Text: "blocked"}},
	})
	require.Equal(t, "incomplete", out.Status)
	require.NotNil(t, out.IncompleteDetails)
	require.Equal(t, "content_filter", out.IncompleteDetails.Reason)
}

func TestChatCompletionsContentFilterMapsToAnthropicRefusal(t *testing.T) {
	out := ChatCompletionsResponseToAnthropic(&ChatCompletionsResponse{
		ID:    "chatcmpl-cf",
		Model: "gemini",
		Choices: []ChatChoice{{
			Message:      ChatMessage{Role: "assistant", Content: []byte(`"blocked"`)},
			FinishReason: "content_filter",
		}},
	}, "claude")
	require.Equal(t, "refusal", AnthropicStopReasonString(out.StopReason))
}
