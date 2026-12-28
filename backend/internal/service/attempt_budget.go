package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/gateway/execution/attempt"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/gateway/execution/journal"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/gateway/execution/lifecycle"
	process "github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/modules/runtime"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/tlsfingerprint"
	"github.com/tidwall/gjson"
)

// Limits are cumulative across account selection, repair and transport fallback.
const DefaultGenerationAttempts = 1
const DefaultGenerationDeadline = 30 * time.Minute

var ErrAttemptBudgetExhausted = errors.New("generation attempt budget exhausted")
var ErrResponseCommitted = errors.New("downstream response committed; generation replay forbidden")
var ErrAttemptOutcomeUnknown = errors.New("upstream submission outcome unknown; generation replay forbidden")

// UpstreamSendError preserves evidence about the entire send, including
// connection attempts retried within one HTTP round trip.
type UpstreamSendError struct {
	Cause  error
	Unsent bool
}

func (e *UpstreamSendError) Error() string { return e.Cause.Error() }
func (e *UpstreamSendError) Unwrap() error { return e.Cause }

var errWrittenRequestTimeout = errors.New("written generation timed out before response headers")

type attemptBudgetKey struct{}

type attemptResponseBody struct {
	io.ReadCloser
	record   *AttemptRecord
	once     sync.Once
	cleanup  func()
	closeErr error
}

func (b *attemptResponseBody) Close() error {
	b.once.Do(func() { b.cleanup(); b.closeErr = b.ReadCloser.Close() })
	return b.closeErr
}

// AttemptRecord contains no credentials, request bodies or caller-controlled labels.
// A transport error cannot prove that the upstream did not execute the request.
type AttemptRecord struct {
	journalID             string
	preHeaderUnknown      bool
	writtenRequestTimeout bool
	AbandonedUncertain    bool
	Turn                  int
	Number                int
	AccountID             int64
	Reason                string
	Outcome               string
	Status                int
}

type AttemptBudget struct {
	// Serialize send admission, including the TPM reservation. Competing replacements
	// must see the consumed permit before creating a reservation for another send.
	admissionMu sync.Mutex
	mu          sync.Mutex
	root        context.Context
	deadline    time.Time
	limit       int
	response    *lifecycle.Response
	pendingWS   *AttemptRecord
	observeWS   func(string, int)
	interrupted *AttemptRecord
	// replayFrom identifies the sole abandoned attempt whose replacement is authorized.
	replayFrom     *AttemptRecord
	replayExcluded []int64
	uncertain      bool
	attempts       []*AttemptRecord
	streamTurns    bool
	turnDeadline   time.Duration
	turn           int
}

// A response can be inspected after a replacement was sent. Apply the rejection
// to the original dispatch, and ignore observations from a previous turn.
func (b *AttemptBudget) rejectBeforeGeneration(record *AttemptRecord) journal.Attempt {
	b.mu.Lock()
	defer b.mu.Unlock()
	if record == nil && len(b.attempts) > 0 {
		record = b.attempts[len(b.attempts)-1]
	}
	if record == nil || record.Turn != b.turn || record.Number < 1 || record.Number > len(b.attempts) ||
		b.attempts[record.Number-1] != record || record.AbandonedUncertain ||
		record.Outcome != "transport_response" || record.Status < 200 || record.Status >= 300 {
		return journal.Attempt{}
	}
	record.Outcome = "protocol_rejected"
	return journal.Attempt{ID: record.journalID, Number: record.Number, AccountID: record.AccountID}
}

// A WebSocket connection is long-lived; only a new client logical turn may
// renew its budget. Reconnects and retries of the same turn cannot renew it.
func WithStreamAttemptBudget(ctx context.Context) context.Context {
	return WithStreamAttemptBudgetWithDeadline(ctx, DefaultGenerationDeadline)
}

// WithStreamAttemptBudgetWithDeadline installs a WebSocket attempt budget whose
// logical turns use turnDeadline (falling back to DefaultGenerationDeadline if <= 0).
func WithStreamAttemptBudgetWithDeadline(ctx context.Context, turnDeadline time.Duration) context.Context {
	if AttemptBudgetFromContext(ctx) != nil {
		return ctx
	}
	if turnDeadline <= 0 {
		turnDeadline = DefaultGenerationDeadline
	}
	b := &AttemptBudget{
		response:     new(lifecycle.Response),
		root:         ctx,
		deadline:     streamTurnDeadline(ctx, turnDeadline),
		limit:        DefaultGenerationAttempts,
		streamTurns:  true,
		turnDeadline: turnDeadline,
	}
	return context.WithValue(ctx, attemptBudgetKey{}, b)
}

