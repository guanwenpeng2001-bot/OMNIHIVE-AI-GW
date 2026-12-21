package repository

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync"
	"time"
)

// defaultUpstreamUploadStallTimeout bounds the gap between consecutive reads of
// an upstream request body while the transport writes each chunk (including
// waiting for HTTP/2 flow-control WINDOW_UPDATE frames). ResponseHeaderTimeout
// does not start until the full body is transmitted, and HTTP/2 health PINGs
// can still succeed on a flow-control-wedged connection.
const defaultUpstreamUploadStallTimeout = 90 * time.Second

// ErrUpstreamUploadStalled reports that sending the upstream request body made
// no progress for the configured stall window.
type ErrUpstreamUploadStalled struct {
	After time.Duration
}

func (e ErrUpstreamUploadStalled) Error() string {
	return fmt.Sprintf("upstream request body stalled after %s", e.After.Round(time.Millisecond))
}

func (e ErrUpstreamUploadStalled) Timeout() bool   { return true }
func (e ErrUpstreamUploadStalled) Temporary() bool { return true }

type uploadStallGuardTransport struct {
	base       http.RoundTripper
	stallAfter time.Duration
}

func httpClientWithUploadStallGuard(client *http.Client) *http.Client {
	if client == nil {
		return nil
	}
	clone := *client
	base := clone.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	clone.Transport = &uploadStallGuardTransport{
		base:       base,
		stallAfter: defaultUpstreamUploadStallTimeout,
	}
	return &clone
}

func (t *uploadStallGuardTransport) timeout() time.Duration {
	if t != nil && t.stallAfter > 0 {
		return t.stallAfter
	}
	return defaultUpstreamUploadStallTimeout
}

func (t *uploadStallGuardTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.try(req)
	var stalled ErrUpstreamUploadStalled
	if !errors.As(err, &stalled) || req.GetBody == nil {
		return resp, err
	}

	// The wedged connection was dropped before the full request body could be
	// delivered, so retry once on a fresh connection. If the pool briefly hands
	// out the just-closed connection, retry a few times against closed-conn errors.
	for attempt := 0; req.Context().Err() == nil; attempt++ {
		body, gerr := req.GetBody()
		if gerr != nil {
			return nil, stalled
		}
		again := req.Clone(req.Context())
		again.Body = body
		resp, err = t.try(again)
		if err == nil || attempt >= 3 || (!errors.Is(err, net.ErrClosed) && !strings.Contains(err.Error(), "use of closed network connection")) {
			return resp, err
		}
		timer := time.NewTimer(20 * time.Millisecond)
		select {
		case <-req.Context().Done():
			timer.Stop()
			return nil, req.Context().Err()
		case <-timer.C:
		}
	}
	return nil, stalled
}

func (t *uploadStallGuardTransport) try(req *http.Request) (*http.Response, error) {
	if req.Body == nil || req.Body == http.NoBody {
		return t.base.RoundTrip(req)
	}
	after := t.timeout()
	ctx, cancel := context.WithCancelCause(req.Context())
	st := &uploadStallTry{after: after}
	dropped := make(chan struct{})
	var dropOnce sync.Once
	st.onStall = func() {
		dropOnce.Do(func() {
			cancel(ErrUpstreamUploadStalled{After: after})
			st.dropConn()
			close(dropped)
		})
	}

	watched := st.watch(req.Body)
	trace := &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) {
			st.setConn(info.Conn)
		},
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			if info.Err == nil {
				st.stop()
			}
		},
	}

	out := req.WithContext(httptrace.WithClientTrace(ctx, trace))
	out.Body = watched
	if req.GetBody != nil {
		origGetBody := req.GetBody
		out.GetBody = func() (io.ReadCloser, error) {
			rc, err := origGetBody()
			if err != nil {
				return nil, err
			}
			return st.watch(rc), nil
		}
	}

	resp, err := t.base.RoundTrip(out)
	st.stop()
	if err != nil {
		cause := context.Cause(ctx)
		cancel(nil)
		var stalled ErrUpstreamUploadStalled
		if errors.As(cause, &stalled) {
			<-dropped
			return nil, stalled
		}
		return nil, err
	}
	if resp.Body == nil {
		cancel(nil)
		return resp, nil
	}
	resp.Body = &uploadStallCancelBody{
		ReadCloser: resp.Body,
		cancel:     func() { cancel(nil) },
	}
	return resp, nil
}

type uploadStallCancelBody struct {
	io.ReadCloser
	once   sync.Once
	cancel func()
}

func (b *uploadStallCancelBody) Close() error {
	err := b.ReadCloser.Close()
	b.once.Do(b.cancel)
	return err
}

type uploadStallTry struct {
	after   time.Duration
	onStall func()

	mu   sync.Mutex
	cur  *uploadStallBody
	conn net.Conn
}

func (st *uploadStallTry) watch(rc io.ReadCloser) *uploadStallBody {
	body := &uploadStallBody{ReadCloser: rc, after: st.after, st: st}
	st.mu.Lock()
	old := st.cur
	st.cur = body
	st.mu.Unlock()
	if old != nil {
		old.halt()
	}
	return body
}

func (st *uploadStallTry) stop() {
	st.mu.Lock()
	body := st.cur
	st.mu.Unlock()
	if body != nil {
		body.halt()
	}
}

func (st *uploadStallTry) setConn(conn net.Conn) {
	st.mu.Lock()
	st.conn = conn
	st.mu.Unlock()
}

func (st *uploadStallTry) dropConn() {
	st.mu.Lock()
	conn := st.conn
	st.mu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
}

type uploadStallBody struct {
	io.ReadCloser
	after time.Duration
	st    *uploadStallTry

	mu    sync.Mutex
	timer *time.Timer
	chunk uint64
	done  bool
}

func (b *uploadStallBody) Read(p []byte) (int, error) {
	b.mu.Lock()
	held := b.timer != nil
	if held {
		b.timer.Stop()
		b.timer = nil
	}
	b.chunk++
	chunk := b.chunk
	b.mu.Unlock()

	n, err := b.ReadCloser.Read(p)

	b.mu.Lock()
	defer b.mu.Unlock()
	if b.done || (err != nil && err != io.EOF) {
		b.done = true
		return n, err
	}
	if n > 0 || (held && err == io.EOF) {
		b.timer = time.AfterFunc(b.after, func() { b.fire(chunk) })
	}
	return n, err
}

func (b *uploadStallBody) Close() error {
	b.halt()
	return b.ReadCloser.Close()
}

func (b *uploadStallBody) fire(chunk uint64) {
	b.mu.Lock()
	if b.done || chunk != b.chunk {
		b.mu.Unlock()
		return
	}
	b.done = true
	b.mu.Unlock()
	if b.st != nil && b.st.onStall != nil {
		b.st.onStall()
	}
}

func (b *uploadStallBody) halt() {
	b.mu.Lock()
	b.done = true
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	b.mu.Unlock()
}
