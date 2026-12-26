//go:build unit

package repository

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func newMiniredisConcurrencyCacheForTest(t *testing.T) (*miniredis.Miniredis, *concurrencyCache) {
	t.Helper()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	cache := NewConcurrencyCache(client, 15, 900).(*concurrencyCache)
	return server, cache
}

func TestCleanupStaleProcessSlotsPreservesLivePeerSlotsAndWaitKeys(t *testing.T) {
	_, cache := newMiniredisConcurrencyCacheForTest(t)
	ctx := context.Background()
	require.NoError(t, cache.rdb.Set(ctx, legacyWaitSweepMarkerKey, "1", 0).Err())

	accountID := int64(701)
	slotKey := accountSlotKey(accountID)
	waitKey := accountWaitKey(accountID)
	now, err := cache.redisUnixSeconds(ctx)
	require.NoError(t, err)

	require.NoError(t, cache.rdb.ZAdd(ctx, slotKey,
		redis.Z{Score: float64(now), Member: "liveproc-1"},
		redis.Z{Score: float64(now), Member: "deadproc-2"},
	).Err())
	require.NoError(t, cache.rdb.Set(ctx, instanceHeartbeatKey("liveproc"), "1", time.Duration(instanceHeartbeatTTLSeconds)*time.Second).Err())
	require.NoError(t, cache.rdb.Set(ctx, waitKey, 2, time.Minute).Err())
	require.NoError(t, cache.rdb.ZAdd(ctx, accountActiveIndexKey, redis.Z{
		Score:  float64(now + 60),
		Member: strconv.FormatInt(accountID, 10),
	}).Err())

	require.NoError(t, cache.CleanupStaleProcessSlots(ctx, "mineproc"))

	members, err := cache.rdb.ZRange(ctx, slotKey, 0, -1).Result()
	require.NoError(t, err)
	require.Equal(t, []string{"liveproc-1"}, members)

	waitVal, err := cache.rdb.Get(ctx, waitKey).Int()
	require.NoError(t, err)
	require.Equal(t, 2, waitVal)

	ttl, err := cache.rdb.TTL(ctx, instanceHeartbeatKey("mineproc")).Result()
	require.NoError(t, err)
	require.Greater(t, ttl, time.Duration(0))
}

func TestCleanupStaleProcessSlotsPreservesWaitersWithoutLiveSlots(t *testing.T) {
	_, cache := newMiniredisConcurrencyCacheForTest(t)
	ctx := context.Background()
	require.NoError(t, cache.rdb.Set(ctx, legacyWaitSweepMarkerKey, "1", 0).Err())

	userID := int64(702)
	slotKey := userSlotKey(userID)
	waitKey := waitQueueKey(userID)
	now, err := cache.redisUnixSeconds(ctx)
	require.NoError(t, err)

	require.NoError(t, cache.rdb.ZAdd(ctx, slotKey,
		redis.Z{Score: float64(now), Member: "deadproc-3"},
		redis.Z{Score: float64(now), Member: "deadproc-4"},
	).Err())
	require.NoError(t, cache.rdb.Set(ctx, waitKey, 4, time.Minute).Err())
	require.NoError(t, cache.rdb.ZAdd(ctx, userActiveIndexKey, redis.Z{
		Score:  float64(now + 60),
		Member: strconv.FormatInt(userID, 10),
	}).Err())

	require.NoError(t, cache.CleanupStaleProcessSlots(ctx, "mineproc"))

	slotExists, err := cache.rdb.Exists(ctx, slotKey).Result()
	require.NoError(t, err)
	require.EqualValues(t, 0, slotExists)

	waitVal, err := cache.rdb.Get(ctx, waitKey).Int()
	require.NoError(t, err)
	require.EqualValues(t, 4, waitVal)

	_, err = cache.rdb.ZScore(ctx, userActiveIndexKey, strconv.FormatInt(userID, 10)).Result()
	require.NoError(t, err)
}

func TestCleanupStaleProcessSlotsPreservesUnreadableWaitKey(t *testing.T) {
	_, cache := newMiniredisConcurrencyCacheForTest(t)
	ctx := context.Background()
	require.NoError(t, cache.rdb.Set(ctx, legacyWaitSweepMarkerKey, "1", 0).Err())
	key := accountWaitKey(706)
	require.NoError(t, cache.rdb.HSet(ctx, key, "value", 3).Err())
	require.NoError(t, cache.rdb.ZAdd(ctx, accountActiveIndexKey, redis.Z{Member: "706", Score: 1}).Err())

	require.Error(t, cache.CleanupStaleProcessSlots(ctx, "mineproc"))
	value, err := cache.rdb.HGet(ctx, key, "value").Int()
	require.NoError(t, err)
	require.Equal(t, 3, value)
	require.NoError(t, cache.rdb.ZScore(ctx, accountActiveIndexKey, "706").Err())
}

