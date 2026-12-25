package service

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestNormalizeCommandCodeReasoningMapsUnsupportedEfforts(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"none":       "off",
		"minimal":    "off",
		"off":        "off",
		"low":        "low",
		"medium":     "medium",
		"high":       "high",
		"xhigh":      "xhigh",
		"max":        "max",
		"unexpected": "high",
	}
	for input, want := range cases {
		body := []byte(`{"model":"moonshotai/Kimi-K3.1-Pro","reasoning_effort":"` + input + `"}`)
		got := sanitizeCommandCodeReasoningEffort(body)
		require.Equal(t, want, gjson.GetBytes(got, "reasoning_effort").String(), "input %q", input)
	}
	nested := []byte(`{"model":"moonshotai/Kimi-K3.1-Pro","reasoning":{"effort":"none"}}`)
	got := sanitizeCommandCodeReasoningEffort(nested)
	require.Equal(t, "off", gjson.GetBytes(got, "reasoning.effort").String())
}