func streamTurnDeadline(ctx context.Context, turnDeadline time.Duration) time.Time {
	if turnDeadline <= 0 {
		turnDeadline = DefaultGenerationDeadline
	}
	deadline := time.Now().Add(turnDeadline)
	if root, ok := ctx.Deadline(); ok && root.Before(deadline) {
		return root
	}
	return deadline
}

func BeginAttemptStreamTurn(ctx context.Context, turn int) {
	b := AttemptBudgetFromContext(ctx)
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.streamTurns || turn <= b.turn {
		return
	}
	if b.turn > 0 {
		b.deadline = streamTurnDeadline(b.root, b.turnDeadline)
		b.attempts = nil
		b.response = new(lifecycle.Response)
		b.pendingWS = nil
		b.observeWS = nil
		b.interrupted = nil
		b.replayFrom = nil
		b.replayExcluded = nil
		b.uncertain = false
	}
	b.turn = turn
}

func CommitAttemptResponse(ctx context.Context) { AttemptBudgetFromContext(ctx).Commit() }

func attemptDeadline(ctx context.Context) time.Time {
	b := AttemptBudgetFromContext(ctx)
	if b == nil {
		return time.Time{}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.deadline
}

func attemptTimeout(ctx context.Context, timeout time.Duration) time.Duration {
	if deadline := attemptDeadline(ctx); !deadline.IsZero() && (timeout <= 0 || time.Until(deadline) < timeout) {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return time.Nanosecond
		}
		return remaining
	}
	return timeout
}

// A provider rejection received before output reconciles this WS send. Losing
// the upstream connection after a successful write leaves acceptance unknown.
func rejectAttemptWS(ctx context.Context, accountID int64, status int) {
	b := AttemptBudgetFromContext(ctx)
	if b == nil {
		return
	}
	b.mu.Lock()
	var observe func(string, int)
	if r := b.pendingWS; r != nil && r.AccountID == accountID {
		r.Outcome, r.Status = "rejected", status
		observe = b.observeWS
		b.pendingWS, b.observeWS = nil, nil
	}
	b.mu.Unlock()
	if observe != nil {
		observe("rejected", status)
	}
}

func writeAttemptWS(ctx context.Context, payload []byte, send func() error) error {
	b := AttemptBudgetFromContext(ctx)
	if b == nil {
		return send()
	}
	event := gjson.GetBytes(payload, "type").String()
	b.mu.Lock()
	r := b.response
	var observe func(string, int)
	if b.pendingWS != nil && b.pendingWS.Outcome != "transport_response" && strings.HasPrefix(event, "response.") {
		b.pendingWS.Outcome = "transport_response"
		observe = b.observeWS
	}
	b.mu.Unlock()
	if observe != nil {
		observe("transport_response", 0)
	}
	if isOpenAIWSTerminalEvent(event) {
		if !r.BeginTerminal() {
			return nil
		}
		err := send()
		r.FinishTerminal(err == nil)
		return err
	}
	if event == "ping" && IsStreamHeartbeatData(string(payload)) {
		r.Heartbeat()
	} else {
		r.Semantic()
	}
	return send()
}

func generationWS(ctx context.Context, accountID int64, value any, send func(ctx context.Context) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	var payload []byte
	if raw, ok := value.(json.RawMessage); ok {
		payload = raw
	} else {
		var err error
		payload, err = json.Marshal(value)
		if err != nil {
			return err
		}
	}
	if gjson.GetBytes(payload, "type").String() != "response.create" || gjson.GetBytes(payload, "generate").Type == gjson.False {
		return send(ctx)
	}
	ctx = withTPMWire(ctx, payload, "/responses")
	finish, _, err := beginGenerationAttempt(ctx, accountID, true)
	if err != nil {
		return err
	}
	ctx, cancel := AttemptExecutionContext(ctx)
	defer cancel()
	err = send(ctx)
	// A successful WS write is not proof of generation success or an HTTP response.
	finish(0, err)
	return err
}

