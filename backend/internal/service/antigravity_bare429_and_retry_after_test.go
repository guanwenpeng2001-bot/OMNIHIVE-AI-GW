//go:build unit

package service

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type antigravityBare429RepoStub struct {
	AccountRepository
	modelRateLimitAccountIDs []int64
	modelRateLimitResetAts   []time.Time
	accountRateLimitIDs      []int64
}

func (r *antigravityBare429RepoStub) SetModelRateLimit(_ context.Context, id int64, _ string, resetAt time.Time, _ ...string) error {
	r.modelRateLimitAccountIDs = append(r.modelRateLimitAccountIDs, id)
	r.modelRateLimitResetAts = append(r.modelRateLimitResetAts, resetAt)
	return nil
}

func (r *antigravityBare429RepoStub) SetRateLimited(_ context.Context, id int64, _ time.Time) error {
	r.accountRateLimitIDs = append(r.accountRateLimitIDs, id)
	return nil
}

func TestAntigravityHandleUpstreamError_Bare429GuardsPoolCascadeAndHonorsRetryAfter(t *testing.T) {
	t.Run("bare 429 cools down at most one account per request", func(t *testing.T) {
		repo := &antigravityBare429RepoStub{}
		svc := &AntigravityGatewayService{accountRepo: repo}
		plan := NewGatewayRequestPlan(GatewayRequestSpec{ExecutionID: "bare-429-test", Model: "claude-sonnet-4-5"})
		ctx := WithGatewayRequestPlan(context.Background(), plan)

		acc1 := &Account{ID: 101, Platform: PlatformAntigravity, Type: AccountTypeOAuth}
		acc2 := &Account{ID: 102, Platform: PlatformAntigravity, Type: AccountTypeOAuth}
		bareBody := []byte(`{"error":{"code":429,"message":"Too Many Requests"}}`)

		svc.handleUpstreamError(ctx, "[test]", acc1, http.StatusTooManyRequests, http.Header{}, bareBody, "claude-sonnet-4-5", 0, "", false)
		svc.handleUpstreamError(ctx, "[test]", acc2, http.StatusTooManyRequests, http.Header{}, bareBody, "claude-sonnet-4-5", 0, "", false)

		require.Equal(t, []int64{101}, repo.modelRateLimitAccountIDs, "second bare 429 in the same request must not cool down another account")
	})

	t.Run("structured 429 with Retry-After header cools down each affected account and honors header", func(t *testing.T) {
		repo := &antigravityBare429RepoStub{}
		svc := &AntigravityGatewayService{accountRepo: repo}
		plan := NewGatewayRequestPlan(GatewayRequestSpec{ExecutionID: "structured-429-test", Model: "claude-sonnet-4-5"})
		ctx := WithGatewayRequestPlan(context.Background(), plan)

		acc1 := &Account{ID: 201, Platform: PlatformAntigravity, Type: AccountTypeOAuth}
		acc2 := &Account{ID: 202, Platform: PlatformAntigravity, Type: AccountTypeOAuth}
		headers := http.Header{"Retry-After": []string{"900"}}
		body := []byte(`{"error":{"code":429,"message":"Resource exhausted"}}`)

		before := time.Now()
		svc.handleUpstreamError(ctx, "[test]", acc1, http.StatusTooManyRequests, headers, body, "claude-sonnet-4-5", 0, "", false)
		svc.handleUpstreamError(ctx, "[test]", acc2, http.StatusTooManyRequests, headers, body, "claude-sonnet-4-5", 0, "", false)

		require.Equal(t, []int64{201, 202}, repo.modelRateLimitAccountIDs)
		require.Len(t, repo.modelRateLimitResetAts, 2)
		require.WithinDuration(t, before.Add(900*time.Second), repo.modelRateLimitResetAts[0], 3*time.Second)
	})
}

