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
