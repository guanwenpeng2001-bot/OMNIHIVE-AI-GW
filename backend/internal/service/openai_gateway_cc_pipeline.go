package service

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/apicompat"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/logger"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/util/responseheaders"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
)

// 本文件收敛三个 CC（Chat Completions）forwarder 之间重复的 HTTP 管线与 SSE
// 循环骨架（PR #3802 遗留项）：
//
//   - forwardAsRawChatCompletions          （原生 CC 直转）
//   - forwardResponsesViaRawChatCompletions（/v1/responses → CC 回退）
//   - forwardAnthropicViaRawChatCompletions（/v1/messages → CC 回退）
//
// 以及 messages / chat_completions 两条 Responses 主路径中逐字相同的错误处理块。
// 所有 helper 都是对既有内联代码的等价提取，不改变任何行为；各路径的差异
// （GLM effort 归一化、fast policy、Grok 分支、ClientDisconnect 语义等）仍留在
// 调用方，属于有意保留的行为差异，不在此强行统一。

// newUpstreamSSEScanner 构造读取上游 SSE 流的行扫描器，按配置放大单行上限。
func (s *OpenAIGatewayService) newUpstreamSSEScanner(r io.Reader) *bufio.Scanner {
	scanner := bufio.NewScanner(r)
	maxLineSize := defaultMaxLineSize
	if s.cfg != nil && s.cfg.Gateway.MaxLineSize > 0 {
		maxLineSize = s.cfg.Gateway.MaxLineSize
	}
	scanner.Buffer(make([]byte, 0, 64*1024), maxLineSize)
	return scanner
}

// newStreamHeaderWriter 返回幂等的 SSE 响应头写入闭包：首次调用时透传过滤后的
// 上游响应头并写入标准 SSE 头 + 200 状态码，后续调用为 no-op。延迟到首个事件
// 写出前才提交响应头，使上游早期失败仍可改走 failover 或非流式错误响应。
func (s *OpenAIGatewayService) newStreamHeaderWriter(c *gin.Context, upstream http.Header) func() {
	headersWritten := false
	return func() {
		if headersWritten {
			return
		}
		headersWritten = true
		if s.responseHeaderFilter != nil {
			responseheaders.WriteFilteredHeaders(c.Writer.Header(), upstream, s.responseHeaderFilter)
		}
		c.Writer.Header().Set("Content-Type", "text/event-stream")
		c.Writer.Header().Set("Cache-Control", "no-cache")
		c.Writer.Header().Set("Connection", "keep-alive")
		c.Writer.Header().Set("X-Accel-Buffering", "no")
		c.Writer.WriteHeader(http.StatusOK)
	}
}

// readOpenAIUpstreamError 读取上游错误体并把 resp.Body 回卷为可重读的副本
// （下游 handleXxxErrorResponse 需要再次读取），返回原始错误体与脱敏后的
// 上游错误消息。
func (s *OpenAIGatewayService) readOpenAIUpstreamError(resp *http.Response) ([]byte, string) {
	respBody := s.readUpstreamErrorBody(resp)
	_ = resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(respBody))

	upstreamMsg := strings.TrimSpace(extractUpstreamErrorMessage(respBody))
	upstreamMsg = sanitizeUpstreamErrorMessage(upstreamMsg)
	return respBody, upstreamMsg
}

