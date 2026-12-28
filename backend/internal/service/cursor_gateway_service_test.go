//go:build unit

package service

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/cursor"
	"github.com/stretchr/testify/require"
)

type cursorDriverStub struct {
	run    func(context.Context, cursor.Credentials, []cursor.ChatMessage, string, func(cursor.StreamEvent) error) (cursor.TokenUsage, error)
	picker func(context.Context, cursor.Credentials) ([]cursor.AvailableModel, error)
}

func (driver cursorDriverStub) Run(ctx context.Context, credentials cursor.Credentials, messages []cursor.ChatMessage, model string, emit func(cursor.StreamEvent) error) (cursor.TokenUsage, error) {
	return driver.run(ctx, credentials, messages, model, emit)
}
func (driver cursorDriverStub) AvailableModels(ctx context.Context, credentials cursor.Credentials) ([]cursor.AvailableModel, error) {
	if driver.picker != nil {
		return driver.picker(ctx, credentials)
	}
	return nil, errors.New("picker unavailable")
}

func cursorTestGateway() (*CursorGatewayService, *Account, *atomic.Int32) {
	provider := NewCursorSessionProvider(newCursorMemoryCache())
	exchanges := &atomic.Int32{}
	provider.exchange = func(context.Context, string) (cursor.Session, error) {
		return cursor.Session{Token: fmt.Sprintf("session-%d", exchanges.Add(1)), ExpiresAt: time.Now().Add(time.Hour)}, nil
	}
	account := &Account{ID: 1, Platform: PlatformCursor, Type: AccountTypeAPIKey, Concurrency: 1, Credentials: map[string]any{"api_key": "key"}}
	return NewCursorGatewayService(provider, nil), account, exchanges
}

func TestCursorGatewayChatRetryUsageAndStream(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprint(stream), func(t *testing.T) {
			gateway, account, exchanges := cursorTestGateway()
			gateway.native = cursorDriverStub{run: func(_ context.Context, credentials cursor.Credentials, _ []cursor.ChatMessage, _ string, emit func(cursor.StreamEvent) error) (cursor.TokenUsage, error) {
				if credentials.AccessToken == "session-1" {
					return cursor.TokenUsage{}, &cursor.HTTPError{Status: 401}
				}
				require.NoError(t, emit(cursor.StreamEvent{Type: "thinking", Text: "reason"}))
				require.NoError(t, emit(cursor.StreamEvent{Type: "text", Text: "hello"}))
				return cursor.TokenUsage{InputTokens: 12, OutputTokens: 5}, nil
			}}
			writer := httptest.NewRecorder()
			requestContext, _ := gin.CreateTestContext(writer)
			result, err := gateway.ForwardAsChatCompletions(context.Background(), requestContext, account, []byte(fmt.Sprintf(`{"model":"default","stream":%t,"stream_options":{"include_usage":true},"messages":[{"role":"user","content":"hi"}]}`, stream)))
			require.NoError(t, err)
			require.Equal(t, int32(2), exchanges.Load())
			require.Equal(t, 12, result.Usage.InputTokens)
			require.Contains(t, writer.Body.String(), "hello")
			require.Contains(t, writer.Body.String(), "reasoning_content")
			if stream {
				require.Contains(t, writer.Body.String(), "[DONE]")
			} else {
				require.Contains(t, writer.Body.String(), "chat.completion")
			}
		})
	}
}

func TestCursorGatewayFailoverOnlyBeforeOutput(t *testing.T) {
	for _, emitContent := range []bool{false, true} {
		t.Run(fmt.Sprint(emitContent), func(t *testing.T) {
			gateway, account, exchanges := cursorTestGateway()
			gateway.native = cursorDriverStub{run: func(_ context.Context, _ cursor.Credentials, _ []cursor.ChatMessage, _ string, emit func(cursor.StreamEvent) error) (cursor.TokenUsage, error) {
				if emitContent {
					_ = emit(cursor.StreamEvent{Type: "text", Text: "partial"})
				}
				return cursor.TokenUsage{InputTokens: 2, OutputTokens: 1}, &cursor.HTTPError{Status: 401}
			}}
			writer := httptest.NewRecorder()
			requestContext, _ := gin.CreateTestContext(writer)
			result, err := gateway.ForwardAsChatCompletions(context.Background(), requestContext, account, []byte(`{"model":"default","stream":true,"messages":[{"role":"user","content":"hi"}]}`))
			require.Error(t, err)
			var failover *UpstreamFailoverError
			if emitContent {
				require.False(t, errors.As(err, &failover))
				require.NotNil(t, result)
				require.Equal(t, int32(1), exchanges.Load())
				require.NotContains(t, writer.Body.String(), "[DONE]")
			} else {
				require.True(t, errors.As(err, &failover))
				require.False(t, requestContext.Writer.Written())
				require.Equal(t, int32(2), exchanges.Load())
			}
		})
	}
}

