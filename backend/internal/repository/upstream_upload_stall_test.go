//go:build unit

package repository

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type uploadStallRoundTripFunc func(*http.Request) (*http.Response, error)

func (f uploadStallRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestUploadStallGuardCancelsDropsConnAndRetriesOnce(t *testing.T) {
	var attempts atomic.Int32
	var connClosed atomic.Bool
	c1, c2 := net.Pipe()
	defer func() { _ = c2.Close() }()

	base := uploadStallRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		n := attempts.Add(1)
		if n == 1 {
			if trace := httptrace.ContextClientTrace(req.Context()); trace != nil && trace.GotConn != nil {
				trace.GotConn(httptrace.GotConnInfo{Conn: &closeTrackConn{Conn: c1, closed: &connClosed}})
			}
			buf := make([]byte, 8)
			_, err := req.Body.Read(buf)
			require.NoError(t, err)
			// Simulate a stalled write after reading the first chunk.
			<-req.Context().Done()
			return nil, context.Cause(req.Context())
		}
		payload, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		require.Equal(t, "hello stalled upload", string(payload))
		if trace := httptrace.ContextClientTrace(req.Context()); trace != nil && trace.WroteRequest != nil {
			trace.WroteRequest(httptrace.WroteRequestInfo{})
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("ok")),
		}, nil
	})

	tr := &uploadStallGuardTransport{
		base:       base,
		stallAfter: 40 * time.Millisecond,
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, "https://example.test/v1/messages", bytes.NewReader([]byte("hello stalled upload")))
	require.NoError(t, err)

	resp, err := tr.RoundTrip(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, "ok", string(body))
	require.Equal(t, int32(2), attempts.Load())
	require.True(t, connClosed.Load(), "stalled connection must be dropped before retry")
}

type sharedUploadConn struct{ *closeTrackConn }

func (c sharedUploadConn) ConnectionState() tls.ConnectionState {
	return tls.ConnectionState{NegotiatedProtocol: "h2"}
}

func TestUploadStallGuardPreservesSharedHTTP2Connection(t *testing.T) {
	client, peer := net.Pipe()
	defer func() { _ = client.Close() }()
	defer func() { _ = peer.Close() }()
	var closed atomic.Bool
	conn := sharedUploadConn{&closeTrackConn{Conn: client, closed: &closed}}
	base := uploadStallRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		defer func() { _ = req.Body.Close() }()
		trace := httptrace.ContextClientTrace(req.Context())
		trace.GotConn(httptrace.GotConnInfo{Conn: conn, Reused: true})
		_, err := req.Body.Read(make([]byte, 4))
		require.NoError(t, err)
		<-req.Context().Done()
		return nil, context.Cause(req.Context())
	})
	tr := &uploadStallGuardTransport{base: base, stallAfter: 30 * time.Millisecond}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "https://example.test", io.NopCloser(strings.NewReader("upload")))
	require.NoError(t, err)
	_, err = tr.RoundTrip(req)
	var stalled ErrUpstreamUploadStalled
	require.ErrorAs(t, err, &stalled)
	require.False(t, closed.Load(), "other streams still share this connection")
}

func TestUploadStallGuardReturnsTypedErrorWhenNotReplayable(t *testing.T) {
	base := uploadStallRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		buf := make([]byte, 4)
		_, _ = req.Body.Read(buf)
		<-req.Context().Done()
		return nil, req.Context().Err()
	})
	tr := &uploadStallGuardTransport{
		base:       base,
		stallAfter: 30 * time.Millisecond,
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, "https://example.test/v1/messages", io.NopCloser(strings.NewReader("stream-only")))
	require.NoError(t, err)
	req.GetBody = nil

	_, err = tr.RoundTrip(req)
	var stalled ErrUpstreamUploadStalled
	require.ErrorAs(t, err, &stalled)
	require.True(t, stalled.Timeout())
}

func TestUploadStallGuardDoesNotTimeoutSlowResponseStream(t *testing.T) {
	base := uploadStallRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		_, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		if trace := httptrace.ContextClientTrace(req.Context()); trace != nil && trace.WroteRequest != nil {
			trace.WroteRequest(httptrace.WroteRequestInfo{})
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("stream-body")),
		}, nil
	})
	tr := &uploadStallGuardTransport{
		base:       base,
		stallAfter: 30 * time.Millisecond,
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, "https://example.test/v1/messages", bytes.NewReader([]byte("payload")))
	require.NoError(t, err)

	resp, err := tr.RoundTrip(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	time.Sleep(60 * time.Millisecond)
	data, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, "stream-body", string(data))
	require.NoError(t, req.Context().Err())
}

type closeTrackConn struct {
	net.Conn
	closed *atomic.Bool
}

func (c *closeTrackConn) Close() error {
	c.closed.Store(true)
	return c.Conn.Close()
}