// failoverOpenAIUpstreamHTTPError 对 >=400 的上游响应做 failover 判定：命中时
// 记录 ops 事件、执行账号级错误处置并返回 *UpstreamFailoverError；未命中返回
// nil，调用方继续走各自端点格式的非 failover 错误处理链。
func (s *OpenAIGatewayService) failoverOpenAIUpstreamHTTPError(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	resp *http.Response,
	respBody []byte,
	upstreamMsg string,
	upstreamModel string,
) *UpstreamFailoverError {
	if publicModelLane(account) && resp.StatusCode == http.StatusUnauthorized {
		failure := s.newOpenAIAccountFailoverError(account, http.StatusTooManyRequests, resp.Header, respBody, upstreamMsg, false, true)
		failure.RequestScopedTransient = true
		failure.Scope = GatewayFailureScopeRequest
		return failure
	}
	if account != nil && account.Platform == PlatformOpenRouter {
		return s.openRouterFailover(ctx, account, resp, respBody, upstreamMsg)
	}
	if failure := commandCodeCreditFailover(c, account, resp.StatusCode, resp.Header, respBody); failure != nil {
		return failure
	}
	if account.IsCommandCode() {
		if commandCodePlanError(resp.StatusCode, respBody) != "" {
			if s.handleOpenAIAccountUpstreamError(ctx, account, resp.StatusCode, resp.Header, respBody, upstreamModel) {
				return s.newOpenAIAccountFailoverError(account, resp.StatusCode, resp.Header, respBody, upstreamMsg, true, false)
			}
			if !IsResponseCommitted(c) && (c == nil || !c.Writer.Written()) {
				appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
					ProxyID:            opsUpstreamProxyID(account),
					ProxyName:          opsUpstreamProxyName(account),
					Platform:           account.Platform,
					AccountID:          account.ID,
					AccountName:        account.Name,
					UpstreamStatusCode: resp.StatusCode,
					UpstreamRequestID:  resp.Header.Get("x-request-id"),
					Kind:               "failover",
					Message:            upstreamMsg,
				})
				return &UpstreamFailoverError{
					StatusCode:                http.StatusForbidden,
					ResponseBody:              respBody,
					ResponseHeaders:           resp.Header.Clone(),
					Reason:                    CommandCodePlanRestrictedReason,
					NextAccountAction:         NextAccountRetry,
					ExcludePlatformOnFailover: true,
					RequestScopedTransient:    true,
					Scope:                     GatewayFailureScopeRequest,
					ClientStatusCode:          http.StatusForbidden,
					ClientMessage:             firstNonEmpty(upstreamMsg, "Model unavailable on the selected plan"),
				}
			}
			return nil
		}
		if isCommandCodeTransientUpstreamError(resp.StatusCode, respBody) {
			if s.handleOpenAIAccountUpstreamError(ctx, account, resp.StatusCode, resp.Header, respBody, upstreamModel) {
				return s.newOpenAIAccountFailoverError(account, resp.StatusCode, resp.Header, respBody, upstreamMsg, true, false)
			}
			failure := s.newOpenAIAccountFailoverError(account, http.StatusBadGateway, resp.Header, respBody, upstreamMsg, false, true)
			failure.RequestScopedTransient = true
			failure.Scope = GatewayFailureScopeRequest
			failure.ClientStatusCode = http.StatusBadGateway
			failure.ClientMessage = "Command Code upstream is temporarily unavailable; please retry"
			return failure
		}
	}
	if resp.StatusCode == http.StatusBadRequest && !IsResponseCommitted(c) &&
		isCompositeCompatibility400(ctx, account, upstreamMsg, respBody) {
		return s.newCompositeCompatibilityFailoverError(c, account, resp, respBody, upstreamMsg)
	}
	shouldFailover := s.shouldFailoverOpenAIUpstreamResponse(account, resp.StatusCode, upstreamMsg, respBody)
	tempUnscheduled := false
	if c != nil && account != nil && account.Platform != PlatformGrok && !shouldFailover && !IsResponseCommitted(c) && s.rateLimitService != nil {
		tempUnscheduled = s.rateLimitService.CheckErrorPolicy(ctx, account, resp.StatusCode, respBody, upstreamModel) == ErrorPolicyTempUnscheduled
		shouldFailover = tempUnscheduled
	}
	if account != nil && account.Platform == PlatformGrok {
		shouldFailover = s.shouldFailoverGrokUpstreamError(resp.StatusCode, respBody)
	}
	if account != nil && account.Platform == PlatformGrok {
		s.handleGrokAccountUpstreamError(ctx, account, resp.StatusCode, resp.Header, respBody)
	}
	if !shouldFailover {
		return nil
	}
	upstreamDetail := ""
	if s.cfg != nil && s.cfg.Gateway.LogUpstreamErrorBody {
		maxBytes := s.cfg.Gateway.LogUpstreamErrorBodyMaxBytes
		if maxBytes <= 0 {
			maxBytes = 2048
		}
		upstreamDetail = truncateString(string(respBody), maxBytes)
	}
	appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
		ProxyID:            opsUpstreamProxyID(account),
		ProxyName:          opsUpstreamProxyName(account),
		Platform:           account.Platform,
		AccountID:          account.ID,
		AccountName:        account.Name,
		UpstreamStatusCode: resp.StatusCode,
		UpstreamRequestID:  resp.Header.Get("x-request-id"),
		Kind:               "failover",
		Message:            upstreamMsg,
		Detail:             upstreamDetail,
	})
	shouldDisable := tempUnscheduled
	if account.Platform != PlatformGrok && !tempUnscheduled {
		shouldDisable = s.handleOpenAIAccountUpstreamError(ctx, account, resp.StatusCode, resp.Header, respBody, upstreamModel)
	}
	return s.newOpenAIAccountFailoverError(
		account,
		resp.StatusCode,
		resp.Header,
		respBody,
		upstreamMsg,
		shouldDisable,
		!shouldDisable && account.IsPoolMode() && (account.IsPoolModeRetryableStatus(resp.StatusCode) || isOpenAITransientProcessingError(resp.StatusCode, upstreamMsg, respBody)),
	)
}

