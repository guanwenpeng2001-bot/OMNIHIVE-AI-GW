//go:build unit

package apicompat

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPreserveChatCompletionStopSequences(t *testing.T) {
	req := &ChatCompletionsRequest{Stop: json.RawMessage(`["END","STOP"]`)}
	anth := &AnthropicRequest{}
	require.NoError(t, PreserveChatCompletionStopSequences(req, anth))
	require.Equal(t, []string{"END", "STOP"}, anth.StopSeqs)

	req.Stop = json.RawMessage(`"HALT"`)
	anth = &AnthropicRequest{}
	require.NoError(t, PreserveChatCompletionStopSequences(req, anth))
	require.Equal(t, []string{"HALT"}, anth.StopSeqs)
}

func TestChatStopSequencesRejectsInvalidStop(t *testing.T) {
	_, err := ChatStopSequences(json.RawMessage(`{"bad":true}`))
	require.EqualError(t, err, "stop must be a string or array of strings")
}

func TestResponsesToAnthropicRequestDisablesParallelToolUse(t *testing.T) {
	parallel := false
	req := &ResponsesRequest{
		Model:             "claude-sonnet-4-5",
		Input:             json.RawMessage(`"hi"`),
		ParallelToolCalls: &parallel,
		Tools: []ResponsesTool{{
			Type:       "function",
			Name:       "lookup",
			Parameters: json.RawMessage(`{"type":"object"}`),
		}},
		ToolChoice: json.RawMessage(`"auto"`),
	}
	out, err := ResponsesToAnthropicRequest(req)
	require.NoError(t, err)
	require.JSONEq(t, `{"type":"auto","disable_parallel_tool_use":true}`, string(out.ToolChoice))
}

func TestAnthropicToResponsesHonorsDisableParallelToolUse(t *testing.T) {
	req := &AnthropicRequest{
		Model:      "gpt-5.2",
		MaxTokens:  16,
		Messages:   []AnthropicMessage{{Role: "user", Content: json.RawMessage(`"hi"`)}},
		Tools:      []AnthropicTool{{Name: "lookup", InputSchema: json.RawMessage(`{"type":"object"}`)}},
		ToolChoice: json.RawMessage(`{"type":"auto","disable_parallel_tool_use":true}`),
	}
	out, err := AnthropicToResponses(req)
	require.NoError(t, err)
	require.NotNil(t, out.ParallelToolCalls)
	require.False(t, *out.ParallelToolCalls)
}
