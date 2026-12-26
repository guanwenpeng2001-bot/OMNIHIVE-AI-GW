package oauthsession

import (
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSessionStoreExpiryAndCleanup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const ttl = 30 * time.Minute
		store := New(ttl, func(created *time.Time) time.Time { return *created })
		defer store.Stop()
		now := time.Now()
		store.Set("first", &now)
		synctest.Wait()

		time.Sleep(ttl)
		synctest.Wait()
		got, ok := store.Get("first")
		require.True(t, ok)
		require.Same(t, &now, got)

		time.Sleep(time.Nanosecond)
		_, ok = store.Get("first")
		require.False(t, ok)
		require.Contains(t, store.sessions, "first")

		later := time.Now()
		store.Set("second", &later)
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		require.NotContains(t, store.sessions, "first")
		require.Contains(t, store.sessions, "second")
		store.Delete("second")
		_, ok = store.Get("second")
		require.False(t, ok)
	})
}

func TestSessionStoreConcurrentStop(t *testing.T) {
	store := New(time.Minute, func(created *time.Time) time.Time { return *created })
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(store.Stop)
	}
	wg.Wait()
	select {
	case <-store.stopCh:
	default:
		t.Fatal("session cleanup is still running")
	}
}