// openAIChatCompletionsTargetURL 解析账号的（非 Grok）Chat Completions 上游端点。
func (s *OpenAIGatewayService) openAIChatCompletionsTargetURL(account *Account) (string, error) {
	if account.Platform == PlatformKilo {
		return kiloEndpoint(account, "/chat/completions", s.validateUpstreamBaseURL)
	}
	if account.Platform == PlatformWorkBuddy {
		base, err := s.validateUpstreamBaseURL(workBuddyEndpoint(account))
		if err != nil {
			return "", err
		}
		return strings.TrimRight(base, "/") + "/v2/chat/completions", nil
	}
	baseURL := account.GetOpenAIBaseURL()
	if isNativeProfilePlatform(account.Platform) {
		baseURL = account.GetCNProtocolBaseURL(APIProtocolChatCompletions)
		if baseURL == "" {
			return "", fmt.Errorf("native profile has no configured Chat endpoint")
		}
	}
	if baseURL == "" {
		baseURL = "https://api.openai.com"
	}
	validatedURL, err := s.validateUpstreamBaseURL(baseURL)
	if err != nil {
		return "", fmt.Errorf("invalid base_url: %w", err)
	}
	return account.buildOpenAIEndpointURL(validatedURL, "/v1/chat/completions"), nil
}

// resolveCCFallbackTarget 解析两条 CC 回退路径共用的账号凭证与上游端点
// 回退路径使用 APIKey 凭证和对应提供商的既有端点解析。
func (s *OpenAIGatewayService) resolveCCFallbackTarget(account *Account) (apiKey string, targetURL string, err error) {
	apiKey = strings.TrimSpace(account.GetOpenAIProtocolAPIKey())
	if account.Platform == PlatformGrok && account.Type == AccountTypeAPIKey {
		apiKey = strings.TrimSpace(account.GetCredential("api_key"))
	}
	if apiKey == "" && !compatibleSpecialKeyOptional(account) {
		return "", "", fmt.Errorf("account %d missing api_key", account.ID)
	}
	targetURL, err = s.rawChatCompletionsURL(account)
	if err != nil {
		return "", "", err
	}
	return apiKey, targetURL, nil
}