func TestCursorGatewayNativeConcurrentCallsSerialize(t *testing.T) {
	gateway, account, _ := cursorTestGateway()
	var active, peak atomic.Int32
	gateway.native = cursorDriverStub{run: func(_ context.Context, _ cursor.Credentials, _ []cursor.ChatMessage, _ string, emit func(cursor.StreamEvent) error) (cursor.TokenUsage, error) {
		count := active.Add(1)
		defer active.Add(-1)
		for previous := peak.Load(); count > previous; previous = peak.Load() {
			if peak.CompareAndSwap(previous, count) {
				break
			}
		}
		_ = emit(cursor.StreamEvent{Type: "text", Text: "ok"})
		return cursor.TokenUsage{InputTokens: 1, OutputTokens: 1}, nil
	}}
	var workers sync.WaitGroup
	for range 10 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			requestContext, _ := gin.CreateTestContext(httptest.NewRecorder())
			_, err := gateway.ForwardAsChatCompletions(context.Background(), requestContext, account, []byte(`{"model":"default","messages":[{"role":"user","content":"hi"}]}`))
			require.NoError(t, err)
		}()
	}
	workers.Wait()
	require.Equal(t, int32(1), peak.Load())
}

func TestCursorRelayChatFakeServer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		require.Equal(t, "/v1/chat/completions", request.URL.Path)
		require.Equal(t, "Bearer relay-key", request.Header.Get("Authorization"))
		require.Empty(t, request.Header.Get("X-Cursor-Checksum"))
		_, _ = fmt.Fprint(writer, `{"id":"relay","choices":[{"message":{"content":"hello"}}],"usage":{"prompt_tokens":12,"completion_tokens":5}}`)
	}))
	defer server.Close()
	gateway, account, exchanges := cursorTestGateway()
	gateway.relayClient = server.Client()
	account.Type = AccountTypeUpstream
	account.Credentials = map[string]any{"base_url": server.URL, "api_key": "relay-key"}
	writer := httptest.NewRecorder()
	requestContext, _ := gin.CreateTestContext(writer)
	result, err := gateway.ForwardAsChatCompletions(context.Background(), requestContext, account, []byte(`{"model":"default","messages":[{"role":"user","content":"hi"}]}`))
	require.NoError(t, err)
	require.Equal(t, 12, result.Usage.InputTokens)
	require.Equal(t, int32(0), exchanges.Load())
	require.True(t, strings.Contains(writer.Body.String(), "hello"))
}

func TestCursorGatewayNativeHTTP2FakeServer(t *testing.T) {
	// Synthetic AgentService fixtures, identical to the protocol contract test.
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != cursor.RunEndpoint {
			writer.WriteHeader(503)
			return
		}
		if request.ProtoMajor != 2 {
			writer.WriteHeader(505)
			return
		}
		prefix := make([]byte, 5)
		if _, err := io.ReadFull(request.Body, prefix); err != nil {
			return
		}
		writer.Header().Set("Content-Type", "application/connect+proto")
		for _, fixture := range []string{"000000000b0a090a070a0568656c6c6f", "00000000080a067204080c1005"} {
			frame, _ := hex.DecodeString(fixture)
			_, _ = writer.Write(frame)
			writer.(http.Flusher).Flush()
		}
	}))
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()
	for _, stream := range []bool{false, true} {
		gateway, account, _ := cursorTestGateway()
		gateway.native = &cursor.Client{HTTPClient: server.Client(), BaseURL: server.URL}
		writer := httptest.NewRecorder()
		requestContext, _ := gin.CreateTestContext(writer)
		result, err := gateway.ForwardAsChatCompletions(context.Background(), requestContext, account, []byte(fmt.Sprintf(`{"model":"default","stream":%t,"messages":[{"role":"user","content":"hi"}]}`, stream)))
		require.NoError(t, err)
		require.Equal(t, 12, result.Usage.InputTokens)
		require.Contains(t, writer.Body.String(), "hello")
	}
}

