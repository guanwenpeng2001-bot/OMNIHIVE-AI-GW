//go:build unit

package service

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

func TestAbortCompositeRouteResolution_DrainReturns503AndClientCancelReturns499(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("server_drain_returns_503_json_with_retry_after", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		ctx, cancel := context.WithCancelCause(context.Background())
		cancel(process.ErrDraining)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil).WithContext(ctx)

		abortCompositeRouteResolution(c, 4, context.Canceled)
		require.True(t, c.IsAborted())
		require.Equal(t, http.StatusServiceUnavailable, rec.Code)
		require.Equal(t, "3", rec.Header().Get("Retry-After"))
		require.True(t, json.Valid(rec.Body.Bytes()), "body=%s", rec.Body.String())
		require.Contains(t, rec.Body.String(), `"server_draining"`)
	})

	t.Run("genuine_client_cancel_returns_499_without_body", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil).WithContext(ctx)

		abortCompositeRouteResolution(c, 4, context.Canceled)
		c.Writer.WriteHeaderNow()
		require.True(t, c.IsAborted())
		require.Equal(t, 499, rec.Code)
		require.Empty(t, rec.Header().Get("Retry-After"))
		require.Empty(t, rec.Body.String())
	})
}
