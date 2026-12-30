//go:build unit

package handler

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/config"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/domain"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
	"github.com/stretchr/testify/require"
)

func TestMainstreamAgentHarnessStickyAffinityContracts(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cfg := &config.Config{}
	cfg.Gateway.SessionAffinityEnabled = true
	gw := service.NewGatewayService(nil, nil, nil, nil, nil, nil, nil, nil, cfg, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	oai := service.NewOpenAIGatewayService(nil, nil, nil, nil, nil, nil, nil, cfg, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)

	type turnSpec struct {
		path    string
		headers map[string]string
		body    string
	}
	harnesses := []struct {
		name     string
		protocol string
		route    string
		model    string
		useOAI   bool
		turn1    turnSpec
		turn2    turnSpec
		other    turnSpec
	}{
		{
			name:     "Pi OpenAI Chat Compat (X-Session-Affinity + prompt_cache_key)",
			protocol: "chat_completions",
			route:    "/v1/chat/completions",
			model:    "deepseek-flash",
			useOAI:   true,
			turn1: turnSpec{
				path:    "/v1/chat/completions",
				headers: map[string]string{"X-Session-Affinity": "pi-sess-001", "X-Client-Request-Id": "req-1"},
				body:    `{"model":"deepseek-flash","prompt_cache_key":"pi-sess-001","messages":[{"role":"system","content":"You are Pi."},{"role":"user","content":"Inspect repo"}]}`,
			},
			turn2: turnSpec{
				path:    "/v1/chat/completions",
				headers: map[string]string{"X-Session-Affinity": "pi-sess-001", "X-Client-Request-Id": "req-2"},
				body:    `{"model":"deepseek-flash","prompt_cache_key":"pi-sess-001","messages":[{"role":"system","content":"You are Pi."},{"role":"user","content":"Inspect repo"},{"role":"assistant","content":"Done"},{"role":"user","content":"Run lint"}]}`,
			},
			other: turnSpec{
				path:    "/v1/chat/completions",
				headers: map[string]string{"X-Session-Affinity": "pi-sess-999"},
				body:    `{"model":"deepseek-flash","prompt_cache_key":"pi-sess-999","messages":[{"role":"system","content":"You are Pi."},{"role":"user","content":"Inspect repo"}]}`,
			},
		},
		{
			name:     "Pi OpenRouter Session Header on Anthropic Messages",
			protocol: "messages",
			route:    "/v1/messages",
			model:    "minimax-m4",
			turn1: turnSpec{
				path:    "/v1/messages",
				headers: map[string]string{"X-Session-Id": "pi-or-001"},
				body:    `{"model":"minimax-m4","max_tokens":64,"system":"You are Pi.","messages":[{"role":"user","content":"Hello"}]}`,
			},
			turn2: turnSpec{
				path:    "/v1/messages",
				headers: map[string]string{"X-Session-Id": "pi-or-001"},
				body:    `{"model":"minimax-m4","max_tokens":64,"system":"You are Pi.","messages":[{"role":"user","content":"Hello"},{"role":"assistant","content":"Hi"},{"role":"user","content":"Next"}]}`,
			},
			other: turnSpec{
				path:    "/v1/messages",
				headers: map[string]string{"X-Session-Id": "pi-or-002"},
				body:    `{"model":"minimax-m4","max_tokens":64,"system":"You are Pi.","messages":[{"role":"user","content":"Hello"}]}`,
			},
		},
		{
			name:     "Pi OpenAI Responses Mode",
			protocol: "responses",
			route:    "/v1/responses",
			model:    "deepseek-flash",
			useOAI:   true,
			turn1: turnSpec{
				path:    "/v1/responses",
				headers: map[string]string{"X-Session-Affinity": "pi-resp-001"},
				body:    `{"model":"deepseek-flash","prompt_cache_key":"pi-resp-001","input":[{"role":"user","content":[{"type":"input_text","text":"First"}]}]}`,
			},
			turn2: turnSpec{
				path:    "/v1/responses",
				headers: map[string]string{"X-Session-Affinity": "pi-resp-001"},
				body:    `{"model":"deepseek-flash","prompt_cache_key":"pi-resp-001","input":[{"role":"user","content":[{"type":"input_text","text":"First"}]},{"role":"assistant","content":[{"type":"output_text","text":"Ack"}]},{"role":"user","content":[{"type":"input_text","text":"Second"}]}]}`,
			},
			other: turnSpec{
				path:    "/v1/responses",
				headers: map[string]string{"X-Session-Affinity": "pi-resp-002"},
				body:    `{"model":"deepseek-flash","prompt_cache_key":"pi-resp-002","input":[{"role":"user","content":[{"type":"input_text","text":"First"}]}]}`,
			},
		},
		{
			name:     "Claude Code Messages (X-Claude-Code-Session-Id + metadata.user_id)",
			protocol: "messages",
			route:    "/v1/messages",
			model:    "deepseek-flash",
			turn1: turnSpec{
				path:    "/v1/messages",
				headers: map[string]string{"X-Claude-Code-Session-Id": "cc-sess-42"},
				body:    `{"model":"deepseek-flash","max_tokens":128,"metadata":{"user_id":"user_abc_account__session_cc-sess-42"},"messages":[{"role":"user","content":"Explain routing"}]}`,
			},
			turn2: turnSpec{
				path:    "/v1/messages",
				headers: map[string]string{"X-Claude-Code-Session-Id": "cc-sess-42"},
				body:    `{"model":"deepseek-flash","max_tokens":128,"metadata":{"user_id":"user_abc_account__session_cc-sess-42"},"messages":[{"role":"user","content":"Explain routing"},{"role":"assistant","content":"Sure"},{"role":"user","content":"More detail"}]}`,
			},
			other: turnSpec{
				path:    "/v1/messages",
				headers: map[string]string{"X-Claude-Code-Session-Id": "cc-sess-99"},
				body:    `{"model":"deepseek-flash","max_tokens":128,"metadata":{"user_id":"user_abc_account__session_cc-sess-99"},"messages":[{"role":"user","content":"Explain routing"}]}`,
			},
		},
		{
			name:     "Codex CLI Responses (session_id + prompt_cache_key)",
			protocol: "responses",
			route:    "/v1/responses",
			model:    "gpt-5.4",
			useOAI:   true,
			turn1: turnSpec{
				path:    "/v1/responses",
				headers: map[string]string{"session_id": "codex-001"},
				body:    `{"model":"gpt-5.4","prompt_cache_key":"codex-001","reasoning":{"effort":"high"},"input":[{"role":"user","content":[{"type":"input_text","text":"Fix bug"}]}]}`,
			},
			turn2: turnSpec{
				path:    "/v1/responses",
				headers: map[string]string{"session_id": "codex-001"},
				body:    `{"model":"gpt-5.4","prompt_cache_key":"codex-001","reasoning":{"effort":"high"},"input":[{"role":"user","content":[{"type":"input_text","text":"Fix bug"}]},{"role":"user","content":[{"type":"input_text","text":"Add test"}]}]}`,
			},
			other: turnSpec{
				path:    "/v1/responses",
				headers: map[string]string{"session_id": "codex-002"},
				body:    `{"model":"gpt-5.4","prompt_cache_key":"codex-002","input":[{"role":"user","content":[{"type":"input_text","text":"Fix bug"}]}]}`,
			},
		},
		{
			name:     "OpenCode (X-OpenCode-Session)",
			protocol: "messages",
			route:    "/v1/messages",
			model:    "glm-5.4",
			turn1: turnSpec{
				path:    "/v1/messages",
				headers: map[string]string{"X-OpenCode-Session": "oc-session-1"},
				body:    `{"model":"glm-5.4","max_tokens":64,"messages":[{"role":"user","content":"Check diff"}]}`,
			},
			turn2: turnSpec{
				path:    "/v1/messages",
				headers: map[string]string{"X-OpenCode-Session": "oc-session-1"},
				body:    `{"model":"glm-5.4","max_tokens":64,"messages":[{"role":"user","content":"Check diff"},{"role":"assistant","content":"OK"},{"role":"user","content":"Commit"}]}`,
			},
			other: turnSpec{
				path:    "/v1/messages",
				headers: map[string]string{"X-OpenCode-Session": "oc-session-2"},
				body:    `{"model":"glm-5.4","max_tokens":64,"messages":[{"role":"user","content":"Check diff"}]}`,
			},
		},
		{
			name:     "Cline / Roo Code (headerless multi-turn prefix anchor)",
			protocol: "chat_completions",
			route:    "/v1/chat/completions",
			model:    "kimi-k3.1-pro",
			useOAI:   true,
			turn1: turnSpec{
				path: "/v1/chat/completions",
				body: `{"model":"kimi-k3.1-pro","messages":[{"role":"system","content":"You are Cline."},{"role":"user","content":"Refactor auth module"}]}`,
			},
			turn2: turnSpec{
				path: "/v1/chat/completions",
				body: `{"model":"kimi-k3.1-pro","messages":[{"role":"system","content":"You are Cline."},{"role":"user","content":"Refactor auth module"},{"role":"assistant","content":"Checking files"},{"role":"user","content":"Now update tests"}]}`,
			},
			other: turnSpec{
				path: "/v1/chat/completions",
				body: `{"model":"kimi-k3.1-pro","messages":[{"role":"system","content":"You are Cline."},{"role":"user","content":"Write release notes"}]}`,
			},
		},
		{
			name:     "Aider (headerless chat completions edit loop)",
			protocol: "chat_completions",
			route:    "/v1/chat/completions",
			model:    "deepseek-flash",
			useOAI:   true,
			turn1: turnSpec{
				path: "/v1/chat/completions",
				body: `{"model":"deepseek-flash","messages":[{"role":"system","content":"Act as an expert software developer."},{"role":"user","content":"Add sticky session test"}]}`,
			},
			turn2: turnSpec{
				path: "/v1/chat/completions",
				body: `{"model":"deepseek-flash","messages":[{"role":"system","content":"Act as an expert software developer."},{"role":"user","content":"Add sticky session test"},{"role":"assistant","content":"SEARCH/REPLACE"},{"role":"user","content":"Fix lint"}]}`,
			},
			other: turnSpec{
				path: "/v1/chat/completions",
				body: `{"model":"deepseek-flash","messages":[{"role":"system","content":"Act as an expert software developer."},{"role":"user","content":"Different task"}]}`,
			},
		},
		{
			name:     "DeepSeek Harness (reasoning_content replay without header)",
			protocol: "chat_completions",
			route:    "/v1/chat/completions",
			model:    "deepseek-flash",
			useOAI:   true,
			turn1: turnSpec{
				path: "/v1/chat/completions",
				body: `{"model":"deepseek-flash","messages":[{"role":"user","content":"Analyze latency"}]}`,
			},
			turn2: turnSpec{
				path: "/v1/chat/completions",
				body: `{"model":"deepseek-flash","messages":[{"role":"user","content":"Analyze latency"},{"role":"assistant","reasoning_content":"Thinking...","content":"Done"},{"role":"user","content":"Summarize"}]}`,
			},
			other: turnSpec{
				path: "/v1/chat/completions",
				body: `{"model":"deepseek-flash","messages":[{"role":"user","content":"Different prompt"}]}`,
			},
		},
		{
			name:     "Cursor / Continue / Goose / Zed (X-Conversation-ID)",
			protocol: "chat_completions",
			route:    "/v1/chat/completions",
			model:    "glm-5.4",
			useOAI:   true,
			turn1: turnSpec{
				path:    "/v1/chat/completions",
				headers: map[string]string{"X-Conversation-ID": "conv-zed-7"},
				body:    `{"model":"glm-5.4","messages":[{"role":"user","content":"Explain error"}]}`,
			},
			turn2: turnSpec{
				path:    "/v1/chat/completions",
				headers: map[string]string{"X-Conversation-ID": "conv-zed-7"},
				body:    `{"model":"glm-5.4","messages":[{"role":"user","content":"Explain error"},{"role":"assistant","content":"Here"},{"role":"user","content":"Patch it"}]}`,
			},
			other: turnSpec{
				path:    "/v1/chat/completions",
				headers: map[string]string{"X-Conversation-ID": "conv-zed-8"},
				body:    `{"model":"glm-5.4","messages":[{"role":"user","content":"Explain error"}]}`,
			},
		},
		{
			name:     "Pi / Gemini CLI (v1beta generateContent with X-Session-Affinity)",
			protocol: domain.PlatformGemini,
			route:    "/v1beta/models",
			model:    "gemini-2.5-flash",
			turn1: turnSpec{
				path:    "/v1beta/models/gemini-2.5-flash:streamGenerateContent",
				headers: map[string]string{"X-Session-Affinity": "gemini-pi-1"},
				body:    `{"contents":[{"role":"user","parts":[{"text":"Read config"}]}]}`,
			},
			turn2: turnSpec{
				path:    "/v1beta/models/gemini-2.5-flash:streamGenerateContent",
				headers: map[string]string{"X-Session-Affinity": "gemini-pi-1"},
				body:    `{"contents":[{"role":"user","parts":[{"text":"Read config"}]},{"role":"model","parts":[{"text":"OK"}]},{"role":"user","parts":[{"text":"Validate"}]}]}`,
			},
			other: turnSpec{
				path:    "/v1beta/models/gemini-2.5-flash:streamGenerateContent",
				headers: map[string]string{"X-Session-Affinity": "gemini-pi-2"},
				body:    `{"contents":[{"role":"user","parts":[{"text":"Read config"}]}]}`,
			},
		},
	}

	makeHash := func(t *testing.T, protocol, route, model string, useOAI bool, turn turnSpec) string {
		t.Helper()
		plan := service.NewGatewayRequestPlan(service.GatewayRequestSpec{
			UserID:         1,
			APIKeyID:       214,
			BillingGroupID: 2,
			Route:          route,
			Protocol:       protocol,
			Model:          model,
		})
		ctx := service.WithGatewayRequestPlan(service.WithAffinityBindingState(context.Background()), plan)
		req := httptest.NewRequest("POST", turn.path, bytes.NewBufferString(turn.body)).WithContext(ctx)
		for k, v := range turn.headers {
			req.Header.Set(k, v)
		}
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = req
		if useOAI {
			return oai.GenerateRequestSessionHash(c, []byte(turn.body))
		}
		parsed, err := service.ParseGatewayRequest(service.NewRequestBodyRef([]byte(turn.body)), protocol)
		require.NoError(t, err)
		return gw.GenerateRequestSessionHash(ctx, parsed, service.ExplicitRequestSessionID(c, []byte(turn.body)))
	}

	for _, tc := range harnesses {
		t.Run(tc.name, func(t *testing.T) {
			h1 := makeHash(t, tc.protocol, tc.route, tc.model, tc.useOAI, tc.turn1)
			h2 := makeHash(t, tc.protocol, tc.route, tc.model, tc.useOAI, tc.turn2)
			hOther := makeHash(t, tc.protocol, tc.route, tc.model, tc.useOAI, tc.other)

			require.True(t, service.IsV2AffinityKey(h1), "must generate a V2 affinity key")
			require.Equal(t, h1, h2, "multi-turn requests in the same harness session must hash identically")
			require.NotEqual(t, h1, hOther, "distinct sessions must not collide")
		})
	}
}

func TestOpenAIAttemptsNextExcludesPlatformOnCompatibilityFailover(t *testing.T) {
	attempts := newOpenAIAttempts(3)
	oai := service.NewOpenAIGatewayService(nil, nil, nil, nil, nil, nil, nil, &config.Config{}, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	account := &service.Account{ID: 19, Platform: service.PlatformWorkBuddy}
	failure := &service.UpstreamFailoverError{
		StatusCode:                400,
		ClientStatusCode:          400,
		ClientMessage:             "WorkBuddy rejected request",
		Reason:                    service.RequestCompatibilityRejectedReason,
		NextAccountAction:         service.NextAccountRetry,
		ExcludePlatformOnFailover: true,
	}

	decision := attempts.next(context.Background(), oai, account, failure, true, "")
	require.Equal(t, "switch_account", string(decision.Action))
	require.Contains(t, attempts.FailedAccountIDs, int64(19))
	require.Contains(t, attempts.FailedPlatforms, service.PlatformWorkBuddy)
}

func TestOpenAIAttemptsKeepsSameAccountRetryDuringOAuth429Storm(t *testing.T) {
	attempts := newOpenAIAttempts(10)
	attempts.SwitchCount = 3
	oai := service.NewOpenAIGatewayService(nil, nil, nil, nil, nil, nil, nil, &config.Config{}, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	account := &service.Account{ID: 22, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth}
	failure := &service.UpstreamFailoverError{
		StatusCode:               http.StatusTooManyRequests,
		RetryableOnSameAccount:   true,
		SameAccountRetryDeadline: time.Now().Add(time.Minute),
		SameAccountRetryDelay:    time.Millisecond,
	}

	decision := attempts.next(context.Background(), oai, account, failure, true, "")
	require.Equal(t, "retry_same_account", string(decision.Action))
	require.Equal(t, 3, attempts.SwitchCount)
}

func TestOpenAIAttemptsStopsOAuth429StormOnlyAfterSwitch(t *testing.T) {
	attempts := newOpenAIAttempts(10)
	attempts.SwitchCount = 2
	oai := service.NewOpenAIGatewayService(nil, nil, nil, nil, nil, nil, nil, &config.Config{}, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	account := &service.Account{ID: 23, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth}
	failure := &service.UpstreamFailoverError{StatusCode: http.StatusTooManyRequests}

	decision := attempts.next(context.Background(), oai, account, failure, false, "")
	require.Equal(t, "stop", string(decision.Action))
	require.Equal(t, "oauth_switch_limit", decision.Reason)
	require.Equal(t, 3, attempts.SwitchCount)
}