// sendCCUpstreamRequest 构建并发送 CC 上游请求：分离的上游 context、OpenAI HTTP
// profile、标准头（含流式 Accept 切换）、客户端 header 白名单透传、自定义 UA 与
// 账号级 header 覆写，最后经代理发出。传输层失败（DNS/TCP/TLS，无 HTTP 响应）
// 统一由 handleOpenAIUpstreamTransportError 归一为 failover。
//
// userAgent 是调用方解析的显式 UA 或 Grok 默认 UA。
func (s *OpenAIGatewayService) sendCCUpstreamRequest(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	targetURL string,
	body []byte,
	stream bool,
	bearerToken string,
	userAgent string,
	grokCacheIdentity string,
) (*http.Response, error) {
	if account.Platform == PlatformWorkBuddy {
		prepared, err := prepareWorkBuddyChat(body)
		if err != nil {
			return nil, err
		}
		body = prepared
	}
	if account.IsCommandCode() {
		body = sanitizeCommandCodeReasoningEffort(body)
	}
	if account.Platform == PlatformMistral {
		// Messages and Responses conversions share the same native Chat schema
		// as direct Chat callers, including the absence of stream_options.
		prepared, err := prepareMistralChatRequest(body)
		if err != nil {
			return nil, err
		}
		body = prepared
	}
	// Fill only missing replay reasoning at the final shared chat boundary.
	body = ensureDeepSeekChatReasoningPlaceholders(account, body)
	upstreamCtx, releaseUpstreamCtx := detachUpstreamContext(ctx)
	if owned, _ := ctx.Value(boundedStreamContextKey{}).(bool); owned {
		upstreamCtx = ctx
	}
	upstreamReq, err := http.NewRequestWithContext(upstreamCtx, http.MethodPost, targetURL, bytes.NewReader(body))
	releaseUpstreamCtx()
	if err != nil {
		return nil, fmt.Errorf("build upstream request: %w", err)
	}
	// 记录本次实际选择的协议端点，供错误日志和用量日志在没有
	// OpenAIForwardResult（例如 503/传输失败）时使用。每次发送都覆盖，
	// 避免 Gin context 在账号 failover 尝试之间残留旧端点。
	SetActualOpenAIUpstreamEndpoint(c, "/v1/chat/completions")
	upstreamReq = upstreamReq.WithContext(WithHTTPUpstreamProfile(upstreamReq.Context(), HTTPUpstreamProfileOpenAI))
	upstreamReq.Header.Set("Content-Type", "application/json")
	setModelProviderChatAuthHeader(upstreamReq.Header, account, bearerToken)
	if stream {
		upstreamReq.Header.Set("Accept", "text/event-stream")
	} else {
		upstreamReq.Header.Set("Accept", "application/json")
	}

	// 透传白名单中的客户端 header。详见 openaiCCRawAllowedHeaders 的设计说明。
	for key, values := range c.Request.Header {
		lowerKey := strings.ToLower(key)
		if openaiCCRawAllowedHeaders[lowerKey] {
			for _, v := range values {
				upstreamReq.Header.Add(key, v)
			}
		}
	}
	if userAgent != "" {
		upstreamReq.Header.Set("user-agent", userAgent)
	}

	if account.Platform == PlatformGrok {
		if account.IsGrokOAuth() {
			applyGrokCLIHeaders(upstreamReq.Header)
		}
		applyGrokCacheHeaders(upstreamReq.Header, grokCacheIdentity)
	}
	// 官方 OpenCode / Command Code 上游收敛为规范客户端 UA：客户端透传的编程库
	// UA 会命中其前置 Cloudflare bot 拦截（CF 1010/403），并被计入账号 403 strike。
	applyOpenCodeUpstreamUserAgent(account, targetURL, upstreamReq.Header)
	applyOpenAIAPIKeyDefaultUserAgent(account, upstreamReq.Header)

	// 账号级请求头覆写：放在所有内置默认头（含 Grok CLI 身份头）之后应用，
	// 使配置值获得除共享传输层强制头之外的最高优先级。
	account.ApplyHeaderOverrides(upstreamReq.Header)
	if account.Platform == PlatformWorkBuddy {
		applyWorkBuddyChatHeaders(upstreamReq.Header, account, body)
	}
	applyOpenCodeSessionHeader(c, account, targetURL, upstreamReq.Header, body)

	proxyURL, egressErr := account.EgressProxyURL(ctx)
	if egressErr != nil {
		return nil, egressErr
	}
	resp, err := s.doOpenAIUpstream(upstreamReq, proxyURL, account)
	if err != nil {
		reported := s.handleOpenAIUpstreamTransportError(ctx, c, account, err, false)
		if IsAttemptAdmissionError(err) || errors.Is(err, ErrAccountModelUnsupported) ||
			errors.Is(err, ErrModelPricingUnavailable) ||
			errors.Is(err, ErrAPIKeyBudgetExceeded) ||
			errors.Is(err, ErrAPIKeyBudgetInsufficientBalance) ||
			errors.Is(err, ErrAPIKeyBudgetUnavailable) {
			return nil, reported
		}
		if owned, _ := ctx.Value(boundedStreamContextKey{}).(bool); owned {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				interruption := context.Canceled
				if errors.Is(err, context.DeadlineExceeded) {
					interruption = context.DeadlineExceeded
				}
				return nil, fmt.Errorf("upstream POST interrupted (acceptance unknown): %w", interruption)
			}
			return nil, fmt.Errorf("upstream POST failed (acceptance unknown): %s", sanitizeUpstreamErrorMessage(err.Error()))
		}
		return nil, reported
	}
	if account.Platform == PlatformWorkBuddy {
		return s.normalizeWorkBuddyResponse(ctx, account, resp, stream)
	}
	return resp, nil
}

