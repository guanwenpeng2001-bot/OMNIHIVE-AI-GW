//go:build unit

package service

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/apicompat"
	"github.com/stretchr/testify/require"
)

func TestHandleCCStreamingFromAnthropicSurfacesStreamError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	resp := &http.Response{
		Header: make(http.Header),
		Body: io.NopCloser(strings.NewReader(strings.Join([]string{
			`event: message_start`,
			`data: {"type":"message_start","message":{"id":"msg_err","type":"message","role":"assistant","content":[],"model":"claude","usage":{"input_tokens":3}}}`,
			``,
			`event: error`,
			`data: {"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`,
			``,
		}, "\n"))),
	}

	result, err := (&GatewayService{}).handleCCStreamingFromAnthropic(resp, c, "claude", "claude", nil, time.Now(), true)
	require.EqualError(t, err, "Overloaded")
	require.NotNil(t, result)
	require.Contains(t, rec.Body.String(), `"message":"Overloaded"`)
	require.NotContains(t, rec.Body.String(), `"finish_reason":"stop"`)
	require.NotContains(t, rec.Body.String(), "[DONE]")
}

func TestHandleCCBufferedFromAnthropicSurfacesStreamError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	resp := &http.Response{
		Header: make(http.Header),
		Body: io.NopCloser(strings.NewReader(strings.Join([]string{
			`event: message_start`,
			`data: {"type":"message_start","message":{"id":"msg_err","type":"message","role":"assistant","content":[],"model":"claude","usage":{"input_tokens":3}}}`,
			``,
			`event: error`,
			`data: {"type":"error","error":{"type":"rate_limit_error","message":"Rate limited"}}`,
			``,
		}, "\n"))),
	}

	_, err := (&GatewayService{}).handleCCBufferedFromAnthropic(resp, c, "claude", "claude", nil, time.Now())
	require.EqualError(t, err, "Rate limited")
	require.Equal(t, http.StatusBadGateway, rec.Code)
	require.Contains(t, rec.Body.String(), "Rate limited")
	require.NotContains(t, rec.Body.String(), `"finish_reason":"stop"`)
}

func TestHandleResponsesStreamingFromAnthropicSurfacesStreamError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	resp := &http.Response{
		Header: make(http.Header),
		Body: io.NopCloser(strings.NewReader(strings.Join([]string{
			`event: message_start`,
			`data: {"type":"message_start","message":{"id":"msg_err","type":"message","role":"assistant","content":[],"model":"claude","usage":{"input_tokens":3}}}`,
			``,
			`event: error`,
			`data: {"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`,
			``,
		}, "\n"))),
	}

	_, err := (&GatewayService{}).handleResponsesStreamingResponse(resp, c, "claude", "claude", nil, time.Now(), apicompat.ResponsesClientToolMapping{})
	require.EqualError(t, err, "Overloaded")
	require.Contains(t, rec.Body.String(), "response.failed")
	require.Contains(t, rec.Body.String(), "Overloaded")
	require.NotContains(t, rec.Body.String(), "response.completed")
}
