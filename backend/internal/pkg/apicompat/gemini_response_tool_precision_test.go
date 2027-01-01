//go:build unit

package apicompat

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestGeminiToMessagesPreservesLargeToolArgumentIntegers(t *testing.T) {
	raw := []byte(`{"candidates":[{"content":{"parts":[{"functionCall":{"name":"lookup","args":{"id":9007199254740993},"id":"call_1"}}]},"finishReason":"STOP"}]}`)
	var geminiResp map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	require.NoError(t, decoder.Decode(&geminiResp))

	converted := GeminiToMessages(geminiResp, "gemini-2.5-pro", "msg_1", false, func(fc map[string]any) string {
		id, _ := fc["id"].(string)
		return id
	}, map[string]any{"input_tokens": 1, "output_tokens": 1})
	encoded, err := json.Marshal(converted)
	require.NoError(t, err)
	require.Equal(t, "9007199254740993", gjson.GetBytes(encoded, "content.0.input.id").Raw)
}

func TestGeminiMessagesStreamPreservesLargeToolArgumentIntegers(t *testing.T) {
	raw := []byte(`{"candidates":[{"content":{"parts":[{"functionCall":{"name":"lookup","args":{"id":9007199254740993},"id":"call_1"}}]},"finishReason":"STOP"}]}`)
	var geminiResp map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	require.NoError(t, decoder.Decode(&geminiResp))

	var toolJSON string
	stream := NewGeminiMessagesStream(func(event string, data any) {
		if event != "content_block_delta" {
			return
		}
		payload, _ := data.(map[string]any)
		delta, _ := payload["delta"].(map[string]any)
		if text, _ := delta["partial_json"].(string); text != "" {
			toolJSON += text
		}
	}, func() {}, func(fc map[string]any) string {
		id, _ := fc["id"].(string)
		return id
	}, func(map[string]any, string, string, map[string]bool) error { return nil })
	require.NoError(t, stream.Observe(geminiResp, func() {}))
	require.NoError(t, stream.Finish(1, 1, 0))
	require.Equal(t, "9007199254740993", gjson.Get(toolJSON, "id").Raw)
}
