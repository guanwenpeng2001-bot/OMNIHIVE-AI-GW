package service

import (
	"context"
	"testing"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/ctxkey"
	"github.com/stretchr/testify/require"
)

type compositeOwnershipAccountRepo struct {
	AccountRepository
	accounts []Account
}

func (r *compositeOwnershipAccountRepo) ListSchedulableByGroupID(context.Context, int64) ([]Account, error) {
	return r.accounts, nil
}

type ownershipDuringCooldownRepo struct {
	visiblePolicyAccountRepo
	ready []Account
}

func (repo *ownershipDuringCooldownRepo) ListSchedulableByGroupID(context.Context, int64) ([]Account, error) {
	return repo.ready, nil
}

func TestCompositeModelOwnershipDuringCooldown(t *testing.T) {
	const name = "claude-opus-4-6-thinking"
	owner := Account{
		ID: 1, Platform: PlatformAntigravity, Status: StatusActive, Schedulable: true, GroupIDs: []int64{7},
		Extra: map[string]any{UpstreamModelAllowlistExtraKey: AccountModelAllowlist{Enabled: true, Models: []string{name}}},
	}
	other := Account{
		ID: 2, Platform: PlatformAnthropic, Status: StatusActive, Schedulable: true, GroupIDs: []int64{7},
		Credentials: map[string]any{"model_mapping": map[string]any{name: name}},
	}
	repo := &ownershipDuringCooldownRepo{}
	repo.accounts = []Account{owner}
	gateway := &GatewayService{accountRepo: repo}
	resolver := NewCompositeRouteResolver(nil)
	resolver.SetModelOwnershipResolver(gateway.resolveCompositeModelOwnership)

	t.Run("one declared owner", func(t *testing.T) {
		decision, err := resolver.Resolve(t.Context(), 7, name, CompositeRouteEndpointMessages)
		require.NoError(t, err)
		require.Equal(t, CompositeRouteSourceAccount, decision.Source)
		require.Equal(t, PlatformAntigravity, decision.TargetPlatform)
	})

	t.Run("two declared owners, only one ready", func(t *testing.T) {
		repo.accounts = append(repo.accounts, other)
		repo.ready = []Account{other}
		decision, err := resolver.Resolve(t.Context(), 7, name, CompositeRouteEndpointMessages)
		require.NoError(t, err)
		require.False(t, decision.Matched)
		require.Contains(t, decision.Reason, "multiple provider platforms")
	})
}

// Scenario: 唯一平台的精确别名可路由
func TestResolveCompositeModelOwnershipKeepsProviderAccountsIsolated(t *testing.T) {
	groupID := int64(7)
	repo := &compositeOwnershipAccountRepo{
		accounts: []Account{
			{
				ID:       1,
				Platform: PlatformOpenAI,
				Credentials: map[string]any{
					"model_mapping": map[string]any{"gpt-public": "gpt-5"},
				},
			},
			{
				ID:       2,
				Platform: PlatformDeepseek,
				Credentials: map[string]any{
					"model_mapping": map[string]any{"reasoning-alias": "deepseek-v4-pro"},
				},
			},
		},
	}
	svc := &GatewayService{accountRepo: repo}

	deepSeekOwnership, err := svc.resolveCompositeModelOwnership(context.Background(), groupID, "reasoning-alias")
	require.NoError(t, err)
	require.Equal(t, CompositeModelOwnership{TargetPlatform: PlatformDeepseek, Matched: true}, deepSeekOwnership)

	openAIOwnership, err := svc.resolveCompositeModelOwnership(context.Background(), groupID, "gpt-public")
	require.NoError(t, err)
	require.Equal(t, CompositeModelOwnership{TargetPlatform: PlatformOpenAI, Matched: true}, openAIOwnership)
}

// Scenario: 通配符和空映射不声明所有权
func TestResolveCompositeModelOwnershipRequiresNonEmptyExactMappings(t *testing.T) {
	groupID := int64(7)
	repo := &compositeOwnershipAccountRepo{
		accounts: []Account{
			{
				ID:       1,
				Platform: PlatformOpenAI,
				Credentials: map[string]any{
					"model_mapping": map[string]any{"*": "gpt-5", "gpt-*": "gpt-5", "empty-alias": ""},
				},
			},
			{
				ID:       2,
				Platform: PlatformGrok,
				Credentials: map[string]any{
					"model_mapping": map[string]any{"grok-public": "grok-4"},
				},
			},
		},
	}
	svc := &GatewayService{accountRepo: repo}

	for _, model := range []string{"gpt-5", "empty-alias", "unknown-alias"} {
		ownership, err := svc.resolveCompositeModelOwnership(context.Background(), groupID, model)
		require.NoError(t, err)
		require.Equal(t, CompositeModelOwnership{}, ownership, "model=%s", model)
	}

	ownership, err := svc.resolveCompositeModelOwnership(context.Background(), groupID, "grok-public")
	require.NoError(t, err)
	require.Equal(t, CompositeModelOwnership{TargetPlatform: PlatformGrok, Matched: true}, ownership)
}

