//go:build unit

package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/config"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func commandCodeResponsesTestAccount() *Account {
	return &Account{
		ID:          46,
		Name:        "commandcode-test",
		Platform:    PlatformCommandCode,
		Type:        AccountTypeAPIKey,
		Concurrency: 2,
		Credentials: map[string]any{
			"api_key":  "sk-commandcode-test",
			"base_url": DefaultCommandCodeBaseURL,
			"protocol_rules": []any{
				map[string]any{"pattern": "deepseek/*", "protocol": APIProtocolResponses},
			},
		},
	}
}

func okResponsesSSEResponse(model string) *http.Response {
	sse := strings.Join([]string{
		`data: {"type":"response.completed","response":{"id":"resp_1","object":"response","model":"` + model + `","status":"completed","output":[{"type":"message","id":"msg_1","role":"assistant","status":"completed","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":100,"input_tokens_details":{"cached_tokens":80},"output_tokens":10,"total_tokens":110}}}`,
		"",
		"data: [DONE]",
		"",
	}, "\n")
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}, "x-request-id": []string{"rid_cc_cache"}},
		Body:       io.NopCloser(strings.NewReader(sse)),
	}
}

func TestCommandCodeChatToResponses_InjectsStableIsolatedPromptCacheKey(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)

	upstream := &httpUpstreamRecorder{responses: []*http.Response{
		okResponsesSSEResponse("deepseek/deepseek-v4.1-flash"),
		okResponsesSSEResponse("deepseek/deepseek-v4.1-flash"),
		okResponsesSSEResponse("deepseek/deepseek-v4.1-flash"),
		okResponsesSSEResponse("deepseek/deepseek-v4.1-flash"),
	}}
	svc := &OpenAIGatewayService{
		cfg:          &config.Config{Security: config.SecurityConfig{URLAllowlist: config.URLAllowlistConfig{Enabled: false}}},
		httpUpstream: upstream,
	}
	account := commandCodeResponsesTestAccount()

	turn1 := []byte(`{"model":"deepseek/deepseek-v4.1-flash","messages":[{"role":"system","content":"be concise"},{"role":"user","content":"thread A first message"}],"stream":false}`)
	turn2 := []byte(`{"model":"deepseek/deepseek-v4.1-flash","messages":[{"role":"system","content":"be concise"},{"role":"user","content":"thread A first message"},{"role":"assistant","content":"ok"},{"role":"user","content":"follow up"}],"stream":false}`)
	threadB := []byte(`{"model":"deepseek/deepseek-v4.1-flash","messages":[{"role":"system","content":"be concise"},{"role":"user","content":"thread B different topic"}],"stream":false}`)

	call := func(apiKeyID int64, body []byte) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Request.Header.Set("x-codex-turn-state", "leaked-codex-state")
		c.Request.Header.Set("originator", "codex_cli_rs")
		c.Set("api_key", &APIKey{ID: apiKeyID})
		_, err := svc.ForwardAsChatCompletions(context.Background(), c, account, body, "", "")
		require.NoError(t, err)
	}

	call(10, turn1)
	call(10, turn2)
	call(10, threadB)
	call(20, turn1)

	require.Len(t, upstream.bodies, 4)
	k1 := gjson.GetBytes(upstream.bodies[0], "prompt_cache_key").String()
	k2 := gjson.GetBytes(upstream.bodies[1], "prompt_cache_key").String()
	k3 := gjson.GetBytes(upstream.bodies[2], "prompt_cache_key").String()
	k4 := gjson.GetBytes(upstream.bodies[3], "prompt_cache_key").String()

	require.NotEmpty(t, k1, "Command Code Chat->Responses must inject prompt_cache_key")
	require.Equal(t, k1, k2, "consecutive turns of the same conversation must share prompt_cache_key")
	require.NotEqual(t, k1, k3, "parallel conversations with different first user messages must not collide")
	require.NotEqual(t, k1, k4, "different API keys with identical prompts must be tenant-isolated")

	require.Equal(t, generateSessionUUID(k1), upstream.requests[0].Header.Get("session_id"))
	require.Equal(t, upstream.requests[0].Header.Get("session_id"), upstream.requests[1].Header.Get("session_id"))
	require.Empty(t, upstream.requests[0].Header.Get("x-codex-turn-state"), "Codex-internal headers must not leak to Command Code")
	require.Empty(t, upstream.requests[0].Header.Get("originator"), "originator must not leak to Command Code")
}

