//go:build unit

package service

import (
	"errors"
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

func TestAnthropicChatStreamReadErrorBeforeOutputFailsOver(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	resp := &http.Response{
		Header: make(http.Header),
		Body:   io.NopCloser(&errTailReader{err: errStreamReadFailoverHTTP2}),
	}

	result, err := (&GatewayService{}).handleCCStreamingFromAnthropic(resp, c, "claude", "claude", nil, time.Now(), true)
	var failoverErr *UpstreamFailoverError
	require.ErrorAs(t, err, &failoverErr)
	require.Nil(t, result)
	require.Empty(t, rec.Body.String())
}

func TestAnthropicResponsesStreamReadErrorBeforeOutputFailsOver(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	resp := &http.Response{
		Header: make(http.Header),
		Body:   io.NopCloser(&errTailReader{err: io.ErrUnexpectedEOF}),
	}

	result, err := (&GatewayService{}).handleResponsesStreamingResponse(resp, c, "claude", "claude", nil, time.Now(), apicompat.ResponsesClientToolMapping{})
	var failoverErr *UpstreamFailoverError
	require.ErrorAs(t, err, &failoverErr)
	require.Nil(t, result)
	require.Empty(t, rec.Body.String())
}

func TestAnthropicChatStreamReadErrorAfterOutputDoesNotFailOver(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	payload := strings.Join([]string{
		`event: message_start`,
		`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","content":[],"model":"claude","usage":{"input_tokens":3}}}`,
		``,
		`event: content_block_start`,
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		``,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"partial"}}`,
		``,
		``,
	}, "\n")
	resp := &http.Response{
		Header: make(http.Header),
		Body:   io.NopCloser(&errTailReader{data: []byte(payload), err: errStreamReadFailoverHTTP2}),
	}

	result, err := (&GatewayService{}).handleCCStreamingFromAnthropic(resp, c, "claude", "claude", nil, time.Now(), true)
	var failoverErr *UpstreamFailoverError
	require.False(t, errors.As(err, &failoverErr))
	require.NotNil(t, result)
	require.Contains(t, rec.Body.String(), "partial")
}
