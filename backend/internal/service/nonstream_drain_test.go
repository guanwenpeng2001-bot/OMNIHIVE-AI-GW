//go:build unit

package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	process "github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/modules/runtime"
	"github.com/stretchr/testify/require"
)

func TestNonStreamDrainController(t *testing.T) {
	ctx, drain := WithNonStreamDrain(context.Background(), 40*time.Millisecond)
	require.Same(t, drain, NonStreamDrainFromContext(ctx))
	require.Equal(t, 40*time.Millisecond, drain.Timeout())

	var callbacks int
	drain.Start(func() { callbacks++ })
	require.False(t, drain.TimedOut())
	select {
	case <-drain.Done():
	case <-time.After(time.Second):
		t.Fatal("drain timer did not fire")
	}
	require.True(t, drain.TimedOut())
	require.Equal(t, 1, callbacks)
	drain.Start(func() { callbacks++ })
	require.Equal(t, 2, callbacks, "late callback must run immediately after timeout")
	drain.Release()

	// Release before expiry cancels the timer and suppresses callbacks.
	_, released := WithNonStreamDrain(context.Background(), 25*time.Millisecond)
	ran := false
	released.Start(func() { ran = true })
	released.Release()
	time.Sleep(60 * time.Millisecond)
	require.False(t, ran)
	require.False(t, released.TimedOut())
}

func TestAttemptExecutionContext_NonStreamDrainSurvivesClientDisconnect(t *testing.T) {
	admission := process.NewAdmission()
	handlerCtxCh := make(chan context.Context, 1)
	h := admission.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handlerCtxCh <- r.Context()
		<-r.Context().Done()
	}))
	reqCtx, cancelReq := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil).WithContext(reqCtx)
	served := make(chan struct{})
	go func() {
		defer close(served)
		h.ServeHTTP(httptest.NewRecorder(), req)
	}()

	handlerCtx := <-handlerCtxCh
	drainCtx, drain := WithNonStreamDrain(handlerCtx, 60*time.Millisecond)
	defer drain.Release()
	cancelReq()
	select {
	case <-handlerCtx.Done():
	case <-time.After(time.Second):
		t.Fatal("client disconnect did not cancel the handler context")
	}
	require.True(t, process.ClientDisconnected(handlerCtx))

	upstreamCtx, release := AttemptExecutionContext(drainCtx)
	defer release()
	require.NoError(t, upstreamCtx.Err(), "client disconnect must not abort non-stream upstream immediately")
	time.Sleep(15 * time.Millisecond)
	require.NoError(t, upstreamCtx.Err())
	select {
	case <-upstreamCtx.Done():
	case <-time.After(time.Second):
		t.Fatal("bounded drain context did not cancel")
	}
	<-served
}

func TestAttemptExecutionContext_InternalCancelStaysPrompt(t *testing.T) {
	parent, cancelParent := context.WithCancel(context.Background())
	ctx, drain := WithNonStreamDrain(parent, time.Minute)
	defer drain.Release()
	var upstreamCtx context.Context
	h := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	_ = h
	// Simulate an internal/restore-fence cancellation without a client disconnect signal.
	cancelParent()
	var cancel context.CancelFunc
	upstreamCtx, cancel = AttemptExecutionContext(ctx)
	defer cancel()
	select {
	case <-upstreamCtx.Done():
	case <-time.After(time.Second):
		t.Fatal("internal cancellation must abort upstream promptly")
	}
	require.False(t, drain.TimedOut())
}