func TestUploadStallGuardReplaysEstablishedConnectionResetOnce(t *testing.T) {
	t.Run("replays once on pre-write ECONNRESET on reused connection and succeeds", func(t *testing.T) {
		var attempts atomic.Int32
		base := uploadStallRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			n := attempts.Add(1)
			if n == 1 {
				if trace := httptrace.ContextClientTrace(req.Context()); trace != nil && trace.GotConn != nil {
					trace.GotConn(httptrace.GotConnInfo{Reused: true})
				}
				return nil, syscall.ECONNRESET
			}
			body, err := io.ReadAll(req.Body)
			require.NoError(t, err)
			require.Equal(t, "payload", string(body))
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("ok"))}, nil
		})
		tr := &uploadStallGuardTransport{base: base, stallAfter: time.Second}
		req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, "https://example.test/v1/responses", bytes.NewReader([]byte("payload")))
		require.NoError(t, err)
		resp, err := tr.RoundTrip(req)
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()
		require.EqualValues(t, 2, attempts.Load())
	})

	t.Run("does not replay EOF on fresh connection or TLS handshake drop", func(t *testing.T) {
		var attempts atomic.Int32
		base := uploadStallRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			attempts.Add(1)
			return nil, io.EOF
		})
		tr := &uploadStallGuardTransport{base: base, stallAfter: time.Second}
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://example.test/v1/models", nil)
		require.NoError(t, err)
		_, err = tr.RoundTrip(req)
		require.ErrorIs(t, err, io.EOF)
		require.EqualValues(t, 1, attempts.Load())
	})

	t.Run("replays once on HTTP/2 REFUSED_STREAM even after WroteRequest", func(t *testing.T) {
		var attempts atomic.Int32
		base := uploadStallRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			n := attempts.Add(1)
			if trace := httptrace.ContextClientTrace(req.Context()); trace != nil && trace.WroteRequest != nil {
				trace.WroteRequest(httptrace.WroteRequestInfo{})
			}
			if n == 1 {
				return nil, errors.New("stream error: stream ID 7; REFUSED_STREAM")
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("ok"))}, nil
		})
		tr := &uploadStallGuardTransport{base: base, stallAfter: time.Second}
		req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, "https://example.test/v1/responses", bytes.NewReader([]byte("payload")))
		require.NoError(t, err)
		resp, err := tr.RoundTrip(req)
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()
		require.EqualValues(t, 2, attempts.Load())
	})

	t.Run("does not replay resets once request bytes may have reached the wire", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			write func(req *http.Request)
		}{
			{"headers written", func(req *http.Request) {
				if trace := httptrace.ContextClientTrace(req.Context()); trace != nil && trace.WroteHeaders != nil {
					trace.WroteHeaders()
				}
			}},
			{"failed write request", func(req *http.Request) {
				if trace := httptrace.ContextClientTrace(req.Context()); trace != nil && trace.WroteRequest != nil {
					trace.WroteRequest(httptrace.WroteRequestInfo{Err: syscall.ECONNRESET})
				}
			}},
			{"partial body read", func(req *http.Request) {
				buf := make([]byte, 3)
				_, _ = req.Body.Read(buf)
			}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var attempts atomic.Int32
				base := uploadStallRoundTripFunc(func(req *http.Request) (*http.Response, error) {
					attempts.Add(1)
					if trace := httptrace.ContextClientTrace(req.Context()); trace != nil && trace.GotConn != nil {
						trace.GotConn(httptrace.GotConnInfo{Reused: true})
					}
					tc.write(req)
					return nil, syscall.ECONNRESET
				})
				tr := &uploadStallGuardTransport{base: base, stallAfter: time.Second}
				req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, "https://example.test/v1/responses", bytes.NewReader([]byte("payload")))
				require.NoError(t, err)
				_, err = tr.RoundTrip(req)
				require.Error(t, err)
				require.EqualValues(t, 1, attempts.Load(), "a reset after bytes were written must not be replayed")
			})
		}
	})

	t.Run("does not replay dial, proxyconnect, or post-write EOF errors", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			wroteAny bool
			err      error
		}{
			{"dial op error", false, &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}},
			{"proxyconnect error", false, errors.New("proxyconnect tcp: EOF")},
			{"post-write unexpected EOF", true, io.ErrUnexpectedEOF},
			{"context deadline", false, context.DeadlineExceeded},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var attempts atomic.Int32
				base := uploadStallRoundTripFunc(func(req *http.Request) (*http.Response, error) {
					attempts.Add(1)
					if tc.wroteAny {
						if trace := httptrace.ContextClientTrace(req.Context()); trace != nil && trace.WroteRequest != nil {
							trace.WroteRequest(httptrace.WroteRequestInfo{})
						}
					}
					return nil, tc.err
				})
				tr := &uploadStallGuardTransport{base: base, stallAfter: time.Second}
				req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, "https://example.test/v1/responses", bytes.NewReader([]byte("payload")))
				require.NoError(t, err)
				_, err = tr.RoundTrip(req)
				require.Error(t, err)
				require.EqualValues(t, 1, attempts.Load())
			})
		}
	})

	t.Run("second consecutive reset falls through after 1 replay", func(t *testing.T) {
		var attempts atomic.Int32
		base := uploadStallRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			attempts.Add(1)
			if trace := httptrace.ContextClientTrace(req.Context()); trace != nil && trace.GotConn != nil {
				trace.GotConn(httptrace.GotConnInfo{Reused: true})
			}
			return nil, errors.New("http2: server sent GOAWAY and closed the connection")
		})
		tr := &uploadStallGuardTransport{base: base, stallAfter: time.Second}
		req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, "https://example.test/v1/responses", bytes.NewReader([]byte("payload")))
		require.NoError(t, err)
		_, err = tr.RoundTrip(req)
		require.Error(t, err)
		require.EqualValues(t, 2, attempts.Load())
	})
}

func TestUploadStallGuardReplaysBodylessRefusedStream(t *testing.T) {
	var attempts atomic.Int32
	base := uploadStallRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if attempts.Add(1) == 1 {
			return nil, errors.New("stream error: stream ID 3; REFUSED_STREAM")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("ok"))}, nil
	})
	tr := &uploadStallGuardTransport{base: base, stallAfter: time.Second}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://example.test/v1/models", nil)
	require.NoError(t, err)
	resp, err := tr.RoundTrip(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	require.EqualValues(t, 2, attempts.Load())
}
