package antigravity

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTransformClaudeToGeminiHonorsToolChoiceAndStopSequences(t *testing.T) {
	body, err := TransformClaudeToGemini(&ClaudeRequest{
		Model:      "claude-sonnet-4-6",
		MaxTokens:  32,
		StopSeqs:   []string{"END", "STOP"},
		ToolChoice: json.RawMessage(`{"type":"tool","name":"lookup"}`),
		Messages:   []ClaudeMessage{{Role: "user", Content: json.RawMessage(`"hi"`)}},
		Tools: []ClaudeTool{{
			Name:        "lookup",
			InputSchema: map[string]any{"type": "object"},
		}},
	}, "project-1", "claude-sonnet-4-6")
	require.NoError(t, err)

	var req V1InternalRequest
	require.NoError(t, json.Unmarshal(body, &req))
	require.Equal(t, "ANY", req.Request.ToolConfig.FunctionCallingConfig.Mode)
	require.Equal(t, []string{"lookup"}, req.Request.ToolConfig.FunctionCallingConfig.AllowedFunctionNames)
	require.Equal(t, []string{"END", "STOP"}, req.Request.GenerationConfig.StopSequences)
}

func TestTransformClaudeToGeminiMapsNoneToolChoice(t *testing.T) {
	body, err := TransformClaudeToGemini(&ClaudeRequest{
		Model:      "claude-sonnet-4-6",
		ToolChoice: json.RawMessage(`{"type":"none"}`),
		Messages:   []ClaudeMessage{{Role: "user", Content: json.RawMessage(`"hi"`)}},
		Tools: []ClaudeTool{{
			Name:        "lookup",
			InputSchema: map[string]any{"type": "object"},
		}},
	}, "project-1", "claude-sonnet-4-6")
	require.NoError(t, err)

	var req V1InternalRequest
	require.NoError(t, json.Unmarshal(body, &req))
	require.Equal(t, "NONE", req.Request.ToolConfig.FunctionCallingConfig.Mode)
}

func TestTransformClaudeToGeminiKeepsURLMediaAndLargeToolIDs(t *testing.T) {
	body, err := TransformClaudeToGemini(&ClaudeRequest{
		Model: "claude-sonnet-4-6",
		Messages: []ClaudeMessage{
			{Role: "user", Content: json.RawMessage(`[
				{"type":"image","source":{"type":"url","media_type":"image/png","url":"https://cdn.example/cat.png"}},
				{"type":"document","source":{"type":"url","media_type":"application/pdf","url":"https://cdn.example/doc.pdf"}}
			]`)},
			{Role: "assistant", Content: json.RawMessage(`[
				{"type":"tool_use","id":"call_1","name":"lookup","input":{"id":9007199254740993}}
			]`)},
		},
	}, "project-1", "claude-sonnet-4-6")
	require.NoError(t, err)
	require.Contains(t, string(body), `"fileUri":"https://cdn.example/cat.png"`)
	require.Contains(t, string(body), `"fileUri":"https://cdn.example/doc.pdf"`)
	require.Contains(t, string(body), `9007199254740993`)
	require.NotContains(t, string(body), `9007199254740992`)
}
