//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/cursor"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/gatewayerror"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
	"github.com/stretchr/testify/require"
)

const pickerUnavailableMessage = "Cursor model catalog temporarily unavailable"

func pickerUnavailableFixture() *service.UpstreamFailoverError {
	return &service.UpstreamFailoverError{
		StatusCode:             http.StatusServiceUnavailable,
		Cause:                  context.DeadlineExceeded,
		ClientStatusCode:       http.StatusServiceUnavailable,
		ClientMessage:          pickerUnavailableMessage,
		Reason:                 service.GatewayFailureReason("cursor_picker_unavailable"),
		Scope:                  service.GatewayFailureScopeRequest,
		NextAccountAction:      service.NextAccountRetry,
		RequestScopedTransient: true,
	}
}

func pickerCompatibilityFixture() *service.UpstreamFailoverError {
	return &service.UpstreamFailoverError{
		StatusCode:        http.StatusBadRequest,
		ClientStatusCode:  http.StatusBadRequest,
		ClientMessage:     "unsupported test variant",
		Reason:            service.RequestCompatibilityRejectedReason,
		Scope:             service.GatewayFailureScopeRequest,
		NextAccountAction: service.NextAccountRetry,
	}
}

func cursorAccountAuthFixture(status int, cause error) *service.UpstreamFailoverError {
	return &service.UpstreamFailoverError{
		StatusCode: status, Cause: cause,
		Stage: service.GatewayFailureStageAccountAuth, Scope: service.GatewayFailureScopeAccount,
		Reason: service.GatewayFailureReason("cursor_account_auth_failed"), NextAccountAction: service.NextAccountRetry,
		ClientStatusCode: http.StatusBadGateway, ClientMessage: "Cursor upstream account authentication failed",
	}
}

func cursorHTTPRateLimitFixture() *service.UpstreamFailoverError {
	return &service.UpstreamFailoverError{
		StatusCode: http.StatusTooManyRequests, ClientStatusCode: http.StatusTooManyRequests,
		Cause: &cursor.HTTPError{Status: http.StatusTooManyRequests}, Reason: "http_error",
		ResponseBody: []byte("Cursor upstream request failed: http_error"),
	}
}

func writePickerTestResponse(t *testing.T, protocol string, failure *service.UpstreamFailoverError, stream bool) *httptest.ResponseRecorder {
	t.Helper()
	path := map[string]string{"messages": "/v1/messages", "chat": "/v1/chat/completions", "responses": "/v1/responses"}[protocol]
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, path, nil)
	if stream {
		c.Writer.WriteHeader(http.StatusOK)
		c.Writer.Flush()
	}
	h := &GatewayHandler{}
	switch protocol {
	case "messages":
		h.handleFailoverExhausted(c, failure, service.PlatformCursor, stream)
	case "chat":
		h.handleCCFailoverExhausted(c, failure, stream)
	case "responses":
		h.handleResponsesFailoverExhausted(c, failure, stream)
	default:
		t.Fatalf("unknown protocol %q", protocol)
	}
	return recorder
}

func TestCursorPickerExhaustedCandidates(t *testing.T) {
	picker := pickerUnavailableFixture()
	compatibility := pickerCompatibilityFixture()
	limited := cursorHTTPRateLimitFixture()
	unauthorized := cursorAccountAuthFixture(401, &cursor.HTTPError{Status: 401})
	forbidden := cursorAccountAuthFixture(403, &cursor.HTTPError{Status: 403})
	ordinary := &service.UpstreamFailoverError{StatusCode: http.StatusBadGateway}
	cases := []struct {
		name     string
		failures []*service.UpstreamFailoverError
		want     *service.UpstreamFailoverError
		status   int
	}{
		{"picker_then_compatibility", []*service.UpstreamFailoverError{picker, compatibility}, picker, 503},
		{"compatibility_then_picker", []*service.UpstreamFailoverError{compatibility, picker}, picker, 503},
		{"all_compatibility", []*service.UpstreamFailoverError{compatibility, compatibility}, compatibility, 400},
		{"persistent_401", []*service.UpstreamFailoverError{unauthorized, unauthorized}, unauthorized, 502},
		{"persistent_403", []*service.UpstreamFailoverError{forbidden, forbidden}, forbidden, 502},
		{"persistent_429", []*service.UpstreamFailoverError{limited, limited}, limited, 429},
		{"picker_then_rate_limit", []*service.UpstreamFailoverError{picker, limited}, limited, 429},
		{"rate_limit_then_picker", []*service.UpstreamFailoverError{limited, picker}, picker, 503},
		{"picker_then_ordinary_then_compatibility", []*service.UpstreamFailoverError{picker, ordinary, compatibility}, compatibility, 400},
		{"picker_then_ordinary", []*service.UpstreamFailoverError{picker, ordinary}, ordinary, 502},
	}
	for _, tc := range cases {
		for _, protocol := range []string{"messages", "chat", "responses"} {
			t.Run(tc.name+"/"+protocol, func(t *testing.T) {
				state := NewFailoverState(4, false)
				for i, failure := range tc.failures {
					require.Equal(t, FailoverContinue, state.HandleFailoverError(context.Background(), nil, int64(i+1), service.PlatformCursor, 0, failure))
				}
				require.Len(t, state.FailedAccountIDs, len(tc.failures))
				recorder := writePickerTestResponse(t, protocol, state.LastFailoverErr, false)
				require.Equal(t, tc.status, recorder.Code, recorder.Body.String())
				if tc.want == picker {
					require.Contains(t, recorder.Body.String(), pickerUnavailableMessage)
				}
				if tc.want == compatibility {
					require.Contains(t, recorder.Body.String(), "unsupported test variant")
				}
			})
		}
	}
}