func TestCompositeModelOwnershipDuringCooldownRespectsGroupAndRevision(t *testing.T) {
	first := catalogEvidenceAccount(1, PlatformOpenAI, "gpt-5")
	first.GroupIDs = []int64{7}
	first.Credentials["model_mapping"] = map[string]any{"shared": "gpt-5"}
	second := catalogEvidenceAccount(2, PlatformDeepseek, "deepseek-v4-pro")
	second.GroupIDs = []int64{8}
	second.Credentials["model_mapping"] = map[string]any{"shared": "deepseek-v4-pro"}
	repo := &catalogBatchTestRepository{accounts: []Account{first, second}}
	groups := []Group{{ID: 7, Platform: PlatformComposite}, {ID: 8, Platform: PlatformComposite}}
	gateway := catalogSnapshotTestGateway(repo, groups)
	resolver := &VisibleModelResolver{gateway: gateway}
	ctx, err := resolver.preloadCatalogGroups(t.Context(), groups)
	require.NoError(t, err)
	for _, tc := range []struct {
		group    int64
		platform string
	}{{7, PlatformOpenAI}, {8, PlatformDeepseek}} {
		owner, err := gateway.resolveCompositeModelOwnership(ctx, tc.group, "shared")
		require.NoError(t, err)
		require.Equal(t, CompositeModelOwnership{Matched: true, TargetPlatform: tc.platform}, owner)
	}
	require.Equal(t, int64(1), repo.reads.Load())

	repo.accounts[1].GroupIDs = []int64{7, 8}
	repo.generation.Add(1)
	for range 2 {
		owner, err := gateway.resolveCompositeModelOwnership(t.Context(), 7, "shared")
		require.NoError(t, err)
		require.Equal(t, CompositeModelOwnership{Ambiguous: true}, owner)
	}
	require.Equal(t, int64(2), repo.reads.Load())
}

func TestResolveCompositeModelOwnershipAllowsSamePlatformAndRejectsCrossPlatformAliases(t *testing.T) {
	groupID := int64(7)
	repo := &compositeOwnershipAccountRepo{
		accounts: []Account{
			{ID: 1, Platform: PlatformOpenAI, Credentials: map[string]any{"model_mapping": map[string]any{"shared-openai": "gpt-5", "ambiguous": "gpt-5"}}},
			{ID: 2, Platform: PlatformOpenAI, Credentials: map[string]any{"model_mapping": map[string]any{"shared-openai": "gpt-5.1"}}},
			{ID: 3, Platform: PlatformDeepseek, Credentials: map[string]any{"model_mapping": map[string]any{"ambiguous": "deepseek-v4-pro"}}},
		},
	}
	svc := &GatewayService{accountRepo: repo}

	samePlatform, err := svc.resolveCompositeModelOwnership(context.Background(), groupID, "shared-openai")
	require.NoError(t, err)
	require.Equal(t, CompositeModelOwnership{TargetPlatform: PlatformOpenAI, Matched: true}, samePlatform)

	ambiguous, err := svc.resolveCompositeModelOwnership(context.Background(), groupID, "ambiguous")
	require.NoError(t, err)
	require.Equal(t, CompositeModelOwnership{Ambiguous: true}, ambiguous)
}

func TestNewGatewayServiceWiresCompositeModelOwnershipResolver(t *testing.T) {
	groupID := int64(7)
	repo := &compositeOwnershipAccountRepo{
		accounts: []Account{{
			ID:          1,
			Platform:    PlatformDeepseek,
			Credentials: map[string]any{"model_mapping": map[string]any{"reasoning-alias": "deepseek-v4-pro"}},
		}},
	}
	resolver := NewCompositeRouteResolver(nil)
	svc := NewGatewayService(
		repo,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		resolver,
		nil,
		nil,
	)
	require.Same(t, resolver, svc.compositeResolver)

	decision, err := resolver.Resolve(context.Background(), groupID, "reasoning-alias", CompositeRouteEndpointResponses)
	require.NoError(t, err)
	require.True(t, decision.Matched)
	require.Equal(t, CompositeRouteSourceAccount, decision.Source)
	require.Equal(t, PlatformDeepseek, decision.TargetPlatform)
}

