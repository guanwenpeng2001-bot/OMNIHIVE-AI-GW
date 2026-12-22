//go:build unit

package service

import (
	"encoding/json"
	"testing"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/apicompat"
	"github.com/stretchr/testify/require"
)

func TestCursorAnthropicLowersToolCacheControl(t *testing.T) {
	body := []byte(`{"model":"grok-4.7","max_tokens":32,"messages":[{"role":"user","content":"hi"}],"tools":[{"name":"read","description":"read","input_schema":{"type":"object","properties":{}},"cache_control":{"type":"ephemeral"}}]}`)

	encoded, model, err := cursorNormalizeRequest(body, APIProtocolAnthropic)
	require.NoError(t, err)
	require.Equal(t, "grok-4.7", model)
	require.NotEmpty(t, encoded)

	var req apicompat.AnthropicRequest
	require.NoError(t, json.Unmarshal(body, &req))
	_, err = apicompat.AnthropicToChatCompletionsRequest(&req)
	require.Error(t, err)
	clearAnthropicToolCacheControl(&req)
	_, err = apicompat.AnthropicToChatCompletionsRequest(&req)
	require.NoError(t, err)
}

func TestCursorResponsesLowersCodexClientTools(t *testing.T) {
	body := []byte(`{
		"model": "gpt-6.3-astra",
		"input": [{"role":"user","content":[{"type":"input_text","text":"Reply OK"}]}],
		"tools": [
			{"type":"custom","name":"exec","description":"run shell","format":{"type":"grammar","syntax":"lark","definition":"start: /.+/"}},
			{"type":"function","name":"wait","description":"wait","parameters":{"type":"object","properties":{}}},
			{"type":"namespace","name":"clock","tools":[{"type":"function","name":"now","description":"current time","parameters":{"type":"object","properties":{}}}]},
			{"type":"web_search"}
		]
	}`)

	encoded, model, err := cursorNormalizeRequest(body, APIProtocolResponses)
	require.NoError(t, err)
	require.Equal(t, "gpt-6.3-astra", model)

	var normalized struct {
		Tools []struct {
			Type     string `json:"type"`
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		} `json:"tools"`
	}
	require.NoError(t, json.Unmarshal(encoded, &normalized))
	names := make([]string, 0, len(normalized.Tools))
	for _, tool := range normalized.Tools {
		require.Equal(t, "function", tool.Type, "Cursor only accepts function tools")
		names = append(names, tool.Function.Name)
	}
	require.Contains(t, names, "exec")
	require.Contains(t, names, "wait")
	for _, name := range names {
		require.NotEqual(t, "web_search", name)
	}

	custom, functions, toolSearch, namespaces := cursorResponsesToolMapping(body)
	require.True(t, custom["exec"])
	require.True(t, functions["wait"])
	require.False(t, toolSearch)
	require.NotEmpty(t, namespaces)
}
