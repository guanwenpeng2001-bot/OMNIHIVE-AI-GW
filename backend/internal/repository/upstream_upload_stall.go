package repository

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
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
	resp, state, err := t.try(req)
	if err == nil || req.Context().Err() != nil {
		return resp, err
	}
	bodyless := req.Body == nil || req.Body == http.NoBody
	if req.GetBody == nil && !bodyless {
		return resp, err
	}
	var stalled ErrUpstreamUploadStalled
	if errors.As(err, &stalled) && req.GetBody != nil {
		// A retired HTTP/1 connection can briefly remain in the pool.
		for attempt := 0; req.Context().Err() == nil; attempt++ {
			body, gerr := req.GetBody()
			if gerr != nil {
				return nil, stalled
			}
			again := req.Clone(req.Context())
			again.Body = body
			resp, _, err = t.try(again)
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

	// Single same-account replay on connection drops that provably happened
	// before the upstream could process the request: HTTP/2 REFUSED_STREAM, or a
	// reset/EOF on a reused idle connection before any request bytes reached the
	// wire. Fresh-dial / TLS handshake / proxy CONNECT errors (reused == false)
	// must bubble up untouched so proxy-group failover rotates immediately.
	if isReplayableConnectionReset(err, state.wroteAny, state.reused) {
		again := req.Clone(req.Context())
		if !bodyless {
			body, gerr := req.GetBody()
			if gerr != nil {
				return nil, err
			}
			again.Body = body
		}
		resp, _, retryErr := t.try(again)
		return resp, retryErr
	}

	return resp, err
}

type uploadTryState struct {
	wroteAny bool
	reused   bool
}

func isReplayableConnectionReset(err error, wroteAny, reused bool) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return false
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Op == "dial" {
		return false
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return false
	}
	lower := strings.ToLower(err.Error())
	for _, veto := range []string{
		"dial tcp",
		"proxyconnect",
		"tls:",
		"no such host",
		"connection refused",
		"no route to host",
		"network is unreachable",
		"i/o timeout",
	} {
		if strings.Contains(lower, veto) {
			return false
		}
	}
	// RFC 9113 §8.7: REFUSED_STREAM guarantees the server performed no processing.
	if strings.Contains(lower, "refused_stream") {
		return true
	}
	if wroteAny || !reused {
		return false
	}
	if errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, syscall.EPIPE) ||
		errors.Is(err, io.EOF) ||
		errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	for _, marker := range []string{
		"goaway",
		"connection reset by peer",
		"broken pipe",
		"unexpected eof",
		"http2: client connection lost",
		"http2: server sent goaway",
		"use of closed network connection",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func (t *uploadStallGuardTransport) try(req *http.Request) (*http.Response, uploadTryState, error) {
	if req.Body == nil || req.Body == http.NoBody {
		var wroteAny, reused atomic.Bool
		trace := &httptrace.ClientTrace{
			GotConn: func(info httptrace.GotConnInfo) {
				if info.Reused {
					reused.Store(true)
				}
			},
			WroteHeaders: func() { wroteAny.Store(true) },
			WroteRequest: func(httptrace.WroteRequestInfo) { wroteAny.Store(true) },
		}
		resp, err := t.base.RoundTrip(req.WithContext(httptrace.WithClientTrace(req.Context(), trace)))
		return resp, uploadTryState{wroteAny: wroteAny.Load(), reused: reused.Load()}, err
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
			if info.Reused {
				st.reused.Store(true)
			}
			st.setConn(info.Conn)
		},
		WroteHeaders: func() { st.wroteAny.Store(true) },
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			st.wroteAny.Store(true)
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
	state := uploadTryState{wroteAny: st.wroteAny.Load(), reused: st.reused.Load()}
	if err != nil {
		cause := context.Cause(ctx)
		cancel(nil)
		var stalled ErrUpstreamUploadStalled
		if errors.As(cause, &stalled) {
			<-dropped
			return nil, uploadTryState{}, stalled
		}
		return nil, state, err
	}
	if resp.Body == nil {
		cancel(nil)
		return resp, state, nil
	}
	resp.Body = &uploadStallCancelBody{
		ReadCloser: resp.Body,
		cancel:     func() { cancel(nil) },
	}
	return resp, state, nil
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

	// wroteAny is set once request headers or body bytes may have reached
	// the wire; after that a connection error is not provably pre-processing.
	wroteAny atomic.Bool
	reused   atomic.Bool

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
	if conn == nil {
		return
	}
	// Cancel only the stalled stream on a multiplexed connection.
	if secure, ok := conn.(interface{ ConnectionState() tls.ConnectionState }); ok && secure.ConnectionState().NegotiatedProtocol == "h2" {
		return
	}
	_ = conn.Close()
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
	if n > 0 && b.st != nil {
		b.st.wroteAny.Store(true)
	}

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
