//go:build unit

package handler

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/core/scope"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/gateway/execution/attempt"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/gateway/execution/journal"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/gateway/execution/lifecycle"
	middleware "github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/server/middleware"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type dispatchScopeJournal struct {
	admitted   bool
	dispatches int
	revoked    bool
}

func (s *dispatchScopeJournal) Admit(ctx context.Context, in journal.Admission) (journal.AdmittedExecution, bool, error) {
	owner, ok := scope.From(ctx)
	if !ok {
		return journal.AdmittedExecution{}, false, journal.ErrScope
	}
	s.admitted = true
	s.revoked = true
	return journal.AdmittedExecution{RequestID: in.RequestID, Scope: owner, AttemptBudget: in.AttemptBudget, Deadline: in.Deadline, Versions: in.Versions}, false, nil
}

func (s *dispatchScopeJournal) Dispatch(_ context.Context, ex journal.AdmittedExecution, n int, accountID int64) (journal.Attempt, error) {
	s.dispatches++
	return journal.Attempt{ID: journal.NewID(), RequestID: ex.RequestID, Number: n, AccountID: accountID}, nil
}
func (*dispatchScopeJournal) Observe(context.Context, journal.Attempt) error { return nil }
func (*dispatchScopeJournal) Decision(context.Context, string, attempt.AttemptDecision) error {
	return nil
}
func (*dispatchScopeJournal) Finish(context.Context, string, lifecycle.State, bool) error { return nil }

func TestGatewayDispatchScopeDenial(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name  string
		path  string
		serve func(*OpenAIGatewayHandler, *gin.Context)
	}{
		{"Chat", "/v1/chat/completions", (*OpenAIGatewayHandler).ChatCompletions},
		{"Responses", "/v1/responses", (*OpenAIGatewayHandler).Responses},
		{"Messages", "/v1/messages", (*OpenAIGatewayHandler).Messages},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := &requestPlanHTTPFixture{t: t}
			handler := newOpenAIResponsesFailoverTestHandler(t, upstream)
			group := &service.Group{ID: 3131, Platform: service.PlatformOpenAI, Status: service.StatusActive, Hydrated: true, AllowMessagesDispatch: true}
			c, response := requestPlanHTTPContext(tc.path, `{"model":"gpt-5.1","messages":[{"role":"user","content":"hello"}],"input":"hello","max_tokens":32,"stream":false}`, group)
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 1, Concurrency: 0})
			owner := scope.Authorized{WorkspaceID: 7, ProjectID: 8, ActorID: 1, KeyID: 2, KeyOwnerID: 1, FundingUserID: 1, Version: 1}
			store := &dispatchScopeJournal{}
			checks := 0
			ctx := journal.WithStore(scope.With(c.Request.Context(), owner), store)
			ctx = journal.WithReauthorization(ctx, func(_ context.Context, frozen scope.Authorized, _ string) error {
				checks++
				require.Equal(t, owner, frozen)
				if store.revoked {
					return fmt.Errorf("private authorization detail: %w", journal.ErrScope)
				}
				return nil
			})
			c.Request = c.Request.WithContext(ctx)

			tc.serve(handler, c)

			require.True(t, store.admitted, "the initial execution must be admitted")
			require.Equal(t, 1, checks, "dispatch must reauthorize the admitted execution; status=%d code=%s", response.Code, gjson.GetBytes(response.Body.Bytes(), "error.code").String())
			require.Zero(t, store.dispatches)
			require.Zero(t, upstream.calls)
			require.Equal(t, http.StatusForbidden, response.Code, response.Body.String())
			require.Equal(t, "permission_error", gjson.GetBytes(response.Body.Bytes(), "error.type").String())
			require.Equal(t, "Access denied", gjson.GetBytes(response.Body.Bytes(), "error.message").String())
			require.NotContains(t, response.Body.String(), "private authorization detail")
			_, hasUpstreamError := c.Get(service.OpsUpstreamErrorsKey)
			require.False(t, hasUpstreamError)
			require.Zero(t, handler.gatewayService.SnapshotOpenAIAccountSchedulerMetrics().AccountSwitchTotal)
		})
	}
}