func TestCursorRelayStreamUsage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(writer, "data: {\"id\":\"relay\",\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\n")
		writer.(http.Flusher).Flush()
		_, _ = fmt.Fprint(writer, "data: {\"id\":\"relay\",\"choices\":[],\"usage\":{\"prompt_tokens\":12,\"completion_tokens\":5}}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	gateway, account, exchanges := cursorTestGateway()
	gateway.relayClient = server.Client()
	account.Type = AccountTypeUpstream
	account.Credentials = map[string]any{"api_key": "relay-key", "base_url": server.URL}
	writer := httptest.NewRecorder()
	requestContext, _ := gin.CreateTestContext(writer)
	result, err := gateway.ForwardAsChatCompletions(context.Background(), requestContext, account, []byte(`{"model":"default","stream":true,"messages":[{"role":"user","content":"hi"}]}`))
	require.NoError(t, err)
	require.Equal(t, 12, result.Usage.InputTokens)
	require.Equal(t, int32(0), exchanges.Load())
	require.Contains(t, writer.Body.String(), "hello")
	require.Contains(t, writer.Body.String(), "[DONE]")
}

func TestCursorMissingTurnEndedMarksEstimates(t *testing.T) {
	gateway, account, _ := cursorTestGateway()
	gateway.native = cursorDriverStub{run: func(_ context.Context, _ cursor.Credentials, _ []cursor.ChatMessage, _ string, emit func(cursor.StreamEvent) error) (cursor.TokenUsage, error) {
		_ = emit(cursor.StreamEvent{Type: "text", Text: "hello"})
		return cursor.TokenUsage{Estimated: true}, nil
	}}
	writer := httptest.NewRecorder()
	requestContext, _ := gin.CreateTestContext(writer)
	result, err := gateway.ForwardAsChatCompletions(context.Background(), requestContext, account, []byte(`{"model":"default","messages":[{"role":"user","content":"hi"}]}`))
	require.NoError(t, err)
	require.Positive(t, result.Usage.InputTokens)
	require.Positive(t, result.Usage.OutputTokens)
	require.Equal(t, "estimated_missing_turn_ended", writer.Header().Get("X-OmniHive-Usage-Source"))
	require.Equal(t, "estimated_missing_turn_ended", writer.Header().Get("X-Sub2API-Usage-Source"))
	require.Contains(t, writer.Body.String(), `"estimated":true`)
}

func TestCursorVariantFailureCanFallbackBeforeSubmission(t *testing.T) {
	for _, tc := range []struct {
		options string
		retry   bool
	}{
		{`,"fast":false`, true},
		{`,"reasoning_effort":"bogus"`, false},
	} {
		gateway, account, _ := cursorTestGateway()
		calls := 0
		gateway.native = cursorProbeDriver{
			models: []cursor.AvailableModel{{ID: "composer-2.5", RunSlug: "composer-2.5-fast"}},
			cursorDriverStub: cursorDriverStub{run: func(context.Context, cursor.Credentials, []cursor.ChatMessage, string, func(cursor.StreamEvent) error) (cursor.TokenUsage, error) {
				calls++
				return cursor.TokenUsage{}, nil
			}},
		}
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		_, err := gateway.ForwardAsChatCompletions(context.Background(), c, account, []byte(`{"model":"composer-2.5","messages":[{"role":"user","content":"hi"}]`+tc.options+`}`))
		require.Error(t, err)
		require.Zero(t, calls)
		var failure *UpstreamFailoverError
		require.Equal(t, tc.retry, errors.As(err, &failure))
		if tc.retry {
			require.Equal(t, http.StatusBadRequest, failure.ClientStatusCode)
			require.True(t, failure.ShouldRetryNextAccount())
			require.False(t, failure.ShouldReportAccountScheduleFailure())
			require.False(t, c.Writer.Written())
		} else {
			require.Equal(t, 400, c.Writer.Status())
		}
	}
}

