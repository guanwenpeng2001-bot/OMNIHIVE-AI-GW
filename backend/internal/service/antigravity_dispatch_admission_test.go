//go:build unit

package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/config"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/core/scope"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/gateway/execution/journal"
	"github.com/stretchr/testify/require"
)

func antigravityDispatchAccount(t *testing.T, model string) *Account {
	t.Helper()
	account := antigravityLiveTestAccount(3757, []string{model}, nil, map[string]any{model: model})
	account.Concurrency = 1
	binding := ResolveAccountModelBinding(t.Context(), &account, model, AccountModelBindingOptions{Endpoint: "generate_content", FinalModel: model})
	require.True(t, binding.Supported)
	return &account
}

func TestAntigravityDispatchAdmission(t *testing.T) {
	for _, protocol := range []string{"chat_completions", "responses", "messages", "generate_content", "images"} {
		t.Run(protocol, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				upstream := &mockSmartRetryUpstream{}
				svc := newAntigravityCompatService(config.GatewayConfig{}, upstream)
				model := "gemini-3.1-pro-high"
				if protocol == "images" {
					model = "gemini-2.5-flash-image"
				}
				account := antigravityDispatchAccount(t, model)
				ctx, stop := WithAttemptBudget(t.Context(), 3, time.Minute)
				defer stop()
				ctx, plan := captureGatewayRequestPlan(ctx, GatewayRequestSpec{Model: model, Protocol: protocol}, nil, nil, nil)
				store := &compositeDispatchJournal{}
				plan.store = store
				installUnlimitedTPMFixture(plan)
				plan.budgetEstimate = &RequestBudgetEstimate{Group: &Group{ID: 7, Platform: PlatformComposite}}
				c, _ := newAntigravityCompatContext(http.MethodPost, "/v1/"+protocol, nil)
				c.Request = c.Request.WithContext(ctx)
				var err error
				begin := time.Now()
				switch protocol {
				case "chat_completions":
					_, err = svc.ForwardAsChatCompletions(ctx, c, account, []byte(`{"model":"gemini-3.1-pro-high","messages":[{"role":"user","content":"hello"}]}`), nil)
				case "responses":
					_, err = svc.ForwardAsResponses(ctx, c, account, []byte(`{"model":"gemini-3.1-pro-high","input":"hello"}`), nil)
				case "messages":
					_, err = svc.Forward(ctx, c, account, []byte(`{"model":"gemini-3.1-pro-high","max_tokens":32,"messages":[{"role":"user","content":"hello"}]}`), false)
				case "images":
					_, err = svc.ForwardImages(ctx, c, account, &AntigravityImagesRequest{Model: model, NativeBody: []byte(`{"contents":[{"role":"user","parts":[{"text":"blue cup"}]}]}`)})
				case "generate_content":
					_, err = svc.ForwardGemini(ctx, c, account, model, "generateContent", false, []byte(`{"contents":[{"role":"user","parts":[{"text":"hello"}]}]}`), false)
				}
				require.Empty(t, upstream.calls)
				require.Zero(t, store.sends)
				require.Empty(t, plan.Attempts())
				var rejected *UpstreamFailoverError
				require.ErrorAs(t, err, &rejected)
				require.Equal(t, LanePricingUnavailableReason, rejected.Reason)
				require.Equal(t, http.StatusUnprocessableEntity, rejected.ClientStatusCode)
				require.False(t, rejected.ShouldRetryNextAccount())
				require.False(t, rejected.ShouldReportAccountScheduleFailure())
				require.False(t, c.Writer.Written())
				require.Zero(t, time.Since(begin))
			})
		})
	}
}

func TestAntigravityDispatchAdmissionOnResend(t *testing.T) {
	const model = "gemini-3.1-pro-high"
	const url = "https://upstream.example"
	for _, branch := range []string{"smart", "single", "credits"} {
		t.Run(branch, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				upstream := &mockSmartRetryUpstream{}
				svc := newAntigravityCompatService(config.GatewayConfig{}, upstream)
				account := antigravityDispatchAccount(t, model)
				account.Extra["allow_overages"] = branch == "credits"
				checks := 0
				ctx := journal.WithReauthorization(t.Context(), func(context.Context, scope.Authorized, string) error {
					checks++
					return fmt.Errorf("scope changed: %w", journal.ErrScope)
				})
				ctx, stop := WithAttemptBudget(ctx, 3, time.Minute)
				defer stop()
				ctx, plan := captureGatewayRequestPlan(ctx, GatewayRequestSpec{Model: model}, nil, nil, nil)
				store := &compositeDispatchJournal{}
				plan.store = store
				installUnlimitedTPMFixture(plan)
				params := antigravityRetryLoopParams{
					ctx: ctx, account: account, action: "generateContent", accessToken: "fixture",
					body: []byte(`{"model":"gemini-3.1-pro-high","request":{}}`), requestedModel: model,
					httpUpstream: upstream, handleError: testConnectionHandleError,
				}
				reply := &http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{}}
				body := []byte(`{"error":{"status":"RESOURCE_EXHAUSTED","details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","metadata":{"model":"gemini-3.1-pro-high"},"reason":"RATE_LIMIT_EXCEEDED"},{"@type":"type.googleapis.com/google.rpc.RetryInfo","retryDelay":"0.5s"}]}}`)
				var got *smartRetryResult
				if branch == "single" {
					reply.StatusCode = http.StatusServiceUnavailable
					got = svc.handleSingleAccountRetryInPlace(params, reply, body, url, time.Second, model)
				} else {
					if branch == "credits" {
						body = []byte(`{"error":{"status":"RESOURCE_EXHAUSTED","message":"QUOTA_EXHAUSTED"}}`)
					}
					got = svc.handleSmartRetry(params, reply, body, url, 0, []string{url})
				}
				require.Equal(t, 1, checks)
				require.Empty(t, upstream.calls)
				require.Zero(t, store.sends)
				require.ErrorIs(t, got.err, journal.ErrScope)
				require.Nil(t, got.resp)
				require.Nil(t, got.switchError)
				require.False(t, account.isCreditsExhausted())
			})
		})
	}
}

func TestAntigravityDispatchRetriesTransportFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		upstream := &mockSmartRetryUpstream{
			responses: []*http.Response{nil, antigravityCompatSuccessResponse()},
			errors:    []error{errors.New("temporary dial failure"), nil},
		}
		params := antigravityRetryLoopParams{
			ctx: t.Context(), account: newAntigravityCompatAccount(AccountTypeOAuth), action: "generateContent",
			accessToken: "fixture", httpUpstream: upstream, body: []byte(`{"model":"gemini-3.1-pro-high","request":{}}`),
		}
		result, err := (&AntigravityGatewayService{}).antigravityRetryLoop(params)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, result.resp.StatusCode)
		require.NoError(t, result.resp.Body.Close())
		require.Len(t, upstream.calls, 2)
	})
}
