//go:build unit

package antigravity

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestTransformGeminiToClaudePreservesLargeToolArgumentIntegers(t *testing.T) {
	payload := []byte(`{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"name":"lookup","args":{"id":9007199254740993},"id":"call_1"}}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":1}}`)
	converted, _, err := TransformGeminiToClaude(payload, "gemini-2.5-flash")
	require.NoError(t, err)
	require.Equal(t, "9007199254740993", gjson.GetBytes(converted, "content.0.input.id").Raw)
}

func TestStreamingProcessorPreservesLargeToolArgumentIntegers(t *testing.T) {
	payload := []byte(`{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"name":"lookup","args":{"id":9007199254740993},"id":"call_1"}}]},"finishReason":"STOP"}]}`)
	processor := NewStreamingProcessor("gemini-2.5-flash")
	out := processor.ProcessLine("data: " + string(payload))
	finish, _ := processor.Finish()
	body := string(out) + string(finish)
	require.Contains(t, body, "9007199254740993")
	require.NotContains(t, body, "9007199254740992")
}
