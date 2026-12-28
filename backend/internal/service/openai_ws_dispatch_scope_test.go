package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/config"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/core/scope"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/gateway/execution/journal"
	"github.com/stretchr/testify/require"
)

func TestOpenAIWSPooledDispatchScopeDenial(t *testing.T) {
	cfg := &config.Config{}
	cfg.Gateway.OpenAIWS.Enabled = true
	cfg.Gateway.OpenAIWS.APIKeyEnabled = true
	cfg.Gateway.OpenAIWS.ResponsesWebsocketsV2 = true
	cfg.Gateway.OpenAIWS.MaxConnsPerAccount = 2
	cfg.Gateway.OpenAIWS.MaxIdlePerAccount = 2
	cfg.Gateway.OpenAIWS.QueueLimitPerConn = 1

	conn := &openAIWSCaptureConn{}
	dialer := &openAIWSQueueDialer{conns: []openAIWSClientConn{conn, &openAIWSCaptureConn{}}}
	pool := newOpenAIWSConnPool(cfg)
	pool.setClientDialerForTest(dialer)
	t.Cleanup(pool.Close)
	svc := &OpenAIGatewayService{
		cfg:              cfg,
		openaiWSResolver: NewOpenAIWSProtocolResolver(cfg),
		openaiWSPool:     pool,
	}
	account := catalogEvidenceAccount(1, PlatformOpenAI, "gpt-5.1")
	account.Concurrency = 1
	account.Extra["responses_websockets_v2_enabled"] = true
	ctx, store := openAIWSDispatchDenialContext(t)

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/responses", nil).WithContext(ctx)
	// Supply the existing in-memory reader so the unopened client connection performs no I/O.
	c.Set("openai_ws_ingress_reader", &openAIWSIngressReader{ctx: t.Context()})
	afterTurnCalls := 0
	hooks := &OpenAIWSIngressHooks{
		AfterTurn: func(turn int, result *OpenAIForwardResult, err error) {
			afterTurnCalls++
			require.Equal(t, 1, turn)
			require.Nil(t, result)
			require.ErrorIs(t, err, journal.ErrScope)
		},
	}
	payload := []byte(`{"type":"response.create","model":"gpt-5.1","store":true,"input":"hello"}`)
	err := svc.ProxyResponsesWebSocketFromClient(ctx, c, &coderws.Conn{}, &account, "test-token", payload, hooks)

	require.ErrorIs(t, err, journal.ErrScope)
	require.Equal(t, 1, afterTurnCalls)
	require.Zero(t, store.sends)
	require.Empty(t, AttemptBudgetFromContext(ctx).Snapshot())
	require.Empty(t, conn.writes)
	require.Equal(t, 1, dialer.DialCount())
	require.False(t, conn.closed, "a denial before send must leave the connection reusable")
}

func TestOpenAIWSHTTPBridgeDispatchScopeDenial(t *testing.T) {
	for _, turn := range []int{1, 2} {
		t.Run(fmt.Sprint(turn), func(t *testing.T) {
			ctx, store := openAIWSDispatchDenialContext(t)
			upstream := &httpUpstreamRecorder{}
			svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream}
			account := catalogEvidenceAccount(1, PlatformOpenAI, "gpt-5.1")
			account.Concurrency = 1
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodGet, "/v1/responses", nil).WithContext(ctx)
			payload := []byte(`{"type":"response.create","model":"gpt-5.1","input":"hello"}`)
			var writes int

			result, err := svc.proxyOpenAIWSHTTPBridgeTurn(ctx, c, &account, "test-token", payload, len(payload),
				"gpt-5.1", "", "", "", "", turn, func([]byte) error {
					writes++
					return nil
				})

			require.Nil(t, result)
			require.ErrorIs(t, err, journal.ErrScope)
			require.Zero(t, writes, "leave the denial for the WebSocket handler")
			require.Zero(t, store.sends)
			require.Empty(t, upstream.requests)
			require.Empty(t, AttemptBudgetFromContext(ctx).Snapshot())
		})
	}
}

type openAIWSBridgeDispatchFailureJournal struct {
	journal.Store
	calls int
}

