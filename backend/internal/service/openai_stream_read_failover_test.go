//go:build unit

package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/config"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const (
	streamReadFailoverCreated = `data: {"type":"response.created","response":{"id":"resp_1","status":"in_progress"}}` + "\n\n"
	streamReadFailoverDelta   = `data: {"type":"response.created","response":{"id":"resp_1","status":"in_progress"}}` + "\n\n" +
		`data: {"type":"response.output_text.delta","delta":"partial"}` + "\n\n"
)

var errStreamReadFailoverHTTP2 = errors.New("stream error: stream ID 5; INTERNAL_ERROR; received from peer")

func newStreamReadFailoverContext(path string) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, path, nil)
	return c, rec
}

func newStreamReadFailoverResponse(body io.ReadCloser) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}, "X-Request-Id": []string{"upstream-rid"}},
		Body:       body,
	}
}

func TestChatStreamReadErrorBeforeOutputFailsOver(t *testing.T) {
	for _, tc := range []struct {
		name    string
		payload string
		err     error
		code    string
	}{
		{"http2 reset, no event", "", errStreamReadFailoverHTTP2, OpenAIUpstreamHTTP2StreamErrorCode},
		{"http2 reset, created only", streamReadFailoverCreated, errStreamReadFailoverHTTP2, OpenAIUpstreamHTTP2StreamErrorCode},
		{"unexpected EOF", streamReadFailoverCreated, io.ErrUnexpectedEOF, OpenAIUpstreamStreamReadErrorCode},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, rec := newStreamReadFailoverContext("/v1/chat/completions")
			svc := &OpenAIGatewayService{cfg: &config.Config{Gateway: config.GatewayConfig{MaxLineSize: defaultMaxLineSize}}}

			result, err := svc.handleChatStreamingResponse(
				newStreamReadFailoverResponse(&errTailReader{data: []byte(tc.payload), err: tc.err}),
				c, &Account{ID: 7, Name: "acc", Platform: PlatformOpenAI},
				"gpt-5.4", "gpt-5.4", "gpt-5.4", time.Now(), 70*1024,
			)

			var failoverErr *UpstreamFailoverError
			require.ErrorAs(t, err, &failoverErr)
			require.Nil(t, result)
			require.Equal(t, http.StatusBadGateway, failoverErr.StatusCode)
			require.Equal(t, tc.code, gjson.GetBytes(failoverErr.ResponseBody, "error.code").String())
			require.Empty(t, rec.Body.String())
		})
	}
}

func TestChatStreamReadErrorAfterOutputIsOnlyRecorded(t *testing.T) {
	c, rec := newStreamReadFailoverContext("/v1/chat/completions")
	svc := &OpenAIGatewayService{cfg: &config.Config{Gateway: config.GatewayConfig{MaxLineSize: defaultMaxLineSize}}}

	result, err := svc.handleChatStreamingResponse(
		newStreamReadFailoverResponse(&errTailReader{data: []byte(streamReadFailoverDelta), err: errStreamReadFailoverHTTP2}),
		c, &Account{ID: 7, Name: "acc", Platform: PlatformOpenAI},
		"gpt-5.4", "gpt-5.4", "gpt-5.4", time.Now(), 0,
	)

	var failoverErr *UpstreamFailoverError
	require.False(t, errors.As(err, &failoverErr))
	require.NotNil(t, result)
	code, _, ok := OpenAIUpstreamStreamReadErrorDetails(err)
	require.True(t, ok)
	require.Equal(t, OpenAIUpstreamHTTP2StreamErrorCode, code)
	require.Contains(t, rec.Body.String(), "partial")
}

func TestMessagesStreamReadErrorBeforeMessageStartFailsOver(t *testing.T) {
	c, rec := newStreamReadFailoverContext("/v1/messages")
	svc := &OpenAIGatewayService{cfg: &config.Config{Gateway: config.GatewayConfig{MaxLineSize: defaultMaxLineSize}}}

	result, err := svc.handleAnthropicStreamingResponse(
		newStreamReadFailoverResponse(&errTailReader{err: errStreamReadFailoverHTTP2}),
		c, &Account{ID: 7, Name: "acc", Platform: PlatformOpenAI},
		"gpt-5.4", "gpt-5.4", "gpt-5.4", time.Now(),
	)

	var failoverErr *UpstreamFailoverError
	require.ErrorAs(t, err, &failoverErr)
	require.Nil(t, result)
	require.Equal(t, OpenAIUpstreamHTTP2StreamErrorCode, gjson.GetBytes(failoverErr.ResponseBody, "error.code").String())
	require.Empty(t, rec.Body.String())
}

func TestMessagesStreamReadErrorAfterMessageStartDoesNotFailOver(t *testing.T) {
	c, rec := newStreamReadFailoverContext("/v1/messages")
	svc := &OpenAIGatewayService{cfg: &config.Config{Gateway: config.GatewayConfig{MaxLineSize: defaultMaxLineSize}}}

	result, err := svc.handleAnthropicStreamingResponse(
		newStreamReadFailoverResponse(&errTailReader{data: []byte(streamReadFailoverCreated), err: errStreamReadFailoverHTTP2}),
		c, &Account{ID: 7, Name: "acc", Platform: PlatformOpenAI},
		"gpt-5.4", "gpt-5.4", "gpt-5.4", time.Now(),
	)

	var failoverErr *UpstreamFailoverError
	require.False(t, errors.As(err, &failoverErr))
	require.NotNil(t, result)
	require.Contains(t, rec.Body.String(), "message_start")
}

func TestChatStreamReadErrorDoesNotFailOverAfterClientCancel(t *testing.T) {
	c, _ := newStreamReadFailoverContext("/v1/chat/completions")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c.Request = c.Request.WithContext(ctx)
	svc := &OpenAIGatewayService{cfg: &config.Config{Gateway: config.GatewayConfig{MaxLineSize: defaultMaxLineSize}}}

	_, err := svc.handleChatStreamingResponse(
		newStreamReadFailoverResponse(&errTailReader{err: io.ErrUnexpectedEOF}),
		c, &Account{ID: 7, Name: "acc", Platform: PlatformOpenAI},
		"gpt-5.4", "gpt-5.4", "gpt-5.4", time.Now(), 0,
	)

	var failoverErr *UpstreamFailoverError
	require.False(t, errors.As(err, &failoverErr))
}