func TestGatewayHeartbeatDispatchDenialUsage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name             string
		statuses         []int
		protocolRejected bool
		usageRecorded    bool
		reviewAccount    int64
	}{
		{name: "http_rejected", statuses: []int{429}},
		{name: "protocol_rejected", statuses: []int{200}, protocolRejected: true},
		{name: "multiple_rejections", statuses: []int{429, 400}},
		{name: "accepted", statuses: []int{200}, reviewAccount: 3},
		{name: "ambiguous_http_failure", statuses: []int{503}, reviewAccount: 3},
		{name: "earlier_ambiguous_send", statuses: []int{503, 429}, reviewAccount: 3},
		{name: "last_accepted", statuses: []int{429, 200}, reviewAccount: 4},
		{name: "partial_usage", statuses: []int{200}, usageRecorded: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(response)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
			key := &service.APIKey{ID: 2, UserID: 1, WorkspaceID: 7}
			owner := scope.Authorized{WorkspaceID: 7, ProjectID: 8, ActorID: 1, KeyID: 2, KeyOwnerID: 1, FundingUserID: 1, Version: 1}
			store := &dispatchScopeJournal{}
			ctx := journal.WithStore(scope.With(c.Request.Context(), owner), store)
			ctx = journal.WithReauthorization(ctx, func(context.Context, scope.Authorized, string) error {
				if store.revoked {
					return journal.ErrScope
				}
				return nil
			})
			c.Request = c.Request.WithContext(ctx)
			receipts := &interruptedStreamReceiptRepo{}
			settlement := service.NewUsageSettlementService(receipts, nil, nil)
			gateway := service.ProvideOpenAIGatewayService(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, settlement)
			handler := &OpenAIGatewayHandler{gatewayService: gateway}
			finish, ok := beginResponsesExecution(c, gateway, key, "gpt-5", []byte(`{"stream":true}`), len(tc.statuses), handler.errorResponse)
			require.True(t, ok)
			ctx = c.Request.Context()
			plan := service.GatewayRequestPlanFromContext(ctx)
			store.revoked = false
			for index, status := range tc.statuses {
				observe, err := service.BeginGenerationAttempt(ctx, int64(index+3))
				require.NoError(t, err)
				observe(status, nil)
			}
			if tc.protocolRejected {
				plan.MarkLastAttemptPreGenerationRejected()
			}
			if tc.usageRecorded {
				require.True(t, claimGatewayUsage(ctx))
			}

			c.Header("Content-Type", "text/event-stream")
			_, err := c.Writer.WriteString(": ping\n\n")
			require.NoError(t, err)
			c.Writer.Flush()
			store.revoked = true
			_, err = service.BeginGenerationAttempt(ctx, 5)
			require.ErrorIs(t, err, journal.ErrScope)
			require.True(t, writeGatewayAdmissionRequestError(c, err))
			finish()

			require.Equal(t, len(tc.statuses), store.dispatches)
			require.Equal(t, http.StatusOK, response.Code)
			require.Contains(t, response.Body.String(), "permission_denied")
			require.True(t, plan.State().Finalized)
			require.Equal(t, tc.usageRecorded || tc.reviewAccount != 0, plan.State().UsageClaimed)
			if tc.reviewAccount == 0 {
				require.Nil(t, receipts.receipt)
				return
			}
			require.NotNil(t, receipts.receipt)
			require.Equal(t, tc.reviewAccount, receipts.receipt.Usage.AccountID)
			require.Equal(t, service.UsageSettlementNeedsReview, receipts.receipt.State)
			require.Equal(t, "interrupted", receipts.receipt.CompletionState)
		})
	}
}

func TestGatewayDispatchScopeErrorWriter(t *testing.T) {
	gin.SetMode(gin.TestMode)
	denial := fmt.Errorf("private authorization detail: %w", journal.ErrScope)
	t.Run("wrapped failover cause", func(t *testing.T) {
		response := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(response)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
		require.True(t, writeGatewayAdmissionRequestError(c, &service.UpstreamFailoverError{StatusCode: http.StatusBadGateway, Cause: denial}))
		require.Equal(t, http.StatusForbidden, response.Code)
		require.Equal(t, "permission_error", gjson.GetBytes(response.Body.Bytes(), "error.type").String())
		require.NotContains(t, response.Body.String(), "private authorization detail")
	})
	t.Run("committed response", func(t *testing.T) {
		response := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(response)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
		c.String(http.StatusAccepted, "already committed")
		require.True(t, writeGatewayAdmissionRequestError(c, denial))
		require.Equal(t, http.StatusAccepted, response.Code)
		require.Equal(t, "already committed", response.Body.String())
	})
	t.Run("committed stream gets one terminal", func(t *testing.T) {
		response := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(response)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
		finish := installAttemptBudget(c)
		defer finish()
		c.Header("Content-Type", "text/event-stream")
		_, err := c.Writer.WriteString(": ping\n\n")
		require.NoError(t, err)
		require.True(t, writeGatewayAdmissionRequestError(c, denial))
		body := response.Body.String()
		require.Contains(t, body, "response.failed")
		require.Contains(t, body, "permission_denied")
		require.True(t, writeGatewayAdmissionRequestError(c, denial))
		require.Equal(t, body, response.Body.String())
	})
	t.Run("transport failure remains eligible", func(t *testing.T) {
		response := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(response)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
		require.False(t, writeGatewayAdmissionRequestError(c, errors.New("synthetic transport failure")))
		require.False(t, c.Writer.Written())
	})
}

type scopeTestTransportFailure struct {
	service.HTTPUpstream
	accountIDs []int64
}

func (u *scopeTestTransportFailure) Do(_ *http.Request, _ string, accountID int64, _ int) (*http.Response, error) {
	u.accountIDs = append(u.accountIDs, accountID)
	return nil, &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("synthetic dial failure")}
}

func TestGatewayTransportErrorStillFailsOver(t *testing.T) {
	gin.SetMode(gin.TestMode)
	upstream := &scopeTestTransportFailure{}
	handler := newOpenAIResponsesFailoverTestHandler(t, upstream)
	c, response := newOpenAIResponsesFailoverTestContext(t, nil)
	handler.Responses(c)
	require.Equal(t, []int64{1, 2}, upstream.accountIDs)
	require.Equal(t, http.StatusBadGateway, response.Code)
}
