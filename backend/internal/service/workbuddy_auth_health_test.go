//go:build unit

package service

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/config"
	"github.com/stretchr/testify/require"
)

func workBuddyAuthHealthAccount() *Account {
	return &Account{
		ID:       42,
		Platform: PlatformWorkBuddy,
		Type:     AccountTypeOAuth,
		Status:   StatusActive,
		Credentials: map[string]any{
			"access_token":  "at",
			"refresh_token": "rt",
			"site":          "cn",
		},
	}
}

func TestWorkBuddyOAuth401EscalatesOnRepeat(t *testing.T) {
	unauthorized := []byte("<html><head><title>401 Authorization Required</title></head></html>")

	t.Run("first 401 only cools down", func(t *testing.T) {
		repo := &rateLimitAccountRepoStub{}
		svc := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
		require.True(t, svc.HandleUpstreamError(context.Background(), workBuddyAuthHealthAccount(), http.StatusUnauthorized, http.Header{}, unauthorized))
		require.Equal(t, 1, repo.tempCalls)
		require.Zero(t, repo.setErrorCalls)
	})

	t.Run("401 again after a recent 401 cooldown requires sign-in", func(t *testing.T) {
		repo := &rateLimitAccountRepoStub{}
		svc := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
		account := workBuddyAuthHealthAccount()
		ended := time.Now().Add(-5 * time.Minute)
		account.TempUnschedulableUntil = &ended
		account.TempUnschedulableReason = "Authentication failed (401): invalid or expired credentials"
		require.True(t, svc.HandleUpstreamError(context.Background(), account, http.StatusUnauthorized, http.Header{}, unauthorized))
		require.Equal(t, 1, repo.setErrorCalls)
		require.Zero(t, repo.tempCalls)
		require.True(t, strings.HasPrefix(repo.lastErrorMsg, workBuddyReauthRequiredMessage))
	})

	t.Run("stale 401 history only cools down", func(t *testing.T) {
		repo := &rateLimitAccountRepoStub{}
		svc := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
		account := workBuddyAuthHealthAccount()
		ended := time.Now().Add(-3 * time.Hour)
		account.TempUnschedulableUntil = &ended
		account.TempUnschedulableReason = "Authentication failed (401): invalid or expired credentials"
		require.True(t, svc.HandleUpstreamError(context.Background(), account, http.StatusUnauthorized, http.Header{}, unauthorized))
		require.Equal(t, 1, repo.tempCalls)
		require.Zero(t, repo.setErrorCalls)
	})

	t.Run("other platforms keep the cooldown", func(t *testing.T) {
		repo := &rateLimitAccountRepoStub{}
		svc := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
		account := workBuddyAuthHealthAccount()
		account.Platform = PlatformGemini
		ended := time.Now().Add(-5 * time.Minute)
		account.TempUnschedulableUntil = &ended
		account.TempUnschedulableReason = "Authentication failed (401): invalid or expired credentials"
		require.True(t, svc.HandleUpstreamError(context.Background(), account, http.StatusUnauthorized, http.Header{}, unauthorized))
		require.Equal(t, 1, repo.tempCalls)
		require.Zero(t, repo.setErrorCalls)
	})
}

func TestWorkBuddyRestricted403CoolsDownWithoutDisabling(t *testing.T) {
	body := []byte(`{"code":11140,"msg":"request illegal","displayMsg":{"en":"Your account has been restricted due to unusual activity"}}`)
	repo := &rateLimitAccountRepoStub{}
	svc := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
	require.True(t, svc.HandleUpstreamError(context.Background(), workBuddyAuthHealthAccount(), http.StatusForbidden, http.Header{}, body))
	require.Equal(t, 1, repo.tempCalls)
	require.Zero(t, repo.setErrorCalls)
	require.Equal(t, workBuddyRestrictedReason, repo.lastTempReason)

	require.True(t, workBuddyAccountRestricted([]byte(`{"error":{"code":"400001","internal_code":"11140","message":"request illegal"}}`)))
	require.False(t, workBuddyAccountRestricted([]byte(`{"code":111400,"msg":"other"}`)))
	require.False(t, workBuddyAccountRestricted([]byte(`{"code":14018,"msg":"credits exhausted"}`)))
}

func TestWorkBuddyRevokedRefreshIsNonRetryable(t *testing.T) {
	require.True(t, isNonRetryableRefreshError(&workBuddyAPIError{Status: http.StatusUnauthorized, Code: workBuddyRefreshRevokedCode}))
	require.False(t, isNonRetryableRefreshError(&workBuddyAPIError{Status: http.StatusBadGateway, Code: 10000}))
}
