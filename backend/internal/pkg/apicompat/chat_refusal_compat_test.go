//go:build unit

package apicompat

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChatCompletionsResponseToResponsesKeepsRefusalAndContentFilter(t *testing.T) {
	resp := &ChatCompletionsResponse{
		ID: "chatcmpl_refusal",
		Choices: []ChatChoice{{
			Message:      ChatMessage{Role: "assistant", Refusal: "I cannot help with that."},
			FinishReason: "stop",
		}},
	}

	out := ChatCompletionsResponseToResponses(resp, "gpt-5.5", nil, nil, false, nil)
	require.Equal(t, "incomplete", out.Status)
	require.NotNil(t, out.IncompleteDetails)
	require.Equal(t, "content_filter", out.IncompleteDetails.Reason)
	require.NotEmpty(t, out.Output)
	require.Equal(t, "message", out.Output[0].Type)
	require.Equal(t, "refusal", out.Output[0].Content[0].Type)
	require.Equal(t, "I cannot help with that.", out.Output[0].Content[0].Refusal)
}

func TestChatCompletionsResponseToResponsesMapsContentFilterFinishReason(t *testing.T) {
	resp := &ChatCompletionsResponse{
		Choices: []ChatChoice{{
			Message:      ChatMessage{Role: "assistant", Content: json.RawMessage(`""`)},
			FinishReason: "content_filter",
		}},
	}

	out := ChatCompletionsResponseToResponses(resp, "gpt-5.5", nil, nil, false, nil)
	require.Equal(t, "incomplete", out.Status)
	require.NotNil(t, out.IncompleteDetails)
	require.Equal(t, "content_filter", out.IncompleteDetails.Reason)
}

func TestChatCompletionsResponseToAnthropicKeepsRefusal(t *testing.T) {
	resp := &ChatCompletionsResponse{
		Choices: []ChatChoice{{
			Message:      ChatMessage{Role: "assistant", Refusal: "blocked"},
			FinishReason: "stop",
		}},
	}

	out := ChatCompletionsResponseToAnthropic(resp, "claude-opus-4-6")
	require.Equal(t, "refusal", AnthropicStopReasonString(out.StopReason))
	require.NotEmpty(t, out.Content)
	require.Equal(t, "blocked", out.Content[0].Text)
}

func TestChatCompletionsChunkToResponsesEventsKeepsRefusalDelta(t *testing.T) {
	state := NewChatCompletionsToResponsesStreamState("gpt-5.5")
	refusal := "no"
	finish := "content_filter"
	events := ChatCompletionsChunkToResponsesEvents(&ChatCompletionsChunk{
		ID: "chatcmpl_1",
		Choices: []ChatChunkChoice{{
			Delta:        ChatDelta{Refusal: &refusal},
			FinishReason: &finish,
		}},
	}, state)
	events = append(events, FinalizeChatCompletionsResponsesStream(state)...)

	var sawDelta, sawIncomplete bool
	for _, event := range events {
		if event.Type == "response.refusal.delta" {
			sawDelta = true
			require.Equal(t, "no", event.Delta)
		}
		if event.Type == "response.completed" && event.Response != nil {
			require.Equal(t, "incomplete", event.Response.Status)
			require.NotNil(t, event.Response.IncompleteDetails)
			require.Equal(t, "content_filter", event.Response.IncompleteDetails.Reason)
			sawIncomplete = true
		}
	}
	require.True(t, sawDelta)
	require.True(t, sawIncomplete)
}

func TestChatCompletionsChunkToAnthropicEventsKeepsRefusalDelta(t *testing.T) {
	events := collectAnthropicStreamEvents(t, []string{
		`{"id":"chatcmpl_1","choices":[{"delta":{"refusal":"blocked"},"finish_reason":"stop"}]}`,
	})

	var text string
	var stop string
	for _, event := range events {
		if event.Type == "content_block_delta" && event.Delta != nil && event.Delta.Type == "text_delta" {
			text += event.Delta.Text
		}
		if event.Type == "message_delta" && event.Delta != nil {
			stop = event.Delta.StopReason
		}
	}
	require.Equal(t, "blocked", text)
	require.Equal(t, "refusal", stop)
}
