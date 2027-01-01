package apicompat

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func feedChatChunks(t *testing.T, state *ChatCompletionsToResponsesStreamState, chunks []string) []ResponsesStreamEvent {
	t.Helper()
	var events []ResponsesStreamEvent
	for _, payload := range chunks {
		var chunk ChatCompletionsChunk
		require.NoError(t, json.Unmarshal([]byte(payload), &chunk))
		events = append(events, ChatCompletionsChunkToResponsesEvents(&chunk, state)...)
	}
	return events
}

func doneFunctionCalls(events []ResponsesStreamEvent) []*ResponsesOutput {
	var calls []*ResponsesOutput
	for _, e := range events {
		if e.Type == "response.output_item.done" && e.Item != nil && e.Item.Type == "function_call" {
			calls = append(calls, e.Item)
		}
	}
	return calls
}

func TestStream_ParallelToolCallsWithoutIndexStaySeparate(t *testing.T) {
	state := NewChatCompletionsToResponsesStreamState("gemini-4-neon")
	events := feedChatChunks(t, state, []string{
		`{"choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"id":"call_a","type":"function","function":{"name":"exec_command","arguments":"{\"cmd\":\"ls /tmp\"}"}}]}}]}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"id":"call_b","type":"function","function":{"name":"exec_command","arguments":"{\"cmd\":\"date\"}"}}]}}]}`,
		`{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":1,"completion_tokens":2,"total_tokens":3}}`,
	})

	require.NoError(t, state.ValidateToolCallArguments())
	events = append(events, FinalizeChatCompletionsResponsesStream(state)...)

	calls := doneFunctionCalls(events)
	require.Len(t, calls, 2)
	require.Equal(t, "call_a", calls[0].CallID)
	require.JSONEq(t, `{"cmd":"ls /tmp"}`, calls[0].Arguments)
	require.Equal(t, "call_b", calls[1].CallID)
	require.JSONEq(t, `{"cmd":"date"}`, calls[1].Arguments)
}

func TestStream_ToolCallFragmentsWithoutIndexContinueLastCall(t *testing.T) {
	state := NewChatCompletionsToResponsesStreamState("some-model")
	events := feedChatChunks(t, state, []string{
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"id":"call_a","type":"function","function":{"name":"exec_command","arguments":"{\"cmd\":"}}]}}]}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"function":{"arguments":"\"ls /tmp\""}}]}}]}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"id":"call_a","function":{"arguments":"}"}}]}}]}`,
		`{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
	})

	require.NoError(t, state.ValidateToolCallArguments())
	events = append(events, FinalizeChatCompletionsResponsesStream(state)...)

	calls := doneFunctionCalls(events)
	require.Len(t, calls, 1)
	require.Equal(t, "call_a", calls[0].CallID)
	require.JSONEq(t, `{"cmd":"ls /tmp"}`, calls[0].Arguments)
}

func TestStream_IndexedParallelToolCallsUnchanged(t *testing.T) {
	state := NewChatCompletionsToResponsesStreamState("gpt")
	events := feedChatChunks(t, state, []string{
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_a","type":"function","function":{"name":"exec_command","arguments":"{\"cmd\":"}}]}}]}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"id":"call_b","type":"function","function":{"name":"exec_command","arguments":"{\"cmd\":\"date\"}"}}]}}]}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"ls\"}"}}]}}]}`,
		`{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
	})

	require.NoError(t, state.ValidateToolCallArguments())
	events = append(events, FinalizeChatCompletionsResponsesStream(state)...)

	calls := doneFunctionCalls(events)
	require.Len(t, calls, 2)
	byID := map[string]string{}
	for _, c := range calls {
		byID[c.CallID] = c.Arguments
	}
	require.JSONEq(t, `{"cmd":"ls"}`, byID["call_a"])
	require.JSONEq(t, `{"cmd":"date"}`, byID["call_b"])
}

func TestChatCompletionsChunkToAnthropicEvents_ParallelToolCallsWithoutIndex(t *testing.T) {
	events := collectAnthropicStreamEvents(t, []string{
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"id":"call_a","type":"function","function":{"name":"tool_a","arguments":"{\"q\":\"a\"}"}}]}}]}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"id":"call_b","type":"function","function":{"name":"tool_b","arguments":"{\"q\":\"b\"}"}}]}}]}`,
		`{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":1,"completion_tokens":2,"total_tokens":3}}`,
	})

	var toolBlocks []string
	var args []string
	for _, e := range events {
		if e.Type == "content_block_start" && e.ContentBlock != nil && e.ContentBlock.Type == "tool_use" {
			toolBlocks = append(toolBlocks, e.ContentBlock.Name)
		}
		if e.Type == "content_block_delta" && e.Delta != nil && e.Delta.Type == "input_json_delta" {
			args = append(args, e.Delta.PartialJSON)
		}
	}
	require.Equal(t, []string{"tool_a", "tool_b"}, toolBlocks)
	require.Equal(t, []string{`{"q":"a"}`, `{"q":"b"}`}, args)
}

func TestChatCompletionsChunkToAnthropicEvents_ToolCallFragmentsWithoutIndex(t *testing.T) {
	events := collectAnthropicStreamEvents(t, []string{
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"id":"call_a","type":"function","function":{"name":"tool_a","arguments":"{\"q\":"}}]}}]}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"function":{"arguments":"\"a\"}"}}]}}]}`,
		`{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
	})

	var toolBlocks []string
	var args string
	for _, e := range events {
		if e.Type == "content_block_start" && e.ContentBlock != nil && e.ContentBlock.Type == "tool_use" {
			toolBlocks = append(toolBlocks, e.ContentBlock.Name)
		}
		if e.Type == "content_block_delta" && e.Delta != nil && e.Delta.Type == "input_json_delta" {
			args += e.Delta.PartialJSON
		}
	}
	require.Equal(t, []string{"tool_a"}, toolBlocks)
	require.JSONEq(t, `{"q":"a"}`, args)
}
