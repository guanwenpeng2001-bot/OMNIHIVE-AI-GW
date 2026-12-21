//go:build unit

package repository

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync/atomic"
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
			// Simulate HTTP/2 flow-control window staying closed after reading a chunk.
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
