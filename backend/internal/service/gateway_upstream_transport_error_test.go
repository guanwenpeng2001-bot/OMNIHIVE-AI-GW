//go:build unit

package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/gateway/execution/journal"
	"github.com/stretchr/testify/require"
)

func TestBoundedPostPreservesDispatchDenial(t *testing.T) {
	for _, path := range []string{"raw", "chat", "responses"} {
		t.Run(path, func(t *testing.T) {
			c := newTransportErrorTestGin(t)
			upstream := &httpUpstreamRecorder{err: fmt.Errorf("dispatch: %w", journal.ErrScope)}
			account := rawChatCompletionsTestAccount()
			account.Platform = PlatformAnthropic
			svc := &GatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
			var err error
			switch path {
			case "raw":
				account.Platform = PlatformCommandCode
				openAI := &OpenAIGatewayService{cfg: svc.cfg, httpUpstream: upstream}
				ctx, received, cancel := boundedStreamContext(t.Context(), time.Second)
				defer cancel()
				_, err = openAI.sendCCUpstreamRequest(ctx, c, account, "https://upstream.example/v1/chat/completions",
					[]byte(`{"model":"amazon/ergo-1.0"}`), true, "fixture", "", "")
				received()
			case "chat":
				_, err = svc.ForwardAsChatCompletions(t.Context(), c, account,
					[]byte(`{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"hello"}]}`), nil)
			case "responses":
				_, err = svc.ForwardAsResponses(t.Context(), c, account,
					[]byte(`{"model":"claude-sonnet-4-6","input":"hello"}`), nil)
			}
			require.ErrorIs(t, err, journal.ErrScope)
			require.False(t, c.Writer.Written())
			_, recorded := c.Get(OpsUpstreamErrorsKey)
			require.False(t, recorded)
		})
	}
}

func TestDispatchLaneAdmission(t *testing.T) {
	targets := []CompositeRouteTarget{
		{Enabled: true, TargetPlatform: PlatformAnthropic, UpstreamModel: "claude-sonnet-4-6"},
		{Enabled: true, Position: 1, TargetPlatform: PlatformOpenRouter, UpstreamModel: "anthropic/claude-sonnet-4-6"},
	}
	ctx := WithCompositeRouteTargets(t.Context(), targets)
	for _, tc := range []struct {
		name           string
		cause          error
		status         int
		switchPlatform bool
	}{
		{"missing price", ErrModelPricingUnavailable, http.StatusUnprocessableEntity, true},
		{"budget exceeded", ErrAPIKeyBudgetExceeded, http.StatusTooManyRequests, false},
		{"insufficient balance", ErrAPIKeyBudgetInsufficientBalance, http.StatusTooManyRequests, false},
		{"reservation unavailable", ErrAPIKeyBudgetUnavailable, http.StatusServiceUnavailable, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newTransportErrorTestGin(t)
			account := rawChatCompletionsTestAccount()
			account.Platform = PlatformAnthropic
			upstream := &httpUpstreamRecorder{err: fmt.Errorf("dispatch: %w", tc.cause)}
			repo := &transportTempUnschedRepoStub{}
			svc := &GatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream, accountRepo: repo}
			_, err := svc.ForwardAsResponses(ctx, c, account, []byte(`{"model":"claude-sonnet-4-6","input":"hello"}`), nil)
			var failure *UpstreamFailoverError
			require.ErrorAs(t, err, &failure)
			require.Equal(t, tc.status, failure.ClientStatusCode)
			require.Equal(t, tc.switchPlatform, failure.ShouldRetryNextAccount())
			require.Equal(t, tc.switchPlatform, failure.ExcludePlatformOnFailover)
			require.False(t, failure.ShouldReportAccountScheduleFailure())
			require.Zero(t, repo.calls)
			require.False(t, c.Writer.Written())
		})
	}
}

