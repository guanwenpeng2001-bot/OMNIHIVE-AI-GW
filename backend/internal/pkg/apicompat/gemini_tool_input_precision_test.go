package apicompat

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestMessagesToGeminiPreservesLargeToolArgumentIntegers(t *testing.T) {
	body, err := MessagesToGemini([]byte(`{
		"model":"gemini-2.5-pro",
		"max_tokens":64,
		"temperature":0.2,
		"messages":[
			{"role":"assistant","content":[{"type":"tool_use","id":"call_1","name":"lookup","input":{"id":9007199254740993}}]}
		]
	}`), func(map[string]any) error { return nil })
	require.NoError(t, err)
	require.Equal(t, "9007199254740993", gjson.GetBytes(body, "contents.0.parts.0.functionCall.args.id").Raw)
	require.Equal(t, 0.2, gjson.GetBytes(body, "generationConfig.temperature").Float())
	require.Equal(t, int64(64), gjson.GetBytes(body, "generationConfig.maxOutputTokens").Int())
}
