//go:build unit

package service

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type heartbeatRecordingCache struct {
	ConcurrencyCache
	mu       sync.Mutex
	prefixes []string
}

func (c *heartbeatRecordingCache) RefreshInstanceHeartbeat(_ context.Context, prefix string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.prefixes = append(c.prefixes, prefix)
	return nil
}

func (c *heartbeatRecordingCache) snapshot() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.prefixes...)
}

type cleanupHeartbeatOrderCache struct {
	heartbeatRecordingCache
	cleanupPrefix string
}

func (c *cleanupHeartbeatOrderCache) CleanupStaleProcessSlots(_ context.Context, prefix string) error {
	c.cleanupPrefix = prefix
	return nil
}

func TestCleanupStaleProcessSlotsRefreshesHeartbeatBeforeCleanup(t *testing.T) {
	cache := &cleanupHeartbeatOrderCache{}
	svc := NewConcurrencyService(cache)

	require.NoError(t, svc.CleanupStaleProcessSlots(context.Background()))
	require.Equal(t, RequestIDPrefix(), cache.cleanupPrefix)
	require.Equal(t, []string{RequestIDPrefix()}, cache.snapshot())
}

func TestStartInstanceHeartbeatRefreshesPrefixAndStops(t *testing.T) {
	cache := &heartbeatRecordingCache{}
	svc := NewConcurrencyService(cache)

	svc.StartInstanceHeartbeat(10 * time.Millisecond)
	require.Eventually(t, func() bool {
		return len(cache.snapshot()) >= 2
	}, time.Second, 10*time.Millisecond)
	svc.StopInstanceHeartbeat()

	stopped := cache.snapshot()
	require.NotEmpty(t, stopped)
	for _, prefix := range stopped {
		require.Equal(t, RequestIDPrefix(), prefix)
	}

	time.Sleep(25 * time.Millisecond)
	require.Len(t, cache.snapshot(), len(stopped), "heartbeat loop must stop on shutdown")
}

func TestInstanceHeartbeatIgnoresUnsupportedCache(t *testing.T) {
	svc := NewConcurrencyService(&stubConcurrencyCacheForTest{})
	require.NoError(t, svc.RefreshInstanceHeartbeat(context.Background()))
	svc.StartInstanceHeartbeat(10 * time.Millisecond)
	svc.StopInstanceHeartbeat()
}
