package apicompat

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResponsesToAnthropicRequestDropsReasoningByDefault(t *testing.T) {
	req := &ResponsesRequest{
		Model: "claude-sonnet-4-20250514",
		Input: json.RawMessage(`[{"type":"reasoning","summary":[{"type":"summary_text","text":"plan"}],"encrypted_content":"sig-1"},{"role":"user","content":"hi"}]`),
	}
	got, err := ResponsesToAnthropicRequest(req)
	require.NoError(t, err)
	require.Len(t, got.Messages, 1)
	require.Equal(t, "user", got.Messages[0].Role)
}

func TestResponsesToAnthropicRequestPreservingReasoningKeepsSignature(t *testing.T) {
	req := &ResponsesRequest{
		Model: "gemini-2.5-flash",
		Input: json.RawMessage(`[{"role":"user","content":"hi"},{"type":"reasoning","summary":[{"type":"summary_text","text":"plan"}],"encrypted_content":"sig-1"}]`),
	}
	got, err := ResponsesToAnthropicRequestPreservingReasoning(req)
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(got.Messages), 2)
	require.Contains(t, string(got.Messages[1].Content), `"signature":"sig-1"`)
	require.Contains(t, string(got.Messages[1].Content), `"thinking":"plan"`)
}
