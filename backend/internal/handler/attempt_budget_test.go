package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/gateway/execution/attempt"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/gateway/execution/lifecycle"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAttemptBudgetWriterCommitBlocksReplay(t *testing.T) {
	for _, kind := range []string{"body", "string", "terminal", "mixed_heartbeat_content", "cr_heartbeat_content", "ping_with_content"} {
		t.Run(kind, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
			cleanup := installAttemptBudget(c)
			service.ConfigureAttemptBudget(c.Request.Context(), 2)
			defer cleanup()
			ctx := c.Request.Context()
			finish, err := service.BeginGenerationAttempt(ctx, 1)
			require.NoError(t, err)
			finish(503, nil)
			switch kind {
			case "body":
				_, _ = c.Writer.Write([]byte("x"))
			case "string":
				_, _ = c.Writer.WriteString("x")
			case "terminal":
				c.Header("Content-Type", "text/event-stream")
				_, _ = c.Writer.WriteString("event: response.failed\ndata: {}\n\n")
			case "mixed_heartbeat_content":
				c.Header("Content-Type", "text/event-stream")
				_, _ = c.Writer.WriteString(": keepalive\n\ndata: [DONE]\n\n")
			case "cr_heartbeat_content":
				c.Header("Content-Type", "text/event-stream")
				_, _ = c.Writer.WriteString(": keepalive\r\rdata: [DONE]\r\r")
			case "ping_with_content":
				c.Header("Content-Type", "text/event-stream")
				_, _ = c.Writer.WriteString("data: {\"type\":\"ping\",\"content\":\"hello\"}\n\n")
			}
			_, err = service.BeginGenerationAttempt(ctx, 2)
			require.ErrorIs(t, err, service.ErrResponseCommitted)
			require.Len(t, service.AttemptBudgetFromContext(ctx).Snapshot(), 1)
		})
	}
}

func TestAttemptBudgetKeepaliveAllowsGeneration(t *testing.T) {
	for _, frames := range [][]string{
		{""}, {" \n\t"}, {": keepalive\n\n"}, {"data:\n\n"}, {"data: \n\n"},
		{": split", " comment\n", "\n"},
		{"event: pi", "ng\ndata: {\"type\":", "\"ping\"}\n\n"},
		{"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"\"}}\n\n"},
		{string(SSEPingFormatClaude)},
		{"event: ping\ndata: {\"type\":\"ping\"}\n\n"},
	} {
		t.Run(frames[0], func(t *testing.T) {
			c, _ := newHelperTestContext(http.MethodPost, "/v1/responses")
			cleanup := installAttemptBudget(c)
			service.ConfigureAttemptBudget(c.Request.Context(), 2)
			defer cleanup()
			c.Header("Content-Type", "text/event-stream")
			c.Writer.WriteHeaderNow()
			for _, frame := range frames {
				_, err := c.Writer.WriteString(frame)
				require.NoError(t, err)
				c.Writer.Flush()
			}
			ctx := c.Request.Context()
			require.Empty(t, service.AttemptBudgetFromContext(ctx).Snapshot())
			if c.Writer.Size() > 0 {
				require.True(t, gatewayStreamHasOnlyHeartbeats(c))
			}
			finish, err := service.BeginGenerationAttempt(ctx, 1)
			require.NoError(t, err)
			finish(http.StatusServiceUnavailable, nil)
			_, err = c.Writer.WriteString(": retry keepalive\n\n")
			require.NoError(t, err)
			_, err = service.BeginGenerationAttempt(ctx, 2)
			require.NoError(t, err)
			_, err = c.Writer.WriteString("data: {\"text\":\"hello\"}\n\n")
			require.NoError(t, err)
			_, err = service.BeginGenerationAttempt(ctx, 3)
			require.ErrorIs(t, err, service.ErrResponseCommitted)
			require.Len(t, service.AttemptBudgetFromContext(ctx).Snapshot(), 2)
		})
	}
}

