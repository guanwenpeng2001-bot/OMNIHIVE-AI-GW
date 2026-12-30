package service

import (
	"strings"

	"github.com/tidwall/gjson"
)

const openAIChatCompletionsStreamErrorCode = "upstream_error"

// openAIChatCompletionsStreamError is an error object delivered inside a raw
// Chat Completions SSE stream. It must reach the client as that upstream
// failure, not as a later truncated-stream classification.
type openAIChatCompletionsStreamError struct {
	message string
}

func (e *openAIChatCompletionsStreamError) Error() string {
	if e == nil || strings.TrimSpace(e.message) == "" {
		return "Upstream Chat Completions stream failed"
	}
	return e.message
}

func parseOpenAIChatCompletionsStreamError(payload string) *openAIChatCompletionsStreamError {
	errObj := gjson.Get(payload, "error")
	if !errObj.Exists() {
		return nil
	}
	message := strings.TrimSpace(errObj.Get("message").String())
	if message == "" {
		message = strings.TrimSpace(errObj.String())
	}
	if message == "" {
		message = "Upstream Chat Completions stream failed"
	}
	return &openAIChatCompletionsStreamError{message: message}
}
