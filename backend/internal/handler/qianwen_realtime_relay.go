package handler

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	ws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	middleware2 "github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/server/middleware"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
	"go.uber.org/zap"
	"golang.org/x/net/http/httpguts"
)

func (h *OpenAIGatewayHandler) qianwenRealtime(c *gin.Context) {
	key, ok := middleware2.GetAPIKeyFromContext(c)
	if !ok || key == nil || key.User == nil || key.Group == nil {
		h.errorResponse(c, 401, "authentication_error", "Invalid API key")
		return
	}
	if openAICompatibleRequestPlatform(c.Request.Context(), key) != service.PlatformQianwen {
		h.errorResponse(c, 404, "unsupported_operation_error", "Realtime requires a Qianwen group")
		return
	}
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		h.errorResponse(c, 401, "authentication_error", "Invalid user context")
		return
	}
	r := c.Request
	if !r.ProtoAtLeast(1, 1) || !httpguts.HeaderValuesContainsToken(r.Header.Values("Connection"), "upgrade") ||
		!httpguts.HeaderValuesContainsToken(r.Header.Values("Upgrade"), "websocket") {
		h.errorResponse(c, 426, "invalid_request_error", "WebSocket upgrade required")
		return
	}
	keys := r.Header.Values("Sec-WebSocket-Key")
	keyBytes, keyErr := base64.StdEncoding.DecodeString(strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key")))
	if r.Method != http.MethodGet || r.Header.Get("Sec-WebSocket-Version") != "13" || len(keys) != 1 || keyErr != nil || len(keyBytes) != 16 {
		h.errorResponse(c, 400, "invalid_request_error", "Invalid WebSocket handshake")
		return
	}
	// Reject browser cross-origin handshakes before dialing or acquiring leases.
	if origin := c.GetHeader("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !strings.EqualFold(u.Host, c.Request.Host) {
			h.errorResponse(c, 403, "permission_error", "Cross-origin realtime handshake rejected")
			return
		}
	}
	if len(c.Request.URL.Query()) != 1 || len(c.Request.URL.Query()["model"]) != 1 {
		h.errorResponse(c, 400, "unsupported_operation_error", "Only one model query is supported")
		return
	}
	if h.upstreamJobs == nil || !h.ensureResponsesDependencies(c, nil) {
		if !c.Writer.Written() {
			h.errorResponse(c, 503, "api_error", "Persistent realtime billing unavailable")
		}
		return
	}
	// Redis admission must not expire before our independent absolute deadline.
	if h.cfg != nil && h.cfg.Gateway.ConcurrencySlotTTLMinutes < 3 {
		h.errorResponse(c, 503, "api_error", "Realtime requires concurrency slot TTL of at least three minutes")
		return
	}
	model := c.Query("model")
	defer beginGatewayRequestPlan(c, h.gatewayService, key, model, "realtime", h.maxAccountSwitches)()
	if c.IsAborted() {
		return
	}
	// 入口前置 hold：媒体/音频/realtime/异步 job 在调用上游之前先按估算占用周期预算，
	// 结算时按实际消耗修正；没有周期预算的 Key 不产生额外工作（T3-2.2）。
	if !reserveGatewayRequestBudget(c, key, model, nil) {
		return
	}
	ctx, release, err := h.upstreamJobs.RegisterQianwenRealtime(c.Request.Context())
	if err != nil {
		h.errorResponse(c, 503, "api_error", "Application is draining")
		return
	}
	defer release()
	subscription, _ := middleware2.GetSubscriptionFromContext(c)
	eligible := func(ctx context.Context) error {
		return h.billingCacheService.CheckBillingEligibility(ctx, key.User, key, key.Group, subscription, service.QuotaPlatform(ctx, key))
	}
	if err := eligible(ctx); err != nil {
		status, code, message, _ := billingErrorDetails(err)
		h.errorResponse(c, status, code, message)
		return
	}
	// Use the user's configured general concurrency instead of a hardcoded 1;
	// the separate durable realtime admission lease still enforces per-user session limits.
	userSlot, err := h.concurrencyHelper.concurrencyService.AcquireUserSlot(ctx, subject.UserID, subject.Concurrency)
	if err != nil {
		h.errorResponse(c, 503, "api_error", "Concurrency store unavailable")
		return
	}
	if !userSlot.Acquired {
		h.errorResponse(c, 429, "rate_limit_error", "Realtime user concurrency limit reached")
		return
	}
	defer userSlot.ReleaseFunc()
	mapping, restricted := h.gatewayService.ResolveChannelMappingAndRestrict(ctx, key.GroupID, model)
	if restricted {
		h.errorResponse(c, 403, "permission_error", "Realtime model restricted by channel")
		return
	}
	// Realtime stays on the ingress-selected target for the session. An empty
	// explicit target keeps channel fallback; account aliases are mapped later.
	forwardModel := service.CompositeTargetForwardModel(ctx, nil, mapping, model)
	if targets, ok := service.CompositeRouteTargetsFromContext(ctx); ok {
		forwardModel = service.CompositeTargetForwardModel(ctx, &targets[0], mapping, model)
	} else if resolved, ok := service.ResolvedUpstreamModelFromContext(ctx); ok {
		forwardModel = resolved
	}
	ctx = service.WithOpenAIForwardModel(ctx, forwardModel, false)
	selection, _, err := h.gatewayService.SelectAccountWithSchedulerForCapability(ctx, key.GroupID, "", "", forwardModel, nil, service.OpenAIUpstreamTransportAny, service.OpenAIEndpointCapabilityChatCompletions, false, false, true, service.PlatformQianwen)
	if err != nil || selection == nil || selection.Account == nil {
		h.errorResponse(c, 503, "api_error", "No realtime account available")
		return
	}
	account := selection.Account
	if selection.Acquired && selection.ReleaseFunc != nil {
		defer selection.ReleaseFunc()
	} else {
		limit := account.Concurrency
		if limit <= 0 || limit > 2 {
			limit = 2
		}
		slot, slotErr := h.concurrencyHelper.concurrencyService.AcquireAccountSlot(ctx, account.ID, limit)
		if slotErr != nil {
			h.errorResponse(c, 503, "api_error", "Concurrency store unavailable")
			return
		}
		if !slot.Acquired {
			h.errorResponse(c, 429, "rate_limit_error", "Realtime account concurrency limit reached")
			return
		}
		defer slot.ReleaseFunc()
	}
	snapshot, err := service.QianwenRealtimeBillingSnapshot(ctx, key.Group, account, key, forwardModel, subscription)
	if err != nil {
		h.errorResponse(c, 422, "unsupported_operation_error", err.Error())
		return
	}
	snapshot.RequestedModel = model
	if requested, ok := service.RequestedPublicModelFromContext(ctx); ok {
		snapshot.RequestedModel = requested
	}
	if key.GroupID != nil {
		pricingAt := service.GatewayRequestPlanFromContext(ctx).Snapshot().PricingAt
		snapshot.RateMultiplier = h.gatewayService.ResolveUserGroupRateMultiplier(ctx, key.UserID, *key.GroupID, key.Group.RateMultiplier) * key.Group.PeakMultiplierAt(pricingAt)
	}
	session, err := h.upstreamJobs.StartQianwenRealtime(ctx, &service.UpstreamJob{Platform: service.PlatformQianwen, AccountID: account.ID, UserID: key.UserID, APIKeyID: key.ID, GroupID: key.GroupID, Billing: snapshot})
	if err != nil {
		status := 503
		if errors.Is(err, service.ErrQianwenRealtimeCapacity) {
			status = 429
		}
		h.errorResponse(c, status, "api_error", "Realtime session admission unavailable or full")
		return
	}
	finishCode := "session_closed"
	defer func() {
		persist, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := h.upstreamJobs.FinishQianwenRealtime(persist, session.PublicRequestID, finishCode); err != nil {
			requestLogger(c, "handler.qianwen_realtime").Error("persist realtime session closure", zap.String("failure_category", "persistence_unconfirmed"), zap.String("session_id", session.PublicRequestID))
		}
	}()
	dialCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	upstream, err := h.gatewayService.OpenQianwenRealtime(dialCtx, account, snapshot.Model)
	cancel()
	if err != nil {
		if writeGatewayTPMError(c, err) {
			return
		}
		finishCode = "handshake_failed"
		h.errorResponse(c, 502, "upstream_error", "DashScope realtime upstream handshake failed")
		return
	}
	defer upstream.Close()
	setOpsSelectedAccount(c, account.ID, account.Platform)
	c.Header("X-Request-ID", session.PublicRequestID)
	conn, err := ws.Accept(c.Writer, c.Request, &ws.AcceptOptions{CompressionMode: ws.CompressionDisabled})
	if err != nil {
		return
	}
	defer func() {
		if err := conn.CloseNow(); err != nil {
			slog.Debug("Qianwen realtime connection cleanup failed")
		}
	}()
	reqLog := requestLogger(c, "handler.qianwen_realtime")
	receipts := map[string]bool{}
	turn := 0
	var turnPlan *service.GatewayRequestPlan
	defer func() {
		if turnPlan != nil {
			turnPlan.Finalize(false)
		}
	}()
	err = service.RelayQianwenRealtime(ctx, conn, upstream, service.QianwenRealtimeCallbacks{
		BeforeCommit: func(turnCtx context.Context, text string) error {
			if err := eligible(turnCtx); err != nil {
				return errors.New("realtime billing eligibility rejected")
			}
			turn++
			if turnPlan != nil {
				turnPlan.Finalize(false)
			}
			spec := service.GatewayRequestPlanFromContext(ctx).Snapshot()
			spec.ExecutionID = session.PublicRequestID + ":" + strconv.Itoa(turn)
			spec.UpstreamModel = snapshot.Model
			_, turnPlan = h.gatewayService.CaptureRequestTurn(ctx, spec)
			turnCtx = service.WithGatewayRequestPlan(turnCtx, turnPlan)
			if err := h.auditQianwenRealtimeTurn(turnCtx, c, reqLog, key, subject, model, text, turn); err != nil {
				return err
			}
			if err := h.upstreamJobs.MarkQianwenRealtimePending(turnCtx, session.PublicRequestID); err != nil {
				return err
			}
			finishCode = "usage_pending"
			return nil
		},
		Receipt: func(turnCtx context.Context, id string, usage []byte, status string) error {
			persist, cancel := context.WithTimeout(context.WithoutCancel(turnCtx), 5*time.Second)
			defer cancel()
			job, err := h.upstreamJobs.RecordQianwenRealtimeTurn(persist, session, id, usage, status)
			if err != nil {
				return err
			}
			// A terminal review receipt is durably retained, not free usage.
			// Let the provider's completion reach the client; unresolved writes
			// and receipts still awaiting settlement remain relay failures.
			reviewRetained := job.Terminal() && (job.ErrorCode == "settlement_needs_review" || job.ErrorCode == "unsupported_usage")
			if job.ChargedUsageLogID == nil && !reviewRetained {
				finishCode = "settlement_pending"
				if job.Terminal() {
					finishCode = job.ErrorCode
				}
				return errors.New("realtime receipt retained pending settlement")
			}
			if !receipts[id] {
				if err = h.upstreamJobs.AcknowledgeQianwenRealtimeReceipt(persist, session.PublicRequestID); err != nil {
					return err
				}
				receipts[id] = true
				finishCode = "session_closed"
				if reviewRetained {
					finishCode = "settlement_needs_review"
				}
			}
			return nil
		},
	})
	if err != nil {
		_ = conn.Close(ws.StatusPolicyViolation, "Realtime session ended; inspect session and turn receipts")
	}
}

func (h *OpenAIGatewayHandler) auditQianwenRealtimeTurn(ctx context.Context, c *gin.Context, reqLog *zap.Logger, key *service.APIKey, subject middleware2.AuthSubject, model, text string, turn int) error {
	// HTTP audit completion is request-scoped; a realtime request contains many
	// turns. Use the established WS stage and bind moderation to the relay's
	// deadline without mutating the original Gin request context.
	auditContext := c.Copy()
	auditContext.Request = c.Request.WithContext(ctx)
	auditContext.Set(securityAuditWSTurnContextKey, turn)
	stage := "subsequent_turn"
	if turn == 1 {
		stage = "first_turn"
	}
	audit, _ := json.Marshal(gin.H{"model": model, "messages": []any{gin.H{"role": "user", "content": text}}})
	if decision := h.checkSecurityAuditStage(auditContext, reqLog, key, subject, service.ContentModerationProtocolOpenAIChat, model, audit, stage); decision != nil && !decision.AllowNextStage {
		return errors.New("realtime content rejected by security audit")
	}
	return nil
}
