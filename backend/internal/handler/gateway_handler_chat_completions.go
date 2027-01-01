package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/modules/policy"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/ip"
	middleware2 "github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/server/middleware"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
)

// ChatCompletions handles OpenAI Chat Completions API endpoint for Anthropic platform groups.
// POST /v1/chat/completions
// This converts Chat Completions requests to Anthropic format (via Responses format chain),
// forwards to Anthropic upstream, and converts responses back to Chat Completions format.
func (h *GatewayHandler) ChatCompletions(c *gin.Context) {
	streamStarted := false

	requestStart := time.Now()

	apiKey, ok := middleware2.GetAPIKeyFromContext(c)
	if !ok {
		h.chatCompletionsErrorResponse(c, http.StatusUnauthorized, "authentication_error", "Invalid API key")
		return
	}

	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		h.chatCompletionsErrorResponse(c, http.StatusInternalServerError, "api_error", "User context not found")
		return
	}
	reqLog := requestLogger(
		c,
		"handler.gateway.chat_completions",
		zap.Int64("user_id", subject.UserID),
		zap.Int64("api_key_id", apiKey.ID),
		zap.Any("group_id", apiKey.GroupID),
	)

	// Read request body
	body, err := readLenientJSONRequestBodyWithPrealloc(c.Request, h.cfg)
	if err != nil {
		if maxErr, ok := extractMaxBytesError(err); ok {
			h.chatCompletionsErrorResponse(c, http.StatusRequestEntityTooLarge, "invalid_request_error", buildBodyTooLargeMessage(maxErr.Limit))
			return
		}
		h.chatCompletionsErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "Failed to read request body")
		return
	}

	if len(body) == 0 {
		h.chatCompletionsErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "Request body is empty")
		return
	}

	setOpsRequestContext(c, "", false)

	// Validate JSON
	if !gjson.ValidBytes(body) {
		logRequestBodyParseFailure(reqLog, body, nil)
		h.chatCompletionsErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "Failed to parse request body")
		return
	}

	// Extract model and stream
	modelResult := gjson.GetBytes(body, "model")
	if !modelResult.Exists() || modelResult.Type != gjson.String || modelResult.String() == "" {
		h.chatCompletionsErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "model is required")
		return
	}
	reqModel := modelResult.String()
	finishExecution, admitted := beginJournaledExecution(c, h.gatewayService, apiKey, reqModel, "chat_completions", body, h.maxAccountSwitches, h.chatCompletionsErrorResponse, h.maxAccountSwitchesGemini)
	defer finishExecution()
	if !admitted {
		return
	}
	bindRequestedReasoningEffort(c, body, reqModel)
	ensureCompositeTargetPlatform(c, apiKey, reqModel)
	if !compositeTargetPlatformResolved(c, apiKey, reqModel) {
		h.chatCompletionsErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "Model is not supported by composite groups")
		return
	}
	reqStream, ok := parseOpenAICompatibleStream(body)
	if !ok {
		h.chatCompletionsErrorResponse(c, http.StatusBadRequest, "invalid_request_error", invalidStreamFieldTypeMessage)
		return
	}
	if service.IsGPTImageGenerationModel(reqModel) {
		h.chatCompletionsErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "This model is not supported on the Chat Completions endpoint")
		return
	}
	reqLog = reqLog.With(zap.String("model", reqModel), zap.Bool("stream", reqStream))

	setOpsRequestContext(c, reqModel, reqStream)
	setOpsEndpointContext(c, "", int16(service.RequestTypeFromLegacy(reqStream, false)))
	pricingCtx, pricingAt := service.WithGatewayTokenRequestPricing(c.Request.Context())
	c.Request = c.Request.WithContext(pricingCtx)

	// 解析渠道级模型映射
	channelMapping, _ := h.gatewayService.ResolveChannelMappingAndRestrict(c.Request.Context(), apiKey.GroupID, reqModel)

	// Claude Code only restriction
	if apiKey.Group != nil && apiKey.Group.ClaudeCodeOnly {
		h.chatCompletionsErrorResponse(c, http.StatusForbidden, "permission_error",
			"This group is restricted to Claude Code clients (/v1/messages only)")
		return
	}

	if decision := h.checkSecurityAudit(c, reqLog, apiKey, subject, service.ContentModerationProtocolOpenAIChat, reqModel, body); decision != nil && !decision.AllowNextStage {
		h.openAISecurityAuditError(c, decision)
		return
	}

	// Error passthrough binding
	if h.errorPassthroughService != nil {
		service.BindErrorPassthroughService(c, h.errorPassthroughService)
	}

	subscription, _ := middleware2.GetSubscriptionFromContext(c)

	service.SetOpsLatencyMs(c, service.OpsAuthLatencyMsKey, time.Since(requestStart).Milliseconds())

	userReleaseFunc, err := h.concurrencyHelper.AcquireUserSlotWithWait(c, subject.UserID, subject.Concurrency, reqStream, &streamStarted)
	if err != nil {
		reqLog.Warn("gateway.cc.user_slot_acquire_failed", zap.Error(err))
		h.handleConcurrencyError(c, err, "user", streamStarted)
		return
	}
	userReleaseFunc = wrapReleaseOnDone(c.Request.Context(), userReleaseFunc)
	if userReleaseFunc != nil {
		defer userReleaseFunc()
	}

	// 2. Re-check billing
	if err := h.billingCacheService.CheckBillingEligibility(c.Request.Context(), apiKey.User, apiKey, apiKey.Group, subscription, service.QuotaPlatform(c.Request.Context(), apiKey)); err != nil {
		reqLog.Info("gateway.cc.billing_check_failed", zap.Error(err))
		status, code, message, _ := billingErrorDetails(err)
		writeAdmissionRejectionHeaders(c, err)
		h.chatCompletionsErrorResponse(c, status, code, message)
		return
	}

	// Period budget hold: insufficient budget is rejected before the upstream.
	if !reserveGatewayRequestBudget(c, apiKey, reqModel, body) {
		return
	}

	// Parse request for session hash
	bodyRef := service.NewRequestBodyRef(body)
	parsedReq, _ := service.ParseGatewayRequest(bodyRef, "chat_completions")
	if parsedReq == nil {
		parsedReq = &service.ParsedRequest{Model: reqModel, Stream: reqStream, Body: bodyRef}
	}
	parsedReq.SessionContext = &service.SessionContext{
		ClientIP:  ip.GetClientIP(c),
		UserAgent: c.GetHeader("User-Agent"),
		APIKeyID:  apiKey.ID,
	}
	sessionHash := h.gatewayService.GenerateRequestSessionHash(c.Request.Context(), parsedReq, service.ExplicitRequestSessionID(c, body))
	groupPlatform := effectiveAPIKeyPlatform(c, apiKey)
	selectionSessionHash := gatewayStickySessionKey(groupPlatform, sessionHash)
	_, hasBoundSession := h.prefetchStickySessionBinding(c, apiKey.GroupID, selectionSessionHash)
	// 3. Account selection + failover loop
	fs := NewFailoverState(h.maxAccountSwitches, hasBoundSession)
	if groupPlatform == service.PlatformGemini {
		fs = NewFailoverState(h.maxAccountSwitchesGemini, hasBoundSession)
	}
	if h.gatewayService != nil && h.gatewayService.IsSingleAntigravityAccountGroup(c.Request.Context(), apiKey.GroupID) {
		c.Request = c.Request.WithContext(service.WithSingleAccountRetry(c.Request.Context(), true, h.metadataBridgeEnabled()))
	}

	sessionSlotAccounts := make(map[int64]*service.Account)
	sessionSlotHashes := make(map[int64]string)
	upstreamServedSession := false
	defer func() {
		if upstreamServedSession {
			return
		}
		for id, acc := range sessionSlotAccounts {
			h.gatewayService.ReleaseAccountSession(context.Background(), acc, sessionSlotHashes[id])
		}
	}()

	for {
		if failoverClientGone(c) {
			return
		}
		selectContext := service.WithCompositeStickySession(fs.compositeSelectionContext(c.Request.Context()), selectionSessionHash)
		attemptTarget, hasAttemptTarget, targetErr := h.gatewayService.CompositeTargetForAttempt(
			service.WithCompositeTargetAdvancement(selectContext), apiKey.GroupID)
		if targetErr != nil {
			h.chatCompletionsErrorResponse(c, http.StatusBadRequest, "invalid_request_error", targetErr.Error())
			return
		}
		if hasAttemptTarget {
			selectContext = service.WithCompositeTargetSelectionContext(selectContext, attemptTarget)
			groupPlatform = attemptTarget.TargetPlatform
			selectionSessionHash = gatewayStickySessionKey(groupPlatform, sessionHash)
		}
		c.Request = c.Request.WithContext(selectContext)
		selection, err := h.gatewayService.SelectAccountWithLoadAwareness(service.WithCompositeTargetAdvancement(selectContext), apiKey.GroupID, selectionSessionHash, reqModel, fs.FailedAccountIDs, "", int64(0))
		if err != nil {
			if errors.Is(err, policy.NativePolicyDenied) {
				h.chatCompletionsErrorResponse(c, policy.NativePolicyDenied.Status, "permission_error", policy.NativePolicyDenied.Reason+": "+policy.NativePolicyDenied.Message)
				return
			}
			if failoverClientGone(c) {
				reqLog.Info("gateway.cc.account_select_aborted_client_disconnected", zap.Error(err))
				return
			}
			if len(fs.FailedAccountIDs) == 0 {
				cls := classifyNoAccountSelectionErrorFromGin(c, h.gatewayService, apiKey, reqModel, reqModel, groupPlatform, err)
				if !cls.ModelNotFound {
					markOpsRoutingCapacityLimitedIfNoAvailable(c, err)
				}
				message := cls.Message
				if !cls.ModelNotFound {
					message = "No available accounts: " + err.Error()
				}
				h.chatCompletionsErrorResponse(c, cls.Status, cls.ErrType, message)
				return
			}
			action := fs.HandleSelectionExhausted(c.Request.Context())
			switch action {
			case FailoverContinue:
				c.Request = c.Request.WithContext(service.WithSingleAccountRetry(c.Request.Context(), true, h.metadataBridgeEnabled()))
				continue
			case FailoverCanceled:
				failoverClientGone(c)
				return
			default:
				if fs.LastFailoverErr != nil {
					h.handleCCFailoverExhausted(c, fs.LastFailoverErr, streamStarted)
				} else {
					h.chatCompletionsErrorResponse(c, http.StatusBadGateway, "server_error", "All available accounts exhausted")
				}
				return
			}
		}
		if selection.CompositeTarget != nil {
			c.Request = c.Request.WithContext(service.WithCompositeTargetSelectionContext(c.Request.Context(), *selection.CompositeTarget))
			groupPlatform = selection.CompositeTarget.TargetPlatform
		}
		account := selection.Account
		setOpsSelectedAccount(c, account.ID, account.Platform)
		sessionSlotAccounts[account.ID] = account
		sessionSlotHashes[account.ID] = selectionSessionHash

		// 4. Acquire account concurrency slot
		accountReleaseFunc := selection.ReleaseFunc
		if !selection.Acquired {
			if selection.WaitPlan == nil {
				markOpsRoutingCapacityLimited(c)
				h.chatCompletionsErrorResponse(c, http.StatusServiceUnavailable, "api_error", "No available accounts")
				return
			}
			releaseWait, queueFull := h.beginAccountWait(c, account.ID, selection.WaitPlan.MaxWaiting)
			if queueFull {
				reqLog.Info("gateway.cc.account_wait_queue_full",
					zap.Int64("account_id", account.ID),
					zap.Int("max_waiting", selection.WaitPlan.MaxWaiting),
				)
				h.chatCompletionsErrorResponse(c, http.StatusTooManyRequests, "rate_limit_error", "Too many pending requests, please retry later")
				return
			}
			accountReleaseFunc, err = h.concurrencyHelper.AcquireAccountSlotWithWaitTimeout(
				c,
				account.ID,
				selection.WaitPlan.MaxConcurrency,
				selection.WaitPlan.Timeout,
				reqStream,
				&streamStarted,
			)
			releaseWait()
			if err != nil {
				reqLog.Warn("gateway.cc.account_slot_acquire_failed", zap.Int64("account_id", account.ID), zap.Error(err))
				h.handleConcurrencyError(c, err, "account", streamStarted)
				return
			}
		}
		// 终检与准入后绑定使用选号结果携带的门（见 responses 同名注释）。
		admissionCtx := service.ContextWithSelectionProfitGate(c.Request.Context(), selection)
		latest, vetoed, reason := h.gatewayService.GatewayProfitControlVetoLatest(admissionCtx, account)
		if vetoed {
			if accountReleaseFunc != nil {
				accountReleaseFunc()
			}
			reqLog.Debug("gateway.cc.account_slot_profit_vetoed", zap.Int64("account_id", account.ID), zap.String("reason", reason))
			if fs.RecordProfitVeto(account.ID) == FailoverExhausted {
				reqLog.Warn("gateway.cc.profit_veto_attempts_exhausted", zap.Int("profit_veto_count", fs.ProfitVetoCount()))
				h.chatCompletionsErrorResponse(c, http.StatusServiceUnavailable, "api_error", profitVetoExhaustedMessage)
				return
			}
			h.gatewayService.ReleaseAccountSession(context.Background(), account, sessionSlotHashes[account.ID])
			delete(sessionSlotAccounts, account.ID)
			delete(sessionSlotHashes, account.ID)
			continue
		}
		account = latest
		selection.Account = latest
		if groupPlatform == service.PlatformGemini && !geminiGroupAccountForwardable(account) {
			if accountReleaseFunc != nil {
				accountReleaseFunc()
			}
			h.gatewayService.ReleaseAccountSession(context.Background(), account, sessionSlotHashes[account.ID])
			delete(sessionSlotAccounts, account.ID)
			delete(sessionSlotHashes, account.ID)
			fs.FailedAccountIDs[account.ID] = struct{}{}
			continue
		}
		sessionSlotAccounts[account.ID] = account
		sessionSlotHashes[account.ID] = selectionSessionHash
		if shouldBindStickySessionAfterAdmission(selection) {
			if err := h.gatewayService.BindStickySessionAfterProfitAdmission(service.WithSelectionStickyTTL(admissionCtx, selection), apiKey.GroupID, selectionSessionHash, account.ID); err != nil {
				reqLog.Warn("gateway.cc.bind_sticky_session_after_profit_admission_failed", zap.Int64("account_id", account.ID), zap.Error(err))
			}
		}
		accountReleaseFunc = wrapReleaseOnDone(c.Request.Context(), accountReleaseFunc)

		// 5. Forward request
		writerSizeBeforeForward := c.Writer.Size()
		if fs.ForceCacheBilling {
			c.Request = c.Request.WithContext(service.WithForceCacheBilling(c.Request.Context()))
		}
		forwardBody := body
		forwardModel := service.CompositeTargetForwardModel(c.Request.Context(), selection.CompositeTarget, channelMapping, reqModel)
		if forwardModel != reqModel {
			forwardBody = h.gatewayService.ReplaceModelInBody(body, forwardModel)
		}
		var result *service.ForwardResult
		var compatibleResult *service.OpenAIForwardResult
		setActualUpstreamEndpoint(c, "")
		// Composite failover may cross adapter families after the ingress
		// handler was chosen. Use the selected target's wire format and meter.
		if compatibleCompositeAdapter(apiKey, account, "chat") {
			if h.openAIGatewayService == nil {
				if accountReleaseFunc != nil {
					accountReleaseFunc()
				}
				h.chatCompletionsErrorResponse(c, http.StatusServiceUnavailable, "api_error", "Chat service unavailable")
				return
			}
			capped, _, policyErr := applyOpenAIReasoningEffortPolicyForRequest(c, apiKey, forwardBody)
			if policyErr != nil {
				if accountReleaseFunc != nil {
					accountReleaseFunc()
				}
				respondOpenAIReasoningEffortPolicyError(c, policyErr, h.chatCompletionsErrorResponse)
				return
			}
			compatibleResult, err = h.openAIGatewayService.ForwardAsChatCompletions(c.Request.Context(), c, account, capped, "", "")
			var usageErr *service.RawChatUsageError
			if compatibleResult == nil && errors.As(err, &usageErr) {
				compatibleResult = usageErr.Result
			}
		} else if account.Platform == service.PlatformGemini {
			if h.geminiCompatService == nil {
				h.chatCompletionsErrorResponse(c, http.StatusBadGateway, "upstream_error", "Gemini compatibility service is not configured")
				if accountReleaseFunc != nil {
					accountReleaseFunc()
				}
				return
			}
			result, err = h.geminiCompatService.ForwardAsChatCompletions(c.Request.Context(), c, account, forwardBody)
		} else if shouldUseAntigravityCompat(account) {
			if h.antigravityGatewayService == nil {
				h.chatCompletionsErrorResponse(c, http.StatusBadGateway, "upstream_error", "Antigravity compatibility service is not configured")
				if accountReleaseFunc != nil {
					accountReleaseFunc()
				}
				return
			}
			setActualUpstreamEndpoint(c, EndpointAntigravityGenerateContent)
			result, err = h.antigravityGatewayService.ForwardAsChatCompletions(service.WithAntigravityForwardSession(c.Request.Context(), hasBoundSession, derefGroupID(apiKey.GroupID), selectionSessionHash), c, account, forwardBody, parsedReq)
		} else {
			if account.IsCursor() {
				if account.Type == service.AccountTypeUpstream {
					setActualUpstreamEndpoint(c, EndpointChatCompletions)
				} else {
					setActualUpstreamEndpoint(c, "/agent.v1.AgentService/Run")
				}
				result, err = h.cursorGatewayService.ForwardAsChatCompletions(c.Request.Context(), c, account, forwardBody)
			} else {
				result, err = h.gatewayService.ForwardAsChatCompletions(c.Request.Context(), c, account, forwardBody, parsedReq)
			}
		}

		if accountReleaseFunc != nil {
			accountReleaseFunc()
		}

		submitUsage := func() {
			if compatibleResult != nil {
				h.recordCompatibleAttempt(c, compatibleResult, account, apiKey, subscription, pricingAt, channelMapping, reqModel, body)
				return
			}
			// Capture metadata before submitting to the worker.
			userAgent := c.GetHeader("User-Agent")
			clientIP := ip.GetClientIP(c)
			requestPayloadHash := service.HashUsageRequestPayload(body)
			inboundEndpoint := GetInboundEndpoint(c)
			upstreamEndpoint := GetUpstreamEndpoint(c, account.Platform)

			quotaPlatform := service.QuotaPlatform(c.Request.Context(), apiKey)
			sessionID := service.ExtractClientSessionID(c)

			if result == nil {
				return
			}
			stampForwardRequestedReasoningEffort(result, service.RequestedReasoningEffortFromContext(c.Request.Context()))
			channelUsageFields := clientRequestedUsageFields(c, channelMapping, reqModel, result.UpstreamModel)
			forceCacheBilling := fs.ForceCacheBilling
			h.submitMandatoryUsageRecordTask(c.Request.Context(), func(ctx context.Context) {
				if err := h.gatewayService.RecordUsage(ctx, &service.RecordUsageInput{
					Result:             result,
					QuotaPlatform:      quotaPlatform,
					APIKey:             apiKey,
					User:               apiKey.User,
					Account:            account,
					Subscription:       subscription,
					PricingAt:          pricingAt,
					InboundEndpoint:    inboundEndpoint,
					UpstreamEndpoint:   upstreamEndpoint,
					UserAgent:          userAgent,
					IPAddress:          clientIP,
					RequestPayloadHash: requestPayloadHash,
					ForceCacheBilling:  forceCacheBilling,
					APIKeyService:      h.apiKeyService,
					SessionID:          sessionID,
					ChannelUsageFields: channelUsageFields,
				}); err != nil {
					reqLog.Error("gateway.cc.record_usage_failed",
						zap.Int64("account_id", account.ID),
						zap.Error(err),
					)
				}
			})
		}

		if err != nil {
			if compatibleResult != nil || forwardResultHasObservedUsage(result) {
				submitUsage()
				upstreamServedSession = true
			}
			if writeGatewayAdmissionRequestError(c, err) {
				return
			}
			var failoverErr *service.UpstreamFailoverError
			if errors.As(err, &failoverErr) {
				// Heartbeat-only SSE bytes are not semantic output, so Chat Completions
				// must keep the same failover window as Messages and Responses.
				action := fs.handleHTTPFailure(c, h.gatewayService, account, writerSizeBeforeForward, failoverErr)
				streamStarted = streamStarted || streamTransportCommitted(c)
				switch action {
				case FailoverContinue:
					h.gatewayService.ReleaseAccountSession(context.Background(), account, sessionSlotHashes[account.ID])
					delete(sessionSlotAccounts, account.ID)
					delete(sessionSlotHashes, account.ID)
					continue
				case FailoverExhausted:
					h.handleCCFailoverExhausted(c, fs.LastFailoverErr, streamStarted)
					return
				case FailoverCanceled:
					failoverClientGone(c)
					return
				}
			}
			// failoverClientGone must run first: it records 499 when nothing was written.
			if failoverClientGone(c) || errors.Is(err, context.Canceled) {
				reqLog.Info("gateway.cc.forward_aborted_client_disconnected",
					zap.Int64("account_id", account.ID),
					zap.Error(err),
				)
				return
			}
			upstreamErrorAlreadyCommunicated := gatewayForwardErrorAlreadyCommunicated(c, writerSizeBeforeForward, err)
			wroteFallback := false
			if !upstreamErrorAlreadyCommunicated {
				wroteFallback = h.ensureForwardErrorResponse(c, streamStarted)
			}
			reqLog.Error("gateway.cc.forward_failed",
				zap.Int64("account_id", account.ID),
				zap.Bool("fallback_error_response_written", wroteFallback),
				zap.Bool("upstream_error_response_already_written", upstreamErrorAlreadyCommunicated),
				zap.Error(err),
			)
			return
		}

		submitUsage()
		upstreamServedSession = true
		return
	}
}

