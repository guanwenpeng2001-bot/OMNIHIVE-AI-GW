package httputil

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// ErrBodyMemoryBudgetExceeded is returned by budgeted ingress readers when the
// process-wide body memory reservation cannot be satisfied. HTTP callers should
// render this as a transient 503 overload, never as a 4xx request error.
var ErrBodyMemoryBudgetExceeded = errors.New("ingress body memory budget exceeded")

// DefaultIngressBodyMemoryBudgetBytes bounds the aggregate ingress request-body
// memory retained by live handlers (including bodies queued behind concurrency
// slots). It can be overridden with GATEWAY_INGRESS_BODY_MEMORY_BUDGET_BYTES.
const DefaultIngressBodyMemoryBudgetBytes int64 = 256 << 20

// BodyMemoryBudget is a concurrency-safe process-wide byte budget. Reservations
// must always be paired with the returned release function.
type BodyMemoryBudget struct {
	limit int64
	used  atomic.Int64
}

func NewBodyMemoryBudget(limit int64) *BodyMemoryBudget {
	return &BodyMemoryBudget{limit: limit}
}

func (b *BodyMemoryBudget) Limit() int64 {
	if b == nil {
		return 0
	}
	return b.limit
}

func (b *BodyMemoryBudget) Used() int64 {
	if b == nil {
		return 0
	}
	return b.used.Load()
}

// TryReserve atomically reserves n bytes. It returns a one-shot release
// function and true on success, or (nil, false) when the budget would be
// exceeded.
func (b *BodyMemoryBudget) TryReserve(n int64) (func(), bool) {
	if n <= 0 {
		return func() {}, true
	}
	if b == nil || b.limit <= 0 {
		return func() {}, true
	}
	for {
		current := b.used.Load()
		if current > b.limit-n {
			return nil, false
		}
		if b.used.CompareAndSwap(current, current+n) {
			var once sync.Once
			return func() { once.Do(func() { b.release(n) }) }, true
		}
	}
}

func (b *BodyMemoryBudget) release(n int64) {
	if b == nil || n <= 0 {
		return
	}
	for {
		current := b.used.Load()
		next := current - n
		if next < 0 {
			next = 0
		}
		if b.used.CompareAndSwap(current, next) {
			return
		}
	}
}

var DefaultBodyMemoryBudget = NewBodyMemoryBudget(configuredBodyMemoryBudgetLimit())

func configuredBodyMemoryBudgetLimit() int64 {
	raw := strings.TrimSpace(os.Getenv("GATEWAY_INGRESS_BODY_MEMORY_BUDGET_BYTES"))
	if raw == "" {
		return DefaultIngressBodyMemoryBudgetBytes
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value <= 0 {
		return DefaultIngressBodyMemoryBudgetBytes
	}
	return value
}
