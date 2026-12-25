package service

import "testing"

func TestAnthropicRequestedEffortFromBody(t *testing.T) {
	cases := []struct {
		name  string
		body  string
		model string
		want  string
	}{
		{"output effort wins", `{"output_config":{"effort":"xhigh"},"thinking":{"type":"enabled","budget_tokens":8192}}`, "deepseek-flash", "xhigh"},
		{"thinking low", `{"thinking":{"type":"enabled","budget_tokens":2048}}`, "deepseek-flash", "low"},
		{"thinking medium", `{"thinking":{"type":"enabled","budget_tokens":8192}}`, "deepseek-flash", "medium"},
		{"thinking high", `{"thinking":{"type":"enabled","budget_tokens":31999}}`, "deepseek-flash", "high"},
		{"adaptive defaults high", `{"thinking":{"type":"adaptive"}}`, "deepseek-flash", "high"},
		{"passback-required stays nil", `{"thinking":{"type":"enabled","budget_tokens":1024}}`, "k3", ""},
		{"disabled", `{"thinking":{"type":"disabled"}}`, "deepseek-flash", ""},
		{"none", `{}`, "deepseek-flash", ""},
	}
	for _, tc := range cases {
		got := AnthropicRequestedEffortFromBody([]byte(tc.body), tc.model)
		value := ""
		if got != nil {
			value = *got
		}
		if value != tc.want {
			t.Errorf("%s: got %q want %q", tc.name, value, tc.want)
		}
	}
}
