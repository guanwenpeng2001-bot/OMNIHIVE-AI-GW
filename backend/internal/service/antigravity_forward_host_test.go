//go:build unit

package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAntigravityForwardHostByPlanType(t *testing.T) {
	const (
		prodURL  = "https://cloudcode-pa.googleapis.com"
		dailyURL = "https://daily-cloudcode-pa.googleapis.com"
	)
	tests := []struct {
		name     string
		planType any
		want     string
	}{
		{"Free", "Free", dailyURL},
		{"free padded", " FREE ", dailyURL},
		{"free-tier", "free-tier", dailyURL},
		{"Plus", "Plus", dailyURL},
		{"Pro", "Pro", dailyURL},
		{"Ultra", "Ultra", dailyURL},
		{"g1-plus-tier", "g1-plus-tier", dailyURL},
		{"g1-plus-lite-tier", "g1-plus-lite-tier", dailyURL},
		{"g1-pro-tier", "g1-pro-tier", dailyURL},
		{"g1-pro-plus-tier", "g1-pro-plus-tier", dailyURL},
		{"g1-ultra-tier", "g1-ultra-tier", dailyURL},
		{"g1-ultra-lite-tier", "g1-ultra-lite-tier", dailyURL},
		{"g1-ultra-lite-tier mixed case", " G1-Ultra-Lite-Tier ", dailyURL},
		{"Abnormal", "Abnormal", prodURL},
		{"unknown-tier", "unknown-tier", prodURL},
		{"empty", "", prodURL},
		{"missing", nil, prodURL},
		{"non-string", 1, prodURL},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(antigravityForwardBaseURLEnv, "")
			account := &Account{Credentials: map[string]any{}}
			if tt.planType != nil {
				account.Credentials["plan_type"] = tt.planType
			}
			require.Equal(t, tt.want, resolveAntigravityForwardBaseURL(account))
		})
	}

	t.Run("prod override wins", func(t *testing.T) {
		t.Setenv(antigravityForwardBaseURLEnv, "prod")
		account := &Account{Credentials: map[string]any{"plan_type": "g1-ultra-lite-tier"}}
		require.Equal(t, prodURL, resolveAntigravityForwardBaseURL(account))
	})
}