// chatCompletionsErrorResponse writes an error in OpenAI Chat Completions format.
func (h *GatewayHandler) chatCompletionsErrorResponse(c *gin.Context, status int, errType, message string) {
	if streamTransportCommitted(c) {
		writeGatewayStreamTerminal(c, status, errType, "", message)
		return
	}
	emitGatewayTerminal(c, func() {
		c.JSON(status, gin.H{
			"error": gin.H{
				"type":    errType,
				"message": message,
			},
		})
	})
}

// handleCCFailoverExhausted writes a failover-exhausted error in CC format.
func (h *GatewayHandler) handleCCFailoverExhausted(c *gin.Context, lastErr *service.UpstreamFailoverError, streamStarted bool) {
	service.SelectOpsFailover(c, lastErr)
	if writeExhaustedGatewayTPM(c, lastErr, streamStarted) {
		return
	}
	writeError := func(status int, code, message string) {
		if streamStarted {
			h.handleStreamingAwareError(c, status, code, message, true)
		} else {
			h.chatCompletionsErrorResponse(c, status, code, message)
		}
	}
	if lastErr != nil && lastErr.Reason == service.CursorPickerUnavailableReason {
		writeError(lastErr.ClientStatusCode, "server_error", lastErr.ClientMessage)
		return
	}
	if mapped := mapRequestFailure(c, lastErr, "server_error"); mapped != nil {
		writeError(mapped.status, mapped.code, mapped.message)
		return
	}
	if lastErr != nil && lastErr.Reason == service.CursorAccountAuthFailedReason {
		writeError(h.mapUpstreamError(lastErr.StatusCode))
		return
	}
	if streamStarted {
		if c.Writer.Size() <= 0 || gatewayStreamHasOnlyHeartbeats(c) || attemptResponse(c) != nil {
			statusCode := http.StatusBadGateway
			if lastErr != nil && lastErr.StatusCode > 0 {
				statusCode = lastErr.StatusCode
			}
			writeError(h.mapUpstreamError(statusCode))
		}
		return
	}
	if lastErr != nil && lastErr.IsCredentialFailure() {
		status, message := credentialFailoverClientResponse(lastErr)
		h.chatCompletionsErrorResponse(c, status, "server_error", message)
		return
	}
	if lastErr != nil && lastErr.IsOpenAICapacityShed() && strings.TrimSpace(lastErr.ClientMessage) != "" {
		status := lastErr.ClientStatusCode
		if status <= 0 {
			status = http.StatusServiceUnavailable
		}
		h.chatCompletionsErrorResponse(c, status, "server_error", lastErr.ClientMessage)
		return
	}
	statusCode := http.StatusBadGateway
	if lastErr != nil && lastErr.StatusCode > 0 {
		statusCode = lastErr.StatusCode
	}
	if lastErr != nil && service.IsOpenAISilentRefusalErrorBody(lastErr.ResponseBody) {
		service.SetOpsUpstreamError(c, statusCode, service.OpenAISilentRefusalClientMessage(), "")
		h.chatCompletionsErrorResponse(c, http.StatusBadGateway, "upstream_error", service.OpenAISilentRefusalClientMessage())
		return
	}
	if lastErr != nil {
		copyFailoverRetryAfter(c, lastErr.ResponseHeaders, statusCode, h.cfg)
	}
	h.chatCompletionsErrorResponse(c, statusCode, "server_error", "All available accounts exhausted")
}
