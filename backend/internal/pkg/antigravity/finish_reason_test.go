//go:build unit

package antigravity

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTransformGeminiToClaudeMapsSafetyToRefusal(t *testing.T) {
	payload := []byte(`{"candidates":[{"content":{"parts":[{"text":"blocked"}]},"finishReason":"SAFETY"}],"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":1}}`)
	out, _, err := TransformGeminiToClaude(payload, "gemini")
	require.NoError(t, err)
	var reply ClaudeResponse
	require.NoError(t, json.Unmarshal(out, &reply))
	require.Equal(t, "refusal", reply.StopReason)
}

func TestTransformGeminiToClaudeMapsPromptBlockToRefusal(t *testing.T) {
	payload := []byte(`{"promptFeedback":{"blockReason":"SAFETY"},"usageMetadata":{"promptTokenCount":3}}`)
	out, _, err := TransformGeminiToClaude(payload, "gemini")
	require.NoError(t, err)
	var reply ClaudeResponse
	require.NoError(t, json.Unmarshal(out, &reply))
	require.Equal(t, "refusal", reply.StopReason)
}

func TestTransformGeminiToClaudeMalformedEmptyReplyErrors(t *testing.T) {
	payload := []byte(`{"candidates":[{"content":{"parts":[]},"finishReason":"MALFORMED_FUNCTION_CALL"}],"usageMetadata":{"promptTokenCount":3}}`)
	_, _, err := TransformGeminiToClaude(payload, "gemini")
	require.ErrorIs(t, err, ErrMalformedFunctionCall)
}

func TestStreamingProcessorSafetyBecomesRefusal(t *testing.T) {
	p := NewStreamingProcessor("gemini")
	_ = p.ProcessLine(`data: {"candidates":[{"content":{"parts":[{"text":"blocked"}]},"finishReason":"SAFETY"}]}`)
	events, _ := p.Finish()
	require.Contains(t, string(events), `"stop_reason":"refusal"`)
}

func TestStreamingProcessorMalformedEmptyReplyEmitsError(t *testing.T) {
	p := NewStreamingProcessor("gemini")
	_ = p.ProcessLine(`data: {"candidates":[{"content":{"parts":[]},"finishReason":"MALFORMED_FUNCTION_CALL"}]}`)
	events, _ := p.Finish()
	require.Contains(t, string(events), `"type":"error"`)
	require.NotContains(t, string(events), `"type":"message_stop"`)
}
