//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/config"
	"github.com/stretchr/testify/require"
)

type bufferedAnthropicCancelBody struct {
	reader     *strings.Reader
	queued     chan struct{}
	closed     chan struct{}
	closeOnce  sync.Once
	late       *strings.Reader
	lateQueued chan struct{}
}

func (b *bufferedAnthropicCancelBody) Read(p []byte) (int, error) {
	n, err := b.reader.Read(p)
	if err != io.EOF {
		return n, err
	}
	select {
	case <-b.queued:
	default:
		close(b.queued)
	}
	<-b.closed
	if b.late != nil {
		n, err := b.late.Read(p)
		if err != io.EOF {
			return n, err
		}
		close(b.lateQueued)
	}
	return 0, io.ErrClosedPipe
}

func (b *bufferedAnthropicCancelBody) Close() error {
	b.closeOnce.Do(func() {
		close(b.closed)
		if b.late != nil {
			// Keep Close in progress until the scanner has queued the late lines.
			select {
			case <-b.lateQueued:
			case <-time.After(2 * time.Second):
			}
		}
	})
	return nil
}

type bufferedAnthropicCancelWriter struct {
	gin.ResponseWriter
	queued <-chan struct{}
	failAt string
}

func (w *bufferedAnthropicCancelWriter) WriteString(value string) (int, error) {
	if value == w.failAt {
		<-w.queued
		return 0, io.ErrClosedPipe
	}
	return w.ResponseWriter.WriteString(value)
}

type anthropicCancelReceiptFixture struct {
	*recordUsageReceiptFixture
	persists int
}

func (r *anthropicCancelReceiptFixture) Persist(ctx context.Context, receipt *UsageSettlementReceipt) (*UsageSettlementReceipt, error) {
	r.persists++
	return r.recordUsageReceiptFixture.Persist(ctx, receipt)
}

func TestAnthropicPassthroughBufferedTerminalAfterCancel(t *testing.T) {
	gin.SetMode(gin.TestMode)
	start := "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"model\":\"claude-sonnet-4-6\",\"usage\":{\"input_tokens\":11}}}\n\n"
	deltaData := `data: {"type":"message_delta","usage":{"output_tokens":5}}`
	delta := "event: message_delta\n" + deltaData + "\n\n"
	stop := "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
	cases := []struct {
		name      string
		suffix    string
		failAt    string
		late      string
		output    int
		recovered bool
		settles   bool
	}{
		{name: "complete_usage_and_terminal", suffix: delta + stop, failAt: "event: message_delta", output: 5, recovered: true},
		{name: "no_final_usage", suffix: "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"text\":\"hello\"}}\n\n", failAt: "event: content_block_delta"},
		{name: "no_terminal", suffix: delta, failAt: "event: message_delta"},
		{name: "invalid_final_usage", suffix: "event: message_delta\ndata: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":\"5\"}}\n\n" + stop, failAt: "event: message_delta"},
		{name: "mismatched_event", suffix: "event: error\n" + deltaData + "\n\n" + stop, failAt: "event: error"},
		{name: "already_parsed_usage", suffix: delta, failAt: deltaData, output: 5, settles: true},
		{name: "multiline_frame_after_failed_data_write", suffix: "event: message_delta\ndata: {\"type\":\"ping\"}\n" + deltaData + "\n\n" + stop, failAt: `data: {"type":"ping"}`},
		{name: "failed_start_event_write", suffix: delta + stop, failAt: "event: message_start", output: 5, recovered: true},
		{name: "terminal_after_snapshot", suffix: delta, failAt: "event: message_delta", late: stop},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := &bufferedAnthropicCancelBody{reader: strings.NewReader(start + tc.suffix), queued: make(chan struct{}), closed: make(chan struct{})}
			if tc.late != "" {
				body.late = strings.NewReader(tc.late)
				body.lateQueued = make(chan struct{})
			}
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
			c.Writer = &bufferedAnthropicCancelWriter{ResponseWriter: c.Writer, queued: body.queued, failAt: tc.failAt}
			upstream := &anthropicHTTPUpstreamRecorder{resp: &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       body,
			}}
			upstream.resp.Header.Set("Content-Type", "text/event-stream")
			upstream.resp.Header.Set("X-Request-Id", "test-cancel")
			cfg := &config.Config{}
			svc := &GatewayService{cfg: cfg, responseHeaderFilter: compileResponseHeaderFilter(cfg), httpUpstream: upstream}
			request := []byte(`{"model":"claude-sonnet-4-6","stream":true,"messages":[{"role":"user","content":"hello"}]}`)
			parsed := &ParsedRequest{Body: NewRequestBodyRef(request), Model: "claude-sonnet-4-6", Stream: true}
			account := newAnthropicAPIKeyAccountForTest()
			result, err := svc.Forward(context.Background(), c, account, parsed)
			require.ErrorIs(t, err, context.Canceled)
			require.NotNil(t, result)
			require.Equal(t, 11, result.Usage.InputTokens)
			require.Equal(t, tc.output, result.Usage.OutputTokens)
			require.True(t, result.ClientDisconnect)
			select {
			case <-body.closed:
			default:
				t.Fatal("upstream body remained open after cancellation")
			}
			if tc.late != "" {
				select {
				case <-body.lateQueued:
				default:
					t.Fatal("the scanner did not queue the late terminal frame during close")
				}
			}

			usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
			userRepo := &openAIRecordUsageUserRepoStub{}
			billing := newGatewayRecordUsageServiceForTest(usageRepo, userRepo, nil)
			billing.billingService = NewBillingService(billing.cfg, &PricingService{pricingData: map[string]*LiteLLMModelPricing{
				"claude-sonnet-4-6": {LiteLLMProvider: PlatformAnthropic, InputCostPerToken: 3e-6, OutputCostPerToken: 15e-6},
			}})
			defer billing.usageSettlement.Stop()
			capture := &anthropicCancelReceiptFixture{recordUsageReceiptFixture: billing.usageSettlement.repo.(*recordUsageReceiptFixture)}
			billing.usageSettlement.repo = capture
			err = billing.RecordUsage(context.Background(), &RecordUsageInput{
				Result: result, APIKey: &APIKey{ID: 2}, User: &User{ID: 1}, Account: account,
			})
			require.Equal(t, 1, capture.persists)
			require.Equal(t, "interrupted", capture.receipt.CompletionState)
			require.Equal(t, PricingStatePriced, capture.receipt.Usage.PricingState)
			require.Positive(t, capture.receipt.Usage.TotalCost)
			require.Equal(t, 11, capture.receipt.Usage.InputTokens)
			require.Equal(t, tc.output, capture.receipt.Usage.OutputTokens)
			if tc.settles {
				require.NoError(t, err)
				require.Equal(t, "resolved", capture.receipt.ResolutionState)
				require.Equal(t, UsageSettlementSettled, capture.receipt.State)
				require.Equal(t, 1, usageRepo.calls)
				require.Equal(t, 1, userRepo.deductCalls)
				require.Positive(t, userRepo.lastAmount)
			} else {
				require.ErrorIs(t, err, ErrUsageSettlementNeedsReview)
				require.Equal(t, "unresolved", capture.receipt.ResolutionState)
				require.Equal(t, UsageSettlementNeedsReview, capture.receipt.State)
				require.Zero(t, usageRepo.calls)
				require.Zero(t, userRepo.deductCalls)
			}
			require.Equal(t, tc.recovered, result.UsageIncomplete)
		})
	}
}