func TestForwardEmbeddingsDispatchAdmission(t *testing.T) {
	for _, cause := range []error{journal.ErrScope, ErrModelPricingUnavailable, ErrAPIKeyBudgetExceeded} {
		t.Run(cause.Error(), func(t *testing.T) {
			c := newTransportErrorTestGin(t)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/embeddings", nil)
			account := &Account{ID: 43, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "fixture"}}
			upstream := &httpUpstreamRecorder{err: fmt.Errorf("dispatch: %w", cause)}
			svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
			_, err := svc.ForwardEmbeddings(t.Context(), c, account, []byte(`{"model":"text-embedding-3-small","input":"hello"}`), "")
			require.False(t, c.Writer.Written())
			if errors.Is(cause, journal.ErrScope) {
				require.ErrorIs(t, err, journal.ErrScope)
				return
			}
			var failure *UpstreamFailoverError
			require.ErrorAs(t, err, &failure)
			require.False(t, failure.ShouldRetryNextAccount())
			require.False(t, failure.ShouldReportAccountScheduleFailure())
			expected := http.StatusTooManyRequests
			if errors.Is(cause, ErrModelPricingUnavailable) {
				expected = http.StatusUnprocessableEntity
			}
			require.Equal(t, expected, failure.ClientStatusCode)
		})
	}
}

func TestControlledProviderDispatchAdmission(t *testing.T) {
	for _, cause := range []error{journal.ErrDispatch, journal.ErrScope, ErrModelPricingUnavailable, ErrAPIKeyBudgetExceeded, ErrAccountModelUnsupported} {
		t.Run(cause.Error(), func(t *testing.T) {
			ctx, stop := WithAttemptBudget(t.Context(), 3, time.Minute)
			defer stop()
			ctx, plan := captureGatewayRequestPlan(ctx, GatewayRequestSpec{Model: "test"}, nil, nil, nil)
			installUnlimitedTPMFixture(plan)
			store := &compositeDispatchJournal{}
			plan.store = store
			plan.admissionErr = fmt.Errorf("dispatch: %w", cause)
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://example.com/v1/responses", nil)
			require.NoError(t, err)
			_, err = controlledProvider(req, func(r *http.Request) (*http.Response, error) {
				return generationHTTP(r, 43, func(*http.Request) (*http.Response, error) {
					t.Fatal("transport invoked for a rejected dispatch")
					return nil, nil
				})
			})
			require.ErrorIs(t, err, cause)
			require.Zero(t, store.sends)
			require.Empty(t, plan.Attempts())
		})
	}
}

