//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSSEQueueBudgetByteWeightedBackpressure(t *testing.T) {
	budget := newSSEQueueBudget(10)
	done := make(chan struct{})
	defer close(done)

	require.NoError(t, budget.reserve(context.Background(), done, 8))
	reserved := make(chan error, 1)
	go func() {
		reserved <- budget.reserve(context.Background(), done, 8)
	}()
	select {
	case err := <-reserved:
		t.Fatalf("reserve should wait for byte budget, got %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	budget.release(8)
	select {
	case err := <-reserved:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("reserve did not wake after release")
	}
	budget.release(8)
}

func TestSSEQueueBudgetAllowsSingleOversizedEvent(t *testing.T) {
	budget := newSSEQueueBudget(10)
	done := make(chan struct{})
	defer close(done)

	require.NoError(t, budget.reserve(context.Background(), done, 20))
	budget.release(20)
}

func TestSSEQueueBudgetCancellationUnblocks(t *testing.T) {
	budget := newSSEQueueBudget(10)
	require.NoError(t, budget.reserve(context.Background(), make(chan struct{}), 10))

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	err := budget.reserve(ctx, make(chan struct{}), 5)
	require.ErrorIs(t, err, context.DeadlineExceeded)

	closedDone := make(chan struct{})
	close(closedDone)
	err = budget.reserve(context.Background(), closedDone, 5)
	require.ErrorIs(t, err, context.Canceled)
}