func TestCleanupStaleProcessSlotsDeletesWaitKeyWhenNoWaitersRemain(t *testing.T) {
	_, cache := newMiniredisConcurrencyCacheForTest(t)
	ctx := context.Background()
	require.NoError(t, cache.rdb.Set(ctx, legacyWaitSweepMarkerKey, "1", 0).Err())

	userID := int64(703)
	slotKey := userSlotKey(userID)
	waitKey := waitQueueKey(userID)
	now, err := cache.redisUnixSeconds(ctx)
	require.NoError(t, err)

	require.NoError(t, cache.rdb.ZAdd(ctx, slotKey,
		redis.Z{Score: float64(now), Member: "deadproc-5"},
	).Err())
	require.NoError(t, cache.rdb.Set(ctx, waitKey, 0, time.Minute).Err())
	require.NoError(t, cache.rdb.ZAdd(ctx, userActiveIndexKey, redis.Z{
		Score:  float64(now + 60),
		Member: strconv.FormatInt(userID, 10),
	}).Err())

	require.NoError(t, cache.CleanupStaleProcessSlots(ctx, "mineproc"))

	exists, err := cache.rdb.Exists(ctx, slotKey, waitKey).Result()
	require.NoError(t, err)
	require.EqualValues(t, 0, exists)

	_, err = cache.rdb.ZScore(ctx, userActiveIndexKey, strconv.FormatInt(userID, 10)).Result()
	require.ErrorIs(t, err, redis.Nil)
}

func TestCleanupStaleProcessSlotsPrunesPrefixAfterHeartbeatExpires(t *testing.T) {
	server, cache := newMiniredisConcurrencyCacheForTest(t)
	ctx := context.Background()
	require.NoError(t, cache.rdb.Set(ctx, legacyWaitSweepMarkerKey, "1", 0).Err())

	accountID := int64(703)
	slotKey := accountSlotKey(accountID)
	waitKey := accountWaitKey(accountID)
	now, err := cache.redisUnixSeconds(ctx)
	require.NoError(t, err)

	require.NoError(t, cache.rdb.ZAdd(ctx, slotKey, redis.Z{Score: float64(now), Member: "expiredproc-1"}).Err())
	require.NoError(t, cache.rdb.Set(ctx, instanceHeartbeatKey("expiredproc"), "1", time.Duration(instanceHeartbeatTTLSeconds)*time.Second).Err())
	require.NoError(t, cache.rdb.Set(ctx, waitKey, 6, time.Minute).Err())
	require.NoError(t, cache.rdb.ZAdd(ctx, accountActiveIndexKey, redis.Z{
		Score:  float64(now + 60),
		Member: strconv.FormatInt(accountID, 10),
	}).Err())

	server.FastForward(time.Duration(instanceHeartbeatTTLSeconds+1) * time.Second)
	require.NoError(t, cache.CleanupStaleProcessSlots(ctx, "mineproc"))

	// Expired prefix's slot member is pruned.
	slotExists, err := cache.rdb.Exists(ctx, slotKey).Result()
	require.NoError(t, err)
	require.EqualValues(t, 0, slotExists)

	// Waiters remain (count 6), so the shared per-account wait key survives a
	// live peer's queue accounting; its own TTL/traffic refresh expires it.
	waitVal, err := cache.rdb.Get(ctx, waitKey).Int()
	require.NoError(t, err)
	require.EqualValues(t, 6, waitVal)
}

func TestCleanupStaleProcessSlotsSkipsLegacyWaitSweepWhilePeerHeartbeatLive(t *testing.T) {
	_, cache := newMiniredisConcurrencyCacheForTest(t)
	ctx := context.Background()

	userWaitKey := waitQueueKey(704)
	require.NoError(t, cache.rdb.Set(ctx, userWaitKey, 3, time.Minute).Err())
	require.NoError(t, cache.rdb.Set(ctx, instanceHeartbeatKey("livepeer"), "1", time.Duration(instanceHeartbeatTTLSeconds)*time.Second).Err())

	require.NoError(t, cache.CleanupStaleProcessSlots(ctx, "mineproc"))

	val, err := cache.rdb.Get(ctx, userWaitKey).Int()
	require.NoError(t, err)
	require.Equal(t, 3, val)

	exists, err := cache.rdb.Exists(ctx, legacyWaitSweepMarkerKey).Result()
	require.NoError(t, err)
	require.EqualValues(t, 0, exists, "sweep marker must stay unset while a peer is live")
}

func TestCleanupStaleProcessSlotsMatchesExactPrefixDespiteSharedPrefix(t *testing.T) {
	_, cache := newMiniredisConcurrencyCacheForTest(t)
	ctx := context.Background()
	require.NoError(t, cache.rdb.Set(ctx, legacyWaitSweepMarkerKey, "1", 0).Err())

	accountID := int64(705)
	slotKey := accountSlotKey(accountID)
	now, err := cache.redisUnixSeconds(ctx)
	require.NoError(t, err)

	require.NoError(t, cache.rdb.ZAdd(ctx, slotKey,
		redis.Z{Score: float64(now), Member: "r1-1"},
		redis.Z{Score: float64(now), Member: "r12-1"},
	).Err())
	require.NoError(t, cache.rdb.ZAdd(ctx, accountActiveIndexKey, redis.Z{
		Score:  float64(now + 60),
		Member: strconv.FormatInt(accountID, 10),
	}).Err())

	require.NoError(t, cache.CleanupStaleProcessSlots(ctx, "r1"))

	members, err := cache.rdb.ZRange(ctx, slotKey, 0, -1).Result()
	require.NoError(t, err)
	require.Equal(t, []string{"r1-1"}, members, "r12-1 must not be protected by r1 heartbeat")
}
