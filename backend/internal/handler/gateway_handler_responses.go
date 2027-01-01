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

// Responses handles OpenAI Responses API endpoint for Anthropic platform groups.
// POST /v1/responses
// This converts Responses API requests to Anthropic format, forwards to Anthropic
// upstream, and converts responses back to Responses format.
func (h *GatewayHandler) Responses(c *gin.Context) {
	streamStarted := false

	requestStart := time.Now()

	apiKey, ok := middleware2.GetAPIKeyFromContext(c)
	if !ok {
		h.responsesErrorResponse(c, http.StatusUnauthorized, "authentication_error", "Invalid API key")
		return
	}

	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		h.responsesErrorResponse(c, http.StatusInternalServerError, "api_error", "User context not found")
		return
	}
	reqLog := requestLogger(
		c,
		"handler.gateway.responses",
		zap.Int64("user_id", subject.UserID),
		zap.Int64("api_key_id", apiKey.ID),
		zap.Any("group_id", apiKey.GroupID),
	)

	// Read request body
	body, err := readLenientJSONRequestBodyWithPrealloc(c.Request, h.cfg)
	if err != nil {
		if maxErr, ok := extractMaxBytesError(err); ok {
			h.responsesErrorResponse(c, http.StatusRequestEntityTooLarge, "invalid_request_error", buildBodyTooLargeMessage(maxErr.Limit))
			return
		}
		h.responsesErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "Failed to read request body")
		return
	}

	if len(body) == 0 {
		h.responsesErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "Request body is empty")
		return
	}

	setOpsRequestContext(c, "", false)

	// Validate JSON
	if !gjson.ValidBytes(body) {
		logRequestBodyParseFailure(reqLog, body, nil)
		h.responsesErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "Failed to parse request body")
		return
	}

	// Extract model and stream using gjson (like OpenAI handler)
	modelResult := gjson.GetBytes(body, "model")
	if !modelResult.Exists() || modelResult.Type != gjson.String || modelResult.String() == "" {
		h.responsesErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "model is required")
		return
	}
	reqModel := modelResult.String()
	finishExecution, admitted := beginResponsesExecution(c, h.gatewayService, apiKey, reqModel, body, h.maxAccountSwitches, h.responsesErrorResponse, h.maxAccountSwitchesGemini)
	defer finishExecution()
	if !admitted {
		return
	}
	bindRequestedReasoningEffort(c, body, reqModel)
	ensureCompositeTargetPlatform(c, apiKey, reqModel)
	if !compositeTargetPlatformResolved(c, apiKey, reqModel) {
		h.responsesErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "Model is not supported by composite groups")
		return
	}
	reqStream, ok := parseOpenAICompatibleStream(body)
	if !ok {
		h.responsesErrorResponse(c, http.StatusBadRequest, "invalid_request_error", invalidStreamFieldTypeMessage)
		return
	}
	reqLog = reqLog.With(zap.String("model", reqModel), zap.Bool("stream", reqStream))

	setOpsRequestContext(c, reqModel, reqStream)
	setOpsEndpointContext(c, "", int16(service.RequestTypeFromLegacy(reqStream, false)))
	requestCtx := c.Request.Context()
	// 定价上下文无条件装配：/v1/responses 是 token 计费端点，声明生图工具的
	// 混合请求同样按 token 计费（外加图片部分），其 token 利润保护不因请求体
	// 里的任何工具声明（含 Codex 被动 image_gen namespace）而关闭。生图意图
	// 仅用于能力路由与图片计费；独立图片/视频端点才在利润门范围之外。
	requestCtx, pricingAt := service.WithGatewayTokenRequestPricing(requestCtx)
	if service.IsImageGenerationIntentForPlatform("/v1/responses", reqModel, body, openAICompatibleRequestPlatform(c.Request.Context(), apiKey)) {
		requestCtx = service.WithOpenAIImageGenerationIntent(requestCtx)
	}
	c.Request = c.Request.WithContext(requestCtx)

	// 解析渠道级模型映射
	channelMapping, _ := h.gatewayService.ResolveChannelMappingAndRestrict(requestCtx, apiKey.GroupID, reqModel)

	// Claude Code only restriction:
	// /v1/responses is never a Claude Code endpoint.
	// When claude_code_only is enabled, this endpoint is rejected.
	// The existing service-layer checkClaudeCodeRestriction handles degradation
	// to fallback groups when the Forward path calls SelectAccountForModelWithExclusions.
	// Here we just reject at handler level since /v1/responses clients can't be Claude Code.
	if apiKey.Group != nil && apiKey.Group.ClaudeCodeOnly {
		h.responsesErrorResponse(c, http.StatusForbidden, "permission_error",
			"This group is restricted to Claude Code clients (/v1/messages only)")
		return
	}

	if decision := h.checkSecurityAudit(c, reqLog, apiKey, subject, service.ContentModerationProtocolOpenAIResponses, reqModel, body); decision != nil && !decision.AllowNextStage {
		h.responsesSecurityAuditError(c, decision)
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
		reqLog.Warn("gateway.responses.user_slot_acquire_failed", zap.Error(err))
		h.handleConcurrencyError(c, err, "user", streamStarted)
		return
	}
	userReleaseFunc = wrapReleaseOnDone(c.Request.Context(), userReleaseFunc)
	if userReleaseFunc != nil {
		defer userReleaseFunc()
	}

	// 2. Re-check billing
	if err := h.billingCacheService.CheckBillingEligibility(requestCtx, apiKey.User, apiKey, apiKey.Group, subscription, service.QuotaPlatform(requestCtx, apiKey)); err != nil {
		reqLog.Info("gateway.responses.billing_check_failed", zap.Error(err))
		status, code, message, _ := billingErrorDetails(err)
		writeAdmissionRejectionHeaders(c, err)
		h.responsesErrorResponse(c, status, code, message)
		return
	}

	// Period budget hold: insufficient budget is rejected before the upstream.
	if !reserveGatewayRequestBudget(c, apiKey, reqModel, body) {
		return
	}

	// Parse request for session hash
	bodyRef := service.NewRequestBodyRef(body)
	parsedReq, _ := service.ParseGatewayRequest(bodyRef, "responses")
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
	fs := NewFailoverState(gatewayAccountSwitchLimit(groupPlatform, h.maxAccountSwitches, h.maxAccountSwitchesGemini), hasBoundSession)
	if h.gatewayService != nil && h.gatewayService.IsSingleAntigravityAccountGroup(c.Request.Context(), apiKey.GroupID) {
		c.Request = c.Request.WithContext(service.WithSingleAccountRetry(c.Request.Context(), true, h.metadataBridgeEnabled()))
		requestCtx = c.Request.Context()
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
		selectContext := service.WithCompositeStickySession(fs.compositeSelectionContext(requestCtx), selectionSessionHash)
		attemptTarget, hasAttemptTarget, targetErr := h.gatewayService.CompositeTargetForAttempt(
			service.WithCompositeTargetAdvancement(selectContext), apiKey.GroupID)
		if targetErr != nil {
			h.responsesErrorResponse(c, http.StatusBadRequest, "invalid_request_error", targetErr.Error())
			return
		}
		if hasAttemptTarget {
			selectContext = service.WithCompositeTargetSelectionContext(selectContext, attemptTarget)
			groupPlatform = attemptTarget.TargetPlatform
			selectionSessionHash = gatewayStickySessionKey(groupPlatform, sessionHash)
		}
		c.Request = c.Request.WithContext(selectContext)
		requestCtx = selectContext
		selection, err := h.gatewayService.SelectAccountWithLoadAwareness(service.WithCompositeTargetAdvancement(selectContext), apiKey.GroupID, selectionSessionHash, reqModel, fs.FailedAccountIDs, "", int64(0))
		if err != nil {
			if errors.Is(err, policy.NativePolicyDenied) {
				h.responsesErrorResponse(c, policy.NativePolicyDenied.Status, "permission_error", policy.NativePolicyDenied.Reason+": "+policy.NativePolicyDenied.Message)
				return
			}
			if failoverClientGone(c) {
				reqLog.Info("gateway.responses.account_select_aborted_client_disconnected", zap.Error(err))
				return
			}
			if len(fs.FailedAccountIDs) == 0 {
				cls := classifyNoAccountSelectionErrorFromGin(c, h.gatewayService, apiKey, reqModel, reqModel, effectiveAPIKeyPlatform(c, apiKey), err)
				if !cls.ModelNotFound {
					markOpsRoutingCapacityLimitedIfNoAvailable(c, err)
				}
				message := cls.Message
				if !cls.ModelNotFound {
					message = "No available accounts: " + err.Error()
				}
				h.responsesErrorResponse(c, cls.Status, cls.ErrType, message)
				return
			}
			action := fs.HandleSelectionExhausted(requestCtx)
			switch action {
			case FailoverContinue:
				c.Request = c.Request.WithContext(service.WithSingleAccountRetry(c.Request.Context(), true, h.metadataBridgeEnabled()))
				requestCtx = c.Request.Context()
				continue
			case FailoverCanceled:
				failoverClientGone(c)
				return
			default:
				if fs.LastFailoverErr != nil {
					h.handleResponsesFailoverExhausted(c, fs.LastFailoverErr, streamStarted)
				} else {
					h.responsesErrorResponse(c, http.StatusBadGateway, "server_error", "All available accounts exhausted")
				}
				return
			}
		}
		if selection.CompositeTarget != nil {
			c.Request = c.Request.WithContext(service.WithCompositeTargetSelectionContext(c.Request.Context(), *selection.CompositeTarget))
			requestCtx = service.WithCompositeTargetSelectionContext(requestCtx, *selection.CompositeTarget)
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
				h.responsesErrorResponse(c, http.StatusServiceUnavailable, "api_error", "No available accounts")
				return
			}
			releaseWait, queueFull := h.beginAccountWait(c, account.ID, selection.WaitPlan.MaxWaiting)
			if queueFull {
				reqLog.Info("gateway.responses.account_wait_queue_full",
					zap.Int64("account_id", account.ID),
					zap.Int("max_waiting", selection.WaitPlan.MaxWaiting),
				)
				h.responsesErrorResponse(c, http.StatusTooManyRequests, gatewayQueueFullCode, "Too many pending requests, please retry later")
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
				reqLog.Warn("gateway.responses.account_slot_acquire_failed", zap.Int64("account_id", account.ID), zap.Error(err))
				h.handleConcurrencyError(c, err, "account", streamStarted)
				return
			}
		}
		// 终检与准入后绑定必须使用选号结果携带的门：门安装在调度栈的局部
		// ctx 上（composite/fallback 还可能解析出与入口分组不同的门），直接用
		// requestCtx 会退化为空操作。
		admissionCtx := service.ContextWithSelectionProfitGate(requestCtx, selection)
		latest, vetoed, reason := h.gatewayService.GatewayProfitControlVetoLatest(admissionCtx, account)
		if vetoed {
			if accountReleaseFunc != nil {
				accountReleaseFunc()
			}
			reqLog.Debug("gateway.responses.account_slot_profit_vetoed", zap.Int64("account_id", account.ID), zap.String("reason", reason))
			if fs.RecordProfitVeto(account.ID) == FailoverExhausted {
				reqLog.Warn("gateway.responses.profit_veto_attempts_exhausted", zap.Int("profit_veto_count", fs.ProfitVetoCount()))
				h.responsesErrorResponse(c, http.StatusServiceUnavailable, "api_error", profitVetoExhaustedMessage)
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
				reqLog.Warn("gateway.responses.bind_sticky_session_after_profit_admission_failed", zap.Int64("account_id", account.ID), zap.Error(err))
			}
		}
		accountReleaseFunc = wrapReleaseOnDone(c.Request.Context(), accountReleaseFunc)

		// 5. Forward request
		writerSizeBeforeForward := c.Writer.Size()
		if fs.ForceCacheBilling {
			requestCtx = service.WithForceCacheBilling(requestCtx)
			c.Request = c.Request.WithContext(requestCtx)
		}
		forwardBody := body
		forwardModel := service.CompositeTargetForwardModel(c.Request.Context(), selection.CompositeTarget, channelMapping, reqModel)
		if forwardModel != reqModel {
			forwardBody = h.gatewayService.ReplaceModelInBody(body, forwardModel)
		}
		var result *service.ForwardResult
		setActualUpstreamEndpoint(c, "")
		var compatibleResult *service.OpenAIForwardResult
		if compatibleCompositeAdapter(apiKey, account, "responses") {
			if h.openAIGatewayService == nil {
				err = errors.New("compatible responses adapter unavailable")
			} else {
				compatibleResult, err = h.openAIGatewayService.Forward(requestCtx, c, account, forwardBody)
			}
		} else if shouldUseAntigravityCompat(account) {
			if h.antigravityGatewayService == nil {
				h.responsesErrorResponse(c, http.StatusBadGateway, "upstream_error", "Antigravity compatibility service is not configured")
				if accountReleaseFunc != nil {
					accountReleaseFunc()
				}
				return
			}
			setActualUpstreamEndpoint(c, EndpointAntigravityGenerateContent)
			result, err = h.antigravityGatewayService.ForwardAsResponses(service.WithAntigravityForwardSession(requestCtx, hasBoundSession, derefGroupID(apiKey.GroupID), selectionSessionHash), c, account, forwardBody, parsedReq)
		} else if account.Platform == service.PlatformGemini {
			if h.geminiCompatService == nil {
				h.responsesErrorResponse(c, http.StatusBadGateway, "upstream_error", "Gemini compatibility service is not configured")
				if accountReleaseFunc != nil {
					accountReleaseFunc()
				}
				return
			}
			result, err = h.geminiCompatService.ForwardAsResponses(requestCtx, c, account, forwardBody, clientRequestedModel(c, reqModel))
		} else {
			if account.IsCursor() {
				result, err = h.cursorGatewayService.ForwardAsResponses(requestCtx, c, account, forwardBody)
			} else {
				result, err = h.gatewayService.ForwardAsResponses(requestCtx, c, account, forwardBody, parsedReq)
			}
		}

		if accountReleaseFunc != nil {
			accountReleaseFunc()
		}

		recordUsage := func() {
			if compatibleResult != nil {
				h.recordCompatibleAttempt(c, compatibleResult, account, apiKey, subscription, pricingAt, channelMapping, reqModel, body)
				return
			}
			if result == nil {
				return
			}
			// 6. Record usage
			userAgent := c.GetHeader("User-Agent")
			clientIP := ip.GetClientIP(c)
			requestPayloadHash := service.HashUsageRequestPayload(body)
			inboundEndpoint := GetInboundEndpoint(c)
			upstreamEndpoint := GetUpstreamEndpoint(c, account.Platform)

			quotaPlatform := service.QuotaPlatform(c.Request.Context(), apiKey)
			sessionID := service.ExtractClientSessionID(c)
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
					reqLog.Error("gateway.responses.record_usage_failed",
						zap.Int64("account_id", account.ID),
						zap.Error(err),
					)
				}
			})
		}

		if err != nil {
			if compatibleResult != nil || forwardResultHasObservedUsage(result) {
				recordUsage()
				upstreamServedSession = true
			}
			if writeGatewayAdmissionRequestError(c, err) {
				return
			}
			var failoverErr *service.UpstreamFailoverError
			if errors.As(err, &failoverErr) {
				action := fs.handleHTTPFailure(c, h.gatewayService, account, writerSizeBeforeForward, failoverErr)
				streamStarted = streamStarted || streamTransportCommitted(c)
				switch action {
				case FailoverContinue:
					h.gatewayService.ReleaseAccountSession(context.Background(), account, sessionSlotHashes[account.ID])
					delete(sessionSlotAccounts, account.ID)
					delete(sessionSlotHashes, account.ID)
					continue
				case FailoverExhausted:
					h.handleResponsesFailoverExhausted(c, fs.LastFailoverErr, streamStarted)
					return
				case FailoverCanceled:
					failoverClientGone(c)
					return
				}
			}
			upstreamErrorAlreadyCommunicated := gatewayForwardErrorAlreadyCommunicated(c, writerSizeBeforeForward, err)
			wroteFallback := false
			if !upstreamErrorAlreadyCommunicated {
				wroteFallback = h.ensureForwardErrorResponse(c, streamStarted)
			}
			reqLog.Error("gateway.responses.forward_failed",
				zap.Int64("account_id", account.ID),
				zap.Bool("fallback_error_response_written", wroteFallback),
				zap.Bool("upstream_error_response_already_written", upstreamErrorAlreadyCommunicated),
				zap.Error(err),
			)
			return
		}

		recordUsage()
		upstreamServedSession = true
		return
	}
}

