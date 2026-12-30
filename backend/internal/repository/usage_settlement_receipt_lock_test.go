//go:build unit

package repository

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
	"github.com/stretchr/testify/require"
)

func TestInsertUsageSettlementReceiptLocksHoldBeforePublish(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	amount := 1.25
	snapshot, err := json.Marshal(service.PricingSnapshot{
		PricingState: service.PricingStatePriced, Model: "receipt-model", Provider: "qianwen", Mode: "image",
		Source: "configured", UnitPrice: &amount, Units: 1, RateMultiplier: 1, TimeMultiplier: 1, ReasoningMultiplier: 1,
		TotalCost: amount, ActualCost: amount, ChargedAmount: service.QuantizeUsageBillingAmount(amount),
	})
	require.NoError(t, err)
	receipt, err := service.PrepareUsageSettlementReceipt(&service.UsageSettlementReceipt{
		Key: service.UsageSettlementKey{RequestID: "req-lock", UserID: 11, APIKeyID: 12},
		Command: service.UsageBillingCommand{
			RequestID: "req-lock", APIKeyID: 12, UserID: 11, AccountID: 13, AccountType: service.AccountTypeAPIKey,
			Model: "receipt-model", BalanceCost: amount, APIKeyQuotaCost: amount, APIKeyRateLimitCost: amount, BudgetReservationID: 44,
		},
		Usage: service.UsageLog{
			RequestID: "req-lock", UserID: 11, APIKeyID: 12, AccountID: 13, Model: "receipt-model",
			TotalCost: amount, ActualCost: amount, RateMultiplier: 1, PricingState: service.PricingStatePriced, PricingSnapshot: string(snapshot),
		},
		ResolutionState: "resolved", CompletionState: "complete",
	})
	require.NoError(t, err)

	mock.ExpectBegin()
	mock.ExpectExec("SELECT id FROM api_key_budget_reservations").
		WithArgs(receipt.Command.BudgetReservationID, receipt.Key.APIKeyID, receipt.Key.UserID, receipt.Key.RequestID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO usage_settlement_receipts").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	tx, err := db.Begin()
	require.NoError(t, err)
	_, err = insertUsageSettlementReceipt(context.Background(), tx, receipt)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	require.NoError(t, mock.ExpectationsWereMet())
}
