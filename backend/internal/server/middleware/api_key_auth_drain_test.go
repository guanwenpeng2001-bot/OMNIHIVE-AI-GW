//go:build unit

package middleware

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/config"
	process "github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/modules/runtime"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAPIKeyAuth_DistinguishesDrain503FromClientCancel499(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &stubApiKeyRepo{getByKey: func(ctx context.Context, _ string) (*service.APIKey, error) {
		return nil, ctx.Err()
	}}
	cfg := &config.Config{RunMode: config.RunModeSimple}
	svc := service.NewAPIKeyService(repo, nil, nil, nil, nil, nil, cfg)

	t.Run("server_drain_returns_503_with_retry_after_and_json", func(t *testing.T) {
		r := gin.New()
		r.Use(GatewayProtocol())
		r.Use(gin.HandlerFunc(NewAPIKeyAuthMiddleware(svc, nil, cfg)))
		r.POST("/v1/responses", func(c *gin.Context) { c.Status(http.StatusOK) })

		ctx, cancel := context.WithCancelCause(context.Background())
		cancel(process.ErrDraining)
		req := httptest.NewRequest(http.MethodPost, "/v1/responses", nil).WithContext(ctx)
		req.Header.Set("Authorization", "Bearer sk-test-drain-key")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusServiceUnavailable, w.Code)
		require.Equal(t, "3", w.Header().Get("Retry-After"))
		require.True(t, json.Valid(w.Body.Bytes()), "body=%s", w.Body.String())
		require.Contains(t, w.Body.String(), "Server is shutting down, please retry")
	})

	t.Run("genuine_client_cancel_returns_499", func(t *testing.T) {
		r := gin.New()
		r.Use(GatewayProtocol())
		r.Use(gin.HandlerFunc(NewAPIKeyAuthMiddleware(svc, nil, cfg)))
		r.POST("/v1/responses", func(c *gin.Context) { c.Status(http.StatusOK) })

		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		req := httptest.NewRequest(http.MethodPost, "/v1/responses", nil).WithContext(ctx)
		req.Header.Set("Authorization", "Bearer sk-test-cancel-key")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		require.Equal(t, 499, w.Code)
		require.Empty(t, w.Header().Get("Retry-After"))
	})
}