// WithAttemptBudget never replaces an existing root, including on detached contexts.
func WithAttemptBudget(ctx context.Context, limit int, duration time.Duration) (context.Context, context.CancelFunc) {
	if AttemptBudgetFromContext(ctx) != nil {
		return ctx, func() {}
	}
	if limit <= 0 {
		limit = DefaultGenerationAttempts
	}
	if duration <= 0 {
		duration = DefaultGenerationDeadline
	}
	root, cancel := context.WithTimeout(ctx, duration)
	deadline, _ := root.Deadline()
	b := &AttemptBudget{response: new(lifecycle.Response), root: root, deadline: deadline, limit: limit}
	return context.WithValue(root, attemptBudgetKey{}, b), cancel
}

func AttemptBudgetFromContext(ctx context.Context) *AttemptBudget {
	if ctx == nil {
		return nil
	}
	b, _ := ctx.Value(attemptBudgetKey{}).(*AttemptBudget)
	return b
}

// ConfigureAttemptBudget freezes the configured allowance before the first send.
// Account repairs and protocol fallbacks consume this same allowance.
func ConfigureAttemptBudget(ctx context.Context, maxAccountSwitches int) {
	budget := AttemptBudgetFromContext(ctx)
	if budget == nil {
		return
	}
	budget.mu.Lock()
	defer budget.mu.Unlock()
	if len(budget.attempts) == 0 {
		budget.limit = 1 + max(0, maxAccountSwitches)
	}
}

func (b *AttemptBudget) Commit() {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.response.Semantic()
	b.mu.Unlock()
}

// interruptGeneration records the outcome only after the upstream has been closed or canceled.
func interruptGeneration(ctx context.Context, accountID int64, silentFirstOutputTimeout bool) {
	b := AttemptBudgetFromContext(ctx)
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.attempts) == 0 {
		return
	}
	r := b.attempts[len(b.attempts)-1]
	if r.AccountID != accountID || r.Outcome == "not_sent" || r.Outcome == "rejected" || r.Outcome == "protocol_rejected" {
		return
	}
	r.Outcome = "unknown"
	r.AbandonedUncertain = r.preHeaderUnknown || silentFirstOutputTimeout && b.response.State() == lifecycle.PreOutput && !b.response.ReplayBlocked()
	b.interrupted = r
}

// IsAbandonedAttemptReplacement identifies the actual replacement send in the current turn.
func IsAbandonedAttemptReplacement(ctx context.Context, accountID int64) bool {
	b := AttemptBudgetFromContext(ctx)
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.replayFrom == nil {
		return false
	}
	current := b.attempts[len(b.attempts)-1]
	return current != b.replayFrom && current.AccountID == accountID
}

func pendingWSTurn(ctx context.Context) bool {
	b := AttemptBudgetFromContext(ctx)
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.pendingWS != nil && b.response.State() < lifecycle.EmittingTerminal
}

func (b *AttemptBudget) checkLocked(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := b.root.Err(); err != nil {
		return err
	}
	if !time.Now().Before(b.deadline) {
		return context.DeadlineExceeded
	}
	if b.interrupted != nil && (b.interrupted != b.replayFrom || !b.interrupted.AbandonedUncertain || b.response.State() != lifecycle.PreOutput || b.response.ReplayBlocked()) {
		return ErrAttemptOutcomeUnknown
	}
	if b.replayFrom != nil && b.attempts[len(b.attempts)-1] != b.replayFrom {
		return ErrAttemptOutcomeUnknown
	}
	if b.response.ReplayBlocked() {
		return ErrResponseCommitted
	}
	if b.uncertain && b.interrupted == nil {
		return ErrAttemptOutcomeUnknown
	}
	if len(b.attempts) >= b.limit {
		return ErrAttemptBudgetExhausted
	}
	if b.pendingWS != nil && b.pendingWS != b.replayFrom {
		return ErrAttemptOutcomeUnknown
	}
	return nil
}

func (b *AttemptBudget) Response() *lifecycle.Response {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.response
}

