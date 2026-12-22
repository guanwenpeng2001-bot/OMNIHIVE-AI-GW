package service

import (
	"context"
	"errors"
	"sync"
	"time"

	process "github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/modules/runtime"
)

// ErrNonStreamClientDisconnectDrainTimeout marks an upstream non-stream request
// that kept running after the downstream client disconnected until the bounded
// drain window expired. The request is cancelled at that point so the handler
// can release its slots and record an unresolved usage review.
var ErrNonStreamClientDisconnectDrainTimeout = errors.New("non-stream client disconnect drain timeout")

// DefaultNonStreamClientDisconnectDrainTimeout bounds how long an in-flight
// non-stream generation may continue after its client disconnects so the
// provider's final usage payload can still be observed and settled.
const DefaultNonStreamClientDisconnectDrainTimeout = 180 * time.Second

type nonStreamDrainState struct {
	mu           sync.Mutex
	timer        *time.Timer
	released     bool
	cancel       context.CancelCauseFunc
	stopParent   func() bool
	stopDeadline context.CancelFunc
	hasDeadline  bool
}

// WithNonStreamClientDisconnectDrain detaches a non-stream request from client
// cancellation. A client disconnect starts a bounded drain timer instead of
// cancelling the upstream call immediately. Parent deadlines and server drain
// (ErrDraining) still propagate promptly; callers must invoke the release
// function when the handler returns so timers and watchers are stopped.
func WithNonStreamClientDisconnectDrain(parent context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if parent == nil {
		parent = context.Background()
	}
	if timeout <= 0 {
		timeout = DefaultNonStreamClientDisconnectDrainTimeout
	}
	lifeBase := context.WithoutCancel(parent)
	lifeCtx := lifeBase
	var stopDeadline context.CancelFunc
	hasDeadline := false
	if deadline, ok := parent.Deadline(); ok {
		lifeCtx, stopDeadline = context.WithDeadlineCause(lifeBase, deadline, context.DeadlineExceeded)
		hasDeadline = true
	}
	child, cancel := context.WithCancelCause(lifeCtx)
	state := &nonStreamDrainState{
		cancel:       cancel,
		stopDeadline: stopDeadline,
		hasDeadline:  hasDeadline,
	}
	state.stopParent = context.AfterFunc(parent, func() {
		cause := context.Cause(parent)
		if process.IsDraining(parent) || errors.Is(cause, process.ErrDraining) {
			cancel(process.ErrDraining)
			return
		}
		if errors.Is(parent.Err(), context.DeadlineExceeded) || errors.Is(cause, context.DeadlineExceeded) {
			if !state.hasDeadline {
				cancel(context.DeadlineExceeded)
			}
			return
		}
		state.mu.Lock()
		if state.released {
			state.mu.Unlock()
			return
		}
		if state.timer != nil {
			state.timer.Stop()
		}
		state.timer = time.AfterFunc(timeout, func() {
			cancel(ErrNonStreamClientDisconnectDrainTimeout)
		})
		state.mu.Unlock()
	})
	release := func() {
		state.mu.Lock()
		if !state.released {
			state.released = true
			if state.timer != nil {
				state.timer.Stop()
				state.timer = nil
			}
		}
		state.mu.Unlock()
		if state.stopParent != nil {
			state.stopParent()
		}
		if state.stopDeadline != nil {
			state.stopDeadline()
		}
		cancel(context.Canceled)
	}
	return child, release
}

// IsNonStreamClientDisconnectDrainTimeout reports whether ctx was cancelled
// because the bounded post-disconnect drain window expired.
func IsNonStreamClientDisconnectDrainTimeout(ctx context.Context) bool {
	return ctx != nil && errors.Is(context.Cause(ctx), ErrNonStreamClientDisconnectDrainTimeout)
}
