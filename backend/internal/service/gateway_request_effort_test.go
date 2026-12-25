package service

import "testing"

func TestAnthropicRequestedEffortFromBody(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"output effort wins", `{"output_config":{"effort":"xhigh"},"thinking":{"type":"enabled","budget_tokens":8192}}`, "xhigh"},
		{"thinking low", `{"thinking":{"type":"enabled","budget_tokens":2048}}`, "low"},
		{"thinking medium", `{"thinking":{"type":"enabled","budget_tokens":8192}}`, "medium"},
		{"thinking high", `{"thinking":{"type":"enabled","budget_tokens":31999}}`, "high"},
		{"adaptive defaults high", `{"thinking":{"type":"adaptive"}}`, "high"},
		{"disabled", `{"thinking":{"type":"disabled"}}`, ""},
		{"none", `{}`, ""},
	}
	for _, tc := range cases {
		got := AnthropicRequestedEffortFromBody([]byte(tc.body))
		value := ""
		if got != nil {
			value = *got
		}
		if value != tc.want {
			t.Errorf("%s: got %q want %q", tc.name, value, tc.want)
		}
	}
}