func TestClampDownstreamRetryAfter(t *testing.T) {
	t.Parallel()

	require.Equal(t, "45", ClampDownstreamRetryAfter(http.Header{"Retry-After": []string{"45"}}, 300))
	require.Equal(t, "300", ClampDownstreamRetryAfter(http.Header{"Retry-After": []string{"7200"}}, 300))
	require.Equal(t, "120", ClampDownstreamRetryAfter(http.Header{"Retry-After": []string{"7200"}}, 120))
	require.Empty(t, ClampDownstreamRetryAfter(http.Header{"Retry-After": []string{"refresh_token=secret"}}, 300))
	require.Equal(t, "300", ClampDownstreamRetryAfter(http.Header{"Retry-After": []string{time.Now().Add(30 * 24 * time.Hour).UTC().Format(http.TimeFormat)}}, 300))
	require.Equal(t, "300", ClampDownstreamRetryAfter(http.Header{"Retry-After": []string{"2592000"}}, 300))
	require.Empty(t, ClampDownstreamRetryAfter(http.Header{"Retry-After": []string{time.Now().Add(-time.Minute).UTC().Format(http.TimeFormat)}}, 300))

	withinDate := time.Now().Add(90 * time.Second).UTC().Format(http.TimeFormat)
	require.Equal(t, withinDate, ClampDownstreamRetryAfter(http.Header{"Retry-After": []string{withinDate}}, 300))

	overDate := time.Now().Add(2 * time.Hour).UTC().Format(http.TimeFormat)
	require.Equal(t, "300", ClampDownstreamRetryAfter(http.Header{"Retry-After": []string{overDate}}, 300))
}

func TestParseHTTPHeaderRetryAfterResetAtCapsLongCooldowns(t *testing.T) {
	t.Parallel()

	now := time.Now()
	limit := now.Add(maxAcceptedUpstreamRetryAfterDuration).Unix()

	resetAt := ParseHTTPHeaderRetryAfterResetAt(http.Header{"Retry-After": []string{"2592000"}})
	require.NotNil(t, resetAt)
	require.InDelta(t, limit, *resetAt, 2)

	farDate := now.Add(30 * 24 * time.Hour).UTC().Format(http.TimeFormat)
	resetAt = ParseHTTPHeaderRetryAfterResetAt(http.Header{"Retry-After": []string{farDate}})
	require.NotNil(t, resetAt)
	require.InDelta(t, limit, *resetAt, 2)

	require.Nil(t, ParseHTTPHeaderRetryAfterResetAt(http.Header{"Retry-After": []string{now.Add(-time.Minute).UTC().Format(http.TimeFormat)}}))
}

func TestAntigravityBodyHasErrorDetails(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		body string
		want bool
	}{
		"empty":                {``, false},
		"bare message":         {`{"error":{"code":429,"message":"Too Many Requests"}}`, false},
		"request info only":    {`{"error":{"code":429,"details":[{"@type":"type.googleapis.com/google.rpc.RequestInfo","requestId":"x"}]}}`, false},
		"debug info only":      {`{"error":{"details":[{"@type":"type.googleapis.com/google.rpc.DebugInfo","detail":"x"}]}}`, false},
		"retry info":           {`{"error":{"details":[{"@type":"type.googleapis.com/google.rpc.RetryInfo","retryDelay":"3s"}]}}`, true},
		"quota failure":        {`{"error":{"details":[{"@type":"type.googleapis.com/google.rpc.QuotaFailure"}]}}`, true},
		"rate limit errorinfo": {`{"error":{"details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"RATE_LIMIT_EXCEEDED"}]}}`, true},
		"other errorinfo":      {`{"error":{"details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"API_KEY_INVALID"}]}}`, false},
		"streaming array":      {`[{"error":{"details":[{"@type":"type.googleapis.com/google.rpc.RetryInfo","retryDelay":"3s"}]}}]`, true},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.want, antigravityBodyHasErrorDetails([]byte(tc.body)))
		})
	}
}
