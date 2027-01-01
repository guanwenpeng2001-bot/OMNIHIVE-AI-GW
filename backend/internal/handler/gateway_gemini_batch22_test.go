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

func TestGatewayChatCompletionsGeminiGroupForwardsMixedAntigravity(t *testing.T) {
	gin.SetMode(gin.TestMode)
	groupID := int64(2201)
	accountID := int64(2202)
	group := &service.Group{ID: groupID, Hydrated: true, Platform: service.PlatformGemini, Status: service.StatusActive}
	account := &service.Account{
		ID: accountID, Name: "ag-mixed", Platform: service.PlatformAntigravity, Type: service.AccountTypeOAuth,
		Credentials:   map[string]any{"access_token": "tok_xxx"},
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
	body := []byte(`{"model":"gemini-2.5-flash","messages":[{"role":"user","content":"hi"}]}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	c.Request = req.WithContext(context.WithValue(req.Context(), ctxkey.Group, group))
	c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{
		ID: 2203, UserID: 2204, GroupID: &groupID, Group: group, Status: service.StatusActive,
		User: &service.User{ID: 2204, Concurrency: 10, Balance: 100},
	})
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2204, Concurrency: 10})

	handler.ChatCompletions(c)

	require.Equal(t, http.StatusBadGateway, recorder.Code, recorder.Body.String())
	require.Contains(t, recorder.Body.String(), "Antigravity compatibility service is not configured")
	require.NotContains(t, recorder.Body.String(), "All available accounts exhausted")
	require.NotContains(t, recorder.Body.String(), "No available accounts")
}

func TestGatewayResponsesGeminiGroupUsesGeminiSwitchBudget(t *testing.T) {
	gin.SetMode(gin.TestMode)
	groupID := int64(2211)
	group := &service.Group{ID: groupID, Hydrated: true, Platform: service.PlatformGemini, Status: service.StatusActive}
	account := &service.Account{
		ID: 2212, Platform: service.PlatformGemini, Type: service.AccountTypeAPIKey,
		Credentials:   map[string]any{"api_key": "test-key"},
		Status:        service.StatusActive,
		Schedulable:   true,
		Concurrency:   1,
		Priority:      1,
		AccountGroups: []service.AccountGroup{{AccountID: 2212, GroupID: groupID}},
	}
	handler, cleanup := newTestGatewayHandler(t, group, []*service.Account{account})
	defer cleanup()
	handler.maxAccountSwitches = 10
	handler.maxAccountSwitchesGemini = 1

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	body := []byte(`{"model":"gemini-2.5-flash","input":"hi"}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	c.Request = req.WithContext(context.WithValue(req.Context(), ctxkey.Group, group))
	c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{
		ID: 2213, UserID: 2214, GroupID: &groupID, Group: group, Status: service.StatusActive,
		User: &service.User{ID: 2214, Concurrency: 10, Balance: 100},
	})
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2214, Concurrency: 10})

	handler.Responses(c)

	plan := service.GatewayRequestPlanFromContext(c.Request.Context())
	require.NotNil(t, plan)
	require.Equal(t, 1, plan.Snapshot().MaxAccountSwitches)
	require.Equal(t, 1, plan.Snapshot().MaxAccountSwitchesGemini)
}

func TestGatewayChatCompletionsGeminiGroupSnapshotsGeminiSwitchBudget(t *testing.T) {
	gin.SetMode(gin.TestMode)
	groupID := int64(2221)
	group := &service.Group{ID: groupID, Hydrated: true, Platform: service.PlatformGemini, Status: service.StatusActive}
	account := &service.Account{
		ID: 2222, Platform: service.PlatformGemini, Type: service.AccountTypeAPIKey,
		Credentials:   map[string]any{"api_key": "test-key"},
		Status:        service.StatusActive,
		Schedulable:   true,
		Concurrency:   1,
		Priority:      1,
		AccountGroups: []service.AccountGroup{{AccountID: 2222, GroupID: groupID}},
	}
	handler, cleanup := newTestGatewayHandler(t, group, []*service.Account{account})
	defer cleanup()
	handler.maxAccountSwitches = 10
	handler.maxAccountSwitchesGemini = 1

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	body := []byte(`{"model":"gemini-2.5-flash","messages":[{"role":"user","content":"hi"}]}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	c.Request = req.WithContext(context.WithValue(req.Context(), ctxkey.Group, group))
	c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{
		ID: 2223, UserID: 2224, GroupID: &groupID, Group: group, Status: service.StatusActive,
		User: &service.User{ID: 2224, Concurrency: 10, Balance: 100},
	})
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2224, Concurrency: 10})

	handler.ChatCompletions(c)

	plan := service.GatewayRequestPlanFromContext(c.Request.Context())
	require.NotNil(t, plan)
	require.Equal(t, 1, plan.Snapshot().MaxAccountSwitches)
}
