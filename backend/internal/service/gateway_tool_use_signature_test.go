//go:build unit

package service

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestStripAnthropicToolUseSignatures_RemovesOnlyToolUseSignature(t *testing.T) {
	body := []byte(`{"model":"claude-sonnet-4-6","messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"plan","signature":"think-sig"},{"type":"tool_use","id":"toolu_1","name":"lookup","input":{"id":9007199254740993},"signature":"gemini-thought"},{"type":"text","text":"ok"}]}]}`)

	out := StripAnthropicToolUseSignatures(body)

	require.False(t, gjson.GetBytes(out, "messages.0.content.1.signature").Exists())
	require.Equal(t, "think-sig", gjson.GetBytes(out, "messages.0.content.0.signature").String())
	require.Equal(t, "9007199254740993", gjson.GetBytes(out, "messages.0.content.1.input.id").Raw)
	require.Equal(t, "lookup", gjson.GetBytes(out, "messages.0.content.1.name").String())
}

func TestStripAnthropicToolUseSignatures_NoopWithoutToolUseSignature(t *testing.T) {
	body := []byte(`{"messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"plan","signature":"think-sig"},{"type":"tool_use","id":"toolu_1","name":"lookup","input":{}}]}]}`)
	require.Equal(t, body, StripAnthropicToolUseSignatures(body))
}
