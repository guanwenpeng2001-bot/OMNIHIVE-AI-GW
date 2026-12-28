package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/config"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/logger"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/util/responseheaders"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
)

type embeddingsPricingKey struct{}

type embeddingsPricing struct {
	model    string
	resolved *ResolvedPricing
	resolver *ModelPricingResolver
}

// WithEmbeddingsPricing freezes the selected account's final model tariff for
// both dispatch admission and usage recording.
func (s *OpenAIGatewayService) WithEmbeddingsPricing(ctx context.Context, key *APIKey, account *Account, body []byte) (context.Context, error) {
	if key == nil || account == nil {
		return ctx, ErrModelPricingUnavailable
	}
	billing := s.billingService.forGatewayRequest(ctx)
	if billing == nil {
		if s.embeddingsPricingOptional(ctx) {
			return ctx, nil
		}
		return ctx, ErrModelPricingUnavailable
	}
	return s.withEmbeddingsPricing(ctx, key, account, body, "", billing)
}

func (s *OpenAIGatewayService) embeddingsPricingOptional(ctx context.Context) bool {
	plan := GatewayRequestPlanFromContext(ctx)
	return (plan == nil || plan.store == nil) &&
		(s.usageSettlement == nil || s.cfg != nil && s.cfg.RunMode == config.RunModeSimple)
}

func (s *OpenAIGatewayService) withEmbeddingsPricing(ctx context.Context, key *APIKey, account *Account, body []byte, defaultMappedModel string, billing *BillingService) (context.Context, error) {
	model := resolveOpenAIForwardModel(account, gjson.GetBytes(body, "model").String(), defaultMappedModel)
	resolver := s.resolver
	if resolver == nil {
		resolver = NewModelPricingResolver(s.channelService, billing)
	}
	ctx = WithResolvedTargetPlatform(ctx, account.Platform)
	resolved := resolver.Resolve(ctx, PricingInput{Mode: BillingModeToken, Model: model, Provider: account.Platform, Group: key.Group, GroupID: pricingGroupID(key)})
	if resolved.pricingErr != nil || resolved.Mode != BillingModeToken {
		return ctx, ErrModelPricingUnavailable
	}
	identified := billing.hasProviderTokenPrice(ctx, account.Platform, model)
	if resolved.descriptor == nil && !identified {
		if resolved.channelPricing == nil {
			return ctx, ErrModelPricingUnavailable
		}
		// An explicit partial card may only inherit from an identified base.
		copy := *resolved
		copy.BasePricing = &ModelPricing{TokenPricePresence: map[string]bool{}}
		copy.SupportsCacheBreakdown = false
		resolver.applyTokenOverrides(copy.channelPricing, &copy)
		resolved = &copy
	}
	pricing := resolver.GetIntervalPricing(resolved, 1)
	if pricing == nil || !pricing.hasTokenPrice("input", pricing.InputPricePerToken) {
		return ctx, ErrModelPricingUnavailable
	}
	if _, err := billing.CalculateCostUnified(CostInput{Ctx: ctx, Mode: BillingModeToken, Model: model,
		Provider: account.Platform, Group: key.Group, GroupID: pricingGroupID(key), Resolver: resolver,
		Resolved: resolved, RateMultiplier: 1, Tokens: UsageTokens{InputTokens: 1}}); err != nil {
		return ctx, fmt.Errorf("%w: %v", ErrModelPricingUnavailable, err)
	}
	pinned := embeddingsPricing{model, resolved, resolver}
	if plan := GatewayRequestPlanFromContext(ctx); plan != nil {
		plan.embeddingsPrice.Store(&pinned)
	}
	return context.WithValue(ctx, embeddingsPricingKey{}, pinned), nil
}

func EmbeddingsUsagePricingContext(ctx, forwardCtx context.Context) context.Context {
	if pinned, ok := forwardCtx.Value(embeddingsPricingKey{}).(embeddingsPricing); ok {
		return context.WithValue(ctx, embeddingsPricingKey{}, pinned)
	}
	return ctx
}

