package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/logger"
	"go.uber.org/zap"
)

// gatewayTransportErrorTempUnschedDuration is how long an account is temporarily
// unscheduled after a durable transport failure (matches the OpenAI-side
// openAITransportErrorTempUnschedDuration).
const gatewayTransportErrorTempUnschedDuration = 10 * time.Minute

// gatewayTransportFailoverBody is the Anthropic-format error body attached to
// the failover error for a transport-level failure. Kept identical to the
// legacy inline 502 body so the client-visible payload is unchanged if
// failover is ultimately exhausted.
var gatewayTransportFailoverBody = []byte(`{"type":"error","error":{"type":"upstream_error","message":"Upstream request failed"}}`)

// ModelBindingRejectedReason identifies a local binding failure, not an HTTP
// response from a provider. Consumers must preserve this distinction on exhaustion.
const ModelBindingRejectedReason GatewayFailureReason = "model_binding_rejected"

// CommandCodePlanRestrictedReason marks a Command Code 403 MODEL_NOT_IN_PLAN
// entitlement denial so sibling accounts or fallback composite targets can run
// and exhaustion returns 403 permission_error with the preserved message.
const CommandCodePlanRestrictedReason GatewayFailureReason = "commandcode_plan_restricted"

// LanePricingUnavailableReason marks a local pre-send pricing failure on a lane.
const LanePricingUnavailableReason GatewayFailureReason = "model_pricing_unavailable"

// LaneBudgetExceededReason marks a local pre-send budget/ceiling failure on a lane.
const LaneBudgetExceededReason GatewayFailureReason = "lane_budget_unavailable"

const ModelBindingRejectedClientMessage = "所选账号的模型绑定或权限与本次请求不匹配，请检查模型选择与账号授权"

var gatewayModelBindingRejectedBody = []byte(`{"type":"error","error":{"type":"model_binding_rejected","message":"` + ModelBindingRejectedClientMessage + `"}}`)

// laneAdmissionFailoverError classifies local lane pricing/budget rejections
// from BeginGenerationAttempt so they are never misreported as HTTP 502
// upstream transport failures and immediately advance past the unpriced platform
// on multi-platform composite routes.
func laneAdmissionFailoverError(ctx context.Context, c *gin.Context, account *Account, err error, event OpsUpstreamErrorEvent) (error, bool) {
	if err == nil {
		return nil, false
	}
	var reason GatewayFailureReason
	var status int
	var clientMsg string
	var excludePlatform bool
	switch {
	case errors.Is(err, ErrModelPricingUnavailable):
		reason = LanePricingUnavailableReason
		status = http.StatusUnprocessableEntity
		clientMsg = "No applicable pricing is available for this model"
		excludePlatform = true
	case errors.Is(err, ErrAPIKeyBudgetExceeded):
		reason = LaneBudgetExceededReason
		status = http.StatusTooManyRequests
		clientMsg = ErrAPIKeyBudgetExceeded.Message
	case errors.Is(err, ErrAPIKeyBudgetInsufficientBalance):
		reason = LaneBudgetExceededReason
		status = http.StatusTooManyRequests
		clientMsg = ErrAPIKeyBudgetInsufficientBalance.Message
	case errors.Is(err, ErrAPIKeyBudgetUnavailable):
		reason = LaneBudgetExceededReason
		status = http.StatusServiceUnavailable
		clientMsg = "api key period budget could not be reserved"
		excludePlatform = true
	default:
		return nil, false
	}
	if c != nil {
		c.Set(OpsUpstreamStatusCodeKey, 0)
	}
	detail := sanitizeUpstreamErrorMessage(err.Error())
	setOpsUpstreamError(c, 0, clientMsg, detail)
	if account != nil {
		event.ProxyID, event.ProxyName = opsUpstreamProxyAttribution(account)
		event.Platform = account.Platform
		event.AccountID = account.ID
		event.AccountName = account.Name
	}
	event.UpstreamStatusCode = 0
	event.Kind = string(reason)
	event.Message = clientMsg
	event.Detail = detail
	appendOpsUpstreamError(c, event)

	nextAction := NextAccountStop
	if excludePlatform && account != nil && hasAlternateCompositePlatform(ctx, account.Platform) {
		nextAction = NextAccountRetry
	}
	return &UpstreamFailoverError{
		StatusCode:                status,
		Reason:                    reason,
		Scope:                     GatewayFailureScopeRequest,
		NextAccountAction:         nextAction,
		ExcludePlatformOnFailover: excludePlatform && nextAction == NextAccountRetry,
		ClientStatusCode:          status,
		ClientMessage:             clientMsg,
	}, true
}