func TestCursorMessagesPickerFailureAndImmediateRecovery(t *testing.T) {
	for _, tc := range []struct {
		name   string
		models []cursor.AvailableModel
		err    error
	}{
		{name: "upstream_5xx", err: &cursor.HTTPError{Status: http.StatusBadGateway}},
		{name: "picker_timeout", err: context.DeadlineExceeded},
		{name: "malformed_response", err: errors.New("invalid picker response")},
		{name: "empty_response", models: []cursor.AvailableModel{}},
		{name: "blank_model_id", models: []cursor.AvailableModel{{ID: " "}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gateway, account, _ := cursorTestGateway()
			models, pickerErr := tc.models, tc.err
			pickerCalls := 0
			var submitted []string
			gateway.native = cursorDriverStub{
				picker: func(context.Context, cursor.Credentials) ([]cursor.AvailableModel, error) {
					pickerCalls++
					return models, pickerErr
				},
				run: func(_ context.Context, _ cursor.Credentials, _ []cursor.ChatMessage, model string, emit func(cursor.StreamEvent) error) (cursor.TokenUsage, error) {
					submitted = append(submitted, model)
					return cursor.TokenUsage{InputTokens: 10, OutputTokens: 1}, emit(cursor.StreamEvent{Type: "text", Text: "OK"})
				},
			}
			forward := func(model string) (*ForwardResult, *gin.Context, error) {
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				body := []byte(fmt.Sprintf(`{"model":%q,"max_tokens":2048,"messages":[{"role":"user","content":"hi"}],"thinking":{"type":"enabled","budget_tokens":1024}}`, model))
				result, err := gateway.ForwardAsAnthropic(context.Background(), c, account, body)
				return result, c, err
			}
			const requested = "claude-sonnet-4-5"
			const runSlug = "claude-4.5-sonnet-thinking"

			t.Run("unavailable_before_run", func(t *testing.T) {
				result, c, err := forward(requested)
				require.Nil(t, result)
				require.Empty(t, submitted)
				require.False(t, c.Writer.Written())
				var failure *UpstreamFailoverError
				require.ErrorAs(t, err, &failure)
				require.True(t, failure.ShouldRetryNextAccount())
				require.Equal(t, http.StatusServiceUnavailable, failure.ClientStatusCode)
				require.Equal(t, http.StatusServiceUnavailable, failure.StatusCode)
				require.Equal(t, CursorPickerUnavailableReason, failure.Reason)
				require.True(t, failure.RequestScopedTransient)
				require.False(t, failure.IsCredentialFailure())
			})

			models, pickerErr = []cursor.AvailableModel{{ID: requested, RunSlug: runSlug}}, nil
			t.Run("next_request_uses_recovered_picker", func(t *testing.T) {
				result, c, err := forward(requested)
				require.NoError(t, err)
				require.Equal(t, http.StatusOK, c.Writer.Status())
				require.Equal(t, requested, result.Model)
				require.Equal(t, runSlug, result.UpstreamModel)
				require.Equal(t, []string{runSlug}, submitted)
				require.Equal(t, 2, pickerCalls)
			})

			models, pickerErr = nil, &cursor.HTTPError{Status: http.StatusBadGateway}
			t.Run("healthy_catalog_missing_target", func(t *testing.T) {
				result, c, err := forward("claude-sonnet-4")
				require.Nil(t, result)
				require.Equal(t, []string{runSlug}, submitted)
				require.False(t, c.Writer.Written())
				var failure *UpstreamFailoverError
				require.ErrorAs(t, err, &failure)
				require.Equal(t, http.StatusBadRequest, failure.ClientStatusCode)
				require.Equal(t, RequestCompatibilityRejectedReason, failure.Reason)
				require.Contains(t, failure.ClientMessage, "unknown model")
				require.Equal(t, 2, pickerCalls)
			})
		})
	}
}

