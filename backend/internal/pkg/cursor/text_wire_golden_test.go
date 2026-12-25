package cursor

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"
)

var wireUUID = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// The digest was taken from the encoder before image support existed. Only the
// random identifiers are normalised, so it pins the remaining text-only bytes.
func TestCursorTextOnlyRunBytesUnchanged(t *testing.T) {
	var messages []ChatMessage
	require.NoError(t, json.Unmarshal([]byte(`[
		{"role":"system","content":"be terse"},
		{"role":"user","content":[{"type":"text","text":"first "},{"type":"text","text":"second"}]},
		{"role":"assistant","content":null,"tool_calls":[{"id":"call-1","type":"function","function":{"name":"weather","arguments":"{}"}}]},
		{"role":"tool","tool_call_id":"call-1","content":"sunny"},
		{"role":"user","content":"thanks"}]`), &messages))
	client, _ := encodeRun(messages, "default", ToolDefinition{Name: "weather", Description: "d", Server: "api", InputSchema: json.RawMessage(`{"type":"object"}`)})
	digest := sha256.Sum256(wireUUID.ReplaceAll(client, []byte("uuid")))
	require.Equal(t, "7e687137c109948c1ac5ac152c4e7032203d9d1a1ed0b92b2444631f45980b0a", hex.EncodeToString(digest[:]))
}
