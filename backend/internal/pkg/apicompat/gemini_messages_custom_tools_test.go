package apicompat

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestConvertClaudeToolsToGeminiToolsKeepsCustomTopLevelSchema(t *testing.T) {
	tools := ConvertClaudeToolsToGeminiTools([]any{
		map[string]any{
			"type":         "custom",
			"name":         "lookup",
			"description":  "Lookup a record",
			"input_schema": map[string]any{"type": "object"},
		},
	})
	require.Len(t, tools, 1)
	decls, ok := tools[0].(map[string]any)["functionDeclarations"].([]any)
	require.True(t, ok)
	require.Len(t, decls, 1)
	decl, ok := decls[0].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "lookup", decl["name"])
}

func TestMessagesToGeminiKeepsCustomToolWithTopLevelSchema(t *testing.T) {
	body, err := MessagesToGemini([]byte(`{
		"model":"gemini-2.5-pro",
		"messages":[{"role":"user","content":"hi"}],
		"tools":[{"type":"custom","name":"lookup","description":"Lookup","input_schema":{"type":"object"}}]
	}`), func(map[string]any) error { return nil })
	require.NoError(t, err)
	require.Equal(t, "lookup", gjson.GetBytes(body, "tools.0.functionDeclarations.0.name").String())
}