func (j *openAIWSBridgeDispatchFailureJournal) Dispatch(context.Context, journal.AdmittedExecution, int, int64) (journal.Attempt, error) {
	j.calls++
	return journal.Attempt{}, journal.ErrDispatch
}

func TestOpenAIWSHTTPBridgeLaterTurnAdmissionDenial(t *testing.T) {
	accountTPMLimit := &TPMLimitExceeded{Scope: TPMScopeAccount}
	for _, tt := range []struct {
		name string
		want error
	}{
		{name: "account_tpm", want: accountTPMLimit},
		{name: "journal_dispatch", want: journal.ErrDispatch},
		{name: "lane_pricing", want: ErrModelPricingUnavailable},
		{name: "revoked_model_binding", want: ErrAccountModelUnsupported},
		{name: "rejected_field_retry_exhausts_attempt", want: ErrAttemptBudgetExhausted},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, _ := openAIWSDispatchDenialContext(t)
			plan := GatewayRequestPlanFromContext(ctx)
			upstream := &httpUpstreamRecorder{responses: []*http.Response{{
				StatusCode: http.StatusOK,
				Body: io.NopCloser(strings.NewReader(
					"data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_first\"}}\n\n",
				)),
			}}}
			svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream}
			account := catalogEvidenceAccount(1, PlatformOpenAI, "gpt-5.1")
			account.Concurrency = 1
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodGet, "/v1/responses", nil)
			var writes [][]byte
			write := func(msg []byte) error {
				return writeAttemptWS(ctx, msg, func() error {
					writes = append(writes, msg)
					return nil
				})
			}
			first := []byte("{\"type\":\"response.create\",\"model\":\"gpt-5.1\",\"input\":\"first\"}")
			BeginAttemptStreamTurn(ctx, 1)
			result, err := svc.proxyOpenAIWSHTTPBridgeTurn(WithGatewayRequestPlan(ctx, nil), c, &account, "test-token", first, len(first),
				"gpt-5.1", "", "", "", "", 1, write)
			require.NoError(t, err)
			require.NotNil(t, result)
			require.Equal(t, "resp_first", result.RequestID)
			require.Len(t, writes, 1)

			BeginAttemptStreamTurn(ctx, 2)
			store := &openAIWSBridgeDispatchFailureJournal{}
			wantSends, wantAttempts := 1, 0
			switch tt.want {
			case accountTPMLimit:
				plan.settlement = NewUsageSettlementService(&tpmBoundaryRepository{rejection: accountTPMLimit}, nil, nil)
			case journal.ErrDispatch:
				plan.store = store
				ctx = journal.WithReauthorization(ctx, func(context.Context, scope.Authorized, string) error { return nil })
			case ErrModelPricingUnavailable:
				require.NoError(t, plan.ReserveBudget(ctx, RequestBudgetEstimate{Group: &Group{Platform: PlatformComposite}}))
			case ErrAccountModelUnsupported:
				account.Extra = catalogEvidenceAccount(account.ID, PlatformOpenAI, "gpt-5.2").Extra
			case ErrAttemptBudgetExhausted:
				plan.store = nil
				upstream.responses = []*http.Response{{
					StatusCode: http.StatusBadRequest,
					Body: io.NopCloser(strings.NewReader(
						"{\"error\":{\"type\":\"invalid_request_error\",\"code\":\"invalid_parameter\",\"param\":\"truncation\",\"message\":\"Unsupported parameter: truncation\"}}",
					)),
				}}
				wantSends, wantAttempts = 2, 1
			}

			second := []byte("{\"type\":\"response.create\",\"model\":\"gpt-5.1\",\"input\":\"second\",\"truncation\":\"auto\"}")
			result, err = svc.proxyOpenAIWSHTTPBridgeTurn(ctx, c, &account, "test-token", second, len(second),
				"gpt-5.1", "", "", "", "", 2, write)
			require.Nil(t, result)
			require.ErrorIs(t, err, tt.want)
			if tt.want == accountTPMLimit {
				require.True(t, IsTPMAdmissionError(err))
			} else {
				var failoverErr *UpstreamFailoverError
				require.NotErrorAs(t, err, &failoverErr)
			}
			if tt.want == journal.ErrDispatch {
				require.Equal(t, 1, store.calls)
			}
			require.Len(t, writes, 1, "only the completed first turn reached the client")
			require.Len(t, upstream.requests, wantSends)
			attempts := AttemptBudgetFromContext(ctx).Snapshot()
			require.Len(t, attempts, wantAttempts)
			if wantAttempts != 0 {
				require.Equal(t, "rejected", attempts[0].Outcome)
				require.Equal(t, 2, attempts[0].Turn)
			}
		})
	}
}

