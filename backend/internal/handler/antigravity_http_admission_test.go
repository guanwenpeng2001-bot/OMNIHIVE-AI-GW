//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/gateway/execution/journal"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type rejectedAntigravityImages struct {
	failure   error
	committed bool
	accounts  []int64
}

func (p *rejectedAntigravityImages) ForwardImages(_ context.Context, c *gin.Context, account *service.Account, _ *service.AntigravityImagesRequest, _ ...service.ForwardGeminiOption) (*service.ForwardResult, error) {
	p.accounts = append(p.accounts, account.ID)
	if p.committed {
		c.JSON(http.StatusConflict, gin.H{"error": "already written"})
	}
	return nil, p.failure
}

func TestAntigravityHTTPAdmission(t *testing.T) {
	scopeErr := fmt.Errorf("private reauthorization detail: %w", journal.ErrScope)
	limit := &service.TPMLimitExceeded{Scope: service.TPMScopeAccount, ResetAt: time.Now().Add(time.Hour)}
	accountTPM := &service.UpstreamFailoverError{StatusCode: 429, TPM: limit}
	price := service.UpstreamFailoverError{StatusCode: 422, ClientStatusCode: 422, ClientMessage: "No applicable pricing is available for this model", Reason: service.LanePricingUnavailableReason, NextAccountAction: service.NextAccountStop}
	exclude := price
	exclude.NextAccountAction = service.NextAccountRetry
	exclude.ExcludePlatformOnFailover = true
	binding := &service.UpstreamFailoverError{StatusCode: 422, ClientStatusCode: 422, ClientMessage: service.ModelBindingRejectedClientMessage, Reason: service.ModelBindingRejectedReason}
	for _, tc := range []struct {
		name                      string
		err                       error
		candidates, calls, status int
		code                      string
		committed                 bool
	}{
		{"scope", scopeErr, 2, 1, 403, "permission_error", false},
		{"dispatch", journal.ErrDispatch, 2, 1, 503, "api_error", false},
		{"wrapped_scope", &service.UpstreamFailoverError{StatusCode: 502, Cause: scopeErr}, 2, 1, 403, "permission_error", false},
		{"price_stop", &price, 2, 1, 422, string(price.Reason), false},
		{"excluded_platform", &exclude, 2, 1, 422, string(price.Reason), false},
		{"budget_stop", &service.UpstreamFailoverError{StatusCode: 429, Reason: service.LaneBudgetExceededReason, ClientStatusCode: 429, ClientMessage: "Request budget exhausted", NextAccountAction: service.NextAccountStop}, 2, 1, 429, "rate_limit_error", false},
		{"binding_selection_exhausted", binding, 1, 1, 422, string(binding.Reason), false},
		{"binding_switch_limit", binding, 2, 2, 422, string(binding.Reason), false},
		{"account_tpm_selection_exhausted", accountTPM, 1, 1, 429, limit.Error(), false},
		{"account_tpm_switch_limit", accountTPM, 2, 2, 429, limit.Error(), false},
		{"request_tpm", service.ErrTPMStateUnavailable, 2, 1, 503, "TPM_STATE_UNAVAILABLE", false},
		{"transport_switch", &service.UpstreamFailoverError{StatusCode: 502}, 2, 2, 502, "api_error", false},
		{"committed", accountTPM, 2, 1, 409, "", true},
	} {
		t.Run("images/"+tc.name, func(t *testing.T) {
			group := antigravityImagesGroup(service.PlatformAntigravity, true)
			model := "gemini-2.5-flash-image"
			var accounts []*service.Account
			for i := 1; i <= tc.candidates; i++ {
				id := int64(i)
				accounts = append(accounts, &service.Account{ID: id, Platform: group.Platform, Type: service.AccountTypeOAuth,
					Status: service.StatusActive, Schedulable: true, Concurrency: 1, AccountGroups: []service.AccountGroup{{AccountID: id, GroupID: group.ID}},
					Credentials: map[string]any{"model_mapping": map[string]any{model: model}}})
			}
			h, finish := newTestGatewayHandler(t, group, accounts)
			t.Cleanup(finish)
			c, res := requestPlanHTTPContext("/v1/images/generations", `{"model":"gemini-2.5-flash-image","prompt":"x"}`, group)
			provider := &rejectedAntigravityImages{failure: fmt.Errorf("provider: %w", tc.err), committed: tc.committed}

			h.antigravityImages(c, provider)

			require.Len(t, provider.accounts, tc.calls, res.Body.String())
			if tc.calls == 2 {
				require.NotEqual(t, provider.accounts[0], provider.accounts[1])
			}
			require.Equal(t, tc.status, res.Code, res.Body.String())
			require.True(t, json.Valid(res.Body.Bytes()), res.Body.String())
			require.Equal(t, tc.code, gjson.GetBytes(res.Body.Bytes(), "error.code").String())
			if tc.committed {
				require.JSONEq(t, `{"error":"already written"}`, res.Body.String())
			}
			if tc.code == limit.Error() {
				require.NotEmpty(t, res.Header().Get("Retry-After"))
			}
			require.NotContains(t, res.Body.String(), "private reauthorization detail")
			plan := service.GatewayRequestPlanFromContext(c.Request.Context())
			require.True(t, plan.State().Finalized)
			require.False(t, plan.State().UsageClaimed)
			require.Empty(t, plan.Attempts())
		})
	}

	h := &GatewayHandler{}
	for _, tc := range []struct {
		path    string
		exhaust func(*gin.Context, *service.UpstreamFailoverError, bool)
	}{
		{EndpointChatCompletions, h.handleCCFailoverExhausted},
		{EndpointResponses, h.handleResponsesFailoverExhausted},
	} {
		t.Run(tc.path, func(t *testing.T) {
			c, res := newAntigravityImagesRequest(tc.path, "application/json", nil)
			require.False(t, writeGatewayAdmissionRequestError(c, accountTPM))
			require.False(t, c.Writer.Written())
			tc.exhaust(c, accountTPM, false)
			require.Equal(t, 429, res.Code)
			require.Equal(t, limit.Error(), gjson.GetBytes(res.Body.Bytes(), "error.code").String())
			require.NotEmpty(t, res.Header().Get("Retry-After"))
		})
		t.Run(tc.path+"/heartbeat", func(t *testing.T) {
			c, res := newAntigravityImagesRequest(tc.path, "application/json", nil)
			defer installAttemptBudget(c)()
			c.Header("Content-Type", "text/event-stream")
			_, err := c.Writer.WriteString(": ping\n\n")
			require.NoError(t, err)
			tc.exhaust(c, accountTPM, true)
			body := res.Body.String()
			require.Contains(t, body, limit.Error())
			event := "event: error\n"
			if tc.path == EndpointResponses {
				event = "event: response.failed\n"
			}
			require.Equal(t, 1, strings.Count(body, event))
			tc.exhaust(c, accountTPM, true)
			require.Equal(t, body, res.Body.String())
		})
	}
}

