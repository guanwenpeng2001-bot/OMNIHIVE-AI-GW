package service

import (
	"context"
	"sync"
)

const (
	defaultSSEQueueBudgetBytes int64 = 8 << 20
	defaultSSEMaxLinesPerEvent       = 4096
	defaultSSEMaxBytesPerEvent       = 4 << 20
	sseQueueEventOverhead      int64 = 64
)

// sseQueueBudget applies byte-weighted backpressure to goroutine-decoupled SSE
// scanner queues. A single oversized event is admitted when the queue is empty
// so legitimate large inline-image frames cannot deadlock; cancellation or
// handler return wakes blocked producers via the done channel.
type sseQueueBudget struct {
	limit int64
	mu    sync.Mutex
	used  int64
	wait  []chan struct{}
}

func newSSEQueueBudget(limit int64) *sseQueueBudget {
	if limit <= 0 {
		limit = defaultSSEQueueBudgetBytes
	}
	return &sseQueueBudget{limit: limit}
}

func sseEventWeight(line string) int64 {
	weight := int64(len(line)) + sseQueueEventOverhead
	if weight <= 0 {
		return sseQueueEventOverhead
	}
	return weight
}

func sseQueuedEventWeight(line string, failed bool) int64 {
	if failed {
		return sseQueueEventOverhead
	}
	return sseEventWeight(line)
}

func reserveSSEQueuedEvent(ctx context.Context, budget *sseQueueBudget, done <-chan struct{}, line string, failed bool) (int64, bool) {
	weight := sseQueuedEventWeight(line, failed)
	if err := budget.reserve(ctx, done, weight); err != nil {
		return 0, false
	}
	return weight, true
}

func (b *sseQueueBudget) reserve(ctx context.Context, done <-chan struct{}, n int64) error {
	if b == nil || n <= 0 {
		return nil
	}
	for {
		b.mu.Lock()
		if b.used == 0 || b.used+n <= b.limit {
			b.used += n
			b.mu.Unlock()
			return nil
		}
		wait := make(chan struct{})
		b.wait = append(b.wait, wait)
		b.mu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
			return ctx.Err()
		case <-done:
			return context.Canceled
		}
	}
}

func (b *sseQueueBudget) release(n int64) {
	if b == nil || n <= 0 {
		return
	}
	b.mu.Lock()
	b.used -= n
	if b.used < 0 {
		b.used = 0
	}
	waiters := b.wait
	b.wait = nil
	b.mu.Unlock()
	for _, wait := range waiters {
		close(wait)
	}
}
