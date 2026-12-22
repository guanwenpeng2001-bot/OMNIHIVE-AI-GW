package service

import (
	"context"
	"errors"
	"sync"
	"time"
)

// ErrNonStreamClientDisconnectDrainTimeout reports that a non-stream upstream
// request outlived the bounded drain window after its client disconnected.
var ErrNonStreamClientDisconnectDrainTimeout = errors.New("non-stream client disconnect drain timeout")

// DefaultNonStreamClientDisconnectDrainTimeout bounds how long an in-flight
// non-stream generation may continue after its client disconnects so the
// provider's final usage payload can still be observed and settled.
const DefaultNonStreamClientDisconnectDrainTimeout = 180 * time.Second

type nonStreamDrainKey struct{}

// NonStreamDrain coordinates the bounded post-disconnect drain for one
// non-stream text request without hiding the client's cancellation from the
// rest of the handler chain.
type NonStreamDrain struct {
	timeout   time.Duration
	mu        sync.Mutex
	timer     *time.Timer
	started   bool
	timedOut  bool
	released  bool
	done      chan struct{}
	onTimeout []func()
}

// WithNonStreamDrain attaches a drain controller to ctx and returns the
// augmented context. The original request context remains unchanged so client
// disconnect and server drain signals still propagate to handlers.
func WithNonStreamDrain(ctx context.Context, timeout time.Duration) (context.Context, *NonStreamDrain) {
	if ctx == nil {
		ctx = context.Background()
	}
	if timeout <= 0 {
		timeout = DefaultNonStreamClientDisconnectDrainTimeout
	}
	d := &NonStreamDrain{timeout: timeout, done: make(chan struct{})}
	return context.WithValue(ctx, nonStreamDrainKey{}, d), d
}

func NonStreamDrainFromContext(ctx context.Context) *NonStreamDrain {
	if ctx == nil {
		return nil
	}
	d, _ := ctx.Value(nonStreamDrainKey{}).(*NonStreamDrain)
	return d
}

func (d *NonStreamDrain) Timeout() time.Duration {
	if d == nil {
		return DefaultNonStreamClientDisconnectDrainTimeout
	}
	return d.timeout
}

// Start arms the single bounded timer and registers onTimeout to run when the
// window expires. It is idempotent; a callback registered after expiry runs
// immediately.
func (d *NonStreamDrain) Start(onTimeout func()) {
	if d == nil {
		return
	}
	d.mu.Lock()
	if d.released {
		d.mu.Unlock()
		return
	}
	if d.timedOut {
		d.mu.Unlock()
		if onTimeout != nil {
			onTimeout()
		}
		return
	}
	if onTimeout != nil {
		d.onTimeout = append(d.onTimeout, onTimeout)
	}
	if !d.started {
		d.started = true
		d.timer = time.AfterFunc(d.timeout, func() {
			d.mu.Lock()
			if d.released {
				d.mu.Unlock()
				return
			}
			d.timedOut = true
			callbacks := d.onTimeout
			d.onTimeout = nil
			d.mu.Unlock()
			close(d.done)
			for _, callback := range callbacks {
				callback()
			}
		})
	}
	d.mu.Unlock()
}

func (d *NonStreamDrain) Done() <-chan struct{} {
	if d == nil {
		return nil
	}
	return d.done
}

func (d *NonStreamDrain) TimedOut() bool {
	if d == nil {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.timedOut
}

func (d *NonStreamDrain) Release() {
	if d == nil {
		return
	}
	d.mu.Lock()
	if !d.released {
		d.released = true
		if d.timer != nil {
			d.timer.Stop()
			d.timer = nil
		}
	}
	d.mu.Unlock()
}

// IsNonStreamClientDisconnectDrainTimeout reports whether ctx was cancelled
// because the bounded post-disconnect drain window expired.
func IsNonStreamClientDisconnectDrainTimeout(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	return NonStreamDrainFromContext(ctx).TimedOut()
}
