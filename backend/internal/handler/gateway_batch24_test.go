//go:build unit

package handler

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/ctxkey"
	middleware "github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/server/middleware"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
	"github.com/stretchr/testify/require"
)

func TestChatCapacityErrorAfterHeartbeatEmitsOneTerminal(t *testing.T) {
	c, rec := newHelperTestContext(http.MethodPost, EndpointChatCompletions)
	t.Cleanup(installAttemptBudget(c))
	c.Header("Content-Type", "text/event-stream")
	_, err := c.Writer.WriteString(": ping\n\n")
	require.NoError(t, err)
	recordGatewayStreamHeartbeat(c, len(": ping\n\n"))

	h := &GatewayHandler{}
	h.handleCCFailoverExhausted(c, &service.UpstreamFailoverError{StatusCode: http.StatusServiceUnavailable}, true)

	require.Equal(t, 1, strings.Count(rec.Body.String(), "event: error"))
	require.Contains(t, rec.Body.String(), "upstream_error")
}

func TestChatCompletionsErrorAfterSSEWaitUsesStreamTerminal(t *testing.T) {
	c, rec := newHelperTestContext(http.MethodPost, EndpointChatCompletions)
	t.Cleanup(installAttemptBudget(c))
	c.Header("Content-Type", "text/event-stream")
	_, err := c.Writer.WriteString(": ping\n\n")
	require.NoError(t, err)

	(&GatewayHandler{}).chatCompletionsErrorResponse(c, http.StatusTooManyRequests, "rate_limit_error", "Too many pending requests, please retry later")

	require.True(t, strings.HasPrefix(rec.Body.String(), ": ping\n\n"))
	require.Contains(t, rec.Body.String(), "event: error")
	require.Contains(t, rec.Body.String(), "rate_limit_error")
	require.False(t, strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(rec.Body.String(), ": ping\n\n")), "{"))
}

func TestGatewayNativeGeminiSkipsMixedAntigravityAPIKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	groupID := int64(2401)
	accountID := int64(2402)
	group := &service.Group{ID: groupID, Hydrated: true, Platform: service.PlatformGemini, Status: service.StatusActive}
	account := &service.Account{
		ID: accountID, Name: "ag-mixed-key", Platform: service.PlatformAntigravity, Type: service.AccountTypeAPIKey,
		Credentials:   map[string]any{"api_key": "tok_xxx"},
		Extra:         map[string]any{"mixed_scheduling": true},
		Concurrency:   1,
		Priority:      1,
		Status:        service.StatusActive,
		Schedulable:   true,
		AccountGroups: []service.AccountGroup{{AccountID: accountID, GroupID: groupID}},
	}
	handler, cleanup := newTestGatewayHandler(t, group, []*service.Account{account})
	defer cleanup()

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	body := []byte(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`)
	req := httptest.NewRequest(http.MethodPost, "/v1beta/models/gemini-2.5-flash:generateContent", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	c.Request = req.WithContext(context.WithValue(req.Context(), ctxkey.Group, group))
	c.Params = gin.Params{{Key: "modelAction", Value: "/gemini-2.5-flash:generateContent"}}
	c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{
		ID: 2403, UserID: 2404, GroupID: &groupID, Group: group, Status: service.StatusActive,
		User: &service.User{ID: 2404, Concurrency: 10, Balance: 100},
	})
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2404, Concurrency: 10})

	handler.GeminiV1BetaModels(c)

	require.NotEqual(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.NotContains(t, recorder.Body.String(), "Failed to get upstream access token")
	require.NotContains(t, recorder.Body.String(), "Antigravity compatibility service is not configured")
}
