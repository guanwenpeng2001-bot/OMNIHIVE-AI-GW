package apicompat

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResponsesToChatCompletionsKeepsRefusal(t *testing.T) {
	resp := &ResponsesResponse{
		ID:     "resp_refusal",
		Status: "completed",
		Output: []ResponsesOutput{{
			Type: "message",
			Role: "assistant",
			Content: []ResponsesContentPart{{
				Type:    "refusal",
				Refusal: "I cannot help with that.",
			}},
		}},
	}

	chat := ResponsesToChatCompletions(resp, "gpt-5.4")
	require.Len(t, chat.Choices, 1)
	require.Equal(t, "I cannot help with that.", chat.Choices[0].Message.Refusal)
	require.Equal(t, "stop", chat.Choices[0].FinishReason)
}

func TestResponsesEventToChatChunksKeepsRefusalSnapshots(t *testing.T) {
	state := NewResponsesEventToChatState()
	var chunks []ChatCompletionsChunk
	for _, evt := range []*ResponsesStreamEvent{
		{Type: "response.created", Response: &ResponsesResponse{ID: "resp_1", Model: "gpt-5.4"}},
		{Type: "response.refusal.done", OutputIndex: 0, ContentIndex: 0, Refusal: "blocked"},
		{Type: "response.completed", Response: &ResponsesResponse{
			ID:     "resp_1",
			Status: "completed",
			Output: []ResponsesOutput{{
				Type:    "message",
				Role:    "assistant",
				Content: []ResponsesContentPart{{Type: "refusal", Refusal: "blocked"}},
			}},
		}},
	} {
		chunks = append(chunks, ResponsesEventToChatChunks(evt, state)...)
	}

	var refusal string
	var finish string
	for _, chunk := range chunks {
		if len(chunk.Choices) == 0 {
			continue
		}
		if chunk.Choices[0].Delta.Refusal != nil {
			refusal += *chunk.Choices[0].Delta.Refusal
		}
		if chunk.Choices[0].FinishReason != nil {
			finish = *chunk.Choices[0].FinishReason
		}
	}
	require.Equal(t, "blocked", refusal)
	require.Equal(t, "stop", finish)
}

func TestResponsesToAnthropicKeepsRefusal(t *testing.T) {
	resp := &ResponsesResponse{
		ID:     "resp_refusal",
		Status: "completed",
		Output: []ResponsesOutput{{
			Type: "message",
			Role: "assistant",
			Content: []ResponsesContentPart{{
				Type:    "refusal",
				Refusal: "I cannot help with that.",
			}},
		}},
	}

	out := ResponsesToAnthropic(resp, "gpt-5.4")
	require.Equal(t, "refusal", AnthropicStopReasonString(out.StopReason))
	require.Len(t, out.Content, 1)
	require.Equal(t, "text", out.Content[0].Type)
	require.Equal(t, "I cannot help with that.", out.Content[0].Text)
}

func TestResponsesEventToAnthropicEventsKeepsRefusal(t *testing.T) {
	state := NewResponsesEventToAnthropicState()
	var events []AnthropicStreamEvent
	for _, evt := range []*ResponsesStreamEvent{
		{Type: "response.created", Response: &ResponsesResponse{ID: "resp_1", Model: "gpt-5.4"}},
		{Type: "response.refusal.delta", Delta: "no"},
		{Type: "response.completed", Response: &ResponsesResponse{ID: "resp_1", Status: "completed"}},
	} {
		events = append(events, ResponsesEventToAnthropicEvents(evt, state)...)
	}

	var text string
	var stop string
	for _, event := range events {
		if event.Delta != nil && event.Delta.Type == "text_delta" {
			text += event.Delta.Text
		}
		if event.Delta != nil && event.Delta.StopReason != "" {
			stop = event.Delta.StopReason
		}
	}
	require.Equal(t, "no", text)
	require.Equal(t, "refusal", stop)

	raw, err := json.Marshal(events)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"stop_reason":"refusal"`)
}