func AttemptDecisionBudget(ctx context.Context) attempt.Budget {
	b := AttemptBudgetFromContext(ctx)
	if b != nil {
		b.mu.Lock()
		defer b.mu.Unlock()
	}
	return decisionBudgetLocked(ctx, b)
}

// A known rejection declines generation even though a physical send occurred.
func generationAcceptance(outcome string, status int) attempt.Acceptance {
	switch outcome {
	case "not_sent", "protocol_rejected":
		return attempt.NotSent
	case "rejected":
		switch status {
		case http.StatusBadRequest, http.StatusUnauthorized, http.StatusPaymentRequired,
			http.StatusForbidden, http.StatusNotFound, http.StatusMethodNotAllowed,
			http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType,
			http.StatusUnprocessableEntity, http.StatusTooManyRequests:
			return attempt.NotSent
		}
		return attempt.Accepted
	case "transport_response":
		return attempt.Accepted
	default:
		return attempt.Unknown
	}
}

func decisionBudgetLocked(ctx context.Context, b *AttemptBudget) attempt.Budget {
	view := attempt.Budget{Acceptance: attempt.NotSent, Remaining: -1}
	var err error
	if b != nil {
		view.Number = len(b.attempts)
		view.Remaining = b.limit - view.Number
		view.Deadline = b.deadline
		if view.Number > 0 {
			r := b.attempts[view.Number-1]
			view.AbandonedUncertain = r.AbandonedUncertain
			view.ReplayAvailable = !r.preHeaderUnknown && b.replayFrom == nil && view.AbandonedUncertain && b.response.State() == lifecycle.PreOutput && !b.response.ReplayBlocked()
			view.Acceptance = generationAcceptance(r.Outcome, r.Status)
			if r.writtenRequestTimeout {
				view.StopReason = attempt.PreHeaderTimeout
				return view
			}
		}
		err = b.checkLocked(ctx)
	} else if ctx != nil {
		err = ctx.Err()
		view.Deadline, _ = ctx.Deadline()
	}
	switch {
	case errors.Is(err, context.Canceled):
		view.StopReason = "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		view.StopReason = "deadline"
	case errors.Is(err, ErrResponseCommitted):
		view.StopReason = "response_committed"
	case errors.Is(err, ErrAttemptOutcomeUnknown):
		view.StopReason = "acceptance_unknown"
	case errors.Is(err, ErrAttemptBudgetExhausted):
		view.StopReason = "attempt_limit"
	}
	return view
}

