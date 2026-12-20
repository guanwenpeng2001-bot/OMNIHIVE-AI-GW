package handler

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/domain"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/ip"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/logger"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
	"go.uber.org/zap"
)

// The selected account determines the transport even after ingress dispatch.
// In particular a compatible key must never fall through to the default
// Anthropic endpoint when its own base URL is implicit.
func compatibleCompositeAdapter(key *service.APIKey, account *service.Account, action string) bool {
	if key == nil || key.Group == nil || key.Group.Platform != service.PlatformComposite || account == nil {
		return false
	}
	cell := domain.PlatformAction(domain.ActionIdentity{Platform: account.Platform, HostedAccountType: account.Type}, action)
	return cell.Adapter == "openai."+action
}

func (h *GatewayHandler) recordCompatibleAttempt(c *gin.Context, result *service.OpenAIForwardResult, account *service.Account, key *service.APIKey, sub *service.UserSubscription, pricingAt time.Time, mapping service.ChannelMappingResult, publicName string, body []byte) {
	if result == nil {
		return
	}
	stampOpenAIRequestedReasoningEffort(result, c)
	input := &service.OpenAIRecordUsageInput{
		Result: result, APIKey: key, User: key.User, Account: account,
		Subscription: sub, APIKeyService: h.apiKeyService, QuotaPlatform: service.QuotaPlatform(c.Request.Context(), key),
		PricingAt: pricingAt, InboundEndpoint: GetInboundEndpoint(c), SessionID: service.ExtractClientSessionID(c),
		UpstreamEndpoint: resolveOpenAIUpstreamEndpoint(c, account, result),
		UserAgent:        c.GetHeader("User-Agent"), IPAddress: ip.GetClientIP(c), RequestPayloadHash: service.HashUsageRequestPayload(body),
		CyberBlocked:       service.GetOpsCyberPolicy(c) != nil,
		ChannelUsageFields: clientRequestedUsageFields(c, mapping, publicName, result.UpstreamModel),
	}
	h.submitMandatoryUsageRecordTask(c.Request.Context(), func(ctx context.Context) {
		if err := h.openAIGatewayService.RecordUsage(ctx, input); err != nil {
			logger.L().Error("gateway.compatible.record_usage_failed", zap.Int64("account_id", account.ID), zap.Error(err))
		}
	})
}
