//go:build unit

package apicompat

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResponsesToChatCompletionsKeepsCustomToolCall(t *testing.T) {
	resp := &ResponsesResponse{
		ID:     "resp_custom",
		Status: "completed",
		Output: []ResponsesOutput{{
			Type:   "custom_tool_call",
			CallID: "call_exec",
			Name:   "exec",
			Input:  "pwd",
		}},
	}

	chat := ResponsesToChatCompletions(resp, "gpt-5.5")
	require.Len(t, chat.Choices, 1)
	require.Equal(t, "tool_calls", chat.Choices[0].FinishReason)
	require.Len(t, chat.Choices[0].Message.ToolCalls, 1)
	require.Equal(t, "call_exec", chat.Choices[0].Message.ToolCalls[0].ID)
	require.Equal(t, "exec", chat.Choices[0].Message.ToolCalls[0].Function.Name)
	require.Equal(t, "pwd", chat.Choices[0].Message.ToolCalls[0].Function.Arguments)
}

func TestResponsesToAnthropicKeepsCustomToolCall(t *testing.T) {
	resp := &ResponsesResponse{
		ID:     "resp_custom",
		Status: "completed",
		Output: []ResponsesOutput{{
			Type:   "custom_tool_call",
			CallID: "call_exec",
			Name:   "exec",
			Input:  "pwd",
		}},
	}

	out := ResponsesToAnthropic(resp, "claude-opus-4-6")
	require.Equal(t, "tool_use", AnthropicStopReasonString(out.StopReason))
	require.Len(t, out.Content, 1)
	require.Equal(t, "tool_use", out.Content[0].Type)
	require.Equal(t, "exec", out.Content[0].Name)
	require.JSONEq(t, `{"input":"pwd"}`, string(out.Content[0].Input))
}

func TestResponsesEventToAnthropicEventsKeepsCustomToolInputDone(t *testing.T) {
	state := NewResponsesEventToAnthropicState()
	var events []AnthropicStreamEvent
	for _, evt := range []*ResponsesStreamEvent{
		{Type: "response.created", Response: &ResponsesResponse{ID: "resp_1", Model: "gpt-5.5"}},
		{Type: "response.output_item.added", OutputIndex: 0, Item: &ResponsesOutput{
			Type: "custom_tool_call", CallID: "call_exec", Name: "exec",
		}},
		{Type: "response.custom_tool_call_input.done", OutputIndex: 0, Input: "pwd"},
		{Type: "response.output_item.done", OutputIndex: 0, Item: &ResponsesOutput{
			Type: "custom_tool_call", CallID: "call_exec", Name: "exec", Input: "pwd", Status: "completed",
		}},
		{Type: "response.completed", Response: &ResponsesResponse{ID: "resp_1", Status: "completed"}},
	} {
		events = append(events, ResponsesEventToAnthropicEvents(evt, state)...)
	}

	var partial string
	for _, event := range events {
		if event.Type == "content_block_delta" && event.Delta != nil && event.Delta.Type == "input_json_delta" {
			partial += event.Delta.PartialJSON
		}
	}
	require.JSONEq(t, `{"input":"pwd"}`, partial)
}

func TestResponsesToAnthropicRequestKeepsCustomToolHistory(t *testing.T) {
	req := &ResponsesRequest{
		Model: "claude-opus-4-6",
		Input: json.RawMessage(`[
			{"role":"user","content":[{"type":"input_text","text":"run"}]},
			{"type":"custom_tool_call","call_id":"call_exec","name":"exec","input":"pwd"},
			{"type":"custom_tool_call_output","call_id":"call_exec","output":"ok"}
		]`),
	}

	out, err := ResponsesToAnthropicRequest(req)
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(out.Messages), 3)

	var sawToolUse, sawToolResult bool
	for _, message := range out.Messages {
		var blocks []AnthropicContentBlock
		require.NoError(t, json.Unmarshal(message.Content, &blocks))
		for _, block := range blocks {
			if block.Type == "tool_use" && block.Name == "exec" {
				sawToolUse = true
				require.JSONEq(t, `{"input":"pwd"}`, string(block.Input))
			}
			if block.Type == "tool_result" {
				sawToolResult = true
			}
		}
	}
	require.True(t, sawToolUse)
	require.True(t, sawToolResult)
}
