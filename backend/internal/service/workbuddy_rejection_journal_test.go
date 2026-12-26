package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/core/scope"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/gateway/execution/attempt"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/gateway/execution/journal"
	"github.com/stretchr/testify/require"
)

type workBuddyAttemptJournal struct {
	journal.Store
	observations map[string][]journal.Attempt
}

func (*workBuddyAttemptJournal) Dispatch(_ context.Context, ex journal.AdmittedExecution, number int, accountID int64) (journal.Attempt, error) {
	return journal.Attempt{ID: strconv.Itoa(number), RequestID: ex.RequestID, Number: number, AccountID: accountID}, nil
}

func (s *workBuddyAttemptJournal) Observe(_ context.Context, observation journal.Attempt) error {
	s.observations[observation.ID] = append(s.observations[observation.ID], observation)
	return nil
}

func TestWorkBuddyNonStreamRejectionJournal(t *testing.T) {
	const rejected = "data: {\"error\":{\"message\":\"invalid request\"}}\n\n"
	const quota = "data: {\"error\":{\"code\":14018}}\n\n"
	const metadata = "data: {\"id\":\"metadata\"}\n\n"
	for _, tc := range []struct {
		name, body                      string
		rejected, failover, replacement bool
	}{
		{name: "first frame rejection", body: ": heartbeat\n\n" + rejected, rejected: true},
		{name: "quota with comment", body: strings.TrimSuffix(quota, "\n") + ": keepalive\n\n", rejected: true, failover: true},
		{name: "incomplete quota", body: strings.TrimSuffix(quota, "\n")},
		{name: "first frame quota", body: quota, rejected: true, failover: true},
		{name: "complete quota after metadata", body: metadata + quota, rejected: true, failover: true},
		{name: "multiline quota after metadata", body: metadata + "data: {\ndata: \"error\":{\"code\":14018}}\n\n", rejected: true, failover: true},
		{name: "incomplete quota after metadata", body: metadata + strings.TrimSuffix(quota, "\n")},
		{name: "truncated quota after metadata", body: metadata + strings.TrimSpace(quota)},
		{name: "trailing data after metadata", body: metadata + strings.TrimSuffix(quota, "\n") + "data: trailing\n\n"},
		{name: "quota after nested usage", body: "data: {\"response\":{\"usage\":{\"output_tokens\":1}}}\n\n" + quota, failover: true},
		{name: "late evidence for first send", body: rejected, rejected: true, replacement: true},
		{name: "empty response"},
		{name: "malformed error", body: "data: {\"error\":{\"message\":\"invalid request\"\n\n"},
		{name: "truncated error line", body: strings.TrimSpace(rejected)},
		{name: "incomplete event", body: strings.TrimSuffix(rejected, "\n")},
		{name: "multiline error with trailing data", body: strings.TrimSuffix(rejected, "\n") + "data: trailing\n\n"},
		{name: "unknown execution error", body: "data: {\"error\":{\"code\":\"server_error\",\"message\":\"generation failed\"}}\n\n"},
		{name: "zero error code", body: "data: {\"error\":{\"code\":0}}\n\n"},
		{name: "request rejected with CRLF", body: strings.ReplaceAll(rejected, "\n", "\r\n"), rejected: true},
		{name: "null error", body: "data: {\"error\":null}\n\n"},
		{name: "error with output", body: "data: {\"error\":{\"message\":\"failure\"},\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n"},
		{name: "quota with usage", body: "data: {\"error\":{\"code\":14018},\"usage\":{\"prompt_tokens\":7}}\n\n", failover: true},
		{name: "quota after output", body: "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n" + quota, failover: true},
		{name: "quota after incomplete usage", body: "data: {\"usage\":{\"prompt_tokens\":7}}\n\n" + quota, failover: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := WithAttemptBudget(t.Context(), 2, time.Minute)
			defer cancel()
			store := &workBuddyAttemptJournal{observations: make(map[string][]journal.Attempt)}
			receipts := &settlementCapture{}
			plan := NewGatewayRequestPlan(GatewayRequestSpec{APIKeyID: 1, UserID: 2, Model: "workbuddy", NonStreamingText: true})
			plan.budget, plan.store = AttemptBudgetFromContext(ctx), store
			plan.execution.RequestID = journal.NewID()
			installUnlimitedTPMFixture(plan)
			ctx = journal.WithReauthorization(WithGatewayRequestPlan(ctx, plan), func(context.Context, scope.Authorized, string) error { return nil })
			account := wbAccount("cn", "", AccountTypeOAuth)
			send := func(body string) *http.Response {
				req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://example.invalid/generate", nil)
				require.NoError(t, err)
				resp, err := generationHTTP(req, account.ID, func(*http.Request) (*http.Response, error) {
					return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
				})
				require.NoError(t, err)
				return resp
			}
			first := send(tc.body)
			if tc.replacement {
				next := send("")
				defer func() { _ = next.Body.Close() }()
			}

			_, err := (&OpenAIGatewayService{}).normalizeWorkBuddyResponse(ctx, account, first, false)
			require.Error(t, err)
			var failover *UpstreamFailoverError
			require.Equal(t, tc.failover, errors.As(err, &failover))

			observations := store.observations["1"]
			require.NotEmpty(t, observations)
			require.Equal(t, attempt.Accepted, observations[0].Acceptance)
			require.Equal(t, "transport_response", observations[0].Outcome)
			if tc.rejected {
				require.Len(t, observations, 2, "a proven rejection must reach the durable journal")
				require.Equal(t, attempt.NotSent, observations[1].Acceptance)
				require.Equal(t, "rejected", observations[1].Outcome)
				require.Equal(t, plan.execution.RequestID, observations[1].RequestID)
				require.Equal(t, "protocol_rejected", plan.Attempts()[0].Outcome)
			} else {
				require.Len(t, observations, 1)
				require.Equal(t, "transport_response", plan.Attempts()[0].Outcome)
			}
			if tc.replacement {
				require.Len(t, store.observations["2"], 1)
				require.Equal(t, "transport_response", plan.Attempts()[1].Outcome)
				return
			}
			plan.settlement = NewUsageSettlementService(receipts, nil, nil)
			plan.ReviewFailedGeneration(ctx)
			if tc.rejected {
				require.Nil(t, receipts.receipt)
			} else {
				require.NotNil(t, receipts.receipt)
				require.Equal(t, UsageSettlementNeedsReview, receipts.receipt.State)
				require.Zero(t, receipts.settles)
			}
		})
	}
}