func TestAttemptBudgetFirstGenerationAfterQueuedHeartbeat(t *testing.T) {
	for _, format := range []SSEPingFormat{SSEPingFormatComment, SSEPingFormatClaude} {
		t.Run(string(format), func(t *testing.T) {
			cache := &helperConcurrencyCacheStub{userSeq: []bool{false, true}, waitAllowed: true}
			helper := NewConcurrencyHelper(service.NewConcurrencyService(cache), format, time.Millisecond)
			c, rec := newHelperTestContext(http.MethodPost, "/v1/responses")
			cleanup := installAttemptBudget(c)
			service.ConfigureAttemptBudget(c.Request.Context(), 2)
			defer cleanup()
			started := false
			release, err := helper.acquireUserSlotWithWaitTimeout(c, 202, 3, time.Second, true, &started)
			require.NoError(t, err)
			defer release()
			require.True(t, started)
			require.Contains(t, rec.Body.String(), string(format))
			require.Empty(t, service.AttemptBudgetFromContext(c.Request.Context()).Snapshot())
			_, err = service.BeginGenerationAttempt(c.Request.Context(), 1)
			require.NoError(t, err, "first generation must be admitted after a real concurrency heartbeat")
		})
	}
}

func TestAttemptBudgetFirstGenerationAfterCompactHeartbeat(t *testing.T) {
	c, rec := newHelperTestContext(http.MethodPost, "/v1/responses")
	cleanup := installAttemptBudget(c)
	service.ConfigureAttemptBudget(c.Request.Context(), 2)
	defer cleanup()
	service.MarkOpenAICompactClientStream(c)
	stop := service.StartOpenAICompactSSEKeepalive(c, time.Millisecond)
	defer stop()
	// Size is synchronized by the real compact writer; do not read the recorder
	// while its heartbeat goroutine may still be writing.
	require.Eventually(t, func() bool { return c.Writer.Size() > 0 }, time.Second, time.Millisecond)
	stop()
	require.Contains(t, rec.Body.String(), ": keepalive\n\n")
	ctx := c.Request.Context()
	require.Empty(t, service.AttemptBudgetFromContext(ctx).Snapshot())
	_, err := service.BeginGenerationAttempt(ctx, 1)
	require.NoError(t, err, "compact pre-send heartbeat must not deny initial generation")
	_, err = c.Writer.WriteString("event: response.completed\ndata: {}\n\n")
	require.NoError(t, err)
	_, err = service.BeginGenerationAttempt(ctx, 2)
	require.ErrorIs(t, err, service.ErrResponseCommitted)
	require.Len(t, service.AttemptBudgetFromContext(ctx).Snapshot(), 1)
}

func TestAttemptBudgetSelection503CannotResetRoot(t *testing.T) {
	ctx, cancel := service.WithAttemptBudget(context.Background(), 1, time.Minute)
	defer cancel()
	finish, err := service.BeginGenerationAttempt(ctx, 1)
	require.NoError(t, err)
	finish(503, nil)
	state := NewFailoverState(10, false)
	state.LastFailoverErr = &service.UpstreamFailoverError{StatusCode: http.StatusServiceUnavailable}
	require.Equal(t, FailoverExhausted, state.HandleSelectionExhausted(ctx))
	require.Len(t, service.AttemptBudgetFromContext(ctx).Snapshot(), 1)
}

type failedAttemptWriter struct {
	gin.ResponseWriter
	writes int
}

func (w *failedAttemptWriter) Write([]byte) (int, error) { w.writes++; return 0, io.ErrClosedPipe }

