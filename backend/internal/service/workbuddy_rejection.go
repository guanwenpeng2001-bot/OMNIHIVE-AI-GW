package service

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// Emit only bounded categories for provider-native 400 envelopes. In particular
// extError can contain entire requests and responses, including user content.
func workBuddyPublicRejection(body []byte) []byte {
	if !gjson.ValidBytes(body) || gjson.GetBytes(body, "error").Exists() || gjson.GetBytes(body, "response.error").Exists() || workBuddyQuotaError(400, body) {
		return body
	}
	code := gjson.GetBytes(body, "code").String()
	if code == "" || code == "0" {
		return body
	}
	for _, r := range code {
		if r < '0' || r > '9' || len(code) > 8 {
			return body
		}
	}
	param := strings.ToLower(gjson.GetBytes(body, "extError.param").String())
	message := strings.ToLower(gjson.GetBytes(body, "extError.message").String())
	reason := "The upstream service rejected this request"
	switch {
	case strings.HasPrefix(param, "tools") || strings.Contains(message, "tool schema") || strings.Contains(message, "function.parameters"):
		reason = "The upstream model rejected a tool definition"
	case strings.Contains(message, "tool_call_id") || strings.Contains(message, "tool result"):
		reason = "The upstream model rejected the tool call history"
	case strings.Contains(message, "context length") || strings.Contains(message, "context window"):
		reason = "The request exceeds the upstream context window"
	case strings.HasPrefix(param, "max_tokens"):
		reason = "The upstream model rejected the requested output limit"
	case strings.HasPrefix(param, "messages"):
		reason = "The upstream model rejected the message history"
	}
	encoded, err := json.Marshal(map[string]any{"error": map[string]string{"type": "invalid_request_error", "code": "provider_" + code, "message": reason + " (provider code " + code + ")"}})
	if err != nil {
		return body
	}
	return encoded
}

// isCompositeCompatibility400 reports whether a pre-output HTTP 400 on a
// multi-platform composite route is a provider-specific compatibility rejection
// that should advance to an alternate platform. Content/cyber policy, context
// window exhaustion, and single-platform 400s remain terminal.
func isCompositeCompatibility400(ctx context.Context, account *Account, upstreamMsg string, respBody []byte) bool {
	if account == nil || !hasAlternateCompositePlatform(ctx, account.Platform) {
		return false
	}
	if hit, _, _ := detectOpenAICyberPolicy(respBody); hit {
		return false
	}
	if isOpenAIContextWindowError(upstreamMsg, respBody) {
		return false
	}
	lowerMsg := strings.ToLower(strings.TrimSpace(firstNonEmpty(upstreamMsg, extractUpstreamErrorMessage(respBody))))
	if strings.Contains(lowerMsg, "context window") || strings.Contains(lowerMsg, "context length") {
		return false
	}
	if account.Platform == PlatformWorkBuddy {
		code := gjson.GetBytes(respBody, "error.code").String()
		if strings.HasPrefix(code, "provider_") {
			return true
		}
		if !workBuddyQuotaError(400, respBody) {
			trimmed := bytes.TrimSpace(respBody)
			if len(trimmed) == 0 || !gjson.ValidBytes(trimmed) {
				return true
			}
			if gjson.GetBytes(trimmed, "code").Int() != 0 || strings.TrimSpace(gjson.GetBytes(trimmed, "msg").String()) != "" {
				return true
			}
		}
	}
	for _, needle := range []string{
		"anthropic-beta", "beta feature", "requires beta",
		"thinking", "thought_signature", "signature", "reasoning_effort",
		"tool_use", "tool_result", "tool schema", "tool definition", "tool call history",
		"function.parameters", "invalid_function_parameters", "defer_loading",
		"unsupported parameter", "unknown parameter", "unrecognized request argument",
		"invalid request parameters", "additionalproperties", "system prompt",
	} {
		if strings.Contains(lowerMsg, needle) {
			return true
		}
	}
	return false
}

func (s *OpenAIGatewayService) newCompositeCompatibilityFailoverError(
	c *gin.Context,
	account *Account,
	resp *http.Response,
	respBody []byte,
	upstreamMsg string,
) *UpstreamFailoverError {
	upstreamDetail := ""
	if s != nil && s.cfg != nil && s.cfg.Gateway.LogUpstreamErrorBody {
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
	return &UpstreamFailoverError{
		StatusCode:                resp.StatusCode,
		ResponseBody:              respBody,
		ResponseHeaders:           resp.Header.Clone(),
		Reason:                    RequestCompatibilityRejectedReason,
		Scope:                     GatewayFailureScopeRequest,
		NextAccountAction:         NextAccountRetry,
		ExcludePlatformOnFailover: true,
		ClientStatusCode:          resp.StatusCode,
		ClientMessage:             firstNonEmpty(upstreamMsg, "The upstream service rejected this request"),
	}
}