// DecideAttempt authorizes a silent-timeout switch atomically with its budget snapshot.
func DecideAttempt(ctx context.Context, controller *attempt.Controller, failure attempt.Failure) attempt.AttemptDecision {
	b := AttemptBudgetFromContext(ctx)
	if b == nil {
		return controller.Decide(AttemptDecisionBudget(ctx), failure)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	view := decisionBudgetLocked(ctx, b)
	view.ReplayAvailable = view.ReplayAvailable && b.interrupted != nil && b.interrupted.AccountID == failure.AccountID
	d := controller.Decide(view, failure)
	if d.Action == attempt.Switch && d.Reason == attempt.FirstOutputTimeoutAbandoned {
		b.replayFrom = b.interrupted
		b.replayExcluded = slices.Clone(d.Excluded)
	}
	return d
}

func (b *AttemptBudget) checkSendLocked(ctx context.Context, accountID int64) error {
	if err := b.checkLocked(ctx); err != nil {
		return err
	}
	if slices.Contains(b.replayExcluded, accountID) {
		return ErrAttemptOutcomeUnknown
	}
	return nil
}

func CheckAttemptBudget(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	if b := AttemptBudgetFromContext(ctx); b != nil {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.checkLocked(ctx)
	}
	return ctx.Err()
}

// HasUnknownAcceptance includes unresolved earlier attempts in this turn.
// A replacement failing before send cannot resolve the first submission.
func (b *AttemptBudget) HasUnknownAcceptance() bool {
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, record := range b.attempts {
		if record.Turn == b.turn && generationAcceptance(record.Outcome, record.Status) == attempt.Unknown {
			return true
		}
	}
	return false
}

// RepeatedPrewriteFailure is a terminal client hint. It does not restrict
// account selection while the gateway still has another route to try.
func (b *AttemptBudget) RepeatedPrewriteFailure() bool {
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.streamTurns || len(b.attempts) < 2 || b.response.State() != lifecycle.PreOutput || b.response.ReplayBlocked() {
		return false
	}
	for _, record := range b.attempts[len(b.attempts)-2:] {
		if record.Turn != b.turn || record.Outcome != "not_sent" || record.Status != 0 {
			return false
		}
	}
	return true
}

func (b *AttemptBudget) Snapshot() []AttemptRecord {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	result := make([]AttemptRecord, len(b.attempts))
	for i, record := range b.attempts {
		result[i] = *record
	}
	return result
}

// BeginGenerationAttempt is called after local validation and immediately before
// the actual send. Denials never enter the upstream telemetry denominator.
func BeginGenerationAttempt(ctx context.Context, accountID int64) (func(int, error), error) {
	finish, _, err := beginGenerationAttempt(ctx, accountID, false)
	return finish, err
}

// Plain EOF, timeout and reset errors can also occur after a provider accepts
// the POST. Only a transport with positive pre-write evidence may release TPM
// and permit a replacement under the remaining attempt budget.
func generationRequestUnsent(err error) bool {
	var send *UpstreamSendError
	if errors.As(err, &send) {
		return send.Unsent
	}
	var networkError *net.OpError
	var connect *ProxyConnectFailure
	var handshake *ProxyTLSHandshakeFailure
	return errors.As(err, &connect) || errors.As(err, &handshake) ||
		(errors.As(err, &networkError) && networkError.Op == "dial")
}

func beginGenerationAttempt(ctx context.Context, accountID int64, ws bool) (func(int, error), *AttemptRecord, error) {
	b := AttemptBudgetFromContext(ctx)
	if b != nil {
		b.admissionMu.Lock()
		defer b.admissionMu.Unlock()
		b.mu.Lock()
		err := b.checkSendLocked(ctx, accountID)
		b.mu.Unlock()
		if err != nil {
			return nil, nil, err
		}
	} else if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	plan := GatewayRequestPlanFromContext(ctx)
	if journal.From(ctx) != nil {
		if plan == nil || plan.store == nil {
			return nil, nil, journal.ErrDispatch
		}
	}
	tpmSequence, tpmErr := plan.beginTPMSend(ctx, accountID)
	if tpmErr != nil {
		return nil, nil, tpmErr
	}
	var durable journal.Attempt
	if plan != nil && plan.store != nil {
		if b == nil {
			plan.releaseUnsentTPM(tpmSequence)
			return nil, nil, journal.ErrDispatch
		}
		b.mu.Lock()
		number := len(b.attempts) + 1
		b.mu.Unlock()
		var err error
		durable, err = plan.journalDispatch(ctx, accountID, number)
		if err != nil {
			plan.releaseUnsentTPM(tpmSequence)
			return nil, nil, err
		}
	}
	var record *AttemptRecord
	if b != nil {
		b.mu.Lock()
		if err := b.checkSendLocked(ctx, accountID); err != nil {
			b.mu.Unlock()
			plan.releaseUnsentTPM(tpmSequence)
			plan.observeJournalAttempt(durable, "not_sent", 0)
			return nil, nil, err
		}
		index := len(b.attempts)
		reason := "initial"
		if index > 0 {
			previous := b.attempts[index-1]
			switch {
			case previous.AccountID != accountID:
				reason = "account_switch"
			case previous.Status == http.StatusUnauthorized:
				reason = "auth_resend"
			case previous.Status == http.StatusBadRequest:
				reason = "request_repair"
			default:
				reason = "same_account_retry"
			}
		}
		record = &AttemptRecord{journalID: durable.ID, Turn: b.turn, Number: index + 1, AccountID: accountID, Reason: reason, Outcome: "unknown"}
		b.attempts = append(b.attempts, record)
		b.interrupted = nil
		b.uncertain = false
		b.pendingWS, b.observeWS = nil, nil
		if ws && b.streamTurns {
			b.pendingWS = record
			if durable.ID != "" {
				b.observeWS = func(outcome string, status int) { plan.observeJournalAttempt(durable, outcome, status) }
			}
		}
		b.mu.Unlock()
	} else if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	var once sync.Once
	return func(status int, err error) {
		once.Do(func() {
			unsent := status == 0 && err != nil && generationRequestUnsent(err)
			if unsent {
				plan.releaseUnsentTPM(tpmSequence)
			}
			if b != nil {
				outcome := "unknown"
				if err == nil && status >= 400 {
					outcome = "rejected"
				}
				if err == nil && status >= 200 && status < 400 {
					outcome = "transport_response"
				}
				b.mu.Lock()
				if record.Status == 0 {
					record.Status = status
				}
				if record.Outcome == "unknown" {
					record.Outcome = outcome
				}
				if err != nil {
					if unsent {
						if b.pendingWS == record {
							b.pendingWS = nil
						}
						record.Outcome = "not_sent"
					} else if record.Turn == b.turn {
						b.uncertain = true
						// A timeout before HTTP headers cannot prove the POST was not accepted.
						if !ws && status == 0 && (errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)) {
							record.preHeaderUnknown, record.AbandonedUncertain = true, true
							b.interrupted = record
						}
					}
				}
				if errors.Is(err, errWrittenRequestTimeout) {
					record.writtenRequestTimeout = true
					record.AbandonedUncertain = false
				}
				outcome, status = record.Outcome, record.Status
				b.mu.Unlock()
				plan.observeJournalAttempt(durable, outcome, status)
			}
		})
	}, record, nil
}