func TestDispatchAdmissionPreservesAccountHealth(t *testing.T) {
	resetOpenAIAdvancedSchedulerSettingCacheForTest()
	t.Cleanup(resetOpenAIAdvancedSchedulerSettingCacheForTest)
	svc := &OpenAIGatewayService{rateLimitService: newOpenAIAdvancedSchedulerRateLimitService("true")}
	account := &Account{ID: 47, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	for _, cause := range []error{
		journal.ErrScope, journal.ErrDispatch, ErrAccountModelUnsupported, ErrModelPricingUnavailable,
		&UpstreamFailoverError{StatusCode: 429, TPM: &TPMLimitExceeded{Scope: TPMScopeAccount}},
		&UpstreamFailoverError{StatusCode: 503, Reason: LaneBudgetExceededReason},
		&UpstreamFailoverError{StatusCode: 422, Reason: LanePricingUnavailableReason},
	} {
		err := fmt.Errorf("dispatch: %w", cause)
		svc.ReportOpenAIAccountScheduleResult(account, "", false, nil, err)
		_, _, eligible := classifyOpenAIAPIKeyHealthFailure(err)
		require.False(t, eligible, cause.Error())
	}
	require.Zero(t, svc.SnapshotOpenAIAccountSchedulerMetrics().RuntimeStatsAccountCount)
	provider := &UpstreamFailoverError{StatusCode: http.StatusTooManyRequests}
	svc.ReportOpenAIAccountScheduleResult(account, "", false, nil, provider)
	_, _, eligible := classifyOpenAIAPIKeyHealthFailure(provider)
	require.True(t, eligible)
	require.EqualValues(t, 1, svc.SnapshotOpenAIAccountSchedulerMetrics().RuntimeStatsAccountCount)
}

type transportTempUnschedRepoStub struct {
	AccountRepository
	calls      int
	lastID     int64
	lastUntil  time.Time
	lastReason string
}

func (r *transportTempUnschedRepoStub) SetTempUnschedulable(_ context.Context, id int64, until time.Time, reason string) error {
	r.calls++
	r.lastID = id
	r.lastUntil = until
	r.lastReason = reason
	return nil
}

func newTransportErrorTestGin(t *testing.T) *gin.Context {
	t.Helper()
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	return c
}

// TestHandleUpstreamTransportError_TransientFailsOverWithoutEviction pins the
// contract for transient transport blips (EOF / connection reset): the request
// fails over to another account, the current account stays schedulable, and
// nothing is written to the response (the handler owns it).
func TestHandleUpstreamTransportError_TransientFailsOverWithoutEviction(t *testing.T) {
	repo := &transportTempUnschedRepoStub{}
	s := &GatewayService{accountRepo: repo}
	c := newTransportErrorTestGin(t)
	account := &Account{ID: 149, Name: "acc", Platform: PlatformAnthropic}

	err := s.handleUpstreamTransportError(context.Background(), c, account,
		errors.New(`Post "http://upstream/v1/messages?beta=true": EOF`), OpsUpstreamErrorEvent{})

	var failoverErr *UpstreamFailoverError
	if !errors.As(err, &failoverErr) {
		t.Fatalf("expected *UpstreamFailoverError, got %T: %v", err, err)
	}
	if failoverErr.StatusCode != http.StatusBadGateway {
		t.Fatalf("StatusCode = %d, want 502", failoverErr.StatusCode)
	}
	if string(failoverErr.ResponseBody) != string(gatewayTransportFailoverBody) {
		t.Fatalf("ResponseBody = %s, want legacy 502 body", failoverErr.ResponseBody)
	}
	if !failoverErr.ShouldRetryNextAccount() {
		t.Fatal("transient transport error must allow retrying the next account")
	}
	if repo.calls != 0 {
		t.Fatalf("SetTempUnschedulable called %d times for a transient error, want 0", repo.calls)
	}
	if c.Writer.Written() {
		t.Fatal("handler owns the response; service must not write on transport failover")
	}
}

// TestHandleUpstreamTransportError_AttributesEventTimeProxy pins that the
// shared helper stamps proxy attribution from the same account snapshot the
// transport used, so every Anthropic/Bedrock caller inherits it.
func TestHandleUpstreamTransportError_AttributesEventTimeProxy(t *testing.T) {
	proxyID := int64(10060)
	tests := []struct {
		name     string
		account  *Account
		wantID   *int64
		wantName string
	}{
		{
			name:     "managed proxy",
			account:  &Account{ID: 149, Name: "acc", Platform: PlatformAnthropic, ProxyID: &proxyID, Proxy: &Proxy{ID: proxyID, Name: "wldsg82-ipv6-10060"}},
			wantID:   &proxyID,
			wantName: "wldsg82-ipv6-10060",
		},
		{
			name:     "direct",
			account:  &Account{ID: 149, Name: "acc", Platform: PlatformAnthropic},
			wantName: opsProxyNameDirect,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &GatewayService{accountRepo: &transportTempUnschedRepoStub{}}
			c := newTransportErrorTestGin(t)
			_ = s.handleUpstreamTransportError(context.Background(), c, tt.account,
				errors.New("EOF"), OpsUpstreamErrorEvent{UpstreamURL: "https://api.anthropic.com/v1/messages", Passthrough: true})
			raw, ok := c.Get(OpsUpstreamErrorsKey)
			if !ok {
				t.Fatal("no upstream events recorded")
			}
			events := raw.([]*OpsUpstreamErrorEvent)
			if len(events) != 1 {
				t.Fatalf("events = %d, want 1", len(events))
			}
			ev := events[0]
			if tt.wantID == nil {
				if ev.ProxyID != nil {
					t.Fatalf("proxy_id = %d, want null", *ev.ProxyID)
				}
			} else if ev.ProxyID == nil || *ev.ProxyID != *tt.wantID {
				t.Fatalf("proxy_id = %v, want %d", ev.ProxyID, *tt.wantID)
			}
			if ev.ProxyName != tt.wantName {
				t.Fatalf("proxy_name = %q, want %q", ev.ProxyName, tt.wantName)
			}
			if !ev.Passthrough || ev.UpstreamURL == "" || ev.Kind != "request_error" {
				t.Fatalf("caller-supplied fields lost: %+v", ev)
			}
		})
	}
}