func TestCommandCodeResponses_InjectsAndIsolatesPromptCacheKeyAndStripsCodexHeaders(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)

	upstream := &httpUpstreamRecorder{responses: []*http.Response{
		okResponsesSSEResponse("deepseek/deepseek-v4.1-flash"),
		okResponsesSSEResponse("deepseek/deepseek-v4.1-flash"),
		okResponsesSSEResponse("deepseek/deepseek-v4.1-flash"),
		okResponsesSSEResponse("deepseek/deepseek-v4.1-flash"),
	}}
	svc := &OpenAIGatewayService{
		cfg:          &config.Config{Security: config.SecurityConfig{URLAllowlist: config.URLAllowlistConfig{Enabled: false}}},
		httpUpstream: upstream,
	}
	account := commandCodeResponsesTestAccount()

	noKeyTurn1 := []byte(`{"model":"deepseek/deepseek-v4.1-flash","instructions":"sys","input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"hello"}]}],"stream":true}`)
	noKeyTurn2 := []byte(`{"model":"deepseek/deepseek-v4.1-flash","instructions":"sys","input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"hello"}]},{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]},{"type":"message","role":"user","content":[{"type":"input_text","text":"next"}]}],"stream":true}`)
	withSharedKey := []byte(`{"model":"deepseek/deepseek-v4.1-flash","prompt_cache_key":"shared-caller-key","instructions":"sys","input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"hello"}]}],"stream":true}`)

	call := func(apiKeyID int64, body []byte) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Request.Header.Set("x-codex-turn-state", "codex-blob")
		c.Request.Header.Set("x-codex-turn-metadata", "codex-meta")
		c.Request.Header.Set("x-codex-beta-features", "remote_compaction_v2")
		c.Request.Header.Set("originator", "codex_cli_rs")
		c.Set("api_key", &APIKey{ID: apiKeyID})
		_, err := svc.Forward(context.Background(), c, account, body)
		require.NoError(t, err)
	}

	call(11, noKeyTurn1)
	call(11, noKeyTurn2)
	call(11, withSharedKey)
	call(22, withSharedKey)

	require.Len(t, upstream.bodies, 4)
	k1 := gjson.GetBytes(upstream.bodies[0], "prompt_cache_key").String()
	k2 := gjson.GetBytes(upstream.bodies[1], "prompt_cache_key").String()
	k3 := gjson.GetBytes(upstream.bodies[2], "prompt_cache_key").String()
	k4 := gjson.GetBytes(upstream.bodies[3], "prompt_cache_key").String()

	require.NotEmpty(t, k1)
	require.Equal(t, k1, k2, "derived prompt_cache_key must stay stable across Responses turns")
	require.NotEqual(t, "shared-caller-key", k3, "caller prompt_cache_key must be tenant-isolated")
	require.NotEqual(t, k3, k4, "different API keys sending the same prompt_cache_key must not collide")
	require.Equal(t, generateSessionUUID(k3), upstream.requests[2].Header.Get("session_id"))

	for _, req := range upstream.requests {
		require.Empty(t, req.Header.Get("x-codex-turn-state"))
		require.Empty(t, req.Header.Get("x-codex-turn-metadata"))
		require.Empty(t, req.Header.Get("x-codex-beta-features"))
		require.Empty(t, req.Header.Get("originator"))
	}
}

func TestNativeDeepSeekResponsesDoesNotInjectPromptCacheKey(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)

	upstream := &httpUpstreamRecorder{responses: []*http.Response{
		okResponsesSSEResponse("deepseek-chat"),
	}}
	svc := &OpenAIGatewayService{
		cfg:          &config.Config{Security: config.SecurityConfig{URLAllowlist: config.URLAllowlistConfig{Enabled: false}}},
		httpUpstream: upstream,
	}
	account := &Account{
		ID:          1,
		Name:        "deepseek-direct",
		Platform:    PlatformDeepseek,
		Type:        AccountTypeAPIKey,
		Concurrency: 2,
		Credentials: map[string]any{
			"api_key":      "sk-deepseek-test",
			"base_url":     "https://api.deepseek.com",
			"api_protocol": APIProtocolResponses,
		},
	}
	body := []byte(`{"model":"deepseek-chat","input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"hello"}]}],"stream":true}`)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("api_key", &APIKey{ID: 5})

	_, err := svc.Forward(context.Background(), c, account, body)
	require.NoError(t, err)
	require.False(t, gjson.GetBytes(upstream.lastBody, "prompt_cache_key").Exists(), "native DeepSeek /v1/responses must not receive unsolicited prompt_cache_key")
}

