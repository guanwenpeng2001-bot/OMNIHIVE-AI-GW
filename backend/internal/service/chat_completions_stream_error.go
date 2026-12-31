package service

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/apicompat"
)

func responsesFailedChatMessage(evt *apicompat.ResponsesStreamEvent) string {
	if evt != nil && evt.Response != nil && evt.Response.Error != nil {
		if message := strings.TrimSpace(evt.Response.Error.Message); message != "" {
			return message
		}
	}
	return "Upstream response failed"
}

func anthropicStreamErrorMessage(event *apicompat.AnthropicStreamEvent) string {
	if event != nil && event.Error != nil {
		if message := strings.TrimSpace(event.Error.Message); message != "" {
			return message
		}
	}
	return "Upstream response failed"
}

func writeChatCompletionsStreamFailure(w io.Writer, message string) error {
	if strings.TrimSpace(message) == "" {
		message = "Upstream response failed"
	}
	payload, err := json.Marshal(map[string]any{
		"error": map[string]any{
			"type":    "upstream_error",
			"message": message,
		},
	})
	if err != nil {
		_, writeErr := io.WriteString(w, "data: {\"error\":{\"type\":\"upstream_error\",\"message\":\"Upstream response failed\"}}\n\n")
		return writeErr
	}
	_, err = fmt.Fprintf(w, "data: %s\n\n", payload)
	return err
}

func responsesFailedChatError(resp *apicompat.ResponsesResponse) error {
	if resp == nil {
		return nil
	}
	if strings.TrimSpace(resp.Status) != "failed" && resp.Error == nil {
		return nil
	}
	message := "Upstream response failed"
	if resp.Error != nil && strings.TrimSpace(resp.Error.Message) != "" {
		message = resp.Error.Message
	}
	return fmt.Errorf("%s", message)
}