// ccStreamScanState 是 scanCCStream 返回的读取状态快照。
type ccStreamScanState struct {
	UsageKnown bool
	// Usage 为 include_usage chunk 中最近一次出现的用量（上游可能重复发送，
	// 总是保留最新值）；终态事件中的用量由调用方在 finalize 阶段自行覆盖。
	Usage OpenAIUsage
	// Observation records which token counters were explicitly reported by the
	// upstream stream so settlement review distinguishes observed zeros from
	// missing counters.
	Observation *TokenUsageObservation
	// FirstTokenMs 为首个实际输出 chunk（排除 usage-only chunk）的到达时延。
	FirstTokenMs *int
	// SawDone 表示上游发出了 [DONE] 哨兵。
	SawDone bool
	// FailoverErr carries a pre-output provider rejection (e.g. WorkBuddy
	// first-frame quota error) when the caller has not emitted any client bytes.
	FailoverErr *UpstreamFailoverError
	// Err 为 scanner 读错误（客户端 context 取消不属于此类，会原样带出）。
	// 非 nil 时调用方必须跳过 finalize 并返回 usage-incomplete 错误，避免
	// 把上游截断伪装成正常收尾。
	Err error
}

// scanCCStream 读取两条 CC 回退路径共享的完整 SSE 事件，在 [DONE]
// 哨兵处停止、保留最新 usage、记录首 token 时延，并把每个解析成功的 chunk 交给
// emit 回调做各自的协议转换与写出。读错误按既有约定过滤 context 取消类噪声后
// 记入 Warn 日志。
func (s *OpenAIGatewayService) scanCCStream(
	c *gin.Context,
	resp *http.Response,
	account *Account,
	logPrefix string,
	requestID string,
	startTime time.Time,
	emit func(*apicompat.ChatCompletionsChunk),
) ccStreamScanState {
	observation := &TokenUsageObservation{}
	st := ccStreamScanState{Observation: observation}
	hunyuanTotal := false

	maxSize, idle := defaultMaxLineSize, 300*time.Second
	if s.cfg != nil {
		if s.cfg.Gateway.MaxLineSize > 0 {
			maxSize = s.cfg.Gateway.MaxLineSize
		}
		if s.cfg.Gateway.StreamDataIntervalTimeout > 0 {
			idle = time.Duration(s.cfg.Gateway.StreamDataIntervalTimeout) * time.Second
		}
	}
	scanner := newUpstreamFrameReader(resp.Body, maxSize, c.Request.Context(), idle)
	defer scanner.Close()
	sawUpstreamFrame := false
	for scanner.Scan() {
		payload := strings.TrimSpace(scanner.frame.Data)
		if payload == "[DONE]" {
			st.SawDone = true
			break
		}
		// 观察上游 CC chunk 回显的 model / service_tier（计费以回显为准）。
		// CC chunk 无 type 字段，按 untyped payload 观察（上游约束：只有终止
		// 事件与无类型 body 报告实际处理档位）。
		raw := []byte(payload)
		if observer := upstreamResponseModelObserverFromContext(c); observer != nil {
			observer.ObserveOpenAI(raw, "")
		}

		if u := extractCCStreamUsage(payload); u != nil {
			if mistralChatUsageKnown(raw) {
				st.Usage = *u
				st.UsageKnown = true
				observation.InputTokensKnown = true
				observation.OutputTokensKnown = true
			} else if !st.UsageKnown {
				// Preserve observed counters for review. Separate partial chunks
				// do not establish a complete, billable usage report.
				if _, ok := openRouterCounter(raw, "usage.prompt_tokens"); ok {
					st.Usage.InputTokens = u.InputTokens
					observation.InputTokensKnown = true
				}
				if _, ok := openRouterCounter(raw, "usage.completion_tokens"); ok {
					st.Usage.OutputTokens = u.OutputTokens
					observation.OutputTokensKnown = true
				}
				u.InputTokens, u.OutputTokens = 0, 0
				mergeOpenAIUsageNonZero(&st.Usage, *u)
			}
			if account.Platform == PlatformHunyuan && gjson.Get(payload, "usage.total_tokens").Exists() {
				_, hunyuanTotal = openRouterCounter(raw, "usage.total_tokens")
			}
		}

		if account.Platform == PlatformWorkBuddy && (gjson.Get(payload, "error").Exists() || gjson.Get(payload, "code").Int() != 0) {
			wbFailover := s.workBuddyFailover(c.Request.Context(), account, resp, raw)
			if !sawUpstreamFrame && !scanner.frame.unterminated && !observation.InputTokensKnown && !observation.OutputTokensKnown && workBuddyPreGenerationRejection(raw) {
				st.FailoverErr = wbFailover
			}
			st.Err = fmt.Errorf("WorkBuddy stream failed")
			break
		}
		if (account.Platform == PlatformOpenRouter || account.Platform == PlatformKilo) && openRouterStreamError(payload) {
			st.Err = fmt.Errorf("%s stream failed", account.Platform)
			break
		}
		if err := captureOpenRouterGoogleDetails(c, raw, true); err != nil {
			st.Err = err
			break
		}
		var chunk apicompat.ChatCompletionsChunk
		if err := json.Unmarshal(raw, &chunk); err != nil || !gjson.Parse(payload).IsObject() || gjson.Get(payload, "error").Exists() || (!gjson.Get(payload, "choices").IsArray() && !gjson.Get(payload, "usage").IsObject()) {
			st.Err = fmt.Errorf("invalid upstream Chat Completions event")
			break
		}
		sawUpstreamFrame = true
		if st.FirstTokenMs == nil && !isOpenAIChatUsageOnlyStreamChunk(payload) && chatChunkStartsResponsesOutput(&chunk) {
			scanner.Semantic()
			ms := int(time.Since(startTime).Milliseconds())
			st.FirstTokenMs = &ms
		}
		emit(&chunk)
	}

	if err := scanner.Err(); err != nil {
		if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			logger.L().Warn(logPrefix+": stream read error",
				zap.Error(err),
				zap.String("request_id", requestID),
			)
		}
		st.Err = err
	}
	usageKnown := st.UsageKnown && (account.Platform != PlatformHunyuan || hunyuanTotal)
	st.UsageKnown = usageKnown
	if st.Err == nil {
		switch {
		case !st.SawDone:
			st.Err = ErrOpenAIUpstreamStreamTruncated
		case !st.UsageKnown:
			st.Err = errors.New("upstream chat usage is unknown")
		}
	}
	if st.Err != nil && !errors.Is(st.Err, context.Canceled) && c.Request.Context().Err() == nil && st.FailoverErr == nil {
		recordOpenAIRawStreamTruncation(c, account, requestID, st.Err, "http_error")
	}
	return st
}