func TestAttemptLifecycleNativeTerminals(t *testing.T) {
	for _, tc := range []struct{ path, event string }{
		{"/v1/responses", "response.completed"},
		{"/v1/messages", "message_stop"},
	} {
		t.Run(tc.event, func(t *testing.T) {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest("POST", tc.path, nil)
			defer installAttemptBudget(c)()
			c.Header("Content-Type", "text/event-stream")
			r := attemptResponse(c)
			for _, s := range []string{": keep", "alive\r", "\n\r\n"} {
				_, err := c.Writer.WriteString(s)
				require.NoError(t, err)
			}
			require.Equal(t, lifecycle.HeartbeatOnly, r.State())
			_, err := c.Writer.WriteString("data: {\"text\":\"ok\"}\n\n")
			require.NoError(t, err)
			require.Equal(t, lifecycle.SemanticOutput, r.State())
			for _, s := range []string{"event: " + tc.event + "\r", "\ndata: {}\r", "\n\r", "\n"} {
				_, err = c.Writer.WriteString(s)
				require.NoError(t, err)
			}
			require.Equal(t, lifecycle.Terminal, r.State())
			wire := rec.Body.String()
			(&GatewayHandler{}).handleStreamingAwareError(c, 502, "api_error", "late failure", false)
			require.Equal(t, wire, rec.Body.String())
		})
	}
}

func TestAttemptLifecycleFailedTerminalOnce(t *testing.T) {
	for _, path := range []string{"/v1/responses", "/v1/messages"} {
		t.Run(path, func(t *testing.T) {
			c, _ := newHelperTestContext(http.MethodPost, path)
			failing := &failedAttemptWriter{ResponseWriter: c.Writer}
			c.Writer = failing
			defer installAttemptBudget(c)()
			c.Header("Content-Type", "text/event-stream")
			c.Writer.Flush()
			h := &GatewayHandler{}
			h.handleStreamingAwareError(c, 502, "api_error", "interrupted", false)
			h.handleStreamingAwareError(c, 502, "api_error", "late failure", false)
			require.Equal(t, 1, failing.writes)
			require.Equal(t, lifecycle.TerminalFailed, attemptResponse(c).State())
			require.ErrorIs(t, service.CheckAttemptBudget(c.Request.Context()), service.ErrResponseCommitted)
		})
	}
}

func BenchmarkAttemptSSEWrite(b *testing.B) {
	for _, tracked := range []bool{false, true} {
		name := "native"
		if tracked {
			name = "lifecycle"
		}
		b.Run(name, func(b *testing.B) {
			rec := httptest.NewRecorder()
			rec.Body = nil
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
			if tracked {
				defer installAttemptBudget(c)()
			}
			c.Header("Content-Type", "text/event-stream")
			chunk := []byte("event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\n")
			b.ReportAllocs()
			for b.Loop() {
				_, _ = c.Writer.Write(chunk)
			}
		})
	}
}

func TestGatewayTerminalDeclinesReplayForUncertainSubmission(t *testing.T) {
	for _, tc := range []struct {
		name      string
		status    int
		err       error
		retryHint string
	}{
		{"lost response", 0, io.EOF, "false"},
		{"timeout", 0, context.DeadlineExceeded, "false"},
		{"rate limited", http.StatusTooManyRequests, nil, ""},
		{"upstream failure", http.StatusServiceUnavailable, nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, rec := newHelperTestContext(http.MethodPost, "/v1/responses")
			defer installAttemptBudget(c)()
			finish, err := service.BeginGenerationAttempt(c.Request.Context(), 7)
			require.NoError(t, err)
			finish(tc.status, tc.err)
			h := &OpenAIGatewayHandler{}
			require.True(t, h.ensureForwardErrorResponse(c, false))
			resp := rec.Result()
			defer resp.Body.Close()
			require.Equal(t, http.StatusBadGateway, resp.StatusCode)
			require.Equal(t, tc.retryHint, resp.Header.Get("X-Should-Retry"))
			require.Contains(t, rec.Body.String(), "Upstream request failed")
		})
	}
}

