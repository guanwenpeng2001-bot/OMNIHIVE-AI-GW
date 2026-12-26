//go:build unit

package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	process "github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/modules/runtime"
	"github.com/stretchr/testify/require"
)

func TestNonStreamDrainController(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, drain := WithNonStreamDrain(t.Context(), time.Minute)
		require.Same(t, drain, NonStreamDrainFromContext(ctx))
		require.Equal(t, time.Minute, drain.Timeout())
		var callbacks int
		increment := func() { callbacks++ }
		drain.Start(increment)
		require.False(t, drain.TimedOut())
		<-drain.Done()
		synctest.Wait()
		require.True(t, drain.TimedOut())
		require.Equal(t, 1, callbacks)
		drain.Start(increment)
		require.Equal(t, 2, callbacks, "late callback must run immediately after timeout")
		drain.Release()

		_, released := WithNonStreamDrain(t.Context(), time.Minute)
		released.Start(increment)
		released.Release()
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		require.Equal(t, 2, callbacks)
		require.False(t, released.TimedOut())
	})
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
	cancelParent()
	upstreamCtx, cancel := AttemptExecutionContext(ctx)
	defer cancel()
	select {
	case <-upstreamCtx.Done():
	case <-time.After(time.Second):
		t.Fatal("internal cancellation must abort upstream promptly")
	}
	require.False(t, drain.TimedOut())
}

func TestNonStreamDrainStopsAllAttemptsOnServerShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		admission := process.NewAdmission()
		parent, disconnect := context.WithCancel(t.Context())
		defer disconnect()
		handler := admission.Wrap(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
			ctx, drain := WithNonStreamDrain(req.Context(), time.Minute)
			defer drain.Release()
			before, release := AttemptExecutionContext(ctx)
			defer release()
			disconnect()
			<-ctx.Done()
			after, releaseAfter := AttemptExecutionContext(ctx)
			defer releaseAfter()
			synctest.Wait()
			require.NoError(t, before.Err())
			require.NoError(t, after.Err())

			admission.BeginDrain()
			synctest.Wait()
			require.ErrorIs(t, before.Err(), context.Canceled)
			require.ErrorIs(t, after.Err(), context.Canceled)
			require.False(t, drain.TimedOut())
		}))
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(parent, http.MethodPost, "/v1/responses", nil))
	})
}

func TestNonStreamDrainDoesNotRestartWindowForLateAttempt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parent, disconnect := context.WithCancel(t.Context())
		disconnect()
		handler := process.NewAdmission().Wrap(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
			ctx, drain := WithNonStreamDrain(req.Context(), time.Minute)
			defer drain.Release()
			drain.Start(nil)
			time.Sleep(50 * time.Second)
			attempt, release := AttemptExecutionContext(ctx)
			defer release()
			require.NoError(t, attempt.Err())
			time.Sleep(10 * time.Second)
			synctest.Wait()
			require.True(t, drain.TimedOut())
			require.ErrorIs(t, attempt.Err(), context.Canceled)
		}))
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(parent, http.MethodPost, "/v1/responses", nil))
	})
}