func (s *OpenAIGatewayService) ForwardEmbeddings(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	body []byte,
	defaultMappedModel string,
) (*OpenAIForwardResult, error) {
	startTime := time.Now()

	originalModel := strings.TrimSpace(gjson.GetBytes(body, "model").String())
	if originalModel == "" {
		writeOpenAIEmbeddingsError(c, http.StatusBadRequest, "invalid_request_error", "model is required")
		return nil, fmt.Errorf("missing model in request")
	}

	if _, alreadyPriced := ctx.Value(embeddingsPricingKey{}).(embeddingsPricing); !alreadyPriced && c != nil {
		if key := getAPIKeyFromContext(c); key != nil {
			if billing := s.billingService.forGatewayRequest(ctx); billing != nil {
				priced, err := s.withEmbeddingsPricing(ctx, key, account, body, defaultMappedModel, billing)
				if err != nil {
					writeOpenAIEmbeddingsError(c, http.StatusUnprocessableEntity, "model_pricing_unavailable", "No applicable pricing is available for this model")
					return nil, err
				}
				ctx = priced
			} else if !s.embeddingsPricingOptional(ctx) {
				writeOpenAIEmbeddingsError(c, http.StatusServiceUnavailable, "model_pricing_unavailable", "Model pricing is unavailable")
				return nil, ErrModelPricingUnavailable
			}
		}
	}

	billingModel := resolveOpenAIForwardModel(account, originalModel, defaultMappedModel)
	upstreamModel := normalizeOpenAIModelForUpstream(account, billingModel)
	SetOpsUpstreamModel(c, upstreamModel)
	upstreamBody := body
	if upstreamModel != originalModel {
		upstreamBody = ReplaceModelInBody(body, upstreamModel)
	}

	logger.L().Debug("openai embeddings: forwarding",
		zap.Int64("account_id", account.ID),
		zap.String("original_model", originalModel),
		zap.String("billing_model", billingModel),
		zap.String("upstream_model", upstreamModel),
	)

	apiKey := strings.TrimSpace(account.GetOpenAIProtocolAPIKey())
	if apiKey == "" {
		return nil, fmt.Errorf("account %d missing api_key", account.ID)
	}
	// 协议感知：Anthropic 协议账号的凭证 base_url 指向 /anthropic 端点，
	// embeddings 需使用 OpenAI 格式 base。
	baseURL := account.GetOpenAIFormatBaseURL()
	if baseURL == "" {
		baseURL = "https://api.openai.com"
	}
	validatedURL, err := s.validateUpstreamBaseURL(baseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid base_url: %w", err)
	}
	targetURL := buildOpenAIEmbeddingsURL(validatedURL)

	upstreamCtx, releaseUpstreamCtx := detachUpstreamContext(ctx)
	upstreamReq, err := http.NewRequestWithContext(upstreamCtx, http.MethodPost, targetURL, bytes.NewReader(upstreamBody))
	releaseUpstreamCtx()
	if err != nil {
		return nil, fmt.Errorf("build upstream request: %w", err)
	}
	upstreamReq = upstreamReq.WithContext(WithHTTPUpstreamProfile(upstreamReq.Context(), HTTPUpstreamProfileOpenAI))
	upstreamReq.Header.Set("Content-Type", "application/json")
	upstreamReq.Header.Set("Authorization", "Bearer "+apiKey)
	upstreamReq.Header.Set("Accept", "application/json")
	for key, values := range c.Request.Header {
		lowerKey := strings.ToLower(key)
		if openaiCCRawAllowedHeaders[lowerKey] {
			for _, v := range values {
				upstreamReq.Header.Add(key, v)
			}
		}
	}
	if customUA := account.GetOpenAIUserAgent(); customUA != "" {
		upstreamReq.Header.Set("user-agent", customUA)
	}

	// 账号级请求头覆写（仅 openai api_key 账号启用时生效）
	account.ApplyHeaderOverrides(upstreamReq.Header)

	proxyURL, egressErr := account.EgressProxyURL(ctx)
	if egressErr != nil {
		return nil, egressErr
	}
	resp, err := s.doOpenAIUpstream(upstreamReq, proxyURL, account)
	if errors.Is(err, ErrAccountModelUnsupported) {
		writeOpenAIEmbeddingsError(c, http.StatusNotFound, "model_not_found", "Model does not support embeddings")
		return nil, err
	}
	if err != nil {
		if rejected := dispatchRejection(ctx, c, account, err, OpsUpstreamErrorEvent{}, openAIModelBindingRejectedBody); rejected != nil {
			return nil, rejected
		}
		safeErr := sanitizeUpstreamErrorMessage(err.Error())
		setOpsUpstreamError(c, 0, safeErr, "")
		appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
			ProxyID:            opsUpstreamProxyID(account),
			ProxyName:          opsUpstreamProxyName(account),
			Platform:           account.Platform,
			AccountID:          account.ID,
			AccountName:        account.Name,
			UpstreamStatusCode: 0,
			Kind:               "request_error",
			Message:            safeErr,
		})
		writeOpenAIEmbeddingsError(c, http.StatusBadGateway, "upstream_error", "Upstream request failed")
		return nil, fmt.Errorf("upstream request failed: %s", safeErr)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 400 {
		respBody := s.readUpstreamErrorBody(resp)
		_ = resp.Body.Close()
		resp.Body = io.NopCloser(bytes.NewReader(respBody))

		upstreamMsg := strings.TrimSpace(extractUpstreamErrorMessage(respBody))
		upstreamMsg = sanitizeUpstreamErrorMessage(upstreamMsg)
		if s.shouldFailoverOpenAIUpstreamResponse(account, resp.StatusCode, upstreamMsg, respBody) {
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
			shouldDisable := s.handleOpenAIAccountUpstreamError(ctx, account, resp.StatusCode, resp.Header, respBody, upstreamModel)
			retryableOnSameAccount := !shouldDisable && account.IsPoolMode() && account.IsPoolModeRetryableStatus(resp.StatusCode)
			if account.IsOpenAIOAuth() && resp.StatusCode == http.StatusTooManyRequests {
				return nil, s.newOpenAIAccountFailoverError(account, resp.StatusCode, resp.Header, respBody, upstreamMsg, shouldDisable, retryableOnSameAccount)
			}
			if isOpenAIHTTPUpstreamAccessStateError(resp.StatusCode, upstreamMsg, respBody) {
				return nil, newOpenAIUpstreamFailoverError(resp.StatusCode, resp.Header, respBody, upstreamMsg, retryableOnSameAccount)
			}
			return nil, &UpstreamFailoverError{StatusCode: resp.StatusCode, ResponseBody: respBody, RetryableOnSameAccount: retryableOnSameAccount}
		}
		writeOpenAIEmbeddingsUpstreamResponse(c, resp, respBody, s.responseHeaderFilter)
		return nil, fmt.Errorf("upstream returned status %d", resp.StatusCode)
	}

	respBody, err := ReadUpstreamResponseBody(resp.Body, s.cfg, c, openAITooLargeError)
	if err != nil {
		if !errors.Is(err, ErrUpstreamResponseBodyTooLarge) {
			writeOpenAIEmbeddingsError(c, http.StatusBadGateway, "api_error", "Failed to read upstream response")
		}
		return nil, fmt.Errorf("read upstream body: %w", err)
	}

	writeOpenAIEmbeddingsUpstreamResponse(c, resp, respBody, s.responseHeaderFilter)

	return &OpenAIForwardResult{
		RequestID:       firstNonEmptyString(resp.Header.Get("x-request-id"), resp.Header.Get("request-id")),
		UpstreamHeaders: resp.Header,
		Usage:           extractOpenAIEmbeddingsUsage(respBody),
		Model:           originalModel,
		BillingModel:    billingModel,
		UpstreamModel:   upstreamModel,
		Stream:          false,
		Duration:        time.Since(startTime),
	}, nil
}

