package handler

import (
	"encoding/json"
	"strings"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
)

func mediaActionScheduleModel(account *service.Account, requestModel string, result *service.OpenAIForwardResult) string {
	if result != nil && strings.TrimSpace(result.UpstreamModel) != "" {
		return result.UpstreamModel
	}
	if account == nil {
		return strings.TrimSpace(requestModel)
	}
	return account.GetMappedModel(requestModel)
}

func mediaSpeechAuditBody(input string) []byte {
	payload := map[string]any{
		"messages": []map[string]any{{"role": "user", "content": input}},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil
	}
	return body
}
