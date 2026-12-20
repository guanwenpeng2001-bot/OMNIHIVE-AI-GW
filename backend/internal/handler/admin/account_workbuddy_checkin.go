package admin

import (
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/response"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
)

func (h *AccountHandler) SetWorkBuddyCheckinService(checkin *service.WorkBuddyCheckinService) {
	h.workBuddyCheckin = checkin
}

// WorkBuddyCheckin triggers an on-demand daily check-in for a WorkBuddy OAuth account.
// POST /api/v1/admin/accounts/:id/workbuddy-checkin
func (h *AccountHandler) WorkBuddyCheckin(c *gin.Context) {
	if h == nil || h.workBuddyCheckin == nil {
		response.ErrorFrom(c, service.ErrWorkBuddyCheckinUnavailable)
		return
	}
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || accountID <= 0 {
		response.BadRequest(c, "Invalid account ID")
		return
	}
	account, err := h.adminService.GetAccount(c.Request.Context(), accountID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	state, err := h.workBuddyCheckin.CheckinAccount(c.Request.Context(), account, "manual")
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, state)
}
