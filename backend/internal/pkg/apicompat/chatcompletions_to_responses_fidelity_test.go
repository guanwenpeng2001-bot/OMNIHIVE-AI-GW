package apicompat

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChatCompletionsToResponses_DeveloperRolePreserved(t *testing.T) {
	tests := []struct {
		name        string
		content     string
		wantContent string
	}{
		{name: "string content", content: `"Answer in French."`, wantContent: `"Answer in French."`},
		{name: "text parts", content: `[{"type":"text","text":"Answer in French."}]`, wantContent: `[{"type":"input_text","text":"Answer in French."}]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := &ChatCompletionsRequest{
				Model: "gpt-4o",
				Messages: []ChatMessage{
					{Role: "developer", Content: json.RawMessage(tt.content)},
					{Role: "user", Content: json.RawMessage(`"Hello"`)},
				},
			}

			resp, err := ChatCompletionsToResponses(req)
			require.NoError(t, err)

			var items []ResponsesInputItem
			require.NoError(t, json.Unmarshal(resp.Input, &items))
			require.Len(t, items, 2)
			require.Equal(t, "message", items[0].Type)
			require.Equal(t, "developer", items[0].Role)
			require.JSONEq(t, tt.wantContent, string(items[0].Content))
			require.Equal(t, "user", items[1].Role)
		})
	}
}

func convertLegacyFunctionHistory(t *testing.T, msgs []ChatMessage) []ResponsesInputItem {
	t.Helper()
	resp, err := ChatCompletionsToResponses(&ChatCompletionsRequest{Model: "gpt-4o", Messages: msgs})
	require.NoError(t, err)
	var items []ResponsesInputItem
	require.NoError(t, json.Unmarshal(resp.Input, &items))
	return items
}

func TestChatCompletionsToResponses_LegacyFunctionCallHistoryPaired(t *testing.T) {
	msgs := []ChatMessage{
		{Role: "user", Content: json.RawMessage(`"Weather in Paris and Rome?"`)},
		{Role: "assistant", Content: json.RawMessage(`"Checking Paris."`), FunctionCall: &ChatFunctionCall{Name: "get_weather", Arguments: `{"city":"Paris"}`}},
		{Role: "function", Name: "get_weather", Content: json.RawMessage(`"sunny"`)},
		{Role: "assistant", FunctionCall: &ChatFunctionCall{Name: "get_weather", Arguments: `{"city":"Rome"}`}},
		{Role: "function", Name: "get_weather", Content: json.RawMessage(`"rainy"`)},
	}

	items := convertLegacyFunctionHistory(t, msgs)
	require.Len(t, items, 6)

	require.Equal(t, "user", items[0].Role)
	require.Equal(t, "assistant", items[1].Role)

	firstCall, firstOutput := items[2], items[3]
	require.Equal(t, "function_call", firstCall.Type)
	require.Equal(t, "get_weather", firstCall.Name)
	require.Equal(t, `{"city":"Paris"}`, firstCall.Arguments)
	require.Equal(t, "function_call_output", firstOutput.Type)
	require.Equal(t, "sunny", firstOutput.Output)
	require.NotEmpty(t, firstCall.CallID)
	require.Equal(t, firstCall.CallID, firstOutput.CallID)

	secondCall, secondOutput := items[4], items[5]
	require.Equal(t, "function_call", secondCall.Type)
	require.Equal(t, `{"city":"Rome"}`, secondCall.Arguments)
	require.Equal(t, "function_call_output", secondOutput.Type)
	require.Equal(t, "rainy", secondOutput.Output)
	require.Equal(t, secondCall.CallID, secondOutput.CallID)
	require.NotEqual(t, firstCall.CallID, secondCall.CallID)

	require.Equal(t, items, convertLegacyFunctionHistory(t, msgs))
}

func TestChatCompletionsToResponses_LegacyFunctionCallIDAvoidsToolCallIDs(t *testing.T) {
	items := convertLegacyFunctionHistory(t, []ChatMessage{
		{Role: "user", Content: json.RawMessage(`"hi"`)},
		{Role: "assistant", FunctionCall: &ChatFunctionCall{Name: "lookup", Arguments: `{}`}},
		{Role: "function", Name: "lookup", Content: json.RawMessage(`"legacy result"`)},
		{Role: "assistant", ToolCalls: []ChatToolCall{{ID: "call_legacy_1", Type: "function", Function: ChatFunctionCall{Name: "lookup", Arguments: `{}`}}}},
		{Role: "tool", ToolCallID: "call_legacy_1", Content: json.RawMessage(`"tool result"`)},
	})
	require.Len(t, items, 5)

	legacyCall, legacyOutput := items[1], items[2]
	require.Equal(t, "function_call", legacyCall.Type)
	require.Equal(t, legacyCall.CallID, legacyOutput.CallID)
	require.NotEqual(t, "call_legacy_1", legacyCall.CallID)

	require.Equal(t, "call_legacy_1", items[3].CallID)
	require.Equal(t, "call_legacy_1", items[4].CallID)
}

func TestChatCompletionsToResponses_LegacyFunctionResultWithoutCallKeepsName(t *testing.T) {
	items := convertLegacyFunctionHistory(t, []ChatMessage{
		{Role: "user", Content: json.RawMessage(`"hi"`)},
		{Role: "function", Name: "lookup", Content: json.RawMessage(`"orphan"`)},
	})
	require.Len(t, items, 2)
	require.Equal(t, "function_call_output", items[1].Type)
	require.Equal(t, "lookup", items[1].CallID)
}

func TestChatCompletionsToResponses_ToolChoiceShape(t *testing.T) {
	tests := []struct {
		name   string
		choice string
		want   string
	}{
		{name: "named chat function is flattened", choice: `{"type":"function","function":{"name":"get_weather"}}`, want: `{"type":"function","name":"get_weather"}`},
		{name: "flat responses function is kept", choice: `{"type":"function","name":"get_weather"}`, want: `{"type":"function","name":"get_weather"}`},
		{name: "auto string is kept", choice: `"auto"`, want: `"auto"`},
		{name: "required string is kept", choice: `"required"`, want: `"required"`},
		{name: "none string is kept", choice: `"none"`, want: `"none"`},
		{name: "allowed_tools policy is kept", choice: `{"type":"allowed_tools","mode":"auto","tools":[{"type":"function","name":"get_weather"}]}`, want: `{"type":"allowed_tools","mode":"auto","tools":[{"type":"function","name":"get_weather"}]}`},
		{name: "function without name is kept", choice: `{"type":"function","function":{}}`, want: `{"type":"function","function":{}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := &ChatCompletionsRequest{
				Model:    "gpt-4o",
				Messages: []ChatMessage{{Role: "user", Content: json.RawMessage(`"weather?"`)}},
				Tools: []ChatTool{{
					Type:     "function",
					Function: &ChatFunction{Name: "get_weather", Parameters: json.RawMessage(`{"type":"object"}`)},
				}},
				ToolChoice: json.RawMessage(tt.choice),
			}

			resp, err := ChatCompletionsToResponses(req)
			require.NoError(t, err)
			require.JSONEq(t, tt.want, string(resp.ToolChoice))
		})
	}
}
