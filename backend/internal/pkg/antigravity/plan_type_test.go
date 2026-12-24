//go:build unit

package antigravity

import "testing"

func TestIsPaidPlanType(t *testing.T) {
	tests := map[string]bool{
		"Plus":                 true,
		" pro ":                true,
		"ULTRA":                true,
		"g1-plus-tier":         true,
		"g1-plus-lite-tier":    true,
		"g1-pro-tier":          true,
		"g1-pro-plus-tier":     true,
		"g1-ultra-tier":        true,
		"g1-ultra-lite-tier":   true,
		" G1-Ultra-Lite-Tier ": true,
		"Free":                 false,
		"free-tier":            false,
		"Abnormal":             false,
		"unknown-tier":         false,
		"g1-ultrasonic-tier":   false,
		"g2-ultra-tier":        false,
		"":                     false,
	}
	for planType, want := range tests {
		t.Run(planType, func(t *testing.T) {
			if got := IsPaidPlanType(planType); got != want {
				t.Errorf("IsPaidPlanType(%q) = %v, want %v", planType, got, want)
			}
		})
	}
}