func TestCursorPickerExhaustedResponses(t *testing.T) {
	for _, protocol := range []string{"messages", "chat", "responses"} {
		for _, stream := range []bool{false, true} {
			t.Run(protocol+map[bool]string{false: "/json", true: "/stream"}[stream], func(t *testing.T) {
				recorder := writePickerTestResponse(t, protocol, pickerUnavailableFixture(), stream)
				if stream {
					require.Equal(t, http.StatusOK, recorder.Code)
					if protocol == "responses" {
						require.Contains(t, recorder.Body.String(), "event: response.failed")
					}
				} else {
					require.Equal(t, http.StatusServiceUnavailable, recorder.Code, recorder.Body.String())
				}
				require.Contains(t, recorder.Body.String(), pickerUnavailableMessage)
				if protocol == "messages" {
					body := recorder.Body.String()
					if stream {
						_, data, found := strings.Cut(body, "data: ")
						require.True(t, found)
						body = strings.TrimSpace(data)
					}
					var envelope struct {
						Error struct {
							Type string `json:"type"`
							Code string `json:"code"`
						} `json:"error"`
					}
					require.NoError(t, json.Unmarshal([]byte(body), &envelope))
					require.Equal(t, "overloaded_error", envelope.Error.Type)
					require.Equal(t, "cursor_picker_unavailable", envelope.Error.Code)
				}
			})
		}
	}
}

func TestCursorPickerExhaustedSelection(t *testing.T) {
	t.Run("picker_only_does_not_reenter_pool", func(t *testing.T) {
		state := NewFailoverState(3, false)
		require.Equal(t, FailoverContinue, state.HandleFailoverError(context.Background(), nil, 1, service.PlatformCursor, 0, pickerUnavailableFixture()))
		ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
		defer cancel()
		require.Equal(t, FailoverExhausted, state.HandleSelectionExhausted(ctx))
		require.Contains(t, state.FailedAccountIDs, int64(1))
	})
	t.Run("picker_does_not_reenter_pool", func(t *testing.T) {
		state := NewFailoverState(3, false)
		require.Equal(t, FailoverContinue, state.HandleFailoverError(context.Background(), nil, 1, service.PlatformCursor, 0, pickerUnavailableFixture()))
		require.Equal(t, FailoverContinue, state.HandleFailoverError(context.Background(), nil, 2, service.PlatformCursor, 0, pickerCompatibilityFixture()))
		ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
		defer cancel()
		require.Equal(t, FailoverExhausted, state.HandleSelectionExhausted(ctx))
		require.Len(t, state.FailedAccountIDs, 2)
	})
	t.Run("ordinary_503_still_reenters_pool", func(t *testing.T) {
		state := NewFailoverState(3, false)
		require.Equal(t, FailoverContinue, state.HandleFailoverError(context.Background(), nil, 1, service.PlatformCursor, 0, &service.UpstreamFailoverError{StatusCode: 503}))
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.Equal(t, FailoverContinue, state.HandleSelectionExhausted(ctx))
		require.Empty(t, state.FailedAccountIDs)
	})
	t.Run("canceled_request_remains_canceled", func(t *testing.T) {
		state := NewFailoverState(3, false)
		state.LastFailoverErr = pickerUnavailableFixture()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		require.Equal(t, FailoverCanceled, state.HandleSelectionExhausted(ctx))
	})
}

func TestCursorPickerScheduleHealth(t *testing.T) {
	require.False(t, pickerUnavailableFixture().ShouldReportAccountScheduleFailure())
	require.False(t, pickerCompatibilityFixture().ShouldReportAccountScheduleFailure())
	require.True(t, cursorAccountAuthFixture(401, &cursor.HTTPError{Status: 401}).ShouldReportAccountScheduleFailure())
	require.True(t, (&service.UpstreamFailoverError{StatusCode: 503, RequestScopedTransient: true}).ShouldReportAccountScheduleFailure())
	require.True(t, (&service.UpstreamFailoverError{StatusCode: 502}).ShouldReportAccountScheduleFailure())
}