func generationHTTP(request *http.Request, accountID int64, send func(*http.Request) (*http.Response, error)) (*http.Response, error) {
	// Status polling, discovery, uploads and token counting do not generate.
	path := request.URL.Path
	if request.Method != http.MethodPost || strings.HasSuffix(path, "/count_tokens") || strings.HasSuffix(path, "/input_tokens") || strings.Contains(path, ":countTokens") ||
		strings.HasSuffix(path, "/files") || strings.Contains(path, "/files/") || strings.HasSuffix(path, "/uploads") || strings.Contains(path, "/uploads/") || strings.HasSuffix(path, "/cancel") {
		return send(request)
	}
	// A 307/308 redirect can silently replay the POST below our send boundary.
	request = request.WithContext(WithHTTPUpstreamRedirectsDisabled(tpmHTTPRequestContext(request)))
	finish, record, err := beginGenerationAttempt(request.Context(), accountID, false)
	if err != nil {
		return nil, err
	}
	// Detached streaming contexts still obey the original cumulative deadline.
	ctx, cancelGeneration := context.WithCancel(request.Context())
	ctx, cancelDeadline := AttemptExecutionContext(ctx)
	cancel := func() { cancelGeneration(); cancelDeadline() }
	var written atomic.Bool
	plan := GatewayRequestPlanFromContext(ctx)
	if plan != nil && plan.spec.NonStreamingText {
		ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{WroteRequest: func(info httptrace.WroteRequestInfo) {
			if info.Err == nil {
				written.Store(true)
			}
		}})
	}
	request = request.WithContext(ctx)
	response, sendErr := send(request)
	status := 0
	if response != nil {
		status = response.StatusCode
		if status >= 400 && response.Body != nil {
			if plan := GatewayRequestPlanFromContext(ctx); plan != nil {
				if identity := plan.TPMReceiptIdentity(accountID); identity != nil {
					response.Body = &tpmFailureBody{ReadCloser: response.Body, plan: plan, identity: *identity}
				}
			}
		}
	}
	var timeout net.Error
	if response == nil && written.Load() && errors.As(sendErr, &timeout) && timeout.Timeout() {
		finish(status, errors.Join(sendErr, errWrittenRequestTimeout))
		controller := attempt.New(0)
		reviewCtx := context.WithoutCancel(ctx)
		attempt.Record(reviewCtx, DecideAttempt(reviewCtx, &controller, attempt.Failure{AccountID: accountID}))
		if record != nil && plan.settlement != nil && plan.Record() {
			plan.persistUnresolvedUsage(reviewCtx, accountID, false)
		}
	} else {
		finish(status, sendErr)
	}
	if sendErr != nil || response == nil || response.Body == nil {
		cancel()
	} else {
		response.Body = &attemptResponseBody{ReadCloser: response.Body, record: record, cleanup: cancel}
	}
	return response, sendErr
}

