//go:build unit

package service

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestConvertGeminiToClaudeMessagePreservesLargeToolArgumentIntegers(t *testing.T) {
	raw := []byte(`{"candidates":[{"content":{"parts":[{"functionCall":{"name":"lookup","args":{"id":9007199254740993},"id":"call_1"}}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":1}}`)
	var geminiResp map[string]any
	require.NoError(t, unmarshalJSONPreserveNumbers(raw, &geminiResp))

	converted, _ := convertGeminiToClaudeMessage(geminiResp, "gemini-2.5-flash", raw, true)
	encoded, err := json.Marshal(converted)
	require.NoError(t, err)
	require.Equal(t, "9007199254740993", gjson.GetBytes(encoded, "content.0.input.id").Raw)
}
