package service

import "testing"

func TestGemini4ThinkingTierPricingAlias(t *testing.T) {
	cases := map[string]string{
		"gemini-4-neon-high":     "gemini-4-neon",
		"gemini-4-neon-xhigh":    "gemini-4-neon",
		"gemini-4-carbon-medium": "gemini-4-carbon",
		"gemini-4-hydrogen-low":  "gemini-4-hydrogen",
		"gemini-helium-high":     "gemini-helium",
		"gemini-4-helium-high":   "gemini-helium",
		"gemini-4-neon-max":      "gemini-4-neon",
		"gemini-4-neon-minimal":  "gemini-4-neon",
		"gemini-4-carbon":        "gemini-4-carbon",
	}
	for input, want := range cases {
		if got := normalizeGeminiThinkingTierAlias(input); got != want {
			t.Errorf("normalizeGeminiThinkingTierAlias(%q) = %q, want %q", input, got, want)
		}
	}
}
