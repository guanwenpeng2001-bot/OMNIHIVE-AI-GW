//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	process "github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/modules/runtime"
	"github.com/stretchr/testify/require"
)

func TestFailoverClientGone_DrainReturnsRetryable503(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("uncommitted_openai_responses_returns_503_json_with_retry_after", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		ctx, cancel := context.WithCancelCause(context.Background())
		cancel(process.ErrDraining)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil).WithContext(ctx)

		require.True(t, failoverClientGone(c))
		require.Equal(t, http.StatusServiceUnavailable, rec.Code)
		require.Equal(t, "3", rec.Header().Get("Retry-After"))
		require.True(t, json.Valid(rec.Body.Bytes()), "body=%s", rec.Body.String())
		require.Contains(t, rec.Body.String(), `"server_draining"`)
	})

	t.Run("uncommitted_anthropic_messages_returns_503_json", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		ctx, cancel := context.WithCancelCause(context.Background())
		cancel(process.ErrDraining)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil).WithContext(ctx)

		require.True(t, failoverClientGone(c))
		require.Equal(t, http.StatusServiceUnavailable, rec.Code)
		require.Equal(t, "3", rec.Header().Get("Retry-After"))
		require.True(t, json.Valid(rec.Body.Bytes()), "body=%s", rec.Body.String())
		require.Contains(t, rec.Body.String(), `"Server is shutting down, please retry"`)
	})

	t.Run("committed_sse_stream_emits_terminal_drain_error", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		ctx, cancel := context.WithCancelCause(context.Background())
		cancel(process.ErrDraining)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil).WithContext(ctx)
		c.Header("Content-Type", "text/event-stream")
		c.Status(http.StatusOK)
		_, _ = c.Writer.Write([]byte(": ping\n\n"))

		require.True(t, failoverClientGone(c))
		require.Contains(t, rec.Body.String(), "server_draining")
	})

	t.Run("genuine_client_disconnect_remains_499_without_body", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil).WithContext(ctx)

		require.True(t, failoverClientGone(c))
		c.Writer.WriteHeaderNow()
		require.Equal(t, statusClientClosedRequest, rec.Code)
		require.Empty(t, rec.Header().Get("Retry-After"))
		require.Empty(t, rec.Body.String())
	})
}

func TestConcurrencyErrorResponseWithContext_DistinguishesDrainFromClientCancel(t *testing.T) {
	drainCtx, drainCancel := context.WithCancelCause(context.Background())
	drainCancel(process.ErrDraining)

	status, errType, code, msg := concurrencyErrorResponseWithContext(drainCtx, context.Canceled, "account")
	require.Equal(t, http.StatusServiceUnavailable, status)
	require.Equal(t, "api_error", errType)
	require.Equal(t, "server_draining", code)
	require.Contains(t, msg, "shutting down")

	clientCtx, clientCancel := context.WithCancel(context.Background())
	clientCancel()
	status, errType, code, msg = concurrencyErrorResponseWithContext(clientCtx, context.Canceled, "account")
	require.Equal(t, statusClientClosedRequest, status)
	require.Equal(t, "api_error", errType)
	require.Empty(t, code)
	require.Equal(t, "context canceled", msg)
}