func TestCursorMessagesPickerRateLimitStopsBeforeRun(t *testing.T) {
	for _, failure := range []struct {
		name string
		err  error
	}{
		{"http", &cursor.HTTPError{Status: http.StatusTooManyRequests}},
		{"connect", &cursor.ConnectError{Code: "resource_exhausted", Message: "synthetic upstream detail"}},
	} {
		for _, model := range []string{"default", "claude-opus-5", "claude-sonnet-4-5"} {
			t.Run(failure.name+"/"+model, func(t *testing.T) {
				gateway, account, exchanges := cursorTestGateway()
				pickerCalls, runs := 0, 0
				gateway.native = cursorDriverStub{
					picker: func(context.Context, cursor.Credentials) ([]cursor.AvailableModel, error) {
						pickerCalls++
						return nil, failure.err
					},
					run: func(context.Context, cursor.Credentials, []cursor.ChatMessage, string, func(cursor.StreamEvent) error) (cursor.TokenUsage, error) {
						runs++
						return cursor.TokenUsage{}, nil
					},
				}
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				body := []byte(fmt.Sprintf(`{"model":%q,"max_tokens":32,"messages":[{"role":"user","content":"hi"}]}`, model))
				result, err := gateway.ForwardAsAnthropic(context.Background(), c, account, body)
				require.Zero(t, runs)
				require.Equal(t, 1, pickerCalls)
				require.Equal(t, int32(1), exchanges.Load())
				require.Nil(t, result)
				require.False(t, c.Writer.Written())
				var failover *UpstreamFailoverError
				require.ErrorAs(t, err, &failover)
				require.ErrorIs(t, failover, failure.err)
				require.Equal(t, http.StatusTooManyRequests, failover.StatusCode)
				require.Equal(t, http.StatusTooManyRequests, failover.ClientStatusCode)
				require.True(t, failover.ShouldRetryNextAccount())
				require.False(t, failover.IsCredentialFailure())
				require.Empty(t, failover.ResponseHeaders.Get("Retry-After"))
			})
		}
	}
}