func writeOpenAIEmbeddingsUpstreamResponse(c *gin.Context, resp *http.Response, body []byte, filter *responseheaders.CompiledHeaderFilter) {
	if c == nil || resp == nil {
		return
	}
	if c.Writer.Written() {
		return
	}
	if resp.Header != nil {
		responseheaders.WriteFilteredHeaders(c.Writer.Header(), resp.Header, filter)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		c.Writer.Header().Set("Content-Type", ct)
	} else {
		c.Writer.Header().Set("Content-Type", "application/json")
	}
	c.Writer.WriteHeader(resp.StatusCode)
	_, _ = c.Writer.Write(body)
}

func writeOpenAIEmbeddingsError(c *gin.Context, statusCode int, errType, message string) {
	c.JSON(statusCode, gin.H{
		"error": gin.H{
			"type":    errType,
			"message": message,
		},
	})
}

func extractOpenAIEmbeddingsUsage(body []byte) OpenAIUsage {
	usage := gjson.GetBytes(body, "usage")
	if !usage.Exists() || !usage.IsObject() {
		return OpenAIUsage{}
	}
	inputTokens := firstPositiveGJSONInt(
		usage.Get("prompt_tokens"),
		usage.Get("input_tokens"),
		usage.Get("total_tokens"),
	)
	outputTokens := firstPositiveGJSONInt(
		usage.Get("completion_tokens"),
		usage.Get("output_tokens"),
	)
	cacheReadTokens := openAICacheReadTokensFromUsage(usage)
	cacheCreationTokens := openAICacheCreationTokensFromUsage(usage)
	// 多模态 embedding（如 doubao-embedding-vision）回传图文 token 拆分，
	// 用于图文不同价计费；纯文本 embedding 该字段为 0，行为不变。
	imageInputTokens := firstPositiveGJSONInt(
		usage.Get("prompt_tokens_details.image_tokens"),
		usage.Get("input_tokens_details.image_tokens"),
	)
	return OpenAIUsage{
		InputTokens:              inputTokens,
		ImageInputTokens:         imageInputTokens,
		OutputTokens:             outputTokens,
		CacheReadInputTokens:     cacheReadTokens,
		CacheCreationInputTokens: cacheCreationTokens,
	}
}

func firstPositiveGJSONInt(values ...gjson.Result) int {
	for _, value := range values {
		if !value.Exists() {
			continue
		}
		n := int(value.Int())
		if n > 0 {
			return n
		}
	}
	return 0
}

func buildOpenAIEmbeddingsURL(base string) string {
	return buildOpenAIEndpointURL(base, "/v1/embeddings")
}
