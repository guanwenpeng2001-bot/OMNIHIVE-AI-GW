package handler

import "github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"

// shouldBindStickySessionAfterAdmission matches Messages: wait-path selections
// are not bound during scheduling, so Chat Completions and Responses must bind
// after the concurrency slot is acquired.
func shouldBindStickySessionAfterAdmission(selection *service.AccountSelectionResult) bool {
	return selection != nil && (selection.ProfitGateActive() || !selection.Acquired)
}