func TestCursorUpstreamErrorResponses(t *testing.T) {
	const privateMarker = "synthetic-private-detail"
	for _, tc := range []struct {
		name     string
		failure  *service.UpstreamFailoverError
		expected int
	}{
		{"persistent_http_401", cursorAccountAuthFixture(401, &cursor.HTTPError{Status: 401}), 502},
		{"persistent_http_403", cursorAccountAuthFixture(403, &cursor.HTTPError{Status: 403}), 502},
		{"persistent_connect_401", cursorAccountAuthFixture(401, &cursor.ConnectError{Code: "unauthenticated", Message: privateMarker}), 502},
		{"persistent_connect_403", cursorAccountAuthFixture(403, &cursor.ConnectError{Code: "permission_denied", Message: privateMarker}), 502},
		{"http_429", cursorHTTPRateLimitFixture(), 429},
		{"connect_429", &service.UpstreamFailoverError{
			StatusCode: 429, ClientStatusCode: 429,
			Cause:  &cursor.ConnectError{Code: "resource_exhausted", Message: privateMarker},
			Reason: "resource_exhausted", ClientMessage: "Cursor upstream resource_exhausted",
			ResponseBody: []byte(`{"error":{"type":"rate_limit_error","code":"resource_exhausted","message":"Cursor upstream resource_exhausted"}}`),
		}, 429},
	} {
		for _, protocol := range []string{"messages", "chat", "responses"} {
			for _, stream := range []bool{false, true} {
				t.Run(tc.name+"/"+protocol+map[bool]string{false: "/json", true: "/stream"}[stream], func(t *testing.T) {
					recorder := writePickerTestResponse(t, protocol, tc.failure, stream)
					if stream {
						require.Equal(t, http.StatusOK, recorder.Code)
						if tc.expected == http.StatusTooManyRequests {
							require.Equal(t, 1, strings.Count(recorder.Body.String(), "event: "))
							require.Contains(t, recorder.Body.String(), "rate_limit")
						}
					} else {
						require.Equal(t, tc.expected, recorder.Code, recorder.Body.String())
					}
					require.NotContains(t, strings.ToLower(recorder.Body.String()), privateMarker)
					require.NotContains(t, recorder.Body.String(), pickerUnavailableMessage)
					require.NotContains(t, recorder.Body.String(), "Grok")
					if tc.expected == http.StatusBadGateway {
						require.Contains(t, recorder.Body.String(), "Upstream")
					}
				})
			}
		}
	}
}

func TestChatRateLimitAfterHeartbeatEmitsOneTerminal(t *testing.T) {
	for _, terminal := range []bool{false, true} {
		c, rec := newHelperTestContext(http.MethodPost, EndpointChatCompletions)
		t.Cleanup(installAttemptBudget(c))
		c.Header("Content-Type", "text/event-stream")
		_, err := c.Writer.WriteString(": ping\n\n")
		require.NoError(t, err)
		if terminal {
			_, err = c.Writer.WriteString("data: [DONE]\n\n")
			require.NoError(t, err)
		}
		h := &GatewayHandler{}
		for range 2 {
			h.handleCCFailoverExhausted(c, cursorHTTPRateLimitFixture(), true)
		}
		if terminal {
			require.Equal(t, ": ping\n\ndata: [DONE]\n\n", rec.Body.String())
		} else {
			require.Equal(t, 1, strings.Count(rec.Body.String(), "event: error"))
			require.Contains(t, rec.Body.String(), "rate_limit_error")
		}
	}
}

func TestCursorPickerErrorEnvelope(t *testing.T) {
	for _, tc := range []struct {
		name, protocol, reason, wantType, wantStatus string
		status                                       int
	}{
		{"anthropic_picker", "anthropic", "cursor_picker_unavailable", "overloaded_error", "", 503},
		{"anthropic_other_503", "anthropic", "upstream_error", "api_error", "", 503},
		{"anthropic_picker_502", "anthropic", "cursor_picker_unavailable", "api_error", "", 502},
		{"anthropic_picker_429", "anthropic", "cursor_picker_unavailable", "rate_limit_error", "", 429},
		{"openai_picker", "openai", "cursor_picker_unavailable", "server_error", "", 503},
		{"google_picker", "google", "cursor_picker_unavailable", "", "UNAVAILABLE", 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, payload := gatewayerror.Envelope(tc.protocol, tc.status, tc.reason, pickerUnavailableMessage)
			require.Equal(t, tc.status, status)
			body := payload.(gin.H)["error"].(gin.H)
			if tc.protocol == "google" {
				require.Equal(t, tc.wantStatus, body["status"])
				require.Equal(t, tc.status, body["code"])
			} else {
				require.Equal(t, tc.wantType, body["type"])
				require.Equal(t, tc.reason, body["code"])
			}
		})
	}
}