// modelBindingRejectedFailover records local diagnostics while keeping another
// account eligible. It must not penalize an account's network or proxy health.
func modelBindingRejectedFailover(c *gin.Context, account *Account, err error, event OpsUpstreamErrorEvent, responseBody []byte) error {
	if c != nil {
		// A previous attempt may have received a real upstream status.
		c.Set(OpsUpstreamStatusCodeKey, 0)
	}
	detail := sanitizeUpstreamErrorMessage(err.Error())
	setOpsUpstreamError(c, 0, ModelBindingRejectedClientMessage, detail)
	event.ProxyID, event.ProxyName = opsUpstreamProxyAttribution(account)
	event.Platform = account.Platform
	event.AccountID = account.ID
	event.AccountName = account.Name
	event.UpstreamStatusCode = 0
	event.Kind = string(ModelBindingRejectedReason)
	event.Message = ModelBindingRejectedClientMessage
	event.Detail = detail
	appendOpsUpstreamError(c, event)
	return &UpstreamFailoverError{
		StatusCode:       http.StatusUnprocessableEntity,
		ResponseBody:     responseBody,
		Reason:           ModelBindingRejectedReason,
		ClientStatusCode: http.StatusUnprocessableEntity,
		ClientMessage:    ModelBindingRejectedClientMessage,
	}
}

// handleUpstreamTransportError handles a transport-level upstream failure on
// the Anthropic/Bedrock forward paths (Do/DoWithTLS returned a non-HTTP error:
// proxy / DNS / TCP / TLS). It:
//  1. records the failure in Ops error logs (status 0, kind=request_error) —
//     the caller passes path-specific fields (UpstreamURL, Passthrough) via
//     event; identity, proxy attribution and classification fields are
//     filled here from the same account snapshot that built the transport.
//     A client disconnect is not recorded (see isClientCanceledTransportError);
//  2. for durable faults (expired/rejected proxy creds, dead proxy,
//     DNS/routing) temporarily unschedules the account and logs a stable warn
//     event that alert rules can key on;
//  3. returns an error that is *UpstreamFailoverError (so the handler fails
//     over to a healthy account) for all non-canceled errors, or the original
//     error for context.Canceled (client gone — no failover, no eviction).
//
// It deliberately does NOT write to the response: the handler owns the
// response (failover, or a protocol-correct error once failover is exhausted).
func (s *GatewayService) handleUpstreamTransportError(ctx context.Context, c *gin.Context, account *Account, err error, event OpsUpstreamErrorEvent) error {
	if errors.Is(err, ErrAccountModelUnsupported) {
		return modelBindingRejectedFailover(c, account, err, event, gatewayModelBindingRejectedBody)
	}
	if laneErr, ok := laneAdmissionFailoverError(ctx, c, account, err, event); ok {
		return laneErr
	}
	if IsAttemptAdmissionError(err) || isClientCanceledTransportError(ctx, err) {
		return err
	}
	safeErr := sanitizeUpstreamErrorMessage(err.Error())
	setOpsUpstreamError(c, 0, safeErr, "")
	event.ProxyID, event.ProxyName = opsUpstreamProxyAttribution(account)
	event.Platform = account.Platform
	event.AccountID = account.ID
	event.AccountName = account.Name
	event.UpstreamStatusCode = 0
	event.Kind = "request_error"
	event.Message = safeErr
	appendOpsUpstreamError(c, event)

	// Client disconnected: do NOT fail over to another account and do NOT
	// evict this one — the upstream never had a chance to exhibit a fault.
	if errors.Is(err, context.Canceled) || (errors.Is(err, context.DeadlineExceeded) && errors.Is(ctx.Err(), context.DeadlineExceeded)) {
		return err
	}

	// Transport attempt left local validation; count Ollama Cloud activity.
	scheduleOllamaCloudUsageActivity(s.deferredService, account)

	if shouldTempUnscheduleUpstreamTransportError(account, err) {
		s.tempUnscheduleTransportError(ctx, account, safeErr)
	}

	return &UpstreamFailoverError{
		StatusCode:   http.StatusBadGateway,
		ResponseBody: gatewayTransportFailoverBody,
	}
}

