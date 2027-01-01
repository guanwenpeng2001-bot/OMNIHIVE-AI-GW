//go:build unit

package handler

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/ctxkey"
	middleware "github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/server/middleware"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
	"github.com/stretchr/testify/require"
)

func TestMessagesFailoverExhaustedCopiesRetryAfter(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

	(&GatewayHandler{}).handleFailoverExhausted(c, &service.UpstreamFailoverError{
		StatusCode:      http.StatusTooManyRequests,
		ResponseHeaders: http.Header{"Retry-After": []string{"17"}},
	}, service.PlatformAnthropic, false)

	require.Equal(t, http.StatusTooManyRequests, recorder.Code)
	require.Equal(t, "17", recorder.Header().Get("Retry-After"))
}

func TestGeminiFailoverExhaustedCopiesRetryAfter(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1beta/models/gemini-2.5-flash:generateContent", nil)

	(&GatewayHandler{}).handleGeminiFailoverExhausted(c, &service.UpstreamFailoverError{
		StatusCode:      http.StatusTooManyRequests,
		ResponseHeaders: http.Header{"Retry-After": []string{"23"}},
	})

	require.Equal(t, http.StatusTooManyRequests, recorder.Code)
	require.Equal(t, "23", recorder.Header().Get("Retry-After"))
}

func TestGatewayResponsesGeminiGroupSkipsMixedAntigravityAPIKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	groupID := int64(2301)
	accountID := int64(2302)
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
	body := []byte(`{"model":"gemini-2.5-flash","input":"hi"}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	c.Request = req.WithContext(context.WithValue(req.Context(), ctxkey.Group, group))
	c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{
		ID: 2303, UserID: 2304, GroupID: &groupID, Group: group, Status: service.StatusActive,
		User: &service.User{ID: 2304, Concurrency: 10, Balance: 100},
	})
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2304, Concurrency: 10})

	handler.Responses(c)

	require.NotEqual(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.NotContains(t, recorder.Body.String(), "Antigravity compatibility service is not configured")
}

func TestGatewayMessagesGeminiGroupSkipsMixedAntigravityAPIKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	groupID := int64(2311)
	accountID := int64(2312)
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
	body := []byte(`{"model":"gemini-2.5-flash","max_tokens":16,"messages":[{"role":"user","content":"hi"}]}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	c.Request = req.WithContext(context.WithValue(req.Context(), ctxkey.Group, group))
	c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{
		ID: 2313, UserID: 2314, GroupID: &groupID, Group: group, Status: service.StatusActive,
		User: &service.User{ID: 2314, Concurrency: 10, Balance: 100},
	})
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2314, Concurrency: 10})

	handler.Messages(c)

	require.NotEqual(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.NotContains(t, recorder.Body.String(), "Failed to get upstream access token")
}
