//go:build unit

package service

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type v2CASStubGatewayCache struct {
	GatewayCache
	mu          sync.Mutex
	values      map[string]string
	ttls        map[string]time.Duration
	setCalls    int
	deleteCalls int
	nonceSeq    int
}

func newV2CASStubGatewayCache() *v2CASStubGatewayCache {
	return &v2CASStubGatewayCache{
		values: make(map[string]string),
		ttls:   make(map[string]time.Duration),
	}
}

func (c *v2CASStubGatewayCache) key(groupID int64, sessionHash string) string {
	return fmt.Sprintf("%d:%s", groupID, sessionHash)
}

func (c *v2CASStubGatewayCache) GetSessionAccountID(ctx context.Context, groupID int64, sessionHash string) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	k := c.key(groupID, sessionHash)
	raw, ok := c.values[k]
	if IsV2AffinityKey(sessionHash) {
		if state := AffinityBindingStateFromContext(ctx); state != nil {
			if ok {
				state.Versions.LoadOrStore(k, raw)
			} else {
				state.Versions.LoadOrStore(k, "")
			}
		}
	}
	if !ok {
		return 0, ErrStickySessionNotFound
	}
	var id int64
	if IsV2AffinityKey(sessionHash) {
		var seq int
		if _, err := fmt.Sscanf(raw, "v2:%d:%d", &id, &seq); err != nil {
			return 0, err
		}
		return id, nil
	}
	if _, err := fmt.Sscanf(raw, "%d", &id); err != nil {
		return 0, err
	}
	return id, nil
}

func (c *v2CASStubGatewayCache) SetSessionAccountID(ctx context.Context, groupID int64, sessionHash string, accountID int64, ttl time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	k := c.key(groupID, sessionHash)
	if IsV2AffinityKey(sessionHash) {
		if !AffinityAdmitted(ctx) {
			return nil
		}
		state := AffinityBindingStateFromContext(ctx)
		if state == nil || accountID <= 0 || ttl < time.Millisecond {
			return nil
		}
		expectedVal, _ := state.Versions.LoadOrStore(k, "")
		old := expectedVal.(string)
		if old != "" && !hasV2AccountPrefix(old, accountID) {
			return nil
		}
		current := c.values[k]
		if current != old {
			return nil
		}
		c.nonceSeq++
		next := fmt.Sprintf("v2:%d:%d", accountID, c.nonceSeq)
		c.values[k] = next
		c.ttls[k] = ttl
		c.setCalls++
		state.Versions.CompareAndSwap(k, old, next)
		return nil
	}
	c.values[k] = fmt.Sprintf("%d", accountID)
	c.ttls[k] = ttl
	c.setCalls++
	return nil
}

func hasV2AccountPrefix(raw string, accountID int64) bool {
	prefix := fmt.Sprintf("v2:%d:", accountID)
	return len(raw) >= len(prefix) && raw[:len(prefix)] == prefix
}

