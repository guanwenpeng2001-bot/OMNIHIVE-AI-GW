//go:build unit

package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/config"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/core/scope"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/gateway/execution/journal"
	middleware "github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/server/middleware"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
	"github.com/stretchr/testify/require"
)

type realtimeUserSlotCall struct {
	userID         int64
	maxConcurrency int
}

type realtimeUserSlotRecordingCache struct {
	fakeConcurrencyCache
	mu    sync.Mutex
	calls []realtimeUserSlotCall
}

func (c *realtimeUserSlotRecordingCache) AcquireUserSlot(_ context.Context, userID int64, maxConcurrency int, _ string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, realtimeUserSlotCall{userID: userID, maxConcurrency: maxConcurrency})
	// Deny immediately so the handler stops right after user-slot admission.
	return false, nil
}

func (c *realtimeUserSlotRecordingCache) callsSnapshot() []realtimeUserSlotCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]realtimeUserSlotCall(nil), c.calls...)
}

func newRealtimeUserSlotProbeHandler(t *testing.T, cache *realtimeUserSlotRecordingCache) *OpenAIGatewayHandler {
	t.Helper()
	cfg := &config.Config{
		RunMode: config.RunModeSimple,
		Gateway: config.GatewayConfig{ConcurrencySlotTTLMinutes: 3},
		Security: config.SecurityConfig{
			URLAllowlist: config.URLAllowlistConfig{AllowInsecureHTTP: true, AllowPrivateHosts: true, UpstreamHosts: []string{"127.0.0.1"}},
		},
	}
	gateway := service.ProvideOpenAIGatewayService(
		&openAIWSUsageHandlerAccountRepoStub{},
		nil, nil, nil, nil, nil, nil,
		cfg,
		nil, nil,
		service.NewBillingService(cfg, nil),
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		service.NewUsageSettlementService(&unlimitedTPMReceiptStub{}, nil, nil),
	)
	billing := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billing.Stop)
	handler := NewOpenAIGatewayHandler(
		gateway,
		service.NewConcurrencyService(cache),
		billing,
		service.NewAPIKeyService(nil, nil, nil, nil, nil, nil, cfg),
		nil, nil, nil, nil, cfg,
	)
	handler.upstreamJobs = service.NewUpstreamJobService(&openAIRealtimeHandlerRepository{}, nil, service.GatewayResourceJobCharge)
	return handler
}

func serveRealtimeUserSlotProbe(t *testing.T, handler *OpenAIGatewayHandler, key *service.APIKey, concurrency int, model string, serve func(*gin.Context)) *httptest.ResponseRecorder {
	t.Helper()
	store := &entrypointJournal{}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		a := scope.Authorized{WorkspaceID: 7, ProjectID: 8, ActorID: key.UserID, KeyID: key.ID, KeyOwnerID: key.UserID, FundingUserID: key.UserID, Version: 1}
		ctx := journal.WithReauthorization(journal.WithStore(scope.With(c.Request.Context(), a), store), func(context.Context, scope.Authorized, string) error { return nil })
		c.Request = c.Request.WithContext(ctx)
	}, InstallExecutionJournal(nil, nil))
	router.GET("/v1/realtime", func(c *gin.Context) {
		if !prepareGatewayDispatch(c) {
			return
		}
		c.Set(string(middleware.ContextKeyAPIKey), key)
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: key.UserID, Concurrency: concurrency})
		serve(c)
	})
	request := httptest.NewRequest(http.MethodGet, "/v1/realtime?model="+model, nil)
	request.Header.Set("Idempotency-Key", "realtime-slot-probe")
	request.Header.Set("Connection", "Upgrade")
	request.Header.Set("Upgrade", "websocket")
	request.Header.Set("Sec-WebSocket-Key", "MDEyMzQ1Njc4OWFiY2RlZg==")
	request.Header.Set("Sec-WebSocket-Version", "13")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func TestRealtimeHandlersPassConfiguredUserConcurrency(t *testing.T) {
	groupID := int64(3)
	tests := []struct {
		name        string
		platform    string
		model       string
		concurrency int
		serve       func(*OpenAIGatewayHandler) func(*gin.Context)
	}{
		{
			name:        "openai_limited",
			platform:    service.PlatformOpenAI,
			model:       "gpt-realtime-2.1",
			concurrency: 3,
			serve:       func(h *OpenAIGatewayHandler) func(*gin.Context) { return h.OpenAIRealtime },
		},
		{
			name:        "openai_unlimited",
			platform:    service.PlatformOpenAI,
			model:       "gpt-realtime-2.1",
			concurrency: 0,
			serve:       func(h *OpenAIGatewayHandler) func(*gin.Context) { return h.OpenAIRealtime },
		},
		{
			name:        "qianwen_limited",
			platform:    service.PlatformQianwen,
			model:       "qwen3-tts-flash-realtime",
			concurrency: 4,
			serve:       func(h *OpenAIGatewayHandler) func(*gin.Context) { return h.QianwenRealtimeCompat },
		},
		{
			name:        "qianwen_unlimited",
			platform:    service.PlatformQianwen,
			model:       "qwen3-tts-flash-realtime",
			concurrency: 0,
			serve:       func(h *OpenAIGatewayHandler) func(*gin.Context) { return h.QianwenRealtimeCompat },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cache := &realtimeUserSlotRecordingCache{}
			handler := newRealtimeUserSlotProbeHandler(t, cache)
			key := &service.APIKey{
				ID:      2,
				UserID:  1,
				GroupID: &groupID,
				User:    &service.User{ID: 1, Status: service.StatusActive},
				Group:   &service.Group{ID: groupID, Platform: tt.platform, Status: service.StatusActive, Hydrated: true, RateMultiplier: 1},
			}
			recorder := serveRealtimeUserSlotProbe(t, handler, key, tt.concurrency, tt.model, tt.serve(handler))

			calls := cache.callsSnapshot()
			if tt.concurrency <= 0 {
				// Unlimited concurrency is a no-op in ConcurrencyService, so admission proceeds to
				// account selection. A hardcoded 1 would have called the cache and returned 429.
				require.Equal(t, http.StatusServiceUnavailable, recorder.Code, recorder.Body.String())
				require.Empty(t, calls)
				return
			}
			require.Equal(t, http.StatusTooManyRequests, recorder.Code, recorder.Body.String())
			require.Len(t, calls, 1)
			require.Equal(t, int64(1), calls[0].userID)
			require.Equal(t, tt.concurrency, calls[0].maxConcurrency)
		})
	}
}
