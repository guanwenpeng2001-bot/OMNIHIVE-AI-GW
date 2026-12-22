package httputil

import (
	"context"
	"errors"
	"io"
	"net/http"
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
	if !b.reserveBytes(n) {
		return nil, false
	}
	var once sync.Once
	return func() { once.Do(func() { b.release(n) }) }, true
}

func (b *BodyMemoryBudget) reserveBytes(n int64) bool {
	if n <= 0 || b == nil || b.limit <= 0 {
		return true
	}
	for {
		current := b.used.Load()
		if current > b.limit-n {
			return false
		}
		if b.used.CompareAndSwap(current, current+n) {
			return true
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

// BodyMemoryReservation tracks the bytes retained by one request through its
// full handler lifetime. Admission.Wrap owns one per request and releases it on
// return; body reads reserve incrementally so a huge declared Content-Length
// cannot pin budget without bytes arriving.
type BodyMemoryReservation struct {
	budget   *BodyMemoryBudget
	mu       sync.Mutex
	reserved int64
	released bool
}

func NewBodyMemoryReservation(budget *BodyMemoryBudget) *BodyMemoryReservation {
	if budget == nil {
		return nil
	}
	return &BodyMemoryReservation{budget: budget}
}

func (r *BodyMemoryReservation) Limit() int64 {
	if r == nil || r.budget == nil {
		return 0
	}
	return r.budget.Limit()
}

func (r *BodyMemoryReservation) Reserved() int64 {
	if r == nil {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reserved
}

func (r *BodyMemoryReservation) ReserveDelta(n int64) bool {
	if r == nil || n <= 0 {
		return true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.released {
		return false
	}
	if !r.budget.reserveBytes(n) {
		return false
	}
	r.reserved += n
	return true
}

// EnsureTotal raises the reservation to cover at least total retained bytes
// (for example a decompressed body larger than the wire Content-Length).
func (r *BodyMemoryReservation) EnsureTotal(total int64) error {
	if r == nil || total <= 0 {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.released {
		return ErrBodyMemoryBudgetExceeded
	}
	if total <= r.reserved {
		return nil
	}
	delta := total - r.reserved
	if !r.budget.reserveBytes(delta) {
		return ErrBodyMemoryBudgetExceeded
	}
	r.reserved = total
	return nil
}

func (r *BodyMemoryReservation) Release() {
	if r == nil {
		return
	}
	r.mu.Lock()
	if r.released {
		r.mu.Unlock()
		return
	}
	r.released = true
	n := r.reserved
	r.reserved = 0
	r.mu.Unlock()
	r.budget.release(n)
}

type bodyMemoryReservationKey struct{}

func WithBodyMemoryReservation(ctx context.Context, reservation *BodyMemoryReservation) context.Context {
	if reservation == nil {
		return ctx
	}
	return context.WithValue(ctx, bodyMemoryReservationKey{}, reservation)
}

func BodyMemoryReservationFromContext(ctx context.Context) *BodyMemoryReservation {
	if ctx == nil {
		return nil
	}
	reservation, _ := ctx.Value(bodyMemoryReservationKey{}).(*BodyMemoryReservation)
	return reservation
}

// EnsureRequestBodyMemory accounts for bytes retained by the request body. It
// is called by ReadRequestBodyWithPrealloc after raw read and decompression.
func EnsureRequestBodyMemory(req *http.Request, retained int64) error {
	if req == nil || retained <= 0 {
		return nil
	}
	if reservation := BodyMemoryReservationFromContext(req.Context()); reservation != nil {
		return reservation.EnsureTotal(retained)
	}
	return nil
}

type budgetedBody struct {
	rc          io.ReadCloser
	reservation *BodyMemoryReservation
}

func (b *budgetedBody) Read(p []byte) (int, error) {
	n, err := b.rc.Read(p)
	if n > 0 && b.reservation != nil && !b.reservation.ReserveDelta(int64(n)) {
		return 0, ErrBodyMemoryBudgetExceeded
	}
	return n, err
}

func (b *budgetedBody) Close() error {
	if b == nil || b.rc == nil {
		return nil
	}
	return b.rc.Close()
}

// BindRequestBodyMemory wraps req.Body so wire bytes reserve against the
// reservation as they are read, and stores the reservation in the request
// context for ReadRequestBodyWithPrealloc's decoded-size accounting.
func BindRequestBodyMemory(req *http.Request, reservation *BodyMemoryReservation) *http.Request {
	if req == nil || reservation == nil {
		return req
	}
	clone := req.WithContext(WithBodyMemoryReservation(req.Context(), reservation))
	if req.Body != nil {
		if _, already := req.Body.(*budgetedBody); !already {
			clone.Body = &budgetedBody{rc: req.Body, reservation: reservation}
		}
	}
	return clone
}