func TestCommandCodeMessagesToResponses_InjectsIsolatedPromptCacheKeyForNonGPT(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)

	upstream := &httpUpstreamRecorder{responses: []*http.Response{
		okResponsesSSEResponse("deepseek/deepseek-v4.1-flash"),
		okResponsesSSEResponse("deepseek/deepseek-v4.1-flash"),
	}}
	svc := &OpenAIGatewayService{
		cfg:          &config.Config{Security: config.SecurityConfig{URLAllowlist: config.URLAllowlistConfig{Enabled: false}}},
		httpUpstream: upstream,
	}
	account := commandCodeResponsesTestAccount()

	turn1 := []byte(`{"model":"deepseek/deepseek-v4.1-flash","max_tokens":64,"messages":[{"role":"user","content":"hello"}],"stream":false}`)
	turn2 := []byte(`{"model":"deepseek/deepseek-v4.1-flash","max_tokens":64,"messages":[{"role":"user","content":"hello"},{"role":"assistant","content":"ok"},{"role":"user","content":"more"}],"stream":false}`)

	for _, b := range [][]byte{turn1, turn2} {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", bytes.NewReader(b))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Request.Header.Set(claudeCodeSessionIDHeader, "cc-sess-abc")
		c.Set("api_key", &APIKey{ID: 7})
		_, err := svc.ForwardAsAnthropic(context.Background(), c, account, b, "", "")
		require.NoError(t, err)
	}

	require.Len(t, upstream.bodies, 2)
	k1 := gjson.GetBytes(upstream.bodies[0], "prompt_cache_key").String()
	k2 := gjson.GetBytes(upstream.bodies[1], "prompt_cache_key").String()
	require.NotEmpty(t, k1)
	require.Equal(t, k1, k2)
	require.NotEqual(t, "cc-sess-abc", k1, "session key must be tenant-isolated")
	require.Equal(t, generateSessionUUID(k1), upstream.requests[0].Header.Get("session_id"))
}

func TestCommandCodeIndependentRequestsWithTheSamePrompt(t *testing.T) {
	const model = "deepseek/deepseek-v4.1-flash"
	for _, path := range []string{"/v1/chat/completions", "/v1/responses", "/v1/messages"} {
		t.Run(path, func(t *testing.T) {
			upstream := &httpUpstreamRecorder{responses: []*http.Response{
				okResponsesSSEResponse(model), okResponsesSSEResponse(model),
			}}
			svc := openCodeSessionTestService()
			svc.httpUpstream = upstream
			account := commandCodeResponsesTestAccount()
			body := []byte(`{"model":"deepseek/deepseek-v4.1-flash","max_tokens":64,"messages":[{"role":"user","content":"hello"}],"stream":false}`)
			if path == "/v1/responses" {
				body = []byte(`{"model":"deepseek/deepseek-v4.1-flash","input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"hello"}]}],"stream":true}`)
			}
			for range 2 {
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
				c.Request.Header.Set("Content-Type", "application/json")
				c.Set("api_key", &APIKey{ID: 7})
				var err error
				switch path {
				case "/v1/messages":
					_, err = svc.ForwardAsAnthropic(t.Context(), c, account, body, "", "")
				case "/v1/responses":
					_, err = svc.Forward(t.Context(), c, account, body)
				default:
					_, err = svc.ForwardAsChatCompletions(t.Context(), c, account, body, "", "")
				}
				require.NoError(t, err)
			}
			require.Len(t, upstream.requests, 2)
			require.NotEqual(t, requireCommandCodeSession(t, upstream.requests[0].Header),
				requireCommandCodeSession(t, upstream.requests[1].Header))
		})
	}
}

