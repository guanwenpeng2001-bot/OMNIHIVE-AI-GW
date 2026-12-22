package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/gatewayerror"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/httputil"
)

// ErrDraining is attached as the cancellation cause on in-flight request
// contexts when Admission.BeginDrain runs during graceful shutdown. Handlers
// check IsDraining(ctx) so server-initiated shutdown returns retryable 503
// Service Unavailable instead of misclassifying it as client-closed 499.
var ErrDraining = errors.New("server draining")

type serverDrainKey struct{}
type clientDisconnectKey struct{}

type clientDisconnectState struct {
	mu           sync.Mutex
	disconnected bool
	done         chan struct{}
	once         sync.Once
}

func newClientDisconnectState() *clientDisconnectState {
	return &clientDisconnectState{done: make(chan struct{})}
}

func (s *clientDisconnectState) mark() {
	if s == nil {
		return
	}
	s.once.Do(func() {
		s.mu.Lock()
		s.disconnected = true
		close(s.done)
		s.mu.Unlock()
	})
}

// ClientDisconnected reports whether the inbound client connection that
// originated ctx has gone away. Admission.Wrap marks this before cancelling the
// request context, so internal/restore-fence cancellations stay distinct.
func ClientDisconnected(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	state, _ := ctx.Value(clientDisconnectKey{}).(*clientDisconnectState)
	if state == nil {
		return false
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	return state.disconnected
}

// ServerDrainDone returns a channel closed when the server's graceful drain
// begins for the request that owns ctx. It remains usable after multiple
// cancellation sources (e.g. a client disconnect followed by server drain).
func ServerDrainDone(ctx context.Context) <-chan struct{} {
	if ctx == nil {
		return nil
	}
	done, _ := ctx.Value(serverDrainKey{}).(<-chan struct{})
	return done
}

// IsDraining reports whether ctx was canceled by server graceful shutdown
// rather than by the remote client disconnecting.
func IsDraining(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	if errors.Is(context.Cause(ctx), ErrDraining) {
		return true
	}
	if done := ServerDrainDone(ctx); done != nil {
		select {
		case <-done:
			return true
		default:
		}
	}
	return false
}

// net/http.Shutdown does not join hijacked handlers. Track the handler lifetime
// including receipt writes before return.
type Admission struct {
	mu                sync.Mutex
	draining          bool
	closingTransports bool
	ctx               context.Context
	cancel            context.CancelFunc
	active            sync.WaitGroup
	hijacked          map[net.Conn]struct{}
	// BodyMemory bounds aggregate ingress request bodies retained by active
	// handlers, including requests waiting for a concurrency slot.
	BodyMemory *httputil.BodyMemoryBudget
}

func NewAdmission() *Admission {
	ctx, cancel := context.WithCancel(context.Background())
	return &Admission{
		ctx:        ctx,
		cancel:     cancel,
		hijacked:   map[net.Conn]struct{}{},
		BodyMemory: httputil.DefaultBodyMemoryBudget,
	}
}
func (a *Admission) BeginDrain() {
	a.mu.Lock()
	a.draining = true
	a.cancel()
	a.mu.Unlock()
}
func (a *Admission) Ready() bool { a.mu.Lock(); defer a.mu.Unlock(); return !a.draining }
func (a *Admission) Wait()       { a.active.Wait() }

type connKey struct{}

func (a *Admission) ConnContext(ctx context.Context, c net.Conn) context.Context {
	return context.WithValue(ctx, connKey{}, c)
}
func (a *Admission) ConnState(c net.Conn, state http.ConnState) {
	if state == http.StateHijacked {
		a.mu.Lock()
		if a.closingTransports {
			a.mu.Unlock()
			_ = c.Close()
			return
		}
		a.hijacked[c] = struct{}{}
		a.mu.Unlock()
	}
}
func (a *Admission) CloseHijacked() {
	a.mu.Lock()
	a.closingTransports = true
	connections := a.hijacked
	a.hijacked = make(map[net.Conn]struct{})
	a.mu.Unlock()
	for c := range connections {
		_ = c.Close()
	}
}
func isProbePath(path string) bool {
	trimmed := strings.TrimSuffix(path, "/")
	return trimmed == "/health" || trimmed == "/ready"
}

func writeDrainingResponse(w http.ResponseWriter, r *http.Request) {
	status, envelope := gatewayerror.Envelope(gatewayerror.Protocol(r), http.StatusServiceUnavailable, "server_draining", "Server is shutting down, please retry")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Retry-After", "3")
	if r != nil && r.ProtoMajor == 1 {
		w.Header().Set("Connection", "close")
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(envelope)
}

func writeOverloadResponse(w http.ResponseWriter, r *http.Request) {
	status, envelope := gatewayerror.Envelope(gatewayerror.Protocol(r), http.StatusServiceUnavailable, "ingress_overloaded", "Ingress memory budget exhausted, please retry")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Retry-After", "1")
	if r != nil && r.ProtoMajor == 1 {
		w.Header().Set("Connection", "close")
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(envelope)
}

func writePayloadTooLargeResponse(w http.ResponseWriter, r *http.Request) {
	status, envelope := gatewayerror.Envelope(gatewayerror.Protocol(r), http.StatusRequestEntityTooLarge, "request_too_large", "Request body exceeds the configured ingress memory budget")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r != nil && r.ProtoMajor == 1 {
		w.Header().Set("Connection", "close")
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(envelope)
}

func (a *Admission) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r != nil && (r.Method == http.MethodGet || r.Method == http.MethodHead) && isProbePath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		lifetime, release, ok := a.Acquire()
		if !ok {
			writeDrainingResponse(w, r)
			return
		}
		defer release()

		parent := r.Context()
		base := context.WithoutCancel(parent)
		lifeCtx := base
		var stopDeadline context.CancelFunc
		if deadline, ok := parent.Deadline(); ok {
			lifeCtx, stopDeadline = context.WithDeadlineCause(base, deadline, context.DeadlineExceeded)
		}
		ctx, cancel := context.WithCancelCause(lifeCtx)
		signal := newClientDisconnectState()
		ctx = context.WithValue(ctx, clientDisconnectKey{}, signal)
		ctx = context.WithValue(ctx, serverDrainKey{}, (<-chan struct{})(lifetime.Done()))
		stopDrain := context.AfterFunc(lifetime, func() { cancel(ErrDraining) })
		if lifetime.Err() != nil {
			cancel(ErrDraining)
		}
		stopClient := context.AfterFunc(parent, func() {
			// Mark the explicit client-disconnect signal before cancelling the
			// derived context so drain classification never observes a bare
			// cancellation without knowing its source.
			if parent.Err() == context.Canceled {
				signal.mark()
			}
			cause := context.Cause(parent)
			if cause == nil {
				cause = parent.Err()
			}
			if cause == nil {
				cause = context.Canceled
			}
			cancel(cause)
		})
		if parent.Err() != nil {
			stopClient()
			if parent.Err() == context.Canceled {
				signal.mark()
			}
			cause := context.Cause(parent)
			if cause == nil {
				cause = parent.Err()
			}
			if cause == nil {
				cause = context.Canceled
			}
			cancel(cause)
		}
		defer func() {
			stopClient()
			stopDrain()
			cancel(nil)
			if stopDeadline != nil {
				stopDeadline()
			}
			if c, ok := ctx.Value(connKey{}).(net.Conn); ok {
				a.mu.Lock()
				delete(a.hijacked, c)
				a.mu.Unlock()
			}
		}()

		req := r.WithContext(ctx)
		if a.BodyMemory != nil {
			reservation := httputil.NewBodyMemoryReservation(a.BodyMemory)
			if r.ContentLength > 0 && r.ContentLength > reservation.Limit() {
				writePayloadTooLargeResponse(w, r)
				return
			}
			defer reservation.Release()
			req = httputil.BindRequestBodyMemory(req, reservation)
		}
		next.ServeHTTP(w, req)
	})
}

func (a *Admission) Acquire() (context.Context, func(), bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.draining {
		return nil, nil, false
	}
	a.active.Add(1)
	return a.ctx, a.active.Done, true
}
