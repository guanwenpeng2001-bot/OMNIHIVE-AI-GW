package service

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
)

// An inbound cache marker is a reservation hint, not measured usage. Only the
// Messages-to-Chat translator may attest that no directive survived conversion.
// A different account or retry starts with the original conservative estimate.
type translatedChatKey struct{}

func translatedChatEstimate(ctx context.Context, accountID int64, estimate RequestBudgetEstimate) RequestBudgetEstimate {
	if estimate.CacheCreationTokens <= 0 || accountID <= 0 {
		return estimate
	}
	owner, _ := ctx.Value(translatedChatKey{}).(int64)
	wire, ok := ctx.Value(tpmWireKey{}).(tpmWireRequest)
	if !ok || owner != accountID || !strings.HasSuffix(wire.path, "/chat/completions") || len(wire.body) == 0 || bytes.Contains(wire.body, []byte("cache_control")) || !json.Valid(wire.body) {
		return estimate
	}
	// Keep every input token at the full input rate. Actual cache units,
	// including unpriced ones, continue through normal receipt settlement.
	estimate.CacheCreationTokens = 0
	return estimate
}