// Converted Chat and Responses requests can be replayed after a local
// rejection only when its classification explicitly permits failover.
func (s *GatewayService) handleConvertedPostError(ctx context.Context, c *gin.Context, account *Account, req *http.Request, err error) error {
	classified := s.handleUpstreamTransportError(ctx, c, account, err, OpsUpstreamErrorEvent{
		UpstreamURL: safeUpstreamURL(req.URL.String()),
	})
	if IsAttemptAdmissionError(err) || errors.Is(err, ErrAccountModelUnsupported) {
		return classified
	}
	return fmt.Errorf("upstream POST failed (acceptance unknown): %s", sanitizeUpstreamErrorMessage(err.Error()))
}

// tempUnscheduleTransportError marks an account temporarily unschedulable
// after a durable transport failure. Unlike the OpenAI side there is no
// in-memory scheduler block on this path: the Anthropic/Bedrock scheduler
// reads the persisted temp-unschedulable state, so the DB write is the single
// source of truth (same as tempUnscheduleGoogleConfigError /
// tempUnscheduleEmptyResponse).
//
// Log semantics:
//   - "gateway.account_temp_unscheduled_transport" — DB write succeeded.
//   - "gateway.account_temp_unschedule_transport_failed" — DB write attempted
//     but returned an error (the account remains schedulable).
func (s *GatewayService) tempUnscheduleTransportError(ctx context.Context, account *Account, safeErr string) {
	if s == nil {
		return
	}
	tempUnscheduleAccountForTransportError(ctx, s.accountRepo, account, safeErr)
}

// tempUnscheduleAccountForTransportError is the repo-level implementation
// shared by every forward path whose scheduler reads the persisted
// temp-unschedulable state (Anthropic/Bedrock and Gemini).
func tempUnscheduleAccountForTransportError(ctx context.Context, repo AccountRepository, account *Account, safeErr string) {
	if account == nil || repo == nil {
		return
	}
	until := time.Now().Add(gatewayTransportErrorTempUnschedDuration)
	reason := "upstream transport error (proxy/network): " + safeErr

	bgCtx, cancel := context.WithTimeout(context.WithoutCancel(WithAccountRuntimeIdentity(ctx, account)), openAIAccountStateUpdateTimeout)
	defer cancel()
	if err := repo.SetTempUnschedulable(bgCtx, account.ID, until, reason); err != nil {
		logger.L().With(zap.String("component", "service.gateway")).Warn(
			"gateway.account_temp_unschedule_transport_failed",
			zap.Int64("account_id", account.ID),
			zap.Error(err),
		)
		return
	}
	logger.L().With(zap.String("component", "service.gateway")).Warn(
		"gateway.account_temp_unscheduled_transport",
		zap.Int64("account_id", account.ID),
		zap.String("account_name", account.Name),
		zap.String("platform", account.Platform),
		zap.Time("until", until),
		zap.String("reason", reason),
	)
}
