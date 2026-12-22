//go:build unit

package runtime

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/httputil"
	"github.com/stretchr/testify/require"
)

func TestIsDraining(t *testing.T) {
	require.False(t, IsDraining(nil))
	require.False(t, IsDraining(context.Background()))

	clientCtx, clientCancel := context.WithCancel(context.Background())
	clientCancel()
	require.False(t, IsDraining(clientCtx))

	drainCtx, drainCancel := context.WithCancelCause(context.Background())
	drainCancel(ErrDraining)
	require.True(t, IsDraining(drainCtx))

	// Child contexts derived from a drain-canceled context must preserve the cause.
	childCtx, childCancel := context.WithTimeout(drainCtx, time.Minute)
	defer childCancel()
	require.True(t, IsDraining(childCtx))
}

func TestAdmissionWrap_DrainingReturnsProtocolJSON503AndAllowsProbes(t *testing.T) {
	admission := NewAdmission()
	admission.BeginDrain()

	probeCalls := 0
	h := admission.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		probeCalls++
		w.WriteHeader(http.StatusOK)
	}))

	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/health"},
		{http.MethodHead, "/ready"},
		{http.MethodGet, "/ready/"},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, nil)
		h.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code, "%s %s must bypass drain rejection", tc.method, tc.path)
	}
	require.Equal(t, 3, probeCalls)

	for _, tc := range []struct {
		name     string
		method   string
		path     string
		wantText string
	}{
		{"openai_responses", http.MethodPost, "/v1/responses", `"server_draining"`},
		{"anthropic_messages", http.MethodPost, "/v1/messages", `"Server is shutting down, please retry"`},
		{"gemini_v1beta", http.MethodPost, "/v1beta/models/gemini-2.5-flash:generateContent", `"UNAVAILABLE"`},
		{"post_ready_not_probe", http.MethodPost, "/ready", `"server_draining"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(tc.method, tc.path, nil)
			h.ServeHTTP(rec, req)

			require.Equal(t, http.StatusServiceUnavailable, rec.Code)
			require.Equal(t, "3", rec.Header().Get("Retry-After"))
			require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
			require.Equal(t, "close", rec.Header().Get("Connection"))
			require.Contains(t, rec.Header().Get("Content-Type"), "application/json")
			require.True(t, json.Valid(rec.Body.Bytes()), "body must be valid JSON: %s", rec.Body.String())
			require.Contains(t, rec.Body.String(), tc.wantText)
		})
	}
}

func TestAdmissionWrap_InFlightCancelDistinguishesDrainFromClientDisconnect(t *testing.T) {
	t.Run("server_drain_sets_ErrDraining_cause", func(t *testing.T) {
		admission := NewAdmission()
		started := make(chan struct{})
		observed := make(chan bool, 1)

		h := admission.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(started)
			<-r.Context().Done()
			observed <- IsDraining(r.Context())
		}))

		done := make(chan struct{})
		go func() {
			defer close(done)
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/v1/responses", nil))
		}()

		<-started
		admission.BeginDrain()
		<-done
		require.True(t, <-observed)
	})

	t.Run("client_disconnect_does_not_set_ErrDraining", func(t *testing.T) {
		admission := NewAdmission()
		started := make(chan struct{})
		observed := make(chan bool, 1)

		h := admission.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(started)
			<-r.Context().Done()
			observed <- IsDraining(r.Context())
		}))

		clientCtx, clientCancel := context.WithCancel(context.Background())
		req := httptest.NewRequest(http.MethodPost, "/v1/responses", nil).WithContext(clientCtx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			h.ServeHTTP(httptest.NewRecorder(), req)
		}()

		<-started
		clientCancel()
		<-done
		require.False(t, <-observed)
	})
}

func TestAdmissionWrap_BodyMemoryBudgetOverloadAndRelease(t *testing.T) {
	admission := NewAdmission()
	admission.BodyMemory = httputil.NewBodyMemoryBudget(10)
	var usedDuringHandler int64
	var readErr error
	h := admission.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, readErr = httputil.ReadRequestBodyWithPrealloc(r)
		usedDuringHandler = admission.BodyMemory.Used()
		if readErr != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))

	tooLarge := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(strings.Repeat("x", 11)))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, tooLarge)
	require.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)
	require.Contains(t, rec.Body.String(), "request_too_large")
	require.Zero(t, admission.BodyMemory.Used())

	allowed := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(strings.Repeat("x", 8)))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, allowed)
	require.NoError(t, readErr)
	require.Equal(t, http.StatusOK, rec.Code)
	require.EqualValues(t, 8, usedDuringHandler)
	require.Zero(t, admission.BodyMemory.Used(), "reservation must release when the handler returns")

	// Aggregate contention: a held reservation leaves too little for the body.
	releaseHeld, ok := admission.BodyMemory.TryReserve(6)
	require.True(t, ok)
	defer releaseHeld()
	contended := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(strings.Repeat("x", 8)))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, contended)
	require.ErrorIs(t, readErr, httputil.ErrBodyMemoryBudgetExceeded)
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	require.EqualValues(t, 6, admission.BodyMemory.Used())
}
