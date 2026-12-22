//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	process "github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/modules/runtime"
	"github.com/stretchr/testify/require"
)

type nonStreamDrainTestKey struct{}

func TestWithNonStreamClientDisconnectDrain(t *testing.T) {
	t.Run("client_cancel_starts_bounded_drain", func(t *testing.T) {
		parent, cancelParent := context.WithCancel(context.WithValue(context.Background(), nonStreamDrainTestKey{}, "kept"))
		ctx, release := WithNonStreamClientDisconnectDrain(parent, 40*time.Millisecond)
		defer release()

		cancelParent()
		require.NoError(t, ctx.Err(), "client cancel must not abort the upstream drain immediately")
		require.Equal(t, "kept", ctx.Value(nonStreamDrainTestKey{}))

		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
			t.Fatal("bounded drain timeout did not fire")
		}
		require.True(t, IsNonStreamClientDisconnectDrainTimeout(ctx))
	})

	t.Run("server_drain_propagates_promptly", func(t *testing.T) {
		parent, cancelParent := context.WithCancelCause(context.Background())
		ctx, release := WithNonStreamClientDisconnectDrain(parent, time.Minute)
		defer release()

		cancelParent(process.ErrDraining)
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
			t.Fatal("server drain did not propagate")
		}
		require.True(t, process.IsDraining(ctx))
	})

	t.Run("parent_deadline_propagates", func(t *testing.T) {
		parent, cancelParent := context.WithTimeout(context.Background(), 25*time.Millisecond)
		defer cancelParent()
		ctx, release := WithNonStreamClientDisconnectDrain(parent, time.Minute)
		defer release()

		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
			t.Fatal("parent deadline did not propagate")
		}
		require.ErrorIs(t, ctx.Err(), context.DeadlineExceeded)
	})

	t.Run("release_stops_pending_drain_timer", func(t *testing.T) {
		parent, cancelParent := context.WithCancel(context.Background())
		ctx, release := WithNonStreamClientDisconnectDrain(parent, 25*time.Millisecond)
		cancelParent()
		release()
		time.Sleep(60 * time.Millisecond)
		require.False(t, IsNonStreamClientDisconnectDrainTimeout(ctx))
	})
}
