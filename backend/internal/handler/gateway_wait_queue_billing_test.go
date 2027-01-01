//go:build unit

package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
	"github.com/stretchr/testify/require"
)

type accountWaitCacheStub struct {
	helperConcurrencyCacheStub
	allowed bool
	incs    int
	decs    int
}

func (s *accountWaitCacheStub) IncrementAccountWaitCount(context.Context, int64, int) (bool, error) {
	s.incs++
	return s.allowed, nil
}

func (s *accountWaitCacheStub) DecrementAccountWaitCount(context.Context, int64) error {
	s.decs++
	return nil
}

func TestBeginAccountWaitHonorsMaxWaiting(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cache := &accountWaitCacheStub{allowed: false}
	h := &GatewayHandler{concurrencyHelper: NewConcurrencyHelper(service.NewConcurrencyService(cache), SSEPingFormatNone, 0)}
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	release, queueFull := h.beginAccountWait(c, 42, 1)
	require.True(t, queueFull)
	release()
	require.Equal(t, 1, cache.incs)
	require.Equal(t, 0, cache.decs)

	cache.allowed = true
	release, queueFull = h.beginAccountWait(c, 42, 1)
	require.False(t, queueFull)
	release()
	require.Equal(t, 2, cache.incs)
	require.Equal(t, 1, cache.decs)
}

func TestForwardResultHasObservedUsage(t *testing.T) {
	require.False(t, forwardResultHasObservedUsage(nil))
	require.False(t, forwardResultHasObservedUsage(&service.ForwardResult{UsageIncomplete: true}))
	require.True(t, forwardResultHasObservedUsage(&service.ForwardResult{Usage: service.ClaudeUsage{InputTokens: 3}}))
	require.True(t, forwardResultHasObservedUsage(&service.ForwardResult{Usage: service.ClaudeUsage{ImageOutputTokens: 8}}))
	require.True(t, forwardResultHasObservedUsage(&service.ForwardResult{Usage: service.ClaudeUsage{CacheCreation5mTokens: 4}}))
	require.True(t, forwardResultHasObservedUsage(&service.ForwardResult{Usage: service.ClaudeUsage{CacheCreation1hTokens: 2}}))
}

func TestGatewayStickySessionKeyNamespacesGemini(t *testing.T) {
	require.Equal(t, "gemini:abc", gatewayStickySessionKey(service.PlatformGemini, "abc"))
	require.Equal(t, "abc", gatewayStickySessionKey(service.PlatformAnthropic, "abc"))
	require.Equal(t, "", gatewayStickySessionKey(service.PlatformGemini, ""))
}