func TestOpenAIWSPassthroughDispatchScopeDenial(t *testing.T) {
	upstream := newStagedPassthroughConn()
	gateway := newPassthroughLifecycleService(passthroughLifecycleConfig(), upstream)
	account := catalogEvidenceAccount(1, PlatformOpenAI, "gpt-5.1")
	account.Concurrency = 1
	account.Extra["openai_apikey_responses_websockets_v2_mode"] = OpenAIWSIngressModePassthrough

	ctx, store := openAIWSDispatchDenialContext(t)
	denied := GatewayRequestPlanFromContext(ctx)
	ctx = WithGatewayRequestPlan(ctx, nil)
	var active atomic.Pointer[GatewayRequestPlan]
	type completion struct {
		turn   int
		result *OpenAIForwardResult
		err    error
	}
	turns := make(chan completion, 3)
	hooks := &OpenAIWSIngressHooks{
		RequestPlan: active.Load,
		BeforeRequest: func(turn int, _ []byte, _ string) error {
			BeginAttemptStreamTurn(ctx, turn)
			active.Store(denied)
			return nil
		},
		AfterTurn: func(turn int, result *OpenAIForwardResult, err error) {
			turns <- completion{turn, result, err}
		},
	}
	server, stopped := startPassthroughHookRecordingServer(t, ctx, gateway, &account, hooks)
	defer server.Close()
	client := dialPassthroughLifecycleClient(t, server)
	defer func() { _ = client.CloseNow() }()
	requirePassthroughUpstreamWrite(t, upstream, 3*time.Second)
	upstream.Send(`{"type":"response.completed","response":{"id":"resp_first","model":"gpt-5.1","usage":{"input_tokens":1,"output_tokens":1}}}`)
	_, err := readPassthroughLifecycleFrame(t, client, 3*time.Second)
	require.NoError(t, err)

	writeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	require.NoError(t, client.Write(writeCtx, coderws.MessageBinary, []byte(`{"type":"response.create","model":"gpt-5.1","input":"next"}`)))
	select {
	case err = <-stopped:
		require.ErrorIs(t, err, journal.ErrScope)
	case <-writeCtx.Done():
		t.Fatal("denied follow-up did not end the relay")
	}
	require.Empty(t, upstream.writes)
	require.Zero(t, store.sends)
	require.Len(t, turns, 2)
	first, second := <-turns, <-turns
	require.Equal(t, 1, first.turn)
	require.NotNil(t, first.result)
	require.NoError(t, first.err)
	require.Equal(t, 2, second.turn)
	require.Nil(t, second.result)
	require.ErrorIs(t, second.err, journal.ErrScope)
}

func openAIWSDispatchDenialContext(t *testing.T) (context.Context, *compositeDispatchJournal) {
	t.Helper()
	owner := scope.Authorized{WorkspaceID: 1, ProjectID: 2, KeyID: 3}
	store := &compositeDispatchJournal{}
	ctx := journal.WithReauthorization(t.Context(), func(_ context.Context, frozen scope.Authorized, _ string) error {
		if frozen != owner {
			return fmt.Errorf("unexpected dispatch scope")
		}
		return fmt.Errorf("synthetic dispatch denial: %w", journal.ErrScope)
	})
	ctx = WithStreamAttemptBudget(ctx)
	ctx, plan := captureGatewayRequestPlan(ctx, GatewayRequestSpec{Model: "gpt-5.1"}, nil, nil, nil)
	installUnlimitedTPMFixture(plan)
	plan.store = store
	plan.execution = journal.AdmittedExecution{RequestID: journal.NewID(), Scope: owner}
	return ctx, store
}