func TestOpenCodeSessionFallbackUsesDeterministicContentSeed(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)

	account := &Account{Platform: PlatformOpenCodeGo, Type: AccountTypeAPIKey}
	turn1 := []byte(`{"model":"glm-5.4","messages":[{"role":"system","content":"sys"},{"role":"user","content":"start task"}]}`)
	turn2 := []byte(`{"model":"glm-5.4","messages":[{"role":"system","content":"sys"},{"role":"user","content":"start task"},{"role":"assistant","content":"done"},{"role":"user","content":"next step"}]}`)
	probe := []byte(`{"model":"glm-5.4","messages":[]}`)

	ctxFor := func(apiKeyID int64) *gin.Context {
		c := newOpenCodeSessionTestContext(t, "")
		c.Set("api_key", &APIKey{ID: apiKeyID})
		return c
	}

	h1 := make(http.Header)
	applyOpenCodeSessionHeader(ctxFor(3), account, "https://opencode.ai/zen/go/v1/chat/completions", h1, turn1)
	h2 := make(http.Header)
	applyOpenCodeSessionHeader(ctxFor(3), account, "https://opencode.ai/zen/go/v1/chat/completions", h2, turn2)
	hOtherTenant := make(http.Header)
	applyOpenCodeSessionHeader(ctxFor(4), account, "https://opencode.ai/zen/go/v1/chat/completions", hOtherTenant, turn1)
	hProbe1 := make(http.Header)
	applyOpenCodeSessionHeader(ctxFor(3), account, "https://opencode.ai/zen/go/v1/chat/completions", hProbe1, probe)
	hProbe2 := make(http.Header)
	applyOpenCodeSessionHeader(ctxFor(3), account, "https://opencode.ai/zen/go/v1/chat/completions", hProbe2, probe)

	require.NotEmpty(t, h1.Get(openCodeSessionHeader))
	require.Equal(t, h1.Get(openCodeSessionHeader), h2.Get(openCodeSessionHeader), "same conversation across turns must keep a stable X-OpenCode-Session")
	require.NotEqual(t, h1.Get(openCodeSessionHeader), hOtherTenant.Get(openCodeSessionHeader), "different API keys must not share X-OpenCode-Session")
	require.NotEmpty(t, hProbe1.Get(openCodeSessionHeader))
	require.NotEqual(t, hProbe1.Get(openCodeSessionHeader), hProbe2.Get(openCodeSessionHeader), "unanchored probe bodies must still fall back to fresh UUIDs")
}

func TestResponsesToAnthropicNativeAutoCache(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)

	anthropicSSE := strings.Join([]string{
		`event: message_start`,
		`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-sonnet-4-6","content":[],"stop_reason":null,"usage":{"input_tokens":10,"output_tokens":1,"cache_creation_input_tokens":50,"cache_read_input_tokens":0}}}`,
		"",
		`event: content_block_start`,
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		"",
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}`,
		"",
		`event: content_block_stop`,
		`data: {"type":"content_block_stop","index":0}`,
		"",
		`event: message_delta`,
		`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}`,
		"",
		`event: message_stop`,
		`data: {"type":"message_stop"}`,
		"",
	}, "\n")

	upstream := &httpUpstreamRecorder{resp: &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       io.NopCloser(strings.NewReader(anthropicSSE)),
	}}
	svc := &OpenAIGatewayService{
		cfg:          &config.Config{Security: config.SecurityConfig{URLAllowlist: config.URLAllowlistConfig{Enabled: false}}},
		httpUpstream: upstream,
	}
	account := &Account{
		ID:          46,
		Name:        "commandcode-claude",
		Platform:    PlatformCommandCode,
		Type:        AccountTypeAPIKey,
		Concurrency: 2,
		Credentials: map[string]any{
			"api_key":  "sk-commandcode-test",
			"base_url": DefaultCommandCodeBaseURL,
		},
	}

	body := []byte(`{"model":"claude-sonnet-4-6","instructions":"be helpful","input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}],"stream":false}`)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	_, err := svc.forwardResponsesViaNativeAnthropic(context.Background(), c, account, body, "")
	require.NoError(t, err)
	require.Equal(t, "ephemeral", gjson.GetBytes(upstream.lastBody, "cache_control.type").String(), "Responses->Anthropic APIKey Claude path must inject automatic cache_control")
}