func TestCursorMessagesPickerAuthUsesSharedRefreshBudget(t *testing.T) {
	rejected := &cursor.HTTPError{Status: http.StatusUnauthorized}
	forbidden := &cursor.HTTPError{Status: http.StatusForbidden}
	connectRejected := &cursor.ConnectError{Code: "unauthenticated", Message: "synthetic upstream detail"}
	connectForbidden := &cursor.ConnectError{Code: "permission_denied", Message: "synthetic upstream detail"}
	for _, tc := range []struct {
		name           string
		pickerErrors   []error
		runError       error
		refreshError   error
		cancelRefresh  bool
		wantAuthError  error
		wantAuthStatus int
		wantRefreshes  int
		wantPicker     int
		wantRuns       int
	}{
		{name: "http_401_rechecks_picker", pickerErrors: []error{rejected}, wantRefreshes: 1, wantPicker: 2, wantRuns: 1},
		{name: "connect_unauthenticated_rechecks_picker", pickerErrors: []error{connectRejected}, wantRefreshes: 1, wantPicker: 2, wantRuns: 1},
		{name: "picker_consumes_run_budget", pickerErrors: []error{rejected}, runError: rejected, wantAuthError: rejected, wantAuthStatus: 401, wantRefreshes: 1, wantPicker: 2, wantRuns: 1},
		{name: "repeated_picker_401", pickerErrors: []error{rejected, connectRejected}, wantAuthError: connectRejected, wantAuthStatus: 401, wantRefreshes: 1, wantPicker: 2},
		{name: "picker_403", pickerErrors: []error{forbidden}, wantAuthError: forbidden, wantAuthStatus: 403, wantPicker: 1},
		{name: "picker_permission_denied", pickerErrors: []error{connectForbidden}, wantAuthError: connectForbidden, wantAuthStatus: 403, wantPicker: 1},
		{name: "run_403", runError: forbidden, wantAuthError: forbidden, wantAuthStatus: 403, wantPicker: 1, wantRuns: 1},
		{name: "refresh_fails", pickerErrors: []error{rejected}, refreshError: errors.New("synthetic upstream detail"), wantAuthError: rejected, wantAuthStatus: 401, wantRefreshes: 1, wantPicker: 1},
		{name: "parent_canceled_during_refresh", pickerErrors: []error{rejected}, cancelRefresh: true, wantRefreshes: 1, wantPicker: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			account := cursorAutoTestAccount()
			account.Credentials["expires_at"] = fmt.Sprint(time.Now().Add(time.Hour).Unix())
			initial := account.GetCredential("access_token")
			const refreshed = "synthetic-refresh-result"
			repo := &cursorOAuthMemoryRepo{account: account}
			provider := ProvideCursorSessionProvider(newCursorMemoryCache(), NewOAuthRefreshAPI(repo, nil))
			refreshes := 0
			provider.refresher.refresh = func(context.Context, string) (cursor.OAuthTokens, error) {
				refreshes++
				if tc.cancelRefresh {
					cancel()
					return cursor.OAuthTokens{}, context.Canceled
				}
				if tc.refreshError != nil {
					return cursor.OAuthTokens{}, tc.refreshError
				}
				return cursor.OAuthTokens{AccessToken: refreshed, ExpiresAt: time.Now().Add(time.Hour)}, nil
			}

			const requested, runSlug = "claude-sonnet-4-5", "claude-4.5-sonnet"
			gateway := NewCursorGatewayService(provider, nil)
			var pickerTokens, runTokens, submitted []string
			gateway.native = cursorDriverStub{
				picker: func(_ context.Context, credentials cursor.Credentials) ([]cursor.AvailableModel, error) {
					attempt := len(pickerTokens)
					pickerTokens = append(pickerTokens, credentials.AccessToken)
					if attempt < len(tc.pickerErrors) {
						return nil, tc.pickerErrors[attempt]
					}
					return []cursor.AvailableModel{{ID: requested, RunSlug: runSlug}}, nil
				},
				run: func(_ context.Context, credentials cursor.Credentials, _ []cursor.ChatMessage, model string, emit func(cursor.StreamEvent) error) (cursor.TokenUsage, error) {
					runTokens = append(runTokens, credentials.AccessToken)
					submitted = append(submitted, model)
					if tc.runError != nil {
						return cursor.TokenUsage{}, tc.runError
					}
					return cursor.TokenUsage{InputTokens: 1, OutputTokens: 1}, emit(cursor.StreamEvent{Type: "text", Text: "OK"})
				},
			}
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			body := []byte(fmt.Sprintf(`{"model":%q,"max_tokens":32,"messages":[{"role":"user","content":"hi"}]}`, requested))
			result, err := gateway.ForwardAsAnthropic(ctx, c, account, body)
			require.Equal(t, tc.wantRefreshes, refreshes)
			require.Len(t, pickerTokens, tc.wantPicker)
			require.Equal(t, initial, pickerTokens[0])
			if tc.wantPicker == 2 {
				require.Equal(t, refreshed, pickerTokens[1])
			}
			require.Len(t, runTokens, tc.wantRuns)
			if tc.wantRuns != 0 {
				require.Equal(t, pickerTokens[len(pickerTokens)-1], runTokens[0])
				require.Equal(t, []string{runSlug}, submitted)
			}

			switch {
			case tc.cancelRefresh:
				require.ErrorIs(t, err, context.Canceled)
			case tc.wantAuthError != nil:
				var failover *UpstreamFailoverError
				require.ErrorAs(t, err, &failover)
				require.ErrorIs(t, failover, tc.wantAuthError)
				require.Equal(t, tc.wantAuthStatus, failover.StatusCode)
				require.True(t, failover.IsCredentialFailure())
				require.Equal(t, CursorAccountAuthFailedReason, failover.Reason)
				require.Equal(t, GatewayFailureScopeAccount, failover.Scope)
				require.True(t, failover.ShouldRetryNextAccount())
				require.GreaterOrEqual(t, failover.ClientStatusCode, 500)
				require.NotEmpty(t, failover.ClientMessage)
				require.NotContains(t, failover.ClientMessage, "synthetic upstream detail")
				require.NotContains(t, string(failover.ResponseBody), "synthetic upstream detail")
			default:
				require.NoError(t, err)
				require.NotNil(t, result)
				require.Equal(t, http.StatusOK, c.Writer.Status())
				require.Equal(t, runSlug, result.UpstreamModel)
				return
			}
			require.Nil(t, result)
			require.False(t, c.Writer.Written())
		})
	}
}

func TestCursorMessagesPickerParentCancellationStopsBeforeRefresh(t *testing.T) {
	gateway, account, exchanges := cursorTestGateway()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	gateway.native = cursorDriverStub{
		picker: func(context.Context, cursor.Credentials) ([]cursor.AvailableModel, error) {
			cancel()
			return nil, &cursor.HTTPError{Status: http.StatusUnauthorized}
		},
	}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	result, err := gateway.ForwardAsAnthropic(ctx, c, account, cursorProtocolRequest(APIProtocolAnthropic, false))
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, int32(1), exchanges.Load())
	require.Nil(t, result)
	require.False(t, c.Writer.Written())
}