func TestGatewayTPMStreamTermination(t *testing.T) {
	h := &GatewayHandler{}
	oa := &OpenAIGatewayHandler{}
	accountLimit := &service.TPMLimitExceeded{Scope: service.TPMScopeAccount, ResetAt: time.Now().Add(time.Minute)}
	requestLimit := &service.TPMLimitExceeded{Scope: service.TPMScopeGroup, ResetAt: accountLimit.ResetAt}
	accountFailure := &service.UpstreamFailoverError{StatusCode: http.StatusTooManyRequests, TPM: accountLimit}
	messages := func(c *gin.Context, err *service.UpstreamFailoverError, started bool) {
		h.handleFailoverExhausted(c, err, service.PlatformAntigravity, started)
	}
	gemini := func(c *gin.Context, err *service.UpstreamFailoverError, _ bool) {
		h.handleGeminiFailoverExhausted(c, err)
	}
	for _, route := range []struct {
		name, path, event, codePath string
		exhaust                     func(*gin.Context, *service.UpstreamFailoverError, bool)
	}{
		{"chat", EndpointChatCompletions, "error", "error.code", h.handleCCFailoverExhausted},
		{"responses", EndpointResponses, "response.failed", "response.error.code", h.handleResponsesFailoverExhausted},
		{"openai_responses", EndpointResponses, "response.failed", "response.error.code", oa.handleFailoverExhausted},
		{"messages", EndpointMessages, "error", "error.code", messages},
		{"openai_messages", EndpointMessages, "error", "error.code", oa.handleAnthropicFailoverExhausted},
		{"gemini", EndpointGeminiModels + "/gemini:streamGenerateContent?alt=sse", "error", "error.code", gemini},
	} {
		t.Run(route.name, func(t *testing.T) {
			for _, denial := range []struct {
				limit *service.TPMLimitExceeded
				write func(*testing.T, *gin.Context)
			}{
				{accountLimit, func(_ *testing.T, c *gin.Context) { route.exhaust(c, accountFailure, false) }},
				{requestLimit, func(t *testing.T, c *gin.Context) {
					require.True(t, writeGatewayAdmissionRequestError(c, requestLimit))
				}},
			} {
				wantCode := denial.limit.Error()
				if route.name == "gemini" {
					wantCode = "429"
				}

				c, res := newAntigravityImagesRequest(route.path, "application/json", nil)
				defer installAttemptBudget(c)()
				denial.write(t, c)
				require.Equal(t, http.StatusTooManyRequests, res.Code)
				require.NotEmpty(t, res.Result().Header.Get("Retry-After"))
				require.True(t, json.Valid(res.Body.Bytes()))
				require.Equal(t, wantCode, gjson.GetBytes(res.Body.Bytes(), "error.code").String())

				c, res = newAntigravityImagesRequest(route.path, "application/json", nil)
				defer installAttemptBudget(c)()
				c.Header("Content-Type", "text/event-stream")
				const heartbeat = ": ping\n\n"
				_, err := c.Writer.WriteString(heartbeat)
				require.NoError(t, err)
				c.Writer.Flush()
				denial.write(t, c)
				body := res.Body.String()
				data, ok := strings.CutPrefix(body, heartbeat+"event: "+route.event+"\ndata: ")
				require.True(t, ok, body)
				payload, ok := strings.CutSuffix(data, "\n\n")
				require.True(t, ok, body)
				require.True(t, json.Valid([]byte(payload)), body)
				require.Equal(t, wantCode, gjson.Get(payload, route.codePath).String(), body)
				if route.name == "gemini" {
					require.Equal(t, "RESOURCE_EXHAUSTED", gjson.Get(payload, "error.status").String())
				}
				require.Equal(t, http.StatusOK, res.Code)
				require.Equal(t, "text/event-stream", res.Result().Header.Get("Content-Type"))
				require.Empty(t, res.Header().Get("Retry-After"))
				route.exhaust(c, accountFailure, false)
				require.True(t, writeGatewayAdmissionRequestError(c, requestLimit))
				require.Equal(t, body, res.Body.String())
			}
		})
	}
}

func TestGatewayTPMStreamBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, prefix, suffix string
		cancel               bool
	}{
		{"semantic_output", "event: message_start\ndata: {\"type\":\"message_start\"}\n\n", "event: error\n", false},
		{"native_terminal", "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n", "", false},
		{"canceled_heartbeat", ": ping\n\n", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, res := newAntigravityImagesRequest(EndpointMessages, "application/json", nil)
			ctx, cancel := context.WithCancel(c.Request.Context())
			defer cancel()
			c.Request = c.Request.WithContext(ctx)
			defer installAttemptBudget(c)()
			c.Header("Content-Type", "text/event-stream")
			_, err := c.Writer.WriteString(tc.prefix)
			require.NoError(t, err)
			c.Writer.Flush()
			if tc.cancel {
				cancel()
			}

			require.True(t, writeGatewayAdmissionRequestError(c, service.ErrTPMStateUnavailable))
			body := res.Body.String()
			if tc.suffix != "" {
				require.True(t, strings.HasPrefix(body, tc.prefix+tc.suffix), body)
				require.Contains(t, body, "TPM_STATE_UNAVAILABLE")
			} else {
				require.Equal(t, tc.prefix, body)
			}
			require.Equal(t, http.StatusOK, res.Code)
		})
	}
}
