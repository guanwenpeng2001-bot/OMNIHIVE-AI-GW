package service

import (
	"encoding/json"
	"strings"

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