func (c *v2CASStubGatewayCache) RefreshSessionTTL(_ context.Context, groupID int64, sessionHash string, ttl time.Duration) error {
	if IsV2AffinityKey(sessionHash) {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ttls[c.key(groupID, sessionHash)] = ttl
	return nil
}

func (c *v2CASStubGatewayCache) DeleteSessionAccountID(ctx context.Context, groupID int64, sessionHash string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	k := c.key(groupID, sessionHash)
	if IsV2AffinityKey(sessionHash) {
		state := AffinityBindingStateFromContext(ctx)
		if state == nil {
			return nil
		}
		expectedVal, ok := state.Versions.Load(k)
		if !ok || expectedVal == "" {
			return nil
		}
		expected := expectedVal.(string)
		if c.values[k] == expected {
			delete(c.values, k)
			delete(c.ttls, k)
			c.deleteCalls++
			state.Versions.CompareAndSwap(k, expected, "")
		}
		return nil
	}
	delete(c.values, k)
	delete(c.ttls, k)
	c.deleteCalls++
	return nil
}

type stickyAccountRepoStub struct {
	AccountRepository
	accounts map[int64]*Account
}

func (r *stickyAccountRepoStub) GetByID(_ context.Context, id int64) (*Account, error) {
	if acc, ok := r.accounts[id]; ok {
		copied := *acc
		return &copied, nil
	}
	return nil, ErrAccountNotFound
}

func TestV2StickySessionBindsOnNormalSelectionAndRollsTTL(t *testing.T) {
	cache := newV2CASStubGatewayCache()
	gw := &GatewayService{cache: cache}
	oai := &OpenAIGatewayService{cache: cache}
	groupID := int64(2)

	t.Run("GatewayService defers bind until admission and rolls TTL on hit", func(t *testing.T) {
		const hash = "v2:binding:sha256:gw-normal-path"
		plan := NewGatewayRequestPlan(GatewayRequestSpec{})
		ctx := WithStickySessionTTL(WithGatewayRequestPlan(WithAffinityBindingState(context.Background()), plan), 3*time.Minute)

		require.NoError(t, gw.BindStickySession(ctx, &groupID, hash, 19))
		_, err := cache.GetSessionAccountID(WithAffinityBindingState(context.Background()), groupID, hash)
		require.ErrorIs(t, err, ErrStickySessionNotFound, "must not write before admission")

		require.NoError(t, admitGatewayRequestBinding(ctx, 19))
		got, err := cache.GetSessionAccountID(WithAffinityBindingState(context.Background()), groupID, hash)
		require.NoError(t, err)
		require.Equal(t, int64(19), got)
		require.Equal(t, 3*time.Minute, cache.ttls[cache.key(groupID, hash)])

		// Turn 2: Layer 1 hit rolls TTL via CAS on admission.
		turn2Plan := NewGatewayRequestPlan(GatewayRequestSpec{})
		turn2Ctx := WithStickySessionTTL(WithGatewayRequestPlan(WithAffinityBindingState(context.Background()), turn2Plan), 7*time.Minute)
		got2, err := gw.GetCachedSessionAccountID(turn2Ctx, &groupID, hash)
		require.NoError(t, err)
		require.Equal(t, int64(19), got2)
		gw.refreshGatewayStickySessionTTL(turn2Ctx, &groupID, hash, 19)
		require.NoError(t, admitGatewayRequestBinding(turn2Ctx, 19))
		require.Equal(t, 7*time.Minute, cache.ttls[cache.key(groupID, hash)])
	})

	t.Run("OpenAIGatewayService defers bind, keeps target TTL, and rolls TTL on hit", func(t *testing.T) {
		const hash = "v2:binding:sha256:oai-normal-path"
		plan := NewGatewayRequestPlan(GatewayRequestSpec{})
		ctx := WithStickySessionTTL(WithGatewayRequestPlan(WithAffinityBindingState(context.Background()), plan), 4*time.Minute)

		require.NoError(t, oai.setStickySessionAccountID(ctx, &groupID, hash, 46, 4*time.Minute))
		_, err := cache.GetSessionAccountID(WithAffinityBindingState(context.Background()), groupID, hash)
		require.ErrorIs(t, err, ErrStickySessionNotFound)

		require.NoError(t, admitGatewayRequestBinding(ctx, 46))
		got, err := cache.GetSessionAccountID(WithAffinityBindingState(context.Background()), groupID, hash)
		require.NoError(t, err)
		require.Equal(t, int64(46), got)
		require.Equal(t, 4*time.Minute, cache.ttls[cache.key(groupID, hash)])

		// Profit-admission deferral must also preserve request TTL.
		plan2 := NewGatewayRequestPlan(GatewayRequestSpec{})
		ctx2 := WithStickySessionTTL(WithGatewayRequestPlan(WithAffinityBindingState(context.Background()), plan2), 9*time.Minute)
		require.NoError(t, oai.BindStickySessionAfterProfitAdmission(ctx2, &groupID, hash, 46))
		require.NoError(t, admitGatewayRequestBinding(ctx2, 46))
		require.Equal(t, 9*time.Minute, cache.ttls[cache.key(groupID, hash)])

		// Layer 1 hit rolls TTL.
		plan3 := NewGatewayRequestPlan(GatewayRequestSpec{})
		ctx3 := WithGatewayRequestPlan(WithAffinityBindingState(context.Background()), plan3)
		_, _ = oai.getStickySessionAccountID(ctx3, &groupID, hash)
		require.NoError(t, oai.refreshOpenAIStickySessionTTL(ctx3, &groupID, hash, 46, 11*time.Minute))
		require.NoError(t, admitGatewayRequestBinding(ctx3, 46))
		require.Equal(t, 11*time.Minute, cache.ttls[cache.key(groupID, hash)])
	})
}

func TestV2StickyFailoverClearsFailedAttemptAndPinsFallback(t *testing.T) {
	cache := newV2CASStubGatewayCache()
	oai := &OpenAIGatewayService{cache: cache}
	groupID := int64(2)
	const hash = "v2:binding:sha256:failover-rebind"

	plan := NewGatewayRequestPlan(GatewayRequestSpec{})
	ctx := WithGatewayRequestPlan(WithAffinityBindingState(context.Background()), plan)

	// Attempt 1 admits WorkBuddy #26, then fails with 400 compatibility rejection.
	require.NoError(t, oai.setStickySessionAccountID(ctx, &groupID, hash, 26, 5*time.Minute))
	require.NoError(t, admitGatewayRequestBinding(ctx, 26))
	got, err := cache.GetSessionAccountID(WithAffinityBindingState(context.Background()), groupID, hash)
	require.NoError(t, err)
	require.Equal(t, int64(26), got)

	ClearFailedAttemptStickyBinding(ctx, 26)
	_, err = cache.GetSessionAccountID(WithAffinityBindingState(context.Background()), groupID, hash)
	require.ErrorIs(t, err, ErrStickySessionNotFound, "failed attempt binding must be CAS-deleted on switch")

	// Attempt 2 admits CommandCode #46 and pins the conversation.
	require.NoError(t, oai.setStickySessionAccountID(ctx, &groupID, hash, 46, 5*time.Minute))
	require.NoError(t, admitGatewayRequestBinding(ctx, 46))
	got, err = cache.GetSessionAccountID(WithAffinityBindingState(context.Background()), groupID, hash)
	require.NoError(t, err)
	require.Equal(t, int64(46), got)
}

func TestCompositeChannelAffinityPrefersWarmStickyTarget(t *testing.T) {
	cache := newV2CASStubGatewayCache()
	groupID := int64(2)
	const hash = "v2:binding:sha256:channel-affinity"

	targets := []CompositeRouteTarget{
		{Position: 0, TargetPlatform: PlatformWorkBuddy, UpstreamModel: "deepseek-v4.1-flash", Enabled: true},
		{Position: 1, TargetPlatform: PlatformCommandCode, UpstreamModel: "deepseek/deepseek-v4.1-flash", Enabled: true},
		{Position: 2, TargetPlatform: PlatformDeepseek, UpstreamModel: "deepseek-chat", Enabled: true},
	}
	ccAccount := &Account{
		ID:          46,
		Platform:    PlatformCommandCode,
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Schedulable: true,
	}
	repo := &stickyAccountRepoStub{accounts: map[int64]*Account{46: ccAccount}}
	gw := &GatewayService{cache: cache, accountRepo: repo}

	// Seed Redis with sticky binding to CommandCode #46.
	seed := WithAffinityAdmission(WithAffinityBindingState(context.Background()))
	require.NoError(t, cache.SetSessionAccountID(seed, groupID, hash, 46, 10*time.Minute))

	ctx := WithCompositeStickySession(WithAffinityBindingState(context.Background()), hash)
	ordered := gw.orderCompositeTargetsForSticky(ctx, &groupID, targets, "deepseek-flash")
	require.Equal(t, PlatformCommandCode, ordered[0].TargetPlatform, "warm sticky target must be tried first")
	require.Equal(t, PlatformWorkBuddy, ordered[1].TargetPlatform, "remaining targets keep declared priority")
	require.Equal(t, PlatformDeepseek, ordered[2].TargetPlatform)

	// When the sticky account becomes unschedulable, declared priority order resumes.
	ccAccount.Schedulable = false
	ordered = gw.orderCompositeTargetsForSticky(ctx, &groupID, targets, "deepseek-flash")
	require.Equal(t, PlatformWorkBuddy, ordered[0].TargetPlatform)

	// When the sticky platform is excluded, declared order skips it.
	ccAccount.Schedulable = true
	excludedPlatformCtx := WithCompositeExcludedPlatforms(ctx, map[string]struct{}{PlatformCommandCode: {}})
	ordered = gw.orderCompositeTargetsForSticky(excludedPlatformCtx, &groupID, targets, "deepseek-flash")
	require.Equal(t, PlatformWorkBuddy, ordered[0].TargetPlatform)

	// When the sticky account is excluded after failover, declared priority resumes.
	excludedAccountCtx := WithCompositeExcludedAccounts(ctx, map[int64]struct{}{46: {}})
	ordered = gw.orderCompositeTargetsForSticky(excludedAccountCtx, &groupID, targets, "deepseek-flash")
	require.Equal(t, PlatformWorkBuddy, ordered[0].TargetPlatform)

	// RemainingCompositeTargets advances strictly forward and never wraps backward.
	base := WithCompositeTargetAdvancement(WithCompositeRouteTargets(context.Background(), targets))
	remCtx, ok := RemainingCompositeTargets(WithCompositeTargetSelectionContext(base, targets[0]))
	require.True(t, ok)
	remTargets, ok := CompositeRouteTargetsFromContext(remCtx)
	require.True(t, ok)
	require.Len(t, remTargets, 2)
	require.Equal(t, PlatformCommandCode, remTargets[0].TargetPlatform)
	require.Equal(t, PlatformDeepseek, remTargets[1].TargetPlatform)

	_, ok = RemainingCompositeTargets(WithCompositeTargetSelectionContext(base, targets[2]))
	require.False(t, ok, "last target must not wrap backward")
}

// A conversation never ping-pongs: it starts on the declared first target,
// follows a failover to the next one, and then stays there even after the
// first target recovers. A new conversation still starts on the declared order.
func TestCompositeConversationStaysOnCurrentTargetAfterFailover(t *testing.T) {
	cache := newV2CASStubGatewayCache()
	groupID := int64(2)
	const moved = "v2:binding:sha256:moved-conversation"
	const fresh = "v2:binding:sha256:new-conversation"
	targets := []CompositeRouteTarget{
		{Position: 0, TargetPlatform: PlatformWorkBuddy, UpstreamModel: "deepseek-v4.1-flash", Enabled: true},
		{Position: 1, TargetPlatform: PlatformCommandCode, UpstreamModel: "deepseek/deepseek-v4.1-flash", Enabled: true},
		{Position: 2, TargetPlatform: PlatformDeepseek, UpstreamModel: "deepseek-chat", Enabled: true},
	}
	wb := &Account{ID: 57, Platform: PlatformWorkBuddy, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true}
	cc := &Account{ID: 56, Platform: PlatformCommandCode, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true}
	gw := &GatewayService{cache: cache, accountRepo: &stickyAccountRepoStub{accounts: map[int64]*Account{57: wb, 56: cc}}}
	seed := WithAffinityAdmission(WithAffinityBindingState(context.Background()))
	platforms := func(hash string, list []CompositeRouteTarget) []string {
		ctx := WithCompositeStickySession(WithAffinityBindingState(context.Background()), hash)
		var out []string
		for _, target := range gw.orderCompositeTargetsForSticky(ctx, &groupID, list, "deepseek-flash") {
			out = append(out, target.TargetPlatform)
		}
		return out
	}

	// Turn 1: nothing bound yet, declared order.
	require.Equal(t, []string{PlatformWorkBuddy, PlatformCommandCode, PlatformDeepseek}, platforms(moved, targets))
	// WorkBuddy failed and Command Code served the turn: the conversation is bound there.
	require.NoError(t, cache.SetSessionAccountID(seed, groupID, moved, cc.ID, 10*time.Minute))
	// Turn 2..n: WorkBuddy is healthy again, yet the conversation stays on Command Code.
	for range 3 {
		require.Equal(t, []string{PlatformCommandCode, PlatformWorkBuddy, PlatformDeepseek}, platforms(moved, targets))
	}
	// A different conversation is unaffected and starts on the declared first target.
	require.Equal(t, []string{PlatformWorkBuddy, PlatformCommandCode, PlatformDeepseek}, platforms(fresh, targets))
	// The same holds whichever way the operator orders the route.
	reversed := []CompositeRouteTarget{targets[1], targets[0], targets[2]}
	require.NoError(t, cache.SetSessionAccountID(seed, groupID, fresh, wb.ID, 10*time.Minute))
	require.Equal(t, []string{PlatformWorkBuddy, PlatformCommandCode, PlatformDeepseek}, platforms(fresh, reversed))
	require.Equal(t, []string{PlatformCommandCode, PlatformWorkBuddy, PlatformDeepseek}, platforms("v2:binding:sha256:third", reversed))
	// When the bound account can no longer serve, the declared order takes over again.
	cc.Schedulable = false
	require.Equal(t, []string{PlatformWorkBuddy, PlatformCommandCode, PlatformDeepseek}, platforms(moved, targets))
}