func TestDetectModelPlatform(t *testing.T) {
	tests := []struct {
		name     string
		model    string
		platform string
		ok       bool
	}{
		{name: "claude", model: "claude-sonnet-4-5", platform: PlatformAnthropic, ok: true},
		{name: "anthropic prefix", model: "anthropic/claude-opus-4-5", platform: PlatformAnthropic, ok: true},
		{name: "gpt", model: "gpt-5.1", platform: PlatformOpenAI, ok: true},
		{name: "o series", model: "o3-mini", platform: PlatformOpenAI, ok: true},
		{name: "embedding", model: "text-embedding-3-large", platform: PlatformOpenAI, ok: true},
		{name: "gemini", model: "gemini-3-pro", platform: PlatformGemini, ok: true},
		{name: "gemini models prefix", model: "models/gemini-2.5-flash", platform: PlatformGemini, ok: true},
		{name: "learnlm", model: "learnlm-2.0-flash-experimental", platform: PlatformGemini, ok: true},
		{name: "grok", model: "grok-4", platform: PlatformGrok, ok: true},
		{name: "xai prefix", model: "xai/grok-4", platform: PlatformGrok, ok: true},
		{name: "kimi", model: "kimi-k2-thinking", ok: false},
		{name: "kimi code bare k3", model: "K3", platform: PlatformKimi, ok: true},
		{name: "kimi code bare k3 256k", model: "k3-256k", platform: PlatformKimi, ok: true},
		{name: "kimi code provider prefix", model: "kimi-code/k3", platform: PlatformKimi, ok: true},
		{name: "moonshot prefix", model: "moonshot/moonshot-v1-32k", platform: PlatformKimi, ok: true},
		{name: "zhipu", model: "glm-5.2", ok: false},
		{name: "deepseek", model: "deepseek-v4-pro", ok: false},
		{name: "minimax", model: "MiniMax-M3", ok: false},
		{name: "minimax prefix", model: "minimax/MiniMax-M2.5", platform: PlatformMiniMax, ok: true},
		{name: "abab legacy", model: "abab6.5-chat", platform: PlatformMiniMax, ok: true},
		{name: "abab7 legacy", model: "abab7-chat-preview", platform: PlatformMiniMax, ok: true},
		{name: "abab unrelated namespace", model: "abab-other", ok: false},
		{name: "unknown k3 alias", model: "k3-preview", ok: false},
		{name: "unknown", model: "llama-4-maverick", ok: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			platform, ok := DetectModelPlatform(tt.model)
			require.Equal(t, tt.ok, ok)
			require.Equal(t, tt.platform, platform)
		})
	}
}

func TestQuotaPlatformCompositeUsesResolvedOrForceOnly(t *testing.T) {
	apiKey := &APIKey{Group: &Group{Platform: PlatformComposite}}

	require.Equal(t, "", QuotaPlatform(context.Background(), apiKey))
	require.Equal(t, PlatformGemini, QuotaPlatform(WithResolvedTargetPlatform(context.Background(), PlatformGemini), apiKey))
	require.Equal(t, PlatformAntigravity, QuotaPlatform(context.WithValue(context.Background(), ctxkey.ForcePlatform, PlatformAntigravity), apiKey))

	ctx := WithResolvedTargetPlatform(context.Background(), PlatformAnthropic)
	ctx = context.WithValue(ctx, ctxkey.ForcePlatform, PlatformAntigravity)
	require.Equal(t, PlatformAntigravity, QuotaPlatform(ctx, apiKey))
}

func TestCompositeGroupSchedulerHasAllCanonicalPlatformBuckets(t *testing.T) {
	seen := make(map[string]struct{})
	for _, bucket := range schedulerCanonicalBuckets(99) {
		seen[bucket.Platform] = struct{}{}
	}
	platforms := make([]string, 0, len(seen))
	for platform := range seen {
		platforms = append(platforms, platform)
	}
	require.ElementsMatch(t, expectedServicePlatforms(), platforms)
	buckets := schedulerCanonicalBuckets(99)
	for _, platform := range expectedServicePlatforms() {
		require.Contains(t, buckets, SchedulerBucket{GroupID: 99, Platform: platform, Mode: SchedulerModeSingle})
		require.Contains(t, buckets, SchedulerBucket{GroupID: 99, Platform: platform, Mode: SchedulerModeForced})
	}
}

func TestCompositeConcretePlatformsIncludeCNProviders(t *testing.T) {
	for _, platform := range []string{PlatformKimi, PlatformZhipu, PlatformDeepseek, PlatformMiniMax, PlatformOpenCodeGo} {
		require.True(t, isConcreteRequestPlatform(platform))
		require.True(t, canCopyAccountsFromGroupPlatform(PlatformComposite, platform))
	}
}
