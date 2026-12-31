//go:build unit

package service

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/apicompat"
	"github.com/stretchr/testify/require"
)

func TestAntigravityChatStreamAdapterDoesNotCompleteAfterError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	writer := newAntigravityClientWriter(c.Writer, rec, "test")
	adapter := newAntigravityChatStreamAdapter("claude", false)

	adapter.Emit(&apicompat.AnthropicStreamEvent{
		Type:    "message_start",
		Message: &apicompat.AnthropicResponse{ID: "msg_err", Model: "claude"},
	}, writer)
	adapter.Emit(&apicompat.AnthropicStreamEvent{
		Type:  "error",
		Error: &apicompat.AnthropicStreamError{Type: "overloaded_error", Message: "Overloaded"},
	}, writer)
	adapter.Finalize(writer, &ClaudeUsage{})

	require.Contains(t, rec.Body.String(), "Overloaded")
	require.NotContains(t, rec.Body.String(), `"finish_reason":"stop"`)
	require.NotContains(t, rec.Body.String(), "[DONE]")
}