// responsesErrorResponse writes an error in OpenAI Responses API format.
func (h *GatewayHandler) responsesErrorResponse(c *gin.Context, status int, code, message string) {
	if streamTransportCommitted(c) {
		writeGatewayStreamTerminal(c, status, code, "", message)
		return
	}
	emitGatewayTerminal(c, func() {
		c.JSON(status, gin.H{
			"error": gin.H{"code": code, "message": message},
		})
	})
}

// handleResponsesFailoverExhausted writes a failover-exhausted error in Responses format.
func (h *GatewayHandler) handleResponsesFailoverExhausted(c *gin.Context, lastErr *service.UpstreamFailoverError, streamStarted bool) {
	service.SelectOpsFailover(c, lastErr)
	if writeExhaustedGatewayTPM(c, lastErr, streamStarted) {
		return
	}
	statusCode := http.StatusBadGateway
	if lastErr != nil && lastErr.StatusCode > 0 {
		statusCode = lastErr.StatusCode
	}
	status, code, message := statusCode, "server_error", "All available accounts exhausted"
	if lastErr != nil && lastErr.Reason == service.CursorPickerUnavailableReason {
		status, code, message = lastErr.ClientStatusCode, "server_error", lastErr.ClientMessage
	} else if mapped := mapRequestFailure(c, lastErr, "server_error"); mapped != nil {
		status, code, message = mapped.status, mapped.code, mapped.message
	} else if lastErr != nil && lastErr.Reason == service.CursorAccountAuthFailedReason {
		status, code, message = h.mapUpstreamError(lastErr.StatusCode)
	} else if lastErr != nil && lastErr.IsCredentialFailure() {
		status, message = credentialFailoverClientResponse(lastErr)
	} else if lastErr != nil && lastErr.IsOpenAICapacityShed() && strings.TrimSpace(lastErr.ClientMessage) != "" {
		status = lastErr.ClientStatusCode
		if status <= 0 {
			status = http.StatusServiceUnavailable
		}
		message = lastErr.ClientMessage
	} else if lastErr != nil && service.IsOpenAISilentRefusalErrorBody(lastErr.ResponseBody) {
		service.SetOpsUpstreamError(c, statusCode, service.OpenAISilentRefusalClientMessage(), "")
		status, code, message = http.StatusBadGateway, "upstream_error", service.OpenAISilentRefusalClientMessage()
	} else if lastErr != nil && statusCode == http.StatusTooManyRequests {
		status, code, message = http.StatusTooManyRequests, "rate_limit_error", "All available accounts are currently rate-limited. Please retry later."
	}
	if lastErr != nil && !lastErr.IsOpenAICapacityShed() && !lastErr.IsCredentialFailure() {
		copyFailoverRetryAfter(c, lastErr.ResponseHeaders, status, h.cfg)
	}
	if streamStarted {
		service.MarkOpsStreamError(c, code, message, status)
		if c != nil && c.Writer != nil && (attemptResponse(c) != nil || c.Writer.Size() <= 0 || gatewayStreamHasOnlyHeartbeats(c)) {
			emitGatewayTerminal(c, func() { writeResponsesFailedSSE(c, code, "", message) })
		}
		return
	}
	h.responsesErrorResponse(c, status, code, message)
}