func TestTerminalRetryHintRetainsEarlierUnknownAttempt(t *testing.T) {
	c, rec := newHelperTestContext(http.MethodPost, "/v1/responses")
	defer installAttemptBudget(c)()
	ctx := c.Request.Context()
	service.ConfigureAttemptBudget(ctx, 1)
	first, err := service.BeginGenerationAttempt(ctx, 1)
	require.NoError(t, err)
	second, err := service.BeginGenerationAttempt(ctx, 2)
	require.NoError(t, err)
	first(0, io.EOF)
	second(http.StatusTooManyRequests, nil)
	require.True(t, (&OpenAIGatewayHandler{}).ensureForwardErrorResponse(c, false))
	require.Equal(t, "false", rec.Header().Get("X-Should-Retry"))
}

func recordedOpenAIAttempts(t *testing.T, path string, switches int, statuses ...int) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	c, rec := newHelperTestContext(http.MethodPost, path)
	t.Cleanup(installAttemptBudget(c))
	ctx := c.Request.Context()
	service.ConfigureAttemptBudget(ctx, switches)
	for index, status := range statuses {
		finish, err := service.BeginGenerationAttempt(ctx, int64(index+1))
		require.NoError(t, err)
		if status == 0 {
			finish(0, &service.UpstreamSendError{Cause: io.EOF, Unsent: true})
		} else {
			finish(status, nil)
		}
	}
	return c, rec
}

func TestTerminalRetryHintAfterRepeatedPrewriteFailures(t *testing.T) {
	for _, tc := range []struct {
		name, path string
		attempts   []int
		status     int
		want       string
	}{
		{"responses after exhausted routes", EndpointResponses, []int{403, 0, 0}, 502, "false"},
		{"chat after exhausted routes", EndpointChatCompletions, []int{0, 0}, 502, "false"},
		{"one failed connection", EndpointResponses, []int{0}, 502, ""},
		{"intervening rate limit", EndpointResponses, []int{0, 429, 0}, 502, ""},
		{"two rate limits", EndpointResponses, []int{429, 429}, 502, ""},
		{"two upstream responses", EndpointResponses, []int{503, 503}, 502, ""},
		{"final rejection", EndpointChatCompletions, []int{0, 0, 403}, 502, ""},
		{"caller forbidden", EndpointResponses, []int{0, 0}, 403, ""},
		{"temporarily unavailable", EndpointResponses, []int{0, 0}, 503, ""},
		{"different protocol", EndpointEmbeddings, []int{0, 0}, 502, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, rec := recordedOpenAIAttempts(t, tc.path, len(tc.attempts), tc.attempts...)
			ctx := c.Request.Context()
			require.NoError(t, service.CheckAttemptBudget(ctx))
			require.Empty(t, c.Writer.Header().Get("X-Should-Retry"))
			h := &OpenAIGatewayHandler{}
			if tc.status == http.StatusBadGateway {
				h.handleFailoverExhausted(c, &service.UpstreamFailoverError{
					StatusCode: tc.status, Reason: service.OpenAIRequestNotSentReason,
				}, false)
			} else {
				h.handleStreamingAwareError(c, tc.status, "upstream_error", "provider failure", false)
			}
			res := rec.Result()
			defer res.Body.Close()
			require.Equal(t, tc.status, res.StatusCode)
			require.Equal(t, tc.want, res.Header.Get("X-Should-Retry"))
			require.Contains(t, rec.Body.String(), "upstream_error")
		})
	}
}

