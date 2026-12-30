package apicompat

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestMessagesToGeminiFailedToolResultUsesErrorKey(t *testing.T) {
	body, err := MessagesToGemini([]byte(`{
		"model":"gemini-2.5-pro",
		"messages":[
			{"role":"assistant","content":[{"type":"tool_use","id":"call_1","name":"lookup","input":{"q":"x"}}]},
			{"role":"user","content":[{"type":"tool_result","tool_use_id":"call_1","content":"permission denied","is_error":true}]}
		]
	}`), func(map[string]any) error { return nil })
	require.NoError(t, err)
	require.Equal(t, "permission denied", gjson.GetBytes(body, "contents.1.parts.0.functionResponse.response.error").String())
	require.False(t, gjson.GetBytes(body, "contents.1.parts.0.functionResponse.response.content").Exists())
}

func TestMessagesToGeminiSuccessfulToolResultKeepsContentKey(t *testing.T) {
	body, err := MessagesToGemini([]byte(`{
		"model":"gemini-2.5-pro",
		"messages":[
			{"role":"assistant","content":[{"type":"tool_use","id":"call_1","name":"lookup","input":{"q":"x"}}]},
			{"role":"user","content":[{"type":"tool_result","tool_use_id":"call_1","content":"found"}]}
		]
	}`), func(map[string]any) error { return nil })
	require.NoError(t, err)
	require.Equal(t, "found", gjson.GetBytes(body, "contents.1.parts.0.functionResponse.response.content").String())
	require.False(t, gjson.GetBytes(body, "contents.1.parts.0.functionResponse.response.error").Exists())
}

func TestMessagesToGeminiEmptyFailedToolResultUsesFallbackError(t *testing.T) {
	body, err := MessagesToGemini([]byte(`{
		"model":"gemini-2.5-pro",
		"messages":[
			{"role":"assistant","content":[{"type":"tool_use","id":"call_1","name":"lookup","input":{}}]},
			{"role":"user","content":[{"type":"tool_result","tool_use_id":"call_1","content":"","is_error":true}]}
		]
	}`), func(map[string]any) error { return nil })
	require.NoError(t, err)
	require.Equal(t, "Tool execution failed with no output.", gjson.GetBytes(body, "contents.1.parts.0.functionResponse.response.error").String())
}