func TestCursorMessagesSameModelPickerSpelling(t *testing.T) {
	for _, tc := range []struct {
		name, model, thinking, want string
		picker                      []cursor.AvailableModel
	}{
		{
			name:  "short Sonnet 4",
			model: "claude-sonnet-4",
			want:  "claude-4-sonnet",
			picker: []cursor.AvailableModel{
				{ID: "claude-4-sonnet-thinking"},
				{ID: "claude-4-sonnet"},
			},
		},
		{
			name:     "short Sonnet 4.5 with thinking",
			model:    "claude-sonnet-4-5",
			thinking: `,"thinking":{"type":"enabled","budget_tokens":1024}`,
			want:     "claude-4.5-sonnet-thinking",
			picker: []cursor.AvailableModel{
				{ID: "claude-4.5-sonnet"},
				{ID: "claude-4.5-sonnet-thinking"},
			},
		},
		{
			name:     "exact Cursor root with thinking",
			model:    "claude-4.5-sonnet",
			thinking: `,"thinking":{"type":"enabled","budget_tokens":1024}`,
			want:     "claude-4.5-sonnet-thinking",
			picker: []cursor.AvailableModel{
				{ID: "claude-4.5-sonnet"},
				{ID: "claude-4.5-sonnet-thinking"},
			},
		},
		{
			name:     "exact Cursor root cannot discard thinking",
			model:    "claude-4.5-sonnet",
			thinking: `,"thinking":{"type":"enabled","budget_tokens":1024}`,
			picker:   []cursor.AvailableModel{{ID: "claude-4.5-sonnet"}},
		},
		{
			name:     "disabled thinking rejects positive effort only",
			model:    "claude-sonnet-4-5",
			thinking: `,"thinking":{"type":"disabled"}`,
			picker:   []cursor.AvailableModel{{ID: "claude-4.5-sonnet-low"}},
		},
		{
			name:  "picker only lists Sonnet 4.6",
			model: "claude-sonnet-4-5",
			picker: []cursor.AvailableModel{
				{ID: "claude-sonnet-4-6", RunSlug: "claude-4.6-sonnet"},
			},
		},
		{
			name:  "exact Cursor slug",
			model: "claude-4.5-sonnet-thinking",
			want:  "claude-4.5-sonnet-thinking",
			picker: []cursor.AvailableModel{
				{ID: "claude-4.5-sonnet"},
				{ID: "claude-4.5-sonnet-thinking"},
			},
		},
		{
			name:  "picker does not list the requested model",
			model: "claude-sonnet-4",
			picker: []cursor.AvailableModel{
				{ID: "claude-4.5-sonnet"},
				{ID: "claude-sonnet-4-6"},
			},
		},
		{
			name:     "picker does not list the requested thinking variant",
			model:    "claude-sonnet-4-5",
			thinking: `,"thinking":{"type":"enabled","budget_tokens":1024}`,
			picker: []cursor.AvailableModel{
				{ID: "claude-4.5-sonnet"},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gateway, account, _ := cursorTestGateway()
			var submitted []string
			gateway.native = cursorProbeDriver{
				models: tc.picker,
				cursorDriverStub: cursorDriverStub{run: func(_ context.Context, _ cursor.Credentials, _ []cursor.ChatMessage, model string, emit func(cursor.StreamEvent) error) (cursor.TokenUsage, error) {
					submitted = append(submitted, model)
					return cursor.TokenUsage{InputTokens: 10, OutputTokens: 1}, emit(cursor.StreamEvent{Type: "text", Text: "OK"})
				}},
			}
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			body := []byte(fmt.Sprintf(`{"model":%q,"max_tokens":2048,"messages":[{"role":"user","content":"hi"}]%s}`, tc.model, tc.thinking))
			result, err := gateway.ForwardAsAnthropic(context.Background(), c, account, body)
			if tc.want == "" {
				var failure *UpstreamFailoverError
				require.ErrorAs(t, err, &failure)
				require.Equal(t, http.StatusBadRequest, failure.ClientStatusCode)
				require.Empty(t, submitted)
				require.False(t, c.Writer.Written())
				return
			}
			require.NoError(t, err)
			require.Equal(t, []string{tc.want}, submitted)
			require.Equal(t, tc.model, result.Model)
			require.Equal(t, tc.want, result.UpstreamModel)
			require.Equal(t, http.StatusOK, recorder.Code)
		})
	}
}
