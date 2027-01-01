package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
)

// shouldBindStickySessionAfterAdmission matches Messages: wait-path selections
// are not bound during scheduling, so Chat Completions and Responses must bind
// after the concurrency slot is acquired.
func shouldBindStickySessionAfterAdmission(selection *service.AccountSelectionResult) bool {
	return selection != nil && (selection.ProfitGateActive() || !selection.Acquired)
}

// prefetchStickySessionBinding looks up the account already bound to this
// session so Chat Completions and Responses can apply the same sticky-switch
// cache billing as Messages.
func (h *GatewayHandler) prefetchStickySessionBinding(c *gin.Context, groupID *int64, sessionKey string) (boundAccountID int64, hasBoundSession bool) {
	if h == nil || h.gatewayService == nil || c == nil || c.Request == nil || sessionKey == "" {
		return 0, false
	}
	boundAccountID, _ = h.gatewayService.GetCachedSessionAccountID(c.Request.Context(), groupID, sessionKey)
	if boundAccountID > 0 {
		prefetchedGroupID := int64(0)
		if groupID != nil {
			prefetchedGroupID = *groupID
		}
		ctx := service.WithPrefetchedStickySession(c.Request.Context(), boundAccountID, prefetchedGroupID, h.metadataBridgeEnabled())
		c.Request = c.Request.WithContext(ctx)
	}
	return boundAccountID, boundAccountID > 0
}

// beginAccountWait registers this request in the account wait queue. The
// returned release function must run after the wait ends. queueFull is true
// when MaxWaiting is already exhausted.
func (h *GatewayHandler) beginAccountWait(c *gin.Context, accountID int64, maxWaiting int) (releaseWait func(), queueFull bool) {
	releaseWait = func() {}
	if h == nil || h.concurrencyHelper == nil || c == nil || c.Request == nil {
		return releaseWait, false
	}
	canWait, err := h.concurrencyHelper.IncrementAccountWaitCount(c.Request.Context(), accountID, maxWaiting)
	if err != nil {
		return releaseWait, false
	}
	if !canWait {
		return releaseWait, true
	}
	counted := true
	return func() {
		if counted {
			h.concurrencyHelper.DecrementAccountWaitCount(c.Request.Context(), accountID)
			counted = false
		}
	}, false
}

func forwardResultHasObservedUsage(result *service.ForwardResult) bool {
	if result == nil {
		return false
	}
	usage := result.Usage
	return usage.InputTokens > 0 || usage.OutputTokens > 0 ||
		usage.CacheReadInputTokens > 0 || usage.CacheCreationInputTokens > 0 ||
		usage.CacheCreation5mTokens > 0 || usage.CacheCreation1hTokens > 0 ||
		usage.ImageOutputTokens > 0
}

// gatewayStickySessionKey namespaces Gemini sticky sessions so Chat Completions,
// Responses, and Messages share the same account binding.
func gatewayStickySessionKey(platform, sessionHash string) string {
	if platform == service.PlatformGemini && sessionHash != "" {
		return "gemini:" + sessionHash
	}
	return sessionHash
}