func TestRepeatedPrewriteHintRequiresUncommittedResponse(t *testing.T) {
	for _, phase := range []string{"heartbeat", "partial", "committed", "stream", "canceled"} {
		t.Run(phase, func(t *testing.T) {
			c, rec := recordedOpenAIAttempts(t, EndpointResponses, 1, 0, 0)
			switch phase {
			case "canceled":
				ctx, cancel := context.WithCancel(c.Request.Context())
				c.Request = c.Request.WithContext(ctx)
				cancel()
			case "heartbeat":
				attemptResponse(c).Heartbeat()
			case "partial":
				attemptResponse(c).SetPartial(true)
			case "committed":
				service.MarkResponseCommitted(c)
			case "stream":
				c.Header("Content-Type", "text/event-stream")
				_, err := c.Writer.WriteString(": ping\n\n")
				require.NoError(t, err)
			}
			h := &OpenAIGatewayHandler{}
			h.handleFailoverExhausted(c, &service.UpstreamFailoverError{
				StatusCode: http.StatusBadGateway, Reason: service.OpenAIRequestNotSentReason,
			}, false)
			require.Empty(t, rec.Header().Get("X-Should-Retry"))
		})
	}
}

func TestPrewriteHistoryDoesNotSuppressUnrelatedFailures(t *testing.T) {
	for _, kind := range []string{"request construction", "other failover", "upstream 503"} {
		t.Run(kind, func(t *testing.T) {
			c, rec := recordedOpenAIAttempts(t, EndpointResponses, 2, 0, 0)
			h := &OpenAIGatewayHandler{}
			switch kind {
			case "request construction":
				require.True(t, h.ensureForwardErrorResponse(c, false))
			case "other failover":
				h.handleFailoverExhausted(c, &service.UpstreamFailoverError{StatusCode: 502}, false)
			case "upstream 503":
				h.handleFailoverExhausted(c, &service.UpstreamFailoverError{StatusCode: 503}, false)
			}
			require.Equal(t, http.StatusBadGateway, rec.Code)
			res := rec.Result()
			defer res.Body.Close()
			require.Empty(t, res.Header.Get("X-Should-Retry"))
		})
	}
}

func TestPrewriteAttemptLimitUsesOriginalFallback(t *testing.T) {
	for _, reason := range []service.GatewayFailureReason{service.OpenAIRequestNotSentReason, ""} {
		c, rec := recordedOpenAIAttempts(t, EndpointChatCompletions, 1, 0, 0)
		h := &OpenAIGatewayHandler{}
		attempts := newOpenAIAttempts(3)
		decision := attempt.AttemptDecision{Action: attempt.Stop, Reason: "attempt_limit", Acceptance: attempt.NotSent}
		failure := &service.UpstreamFailoverError{StatusCode: http.StatusBadGateway, Reason: reason}
		h.handleOpenAIRequestStop(c, &attempts, decision, failure, "", false)
		require.Equal(t, http.StatusBadGateway, rec.Code)
		require.Contains(t, rec.Body.String(), "Upstream request failed")
		res := rec.Result()
		res.Body.Close()
		require.Equal(t, reason != "", res.Header.Get("X-Should-Retry") == "false")
	}
}

func TestPrewriteFailuresAllowSuccessfulReplacement(t *testing.T) {
	c, rec := recordedOpenAIAttempts(t, EndpointResponses, 2, 0, 0)
	finish, err := service.BeginGenerationAttempt(c.Request.Context(), 3)
	require.NoError(t, err)
	finish(http.StatusOK, nil)
	c.JSON(http.StatusOK, gin.H{"ok": true})
	require.Empty(t, rec.Header().Get("X-Should-Retry"))
	require.JSONEq(t, `{"ok":true}`, rec.Body.String())
}

func TestAttemptLifecycleNativeJSONOnce(t *testing.T) {
	c, rec := newHelperTestContext(http.MethodPost, "/v1/messages")
	defer installAttemptBudget(c)()
	h := &GatewayHandler{}
	h.errorResponse(c, 403, "permission_error", "forbidden")
	first := rec.Body.String()
	require.Contains(t, first, "forbidden")
	h.errorResponse(c, 502, "api_error", "late failure")
	require.Equal(t, first, rec.Body.String())
	require.Equal(t, lifecycle.Terminal, attemptResponse(c).State())
}
