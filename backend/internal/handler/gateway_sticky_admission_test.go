package handler

import (
	"testing"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
	"github.com/stretchr/testify/require"
)

func TestShouldBindStickySessionAfterAdmission(t *testing.T) {
	require.False(t, shouldBindStickySessionAfterAdmission(nil))
	require.False(t, shouldBindStickySessionAfterAdmission(&service.AccountSelectionResult{Acquired: true}))
	require.True(t, shouldBindStickySessionAfterAdmission(&service.AccountSelectionResult{Acquired: false}))
}

func TestGatewayStickySessionKeyUsedByResponsesAndChat(t *testing.T) {
	require.Equal(t, "gemini:session-1", gatewayStickySessionKey(service.PlatformGemini, "session-1"))
	require.Equal(t, "session-1", gatewayStickySessionKey(service.PlatformAntigravity, "session-1"))
}