// TestHandleUpstreamTransportError_PersistentEvictsAccount pins the contract
// for durable proxy/account-scoped faults (managed proxy dead endpoint / DNS /
// proxy credentials): fail over AND temporarily unschedule the account for the
// transport cooldown.
func TestHandleUpstreamTransportError_PersistentEvictsAccount(t *testing.T) {
	repo := &transportTempUnschedRepoStub{}
	s := &GatewayService{accountRepo: repo}
	c := newTransportErrorTestGin(t)
	proxyID := int64(42)
	account := &Account{
		ID:       149,
		Name:     "acc",
		Platform: PlatformAnthropic,
		ProxyID:  &proxyID,
		Proxy:    &Proxy{ID: proxyID, Name: "managed-proxy"},
	}

	before := time.Now()
	err := s.handleUpstreamTransportError(context.Background(), c, account,
		errors.New(`dial tcp 1.2.3.4:443: connect: connection refused`), OpsUpstreamErrorEvent{})

	var failoverErr *UpstreamFailoverError
	if !errors.As(err, &failoverErr) {
		t.Fatalf("expected *UpstreamFailoverError, got %T: %v", err, err)
	}
	if repo.calls != 1 {
		t.Fatalf("SetTempUnschedulable called %d times for a persistent error, want 1", repo.calls)
	}
	if repo.lastID != account.ID {
		t.Fatalf("unscheduled account = %d, want %d", repo.lastID, account.ID)
	}
	wantUntil := before.Add(gatewayTransportErrorTempUnschedDuration)
	if repo.lastUntil.Before(wantUntil.Add(-time.Minute)) || repo.lastUntil.After(wantUntil.Add(time.Minute)) {
		t.Fatalf("until = %v, want ~%v", repo.lastUntil, wantUntil)
	}
	if !strings.HasPrefix(repo.lastReason, "upstream transport error (proxy/network): ") {
		t.Fatalf("reason = %q, want transport-error prefix", repo.lastReason)
	}
}

// TestHandleUpstreamTransportError_DirectConnectionRefusedFailsOverWithoutEviction
// pins that bare connection refused on a direct default-egress account (e.g. a
// brief host transparent-proxy/egress flap) fails over without writing a 10m
// DB cooldown that would lock out the entire direct pool.
func TestHandleUpstreamTransportError_DirectConnectionRefusedFailsOverWithoutEviction(t *testing.T) {
	repo := &transportTempUnschedRepoStub{}
	s := &GatewayService{accountRepo: repo}
	c := newTransportErrorTestGin(t)
	account := &Account{ID: 149, Name: "direct-acc", Platform: PlatformAnthropic}

	err := s.handleUpstreamTransportError(context.Background(), c, account,
		errors.New(`dial tcp 1.2.3.4:443: connect: connection refused`), OpsUpstreamErrorEvent{})

	var failoverErr *UpstreamFailoverError
	if !errors.As(err, &failoverErr) {
		t.Fatalf("expected *UpstreamFailoverError, got %T: %v", err, err)
	}
	if failoverErr.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", failoverErr.StatusCode)
	}
	if repo.calls != 0 {
		t.Fatalf("SetTempUnschedulable called %d times for direct connection refused, want 0", repo.calls)
	}
}

// TestHandleUpstreamTransportError_ClientCanceledNoFailover pins that a
// canceled client neither fails over nor evicts: the upstream never had a
// chance to exhibit a fault.
func TestHandleUpstreamTransportError_ClientCanceledNoFailover(t *testing.T) {
	repo := &transportTempUnschedRepoStub{}
	s := &GatewayService{accountRepo: repo}
	c := newTransportErrorTestGin(t)
	account := &Account{ID: 149, Name: "acc", Platform: PlatformAnthropic}

	inErr := context.Canceled
	err := s.handleUpstreamTransportError(context.Background(), c, account, inErr, OpsUpstreamErrorEvent{})

	var failoverErr *UpstreamFailoverError
	if errors.As(err, &failoverErr) {
		t.Fatal("canceled client must not fail over to another account")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled passthrough", err)
	}
	if repo.calls != 0 {
		t.Fatalf("SetTempUnschedulable called %d times on client cancel, want 0", repo.calls)
	}
}

// TestHandleUpstreamTransportError_UpstreamDeadlineStillFailsOver pins that an
// upstream-side timeout (request context still alive) is treated as a
// transient fault: fail over, no eviction.
func TestHandleUpstreamTransportError_UpstreamDeadlineStillFailsOver(t *testing.T) {
	repo := &transportTempUnschedRepoStub{}
	s := &GatewayService{accountRepo: repo}
	c := newTransportErrorTestGin(t)
	account := &Account{ID: 149, Name: "acc", Platform: PlatformAnthropic}

	err := s.handleUpstreamTransportError(context.Background(), c, account,
		context.DeadlineExceeded, OpsUpstreamErrorEvent{})

	var failoverErr *UpstreamFailoverError
	if !errors.As(err, &failoverErr) {
		t.Fatalf("upstream deadline with live request context must fail over, got %T: %v", err, err)
	}
	if repo.calls != 0 {
		t.Fatalf("SetTempUnschedulable called %d times for upstream deadline, want 0", repo.calls)
	}
}
