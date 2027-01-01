//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAntigravityForwardSessionFromContext(t *testing.T) {
	require.Equal(t, antigravityForwardSession{}, antigravityForwardSessionFromContext(nil))
	require.Equal(t, antigravityForwardSession{}, antigravityForwardSessionFromContext(context.Background()))

	ctx := WithAntigravityForwardSession(context.Background(), true, 42, "gemini:sticky-hash")
	got := antigravityForwardSessionFromContext(ctx)
	require.True(t, got.sticky)
	require.Equal(t, int64(42), got.groupID)
	require.Equal(t, "gemini:sticky-hash", got.sessionHash)
}
