package service

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/apicompat"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const geminiAIStudioHost = "generativelanguage.googleapis.com"

func targetsGeminiAIStudio(account *Account) bool {
	if account == nil {
		return false
	}
	raw := strings.TrimSpace(account.GetOpenAIBaseURL())
	if raw == "" {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Hostname(), geminiAIStudioHost)
}

// ensureGeminiChatThoughtSignatures gives every replayed assistant tool call a
// Gemini thought signature before the request goes to AI Studio's
// OpenAI-compatible endpoint. Missing signatures become the documented skip
// value used by the native Gemini path.
func ensureGeminiChatThoughtSignatures(account *Account, body []byte) []byte {
	if !targetsGeminiAIStudio(account) || len(body) == 0 {
		return body
	}
	messages := gjson.GetBytes(body, "messages")
	if !messages.IsArray() {
		return body
	}
	updated := body
	changed := false
	for messageIndex, message := range messages.Array() {
		if strings.TrimSpace(message.Get("role").String()) != "assistant" {
			continue
		}
		calls := message.Get("tool_calls")
		if !calls.IsArray() {
			continue
		}
		for callIndex, call := range calls.Array() {
			if strings.TrimSpace(call.Get("extra_content.google.thought_signature").String()) != "" {
				continue
			}
			path := "messages." + strconv.Itoa(messageIndex) + ".tool_calls." + strconv.Itoa(callIndex) + ".extra_content.google.thought_signature"
			next, err := sjson.SetBytes(updated, path, apicompat.GeminiDummyThoughtSignature)
			if err != nil {
				return body
			}
			updated = next
			changed = true
		}
	}
	if !changed {
		return body
	}
	return updated
}