// AttemptExecutionContext binds detached HTTP/WS work to the root cancellation
// and the current logical turn's original deadline, not a renewed retry window.
func AttemptExecutionContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if drain := NonStreamDrainFromContext(ctx); drain != nil {
		return nonStreamDrainAttemptContext(ctx, drain)
	}
	b := AttemptBudgetFromContext(ctx)
	if b == nil {
		return context.WithTimeout(ctx, DefaultGenerationDeadline)
	}
	b.mu.Lock()
	deadline := b.deadline
	b.mu.Unlock()
	if d, ok := ctx.Deadline(); ok && !d.After(deadline) {
		return context.WithCancel(ctx)
	}
	child, cancel := context.WithDeadline(ctx, deadline)
	stop := context.AfterFunc(b.root, func() {
		if !errors.Is(b.root.Err(), context.DeadlineExceeded) {
			cancel()
		}
	})
	return child, func() { stop(); cancel() }
}

// nonStreamDrainAttemptContext keeps a non-stream upstream attempt alive for
// the bounded client-disconnect drain window while preserving the request's
// generation deadline. Server drain and internal/restore-fence cancellation
// still cancel immediately; only an explicit client disconnect arms the drain
// timer.
func nonStreamDrainAttemptContext(ctx context.Context, drain *NonStreamDrain) (context.Context, context.CancelFunc) {
	deadline := time.Now().Add(DefaultGenerationDeadline)
	if d, ok := ctx.Deadline(); ok {
		deadline = d
	}
	if b := AttemptBudgetFromContext(ctx); b != nil {
		b.mu.Lock()
		budgetDeadline := b.deadline
		b.mu.Unlock()
		if !budgetDeadline.IsZero() && budgetDeadline.Before(deadline) {
			deadline = budgetDeadline
		}
	}
	child, cancel := context.WithDeadline(context.WithoutCancel(ctx), deadline)
	if process.IsDraining(ctx) || drain.TimedOut() {
		cancel()
		return child, cancel
	}
	parentDone := ctx.Done()
	onParentDone := func() {
		switch {
		case process.IsDraining(ctx):
			cancel()
		case errors.Is(ctx.Err(), context.DeadlineExceeded), errors.Is(context.Cause(ctx), context.DeadlineExceeded):
			// The child's deadline preserves DeadlineExceeded.
		case process.ClientDisconnected(ctx):
			drain.Start(nil)
		default:
			cancel()
		}
	}
	if ctx.Err() != nil {
		onParentDone()
		parentDone = nil
	}
	serverDone := process.ServerDrainDone(ctx)
	go func() {
		defer cancel()
		for {
			select {
			case <-child.Done():
				return
			case <-serverDone:
				return
			case <-drain.Done():
				return
			case <-parentDone:
				onParentDone()
				parentDone = nil
			}
		}
	}()
	return child, cancel
}

func IsAttemptAdmissionError(err error) bool {
	return IsTPMAdmissionError(err) || errors.Is(err, journal.ErrScope) || errors.Is(err, journal.ErrDispatch) ||
		errors.Is(err, ErrAttemptBudgetExhausted) || errors.Is(err, ErrResponseCommitted) || errors.Is(err, ErrAttemptOutcomeUnknown)
}

func generationDo(upstream HTTPUpstream, req *http.Request, proxy string, id int64, concurrency int) (*http.Response, error) {
	return generationHTTP(req, id, func(r *http.Request) (*http.Response, error) { return upstream.Do(r, proxy, id, concurrency) })
}

func generationDoWithTLS(upstream HTTPUpstream, req *http.Request, proxy string, id int64, concurrency int, profile *tlsfingerprint.Profile) (*http.Response, error) {
	return generationHTTP(req, id, func(r *http.Request) (*http.Response, error) {
		return upstream.DoWithTLS(r, proxy, id, concurrency, profile)
	})
}

// Batch creation uses provider-owned clients but shares the generation boundary.
// Uploads, status reads and cancellation must not call this helper.
func generationBatchHTTP(request *http.Request, client *http.Client) (*http.Response, error) {
	accountID := int64(0)
	if plan := GatewayRequestPlanFromContext(request.Context()); plan != nil {
		accountID = plan.spec.UpstreamAccountID
	}
	noRedirect := *client
	noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return generationHTTP(request, accountID, func(req *http.Request) (*http.Response, error) { return batchImageDo(req, &noRedirect) })
}
