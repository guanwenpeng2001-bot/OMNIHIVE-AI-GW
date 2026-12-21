package service

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
)

// An inbound cache marker is a reservation hint, not measured usage. Only a
// protocol translator whose outbound wire dropped Anthropic cache_control
// directives (Messages-to-Chat, Messages-to-Responses without cache markers,
// or Cursor/Gemini native transports) may clear the cache-creation hint.
// A different account or retry starts with the original conservative estimate.
type translatedChatKey struct{}

func translatedChatEstimate(ctx context.Context, accountID int64, estimate RequestBudgetEstimate) RequestBudgetEstimate {
	if estimate.CacheCreationTokens <= 0 || accountID <= 0 {
		return estimate
	}
	if native, ok := ctx.Value(nativeLaneKey{}).(nativeLaneModel); ok && native.accountID == accountID &&
		(native.platform == PlatformCursor || native.platform == PlatformGemini || native.platform == PlatformAntigravity) {
		estimate.CacheCreationTokens = 0
		return estimate
	}
	owner, _ := ctx.Value(translatedChatKey{}).(int64)
	wire, ok := ctx.Value(tpmWireKey{}).(tpmWireRequest)
	validPath := strings.HasSuffix(wire.path, "/chat/completions") || strings.HasSuffix(wire.path, "/responses")
	if !ok || owner != accountID || !validPath || len(wire.body) == 0 || bytes.Contains(wire.body, []byte("cache_control")) || !json.Valid(wire.body) {
		return estimate
	}
	// Keep every input token at the full input rate. Actual cache units,
	// including unpriced ones, continue through normal receipt settlement.
	estimate.CacheCreationTokens = 0
	return estimate
}