// readCCUpstreamJSONResponse 读取并解析 CC 非流式 JSON 响应，失败时以调用方
// 端点格式回写错误；成功时顺带提取 usage。
func (s *OpenAIGatewayService) readCCUpstreamJSONResponse(
	c *gin.Context,
	resp *http.Response,
	account *Account,
	writeError compatErrorWriter,
) (*apicompat.ChatCompletionsResponse, OpenAIUsage, error) {
	respBody, err := ReadUpstreamResponseBody(resp.Body, s.cfg, c, openAITooLargeError)
	if err != nil {
		if !errors.Is(err, ErrUpstreamResponseBodyTooLarge) {
			writeError(c, http.StatusBadGateway, "api_error", "Failed to read upstream response")
		}
		return nil, OpenAIUsage{}, fmt.Errorf("read upstream body: %w", err)
	}

	if (account.Platform == PlatformMistral || account.Platform == PlatformOpenRouter || (account.Platform == PlatformWorkBuddy || account.Platform == PlatformKilo)) && !mistralChatUsageKnown(respBody) {
		setOpsUpstreamError(c, resp.StatusCode, "Upstream chat usage is unknown", "")
		MarkResponseCommitted(c)
		writeError(c, http.StatusBadGateway, "upstream_error", "Upstream chat usage is unknown")
		return nil, OpenAIUsage{}, fmt.Errorf("upstream chat usage is unknown")
	}
	var hunyuanUsage *OpenAIUsage
	if account.Platform == PlatformHunyuan {
		reported, usageErr := parseHunyuanChatUsage(respBody)
		if usageErr != nil || reported == nil {
			setOpsUpstreamError(c, resp.StatusCode, "Upstream usage is unknown", "")
			MarkResponseCommitted(c)
			writeError(c, http.StatusBadGateway, "upstream_error", "Upstream usage is unknown")
			return nil, OpenAIUsage{}, fmt.Errorf("hunyuan usage unknown or invalid: %v", usageErr)
		}
		hunyuanUsage = reported
	}
	if err := captureOpenRouterGoogleDetails(c, respBody, false); err != nil {
		return nil, OpenAIUsage{}, err
	}
	var ccResp apicompat.ChatCompletionsResponse
	if err := json.Unmarshal(respBody, &ccResp); err != nil {
		writeError(c, http.StatusBadGateway, "api_error", "Failed to parse upstream response")
		return nil, OpenAIUsage{}, fmt.Errorf("parse chat completions response: %w", err)
	}
	// 观察上游 CC JSON 回显的 model / service_tier（计费以回显为准）。
	// CC JSON 无 type 字段，按 untyped payload 观察（上游约束）。
	if observer := upstreamResponseModelObserverFromContext(c); observer != nil {
		observer.ObserveOpenAI(respBody, "")
	}

	usage := OpenAIUsage{}
	if hunyuanUsage != nil {
		usage = *hunyuanUsage
	} else if parsed, ok := extractOpenAIUsageFromJSONBytes(respBody); ok {
		usage = parsed
	}
	return &ccResp, usage, nil
}

// writeOpenAIResponsesFallbackError 以 /v1/responses 回退路径的既有错误格式回写
// （裸 error 对象；不调用 MarkResponseCommitted，与原内联写法保持一致）。
func writeOpenAIResponsesFallbackError(c *gin.Context, statusCode int, errType, message string) {
	c.JSON(statusCode, gin.H{
		"error": gin.H{
			"type":    errType,
			"message": message,
		},
	})
}
