package service

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync/atomic"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/gateway/execution/attempt"
)

var usageRecordPanicTotal atomic.Uint64

// UsageRecordPanicCount counts failures even when the bounded replay succeeds.
func UsageRecordPanicCount() uint64 { return usageRecordPanicTotal.Load() }

// RunUsageEvidenceTask retries only persistence of already-observed evidence.
// The task must never generate upstream output. Durable settlement is idempotent.
func RunUsageEvidenceTask(ctx context.Context, task UsageRecordTask) {
	for replay := 0; replay < 2; replay++ {
		panicked := false
		func() {
			defer func() {
				if recover() != nil {
					panicked = true
					usageRecordPanicTotal.Add(1)
					if plan := GatewayRequestPlanFromContext(ctx); plan != nil {
						plan.mu.Lock()
						plan.state.UsageRecoveryRequired = true
						plan.mu.Unlock()
					}
					slog.Error("usage evidence task panic", "replay", replay)
				}
			}()
			task(ctx)
		}()
		if !panicked {
			if plan := GatewayRequestPlanFromContext(ctx); plan != nil {
				plan.mu.Lock()
				plan.state.UsageRecoveryRequired = false
				plan.mu.Unlock()
			}
			return
		}
		if ctx.Err() != nil {
			break
		}
	}
	if plan := GatewayRequestPlanFromContext(ctx); plan != nil {
		plan.persistUsagePanic(ctx)
	}
}

// When calculation itself panics twice, retain an unresolved review receipt.
// Unknown quantities are never priced or debited; operator reconciliation can
// distinguish this failure from a successful zero-usage response.
func (p *GatewayRequestPlan) persistUsagePanic(ctx context.Context) {
	if p.settlement == nil || p.State().ReceiptState != "" {
		return
	}
	if attempts := p.Attempts(); len(attempts) > 0 {
		p.persistUnresolvedUsage(ctx, attempts[len(attempts)-1].AccountID, false)
	}
}

// ReviewInterruptedStream records delivered SSE output even when the adapter returned no result.
func (p *GatewayRequestPlan) ReviewInterruptedStream(ctx context.Context) {
	if p == nil || p.settlement == nil || p.usage.Load() {
		return
	}
	// A terminal error can follow only heartbeats and rejected attempts.
	// Attribute review to the last attempt that could have generated output.
	for _, record := range slices.Backward(p.Attempts()) {
		if generationAcceptance(record.Outcome, record.Status) == attempt.NotSent {
			continue
		}
		if p.Record() {
			p.persistUnresolvedUsage(ctx, record.AccountID, true)
		}
		return
	}
}

// MarkLastAttemptPreGenerationRejected records that the most recent HTTP 200
// attempt ended in a proven protocol-level rejection before generation (such as
// Connect-RPC resource_exhausted or a WorkBuddy first-frame quota/400 error),
// preventing ReviewFailedGeneration from writing a phantom unresolved receipt.
func (p *GatewayRequestPlan) MarkLastAttemptPreGenerationRejected() {
	p.markPreGenerationRejected(nil)
}

func (p *GatewayRequestPlan) markPreGenerationRejected(record *AttemptRecord) {
	if p == nil || p.budget == nil {
		return
	}
	dispatch := p.budget.rejectBeforeGeneration(record)
	if dispatch.ID != "" {
		dispatch.RequestID = p.execution.RequestID
		p.observeJournalAttempt(dispatch, "protocol_rejected", 0)
	}
}

// ReviewFailedGeneration closes an accepted non-stream attempt whose adapter
// failed before handing any usage evidence to settlement.
func (p *GatewayRequestPlan) ReviewFailedGeneration(ctx context.Context) {
	attempts := p.Attempts()
	if p.settlement == nil || len(attempts) == 0 {
		return
	}
	last := attempts[len(attempts)-1]
	if last.Outcome == "transport_response" && last.Status >= 200 && last.Status < 300 && p.Record() {
		p.persistUnresolvedUsage(ctx, last.AccountID, false)
	}
}

func (p *GatewayRequestPlan) persistUnresolvedUsage(ctx context.Context, accountID int64, stream bool) {
	requestID := resolveUsageBillingRequestID(ctx, "")
	receipt := &UsageSettlementReceipt{
		Key:             UsageSettlementKey{RequestID: requestID, UserID: p.spec.UserID, APIKeyID: p.spec.APIKeyID},
		Command:         UsageBillingCommand{RequestID: requestID, UserID: p.spec.UserID, APIKeyID: p.spec.APIKeyID, AccountID: accountID, Model: p.spec.Model},
		Usage:           UsageLog{Stream: stream, InboundEndpoint: optionalTrimmedStringPtr(p.spec.Route), RequestID: requestID, UserID: p.spec.UserID, APIKeyID: p.spec.APIKeyID, AccountID: accountID, Model: p.spec.Model, PricingState: PricingStateError},
		ResolutionState: "unresolved", CompletionState: "interrupted",
	}
	if err := p.settlement.Submit(ctx, receipt, nil); err != nil && !errors.Is(err, ErrUsageSettlementNeedsReview) {
		slog.Error("unresolved usage receipt", "request_id", requestID, "failure_category", billingFailureCategory(err))
	}
}
