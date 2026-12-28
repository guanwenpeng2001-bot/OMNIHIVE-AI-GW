package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/config"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/core/scope"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/tlsfingerprint"
	"github.com/stretchr/testify/require"
)

func newOpenCodeSessionTestContext(t *testing.T, value string) *gin.Context {
	t.Helper()
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	if value != "" {
		c.Request.Header.Set(openCodeSessionHeader, value)
	}
	return c
}

func openCodeSessionTestService() *OpenAIGatewayService {
	return &OpenAIGatewayService{cfg: &config.Config{
		Security: config.SecurityConfig{
			URLAllowlist: config.URLAllowlistConfig{Enabled: false},
		},
	}}
}

func openCodeSessionTestAccount(baseURL string) *Account {
	return &Account{
		ID:       1,
		Platform: PlatformOpenAI,
		Type:     AccountTypeAPIKey,
		Credentials: map[string]any{
			"base_url":                   baseURL,
			credKeyHeaderOverrideEnabled: true,
			credKeyHeaderOverrides:       map[string]any{"x-opencode-session": "fixed-account-value"},
		},
	}
}

func requireSingleOpenCodeSessionHeader(t *testing.T, headers http.Header, want string) {
	t.Helper()
	count := 0
	for key, values := range headers {
		if strings.EqualFold(key, openCodeSessionHeader) {
			count += len(values)
			require.Equal(t, []string{want}, values)
		}
	}
	require.Equal(t, 1, count)
}

func TestApplyOpenCodeSessionHeaderTrustBoundary(t *testing.T) {
	tests := []struct {
		name      string
		account   *Account
		targetURL string
		incoming  string
		want      string
	}{
		{
			name:      "official origin",
			account:   openCodeSessionTestAccount("https://opencode.ai/zen/v1"),
			targetURL: "https://opencode.ai/zen/v1/chat/completions",
			incoming:  " conversation-123 ",
			want:      "conversation-123",
		},
		{
			name:      "lookalike origin",
			account:   openCodeSessionTestAccount("https://opencode.ai.evil.example/v1"),
			targetURL: "https://opencode.ai.evil.example/v1/responses",
			incoming:  "conversation-123",
		},
		{
			name:      "subdomain is not implicitly trusted",
			account:   openCodeSessionTestAccount("https://api.opencode.ai/v1"),
			targetURL: "https://api.opencode.ai/v1/responses",
			incoming:  "conversation-123",
		},
		{
			name:      "insecure official origin",
			account:   openCodeSessionTestAccount("http://opencode.ai/zen/v1"),
			targetURL: "http://opencode.ai/zen/v1/responses",
			incoming:  "conversation-123",
		},
		{
			name:      "missing caller value generates session on go endpoint",
			account:   openCodeSessionTestAccount("https://opencode.ai/zen/go/v1"),
			targetURL: "https://opencode.ai/zen/go/v1/responses",
			want:      "<generated>",
		},
		{
			name:      "zen endpoint does not invent a session",
			account:   openCodeSessionTestAccount("https://opencode.ai/zen/v1"),
			targetURL: "https://opencode.ai/zen/v1/responses",
		},
		{
			name:      "oauth account",
			account:   &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth},
			targetURL: "https://opencode.ai/zen/v1/responses",
			incoming:  "conversation-123",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			headers := make(http.Header)
			applyOpenCodeSessionHeader(newOpenCodeSessionTestContext(t, tt.incoming), tt.account, tt.targetURL, headers)
			got := headers.Get(openCodeSessionHeader)
			if tt.want == "<generated>" {
				require.NotEmpty(t, got)
				return
			}
			require.Equal(t, tt.want, got)
		})
	}
}

func TestApplyOpenCodeSessionHeaderOpenCodeGoAlwaysSetsSession(t *testing.T) {
	account := &Account{
		ID:       4,
		Platform: PlatformOpenCodeGo,
		Type:     AccountTypeAPIKey,
		Credentials: map[string]any{
			"base_url": "https://relay.example.com/v1",
		},
	}
	headers := make(http.Header)
	applyOpenCodeSessionHeader(newOpenCodeSessionTestContext(t, ""), account, "https://relay.example.com/v1/chat/completions", headers)
	require.NotEmpty(t, headers.Get(openCodeSessionHeader))
}

func TestOpenCodeSessionParentHeaderPassthrough(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tests := []struct {
		name      string
		platform  string
		targetURL string
		incoming  string
		existing  http.Header
		want      string
	}{
		{name: "official host without child session", targetURL: "https://opencode.ai/zen/v1/responses", incoming: "parent-123", want: "parent-123"},
		{name: "go account with custom relay", platform: PlatformOpenCodeGo, targetURL: "https://relay.example.com/v1/responses", incoming: "parent-123", want: "parent-123"},
		{name: "missing parent is never generated", platform: PlatformOpenCodeGo, targetURL: "https://opencode.ai/zen/go/v1/responses"},
		{name: "other upstream", targetURL: "https://api.openai.com/v1/responses", incoming: "parent-123"},
		{name: "lookalike host", targetURL: "https://opencode.ai.evil.example/v1/responses", incoming: "parent-123"},
		{name: "subdomain", targetURL: "https://api.opencode.ai/v1/responses", incoming: "parent-123"},
		{name: "insecure host", targetURL: "http://opencode.ai/zen/v1/responses", incoming: "parent-123"},
		{name: "whitespace sanitized", targetURL: "https://opencode.ai/zen/v1/responses", incoming: " parent-123 ", want: "parent-123"},
		{name: "control characters rejected", targetURL: "https://opencode.ai/zen/v1/responses", incoming: "parent\r\nInjected: value"},
		{name: "overlong value rejected", targetURL: "https://opencode.ai/zen/v1/responses", incoming: strings.Repeat("p", maxPersistedSessionIDLength+1)},
		{name: "existing override preserved", targetURL: "https://opencode.ai/zen/v1/responses", incoming: "parent-123", existing: http.Header{"x-opencode-parent-session-id": {"account-parent"}}, want: "account-parent"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			clientContext := newOpenCodeSessionTestContext(t, "")
			clientContext.Request.Header.Set("x-opencode-parent-session-id", test.incoming)
			headers := test.existing.Clone()
			if headers == nil {
				headers = make(http.Header)
			}
			account := &Account{Platform: test.platform, Type: AccountTypeAPIKey}
			applyOpenCodeSessionHeader(clientContext, account, test.targetURL, headers)
			require.Equal(t, test.want, getHeaderRaw(headers, "x-opencode-parent-session-id"))
			require.Equal(t, test.incoming, clientContext.GetHeader("x-opencode-parent-session-id"))
		})
	}
}

func TestOpenCodeSessionParentHeaderNilSafe(t *testing.T) {
	account := &Account{Platform: PlatformOpenCodeGo, Type: AccountTypeAPIKey}
	headers := make(http.Header)
	applyOpenCodeSessionHeader(nil, account, "https://opencode.ai/zen/go/v1/responses", headers)
	require.Empty(t, headers.Get(openCodeParentSessionHeader))
	applyOpenCodeParentSessionHeader(&gin.Context{}, account, "https://opencode.ai/zen/go/v1/responses", headers)
	applyOpenCodeParentSessionHeader(newOpenCodeSessionTestContext(t, ""), account, "https://opencode.ai/zen/go/v1/responses", nil)
}

func TestApplyOpenCodeSessionHeaderMapsCallerSessionID(t *testing.T) {
	account := &Account{Platform: PlatformOpenCodeGo, Type: AccountTypeAPIKey}
	c := newOpenCodeSessionTestContext(t, "")
	c.Request.Header.Set("session_id", "conv-from-client")
	headers := make(http.Header)
	applyOpenCodeSessionHeader(c, account, "https://opencode.ai/zen/go/v1/chat/completions", headers)
	require.Equal(t, "conv-from-client", headers.Get(openCodeSessionHeader))
}

func TestApplyOpenCodeSessionHeaderRejectsControlCharsInPromptCacheKey(t *testing.T) {
	account := &Account{Platform: PlatformOpenCodeGo, Type: AccountTypeAPIKey}
	body := []byte("{\"model\":\"glm-5.3\",\"prompt_cache_key\":\"a\\nb\",\"input\":\"hello\"}")
	headers := make(http.Header)
	applyOpenCodeSessionHeader(newOpenCodeSessionTestContext(t, ""), account, "https://opencode.ai/zen/go/v1/responses", headers, body)
	got := headers.Get(openCodeSessionHeader)
	require.NotEmpty(t, got)
	require.NotContains(t, got, "\n")
	require.NotEqual(t, "a\nb", got)
}

func TestApplyOpenCodeSessionHeaderUsesPromptCacheKeyInsteadOfRandomUUID(t *testing.T) {
	account := &Account{Platform: PlatformOpenCodeGo, Type: AccountTypeAPIKey}
	body := []byte(`{"model":"grok-4.6","prompt_cache_key":"kimi-session-42","input":"hello"}`)
	headers := make(http.Header)
	applyOpenCodeSessionHeader(newOpenCodeSessionTestContext(t, ""), account, "https://opencode.ai/zen/go/v1/responses", headers, body)
	require.Equal(t, "kimi-session-42", headers.Get(openCodeSessionHeader))

	headers2 := make(http.Header)
	laterTurn := []byte(`{"model":"grok-4.6","prompt_cache_key":"kimi-session-42","input":"follow up"}`)
	applyOpenCodeSessionHeader(newOpenCodeSessionTestContext(t, ""), account, "https://opencode.ai/zen/go/v1/responses", headers2, laterTurn)
	require.Equal(t, headers.Get(openCodeSessionHeader), headers2.Get(openCodeSessionHeader))
}

func TestApplyOpenCodeSessionHeaderUsesAnthropicMetadataUserID(t *testing.T) {
	account := &Account{Platform: PlatformOpenCodeGo, Type: AccountTypeAPIKey}
	body := []byte(`{"model":"minimax-m3","metadata":{"user_id":"coding-agent-session"},"messages":[{"role":"user","content":"hi"}]}`)
	headers := make(http.Header)
	applyOpenCodeSessionHeader(newOpenCodeSessionTestContext(t, ""), account, "https://opencode.ai/zen/go/v1/messages", headers, body)
	require.Equal(t, "coding-agent-session", headers.Get(openCodeSessionHeader))
}

func TestApplyOpenCodeSessionHeaderUnwrapsClaudeCodeMetadataSessionJSON(t *testing.T) {
	account := &Account{Platform: PlatformOpenCodeGo, Type: AccountTypeAPIKey}
	body := []byte(`{"model":"claude-sonnet-4","metadata":{"user_id":"{\"session_id\":\"meta-session-xyz\"}"},"messages":[]}`)
	headers := make(http.Header)
	applyOpenCodeSessionHeader(newOpenCodeSessionTestContext(t, ""), account, "https://opencode.ai/zen/go/v1/messages", headers, body)
	require.Equal(t, "meta-session-xyz", headers.Get(openCodeSessionHeader))
}

func TestApplyOpenCodeSessionHeaderBodyBeatsGeneratedUUIDAndLosesToCallerHeader(t *testing.T) {
	account := &Account{Platform: PlatformOpenCodeGo, Type: AccountTypeAPIKey}
	body := []byte(`{"prompt_cache_key":"from-body"}`)

	headers := make(http.Header)
	applyOpenCodeSessionHeader(newOpenCodeSessionTestContext(t, "from-header"), account, "https://opencode.ai/zen/go/v1/responses", headers, body)
	require.Equal(t, "from-header", headers.Get(openCodeSessionHeader))

	converted := []byte(`{"model":"minimax-m3","messages":[]}`)
	headers2 := make(http.Header)
	applyOpenCodeSessionHeader(newOpenCodeSessionTestContext(t, ""), account, "https://opencode.ai/zen/go/v1/messages", headers2, converted, body)
	require.Equal(t, "from-body", headers2.Get(openCodeSessionHeader))
}

func TestApplyOpenCodeSessionHeaderUsesRememberedInboundBodyAfterConversion(t *testing.T) {
	account := &Account{Platform: PlatformOpenCodeGo, Type: AccountTypeAPIKey}

	c := newOpenCodeSessionTestContext(t, "")
	rememberOpenCodeInboundBody(c, []byte(`{"model":"gpt-5","prompt_cache_key":"inbound-responses-session","input":"hello"}`))
	headers := make(http.Header)
	convertedCC := []byte(`{"model":"deepseek-v4-flash","messages":[{"role":"user","content":"hello"}]}`)
	applyOpenCodeSessionHeader(c, account, "https://opencode.ai/zen/go/v1/chat/completions", headers, convertedCC)
	require.Equal(t, "inbound-responses-session", headers.Get(openCodeSessionHeader))

	c2 := newOpenCodeSessionTestContext(t, "")
	rememberOpenCodeInboundBody(c2, []byte(`{"model":"grok-4.6","metadata":{"user_id":"inbound-messages-session"},"messages":[{"role":"user","content":"hi"}]}`))
	headers2 := make(http.Header)
	convertedResponses := []byte(`{"model":"grok-4.6","input":"hi"}`)
	applyOpenCodeSessionHeader(c2, account, "https://opencode.ai/zen/go/v1/responses", headers2, convertedResponses)
	require.Equal(t, "inbound-messages-session", headers2.Get(openCodeSessionHeader))
}

func TestOpenCodeSessionIDFromPayloadIgnoresEmptyBody(t *testing.T) {
	require.Empty(t, openCodeSessionIDFromPayload(nil))
	require.Empty(t, openCodeSessionIDFromPayload([]byte(`{"model":"gpt-5"}`)))
}

func TestOpenCodeSessionForwardedByResponsesBuildersAfterAccountOverride(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc := openCodeSessionTestService()
	account := openCodeSessionTestAccount("https://opencode.ai/zen/v1")
	body := []byte(`{"model":"gpt-5","input":"hello"}`)

	tests := []struct {
		name  string
		build func(*gin.Context) (*http.Request, error)
	}{
		{
			name: "normal responses",
			build: func(c *gin.Context) (*http.Request, error) {
				return svc.buildUpstreamRequest(context.Background(), c, account, body, "token", false, "", false)
			},
		},
		{
			name: "passthrough responses",
			build: func(c *gin.Context) (*http.Request, error) {
				return svc.buildUpstreamRequestOpenAIPassthrough(context.Background(), c, account, body, "token")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newOpenCodeSessionTestContext(t, "conversation-456")
			c.Request.Header.Set("x-opencode-parent-session-id", "parent-conversation-456")
			req, err := tt.build(c)
			require.NoError(t, err)
			requireSingleOpenCodeSessionHeader(t, req.Header, "conversation-456")
			require.Equal(t, "parent-conversation-456", req.Header.Get("x-opencode-parent-session-id"))
		})
	}
}

func TestOpenCodeSessionForwardedFromPromptCacheKeyWithoutCallerHeader(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc := openCodeSessionTestService()
	account := &Account{
		ID:       1,
		Platform: PlatformOpenCodeGo,
		Type:     AccountTypeAPIKey,
		Credentials: map[string]any{
			"base_url": "https://opencode.ai/zen/go/v1",
		},
	}
	c := newOpenCodeSessionTestContext(t, "")
	body := []byte(`{"model":"gpt-5","prompt_cache_key":"stable-cache-key","input":"hello"}`)
	req, err := svc.buildUpstreamRequest(context.Background(), c, account, body, "token", false, "", false)
	require.NoError(t, err)
	requireSingleOpenCodeSessionHeader(t, req.Header, "stable-cache-key")
}

func TestOpenCodeSessionMissingCallerValueKeepsExistingOverrideBehavior(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc := openCodeSessionTestService()
	account := openCodeSessionTestAccount("https://opencode.ai/zen/v1")
	c := newOpenCodeSessionTestContext(t, "")

	req, err := svc.buildUpstreamRequest(
		context.Background(), c, account,
		[]byte(`{"model":"gpt-5","input":"hello"}`), "token", false, "", false,
	)
	require.NoError(t, err)
	require.Equal(t, "fixed-account-value", getHeaderRaw(req.Header, "x-opencode-session"))
}

type openCodeSessionHTTPUpstream struct {
	request *http.Request
}

func (u *openCodeSessionHTTPUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	u.request = req
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(`{}`)),
	}, nil
}

func (u *openCodeSessionHTTPUpstream) DoWithTLS(req *http.Request, proxyURL string, accountID int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, proxyURL, accountID, concurrency)
}

func TestApplyOpenCodeUpstreamUserAgent(t *testing.T) {
	tests := []struct {
		name      string
		account   *Account
		targetURL string
		seed      string
		want      string
	}{
		{
			name:      "opencode go account canonicalizes passthrough UA",
			account:   &Account{Platform: PlatformOpenCodeGo, Type: AccountTypeAPIKey},
			targetURL: "https://opencode.ai/zen/go/v1/chat/completions",
			seed:      "Python-urllib/3.13",
			want:      openCodeUpstreamUserAgent,
		},
		{
			name:      "opencode go account canonicalizes on custom relay too",
			account:   &Account{Platform: PlatformOpenCodeGo, Type: AccountTypeAPIKey},
			targetURL: "https://relay.example.com/v1/chat/completions",
			seed:      "Python-urllib/3.13",
			want:      openCodeUpstreamUserAgent,
		},
		{
			name:      "non-opencode account targeting official host",
			account:   &Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey},
			targetURL: "https://opencode.ai/zen/go/v1/responses",
			seed:      "Python-urllib/3.13",
			want:      openCodeUpstreamUserAgent,
		},
		{
			name:      "official command code host uses canonical Codex UA",
			account:   &Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey},
			targetURL: "https://api.commandcode.ai/provider/v1/responses",
			seed:      "Python-urllib/3.13",
			want:      CodexCanonicalUserAgent(),
		},
		{
			name:      "command code lookalike host keeps client UA",
			account:   &Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey},
			targetURL: "https://api.commandcode.ai.evil.example/provider/v1/responses",
			seed:      "Python-urllib/3.13",
			want:      "Python-urllib/3.13",
		},
		{
			name:      "command code subdomain keeps client UA",
			account:   &Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey},
			targetURL: "https://proxy.api.commandcode.ai/provider/v1/responses",
			seed:      "Python-urllib/3.13",
			want:      "Python-urllib/3.13",
		},
		{
			name:      "insecure command code host keeps client UA",
			account:   &Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey},
			targetURL: "http://api.commandcode.ai/provider/v1/responses",
			seed:      "Python-urllib/3.13",
			want:      "Python-urllib/3.13",
		},
		{
			name:      "non-official account and host keeps client UA",
			account:   &Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey},
			targetURL: "https://api.openai.com/v1/chat/completions",
			seed:      "Python-urllib/3.13",
			want:      "Python-urllib/3.13",
		},
		{
			name:      "lookalike host does not count as official",
			account:   &Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey},
			targetURL: "https://opencode.ai.evil.example/v1/chat/completions",
			seed:      "Python-urllib/3.13",
			want:      "Python-urllib/3.13",
		},
		{
			name:      "missing UA is filled for opencode account",
			account:   &Account{Platform: PlatformOpenCodeGo, Type: AccountTypeAPIKey},
			targetURL: "https://opencode.ai/zen/go/v1/messages",
			want:      openCodeUpstreamUserAgent,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			headers := make(http.Header)
			if tt.seed != "" {
				headers.Set("User-Agent", tt.seed)
			}
			applyOpenCodeUpstreamUserAgent(tt.account, tt.targetURL, headers)
			require.Equal(t, tt.want, headers.Get("User-Agent"))
		})
	}
}

func TestApplyOpenCodeUpstreamUserAgentDropsNonCanonicalKeyVariants(t *testing.T) {
	headers := http.Header{"user-agent": []string{"Python-urllib/3.13"}}
	applyOpenCodeUpstreamUserAgent(&Account{Platform: PlatformOpenCodeGo, Type: AccountTypeAPIKey},
		"https://opencode.ai/zen/go/v1/chat/completions", headers)

	count := 0
	for key, values := range headers {
		if strings.EqualFold(key, "User-Agent") {
			count += len(values)
			require.Equal(t, []string{openCodeUpstreamUserAgent}, values)
		}
	}
	require.Equal(t, 1, count)
}

func TestApplyOpenCodeUpstreamUserAgentNilSafe(t *testing.T) {
	applyOpenCodeUpstreamUserAgent(&Account{Platform: PlatformOpenCodeGo, Type: AccountTypeAPIKey},
		"https://opencode.ai/zen/go/v1/chat/completions", nil)
}

func TestOpenCodeUpstreamUserAgentCanonicalizedAfterPassthrough(t *testing.T) {
	// 回归：客户端透传的编程库 UA（Python-urllib）会被 opencode.ai 前置
	// Cloudflare 以 error code 1010 拦截并计入账号 403 strike，导致健康账号
	// 被自动禁用。出站 UA 必须收敛为规范 opencode 客户端身份。
	gin.SetMode(gin.TestMode)
	svc := openCodeSessionTestService()
	account := &Account{
		ID:       1,
		Platform: PlatformOpenCodeGo,
		Type:     AccountTypeAPIKey,
		Credentials: map[string]any{
			"base_url": "https://opencode.ai/zen/go/v1",
		},
	}
	clientContext := newOpenCodeSessionTestContext(t, "")
	clientContext.Request.Header.Set("User-Agent", "Python-urllib/3.13")

	req, err := svc.buildUpstreamRequest(
		context.Background(), clientContext, account,
		[]byte(`{"model":"glm-5.3","input":"hello"}`), "token", false, "", false,
	)
	require.NoError(t, err)
	require.Equal(t, openCodeUpstreamUserAgent, req.Header.Get("User-Agent"))
}

func TestCommandCodeUpstreamUserAgentCanonicalizedAfterPassthrough(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc := openCodeSessionTestService()
	account := &Account{
		ID:       2,
		Platform: PlatformOpenAI,
		Type:     AccountTypeAPIKey,
		Credentials: map[string]any{
			"base_url": "https://api.commandcode.ai/provider/v1",
		},
	}
	clientContext := newOpenCodeSessionTestContext(t, "")
	clientContext.Request.Header.Set("User-Agent", "Python-urllib/3.13")

	req, err := svc.buildUpstreamRequest(
		context.Background(), clientContext, account,
		[]byte(`{"model":"gpt-5","input":"hello"}`), "token", false, "", false,
	)
	require.NoError(t, err)
	require.Equal(t, CodexCanonicalUserAgent(), req.Header.Get("User-Agent"))
}

func TestOpenCodeUpstreamUserAgentYieldsToExplicitAccountOverride(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc := openCodeSessionTestService()
	account := &Account{
		ID:       1,
		Platform: PlatformOpenCodeGo,
		Type:     AccountTypeAPIKey,
		Credentials: map[string]any{
			"base_url":                   "https://opencode.ai/zen/go/v1",
			credKeyHeaderOverrideEnabled: true,
			credKeyHeaderOverrides:       map[string]any{"user-agent": "custom-relay-agent/2.0"},
		},
	}
	clientContext := newOpenCodeSessionTestContext(t, "")
	clientContext.Request.Header.Set("User-Agent", "Python-urllib/3.13")

	req, err := svc.buildUpstreamRequest(
		context.Background(), clientContext, account,
		[]byte(`{"model":"glm-5.3","input":"hello"}`), "token", false, "", false,
	)
	require.NoError(t, err)
	require.Equal(t, "custom-relay-agent/2.0", req.Header.Get("User-Agent"))
}

func TestOpenCodeSessionForwardedByRawChatCompletionsAfterAccountOverride(t *testing.T) {
	gin.SetMode(gin.TestMode)
	upstream := &openCodeSessionHTTPUpstream{}
	svc := openCodeSessionTestService()
	svc.httpUpstream = upstream
	account := openCodeSessionTestAccount("https://opencode.ai/zen/v1")
	c := newOpenCodeSessionTestContext(t, "conversation-789")
	c.Request.Header.Set("x-opencode-parent-session-id", "parent-conversation-789")

	resp, err := svc.sendCCUpstreamRequest(
		context.Background(), c, account,
		"https://opencode.ai/zen/v1/chat/completions", []byte(`{"model":"gpt-5"}`),
		false, "token", "", "",
	)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	require.NotNil(t, upstream.request)
	require.Equal(t, openCodeUpstreamUserAgent, upstream.request.Header.Get("User-Agent"))
	requireSingleOpenCodeSessionHeader(t, upstream.request.Header, "conversation-789")
	require.Equal(t, "parent-conversation-789", upstream.request.Header.Get("x-opencode-parent-session-id"))
}

func TestOpenCodeNativeAnthropicUpstreamUserAgent(t *testing.T) {
	gateway := openCodeSessionTestService()
	account := openCodeSessionTestAccount("https://opencode.ai/zen/v1")
	clientContext := newOpenCodeSessionTestContext(t, "conversation-native")
	clientContext.Request.Header.Set("User-Agent", "Python-urllib/3.13")
	request, _, err := gateway.buildNativeAnthropicUpstreamRequest(
		context.Background(), clientContext, account,
		[]byte(`{"model":"claude-sonnet-4","max_tokens":16,"messages":[{"role":"user","content":"hello"}]}`),
		"token", "https://opencode.ai/zen/v1/messages",
	)
	require.NoError(t, err)
	require.Equal(t, openCodeUpstreamUserAgent, request.Header.Get("User-Agent"))
	require.Equal(t, "Python-urllib/3.13", clientContext.GetHeader("User-Agent"))
}

func TestOpenCodeSessionIsNotForwardedToOtherUpstreams(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc := openCodeSessionTestService()
	body := []byte(`{"model":"gpt-5","input":"hello"}`)

	for _, baseURL := range []string{
		"https://api.openai.com/v1",
		"https://opencode.ai.evil.example/v1",
		"https://api.opencode.ai/v1",
	} {
		t.Run(baseURL, func(t *testing.T) {
			account := &Account{
				ID:          1,
				Platform:    PlatformOpenAI,
				Type:        AccountTypeAPIKey,
				Credentials: map[string]any{"base_url": baseURL},
			}
			c := newOpenCodeSessionTestContext(t, "private-conversation")
			c.Request.Header.Set("x-opencode-parent-session-id", "private-parent")
			req, err := svc.buildUpstreamRequest(context.Background(), c, account, body, "token", false, "", false)
			require.NoError(t, err)
			require.Empty(t, req.Header.Get(openCodeSessionHeader))
			require.Empty(t, req.Header.Get("x-opencode-parent-session-id"))
		})
	}
}

func newCommandCodeSessionTestContext(t *testing.T, workspace, project, key int64) *gin.Context {
	t.Helper()
	c := newOpenCodeSessionTestContext(t, "")
	c.Request = c.Request.WithContext(scope.With(c.Request.Context(), scope.Authorized{
		WorkspaceID: workspace, ProjectID: project, KeyID: key,
	}))
	c.Set("api_key", &APIKey{ID: key, WorkspaceID: workspace})
	return c
}

func requireCommandCodeSession(t *testing.T, headers http.Header) string {
	t.Helper()
	var values []string
	for name, headerValues := range headers {
		if strings.EqualFold(name, "CommandCode-Session-Id") {
			values = append(values, headerValues...)
		}
	}
	require.Len(t, values, 1)
	require.Regexp(t, `^[ -~]{1,256}$`, values[0])
	require.NotEmpty(t, strings.TrimSpace(values[0]))
	return values[0]
}

func TestCommandCodeSessionInferenceRequests(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const baseURL = "https://api.commandcode.ai/provider/v1"
	const chatPath = "/provider/v1/chat/completions"
	const responsesPath = "/provider/v1/responses"
	const messagesPath = "/provider/v1/messages"
	const privateID = "private-customer-conversation"
	ctx := context.Background()
	svc := openCodeSessionTestService()
	upstream := &openCodeSessionHTTPUpstream{}
	svc.httpUpstream = upstream
	account := &Account{
		ID:          2,
		Platform:    PlatformCommandCode,
		Type:        AccountTypeAPIKey,
		Credentials: map[string]any{"base_url": baseURL},
	}
	responsesBody := []byte(`{"model":"gpt-5","input":"hello","prompt_cache_key":"private-customer-conversation"}`)
	var conversationID string
	for _, tt := range []struct {
		name, path string
		build      func(*gin.Context) (*http.Request, error)
	}{
		{"chat_completions", chatPath, func(c *gin.Context) (*http.Request, error) {
			c.Request.Header.Set("CommandCode-Session-Id", privateID)
			resp, err := svc.sendCCUpstreamRequest(ctx, c, account, "https://api.commandcode.ai"+chatPath,
				[]byte(`{"model":"gpt-5","messages":[{"role":"user","content":"hello"}]}`), false, "synthetic-token", "", "")
			if err != nil {
				return nil, err
			}
			return upstream.request, resp.Body.Close()
		}},
		{"responses", responsesPath, func(c *gin.Context) (*http.Request, error) {
			return svc.buildUpstreamRequest(ctx, c, account, responsesBody, "synthetic-token", false, "", false)
		}},
		{"responses_passthrough", responsesPath, func(c *gin.Context) (*http.Request, error) {
			rememberOpenCodeInboundBody(c, responsesBody)
			return svc.buildUpstreamRequestOpenAIPassthrough(ctx, c, account,
				[]byte(`{"model":"gpt-5","input":"hello"}`), "synthetic-token")
		}},
		{"messages", messagesPath, func(c *gin.Context) (*http.Request, error) {
			req, _, err := svc.buildNativeAnthropicUpstreamRequest(ctx, c, account,
				[]byte(`{"model":"claude-sonnet-4","max_tokens":16,"messages":[{"role":"user","content":"hello"}],"metadata":{"user_id":"{\"session_id\":\"private-customer-conversation\"}"}}`),
				"synthetic-token", "https://api.commandcode.ai"+messagesPath)
			return req, err
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req, err := tt.build(newCommandCodeSessionTestContext(t, 10, 20, 30))
			require.NoError(t, err)
			t.Cleanup(func() { _ = req.Body.Close() })
			require.Equal(t, tt.path, req.URL.Path)
			id := requireCommandCodeSession(t, req.Header)
			require.NotContains(t, id, privateID)
			if conversationID == "" {
				conversationID = id
			}
			require.Equal(t, conversationID, id)
		})
	}
}

func TestCommandCodeSessionBoundary(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const official = "https://api.commandcode.ai"
	const path = "/provider/v1/responses"
	apiKey := &Account{Platform: PlatformCommandCode, Type: AccountTypeAPIKey}
	for _, tt := range []struct {
		name, target string
		account      *Account
	}{
		{"wrong_host", "https://relay.example" + path, apiKey},
		{"lookalike_host", "https://api.commandcode.ai.relay.example" + path, apiKey},
		{"subdomain", "https://relay.api.commandcode.ai" + path, apiKey},
		{"http", "http://api.commandcode.ai" + path, apiKey},
		{"non_https_port", "https://api.commandcode.ai:8443" + path, apiKey},
		{"userinfo", "https://example@api.commandcode.ai" + path, apiKey},
		{"malformed_url", "https://api.commandcode.ai:bad" + path, apiKey},
		{"models", official + "/provider/v1/models", apiKey},
		{"embeddings", official + "/provider/v1/embeddings", apiKey},
		{"count_tokens", official + "/provider/v1/messages/count_tokens", apiKey},
		{"compact", official + path + "/compact", apiKey},
		{"encoded_alias", official + "/provider/v1/%72esponses", apiKey},
		{"other_prefix", official + "/private" + path, apiKey},
		{"oauth", official + path, &Account{Platform: PlatformCommandCode, Type: AccountTypeOAuth}},
		{"nil_account", official + path, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := newCommandCodeSessionTestContext(t, 10, 20, 30)
			c.Request.Header.Set("CommandCode-Session-Id", "private-boundary-id")
			headers := http.Header{"X-Unrelated": {"preserve"}}
			applyOpenCodeSessionHeader(c, tt.account, tt.target, headers)
			require.Equal(t, http.Header{"X-Unrelated": {"preserve"}}, headers)
		})
	}
	t.Run("official_default_port_with_query", func(t *testing.T) {
		headers := http.Header{}
		applyOpenCodeSessionHeader(nil, apiKey, "https://API.COMMANDCODE.AI:443"+path+"?test=1", headers)
		requireCommandCodeSession(t, headers)
	})
}

func TestCommandCodeSessionScopeAndRetries(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const target = "https://api.commandcode.ai/provider/v1/responses"
	account := &Account{ID: 1, Type: AccountTypeAPIKey}
	build := func(t *testing.T, c *gin.Context, a *Account, body string) string {
		t.Helper()
		headers := http.Header{}
		applyOpenCodeSessionHeader(c, a, target, headers, []byte(body))
		return requireCommandCodeSession(t, headers)
	}
	first := newCommandCodeSessionTestContext(t, 10, 20, 30)
	first.Request.Header.Set("X-Claude-Code-Session-Id", "shared-private-id")
	id := build(t, first, account, `{"input":"first turn"}`)
	require.NotContains(t, id, "shared-private-id")
	require.Equal(t, id, build(t, first, &Account{ID: 2, Type: AccountTypeAPIKey}, `{"input":"retry"}`))
	for _, tt := range []struct {
		name               string
		workspace, project int64
		key                int64
		body               string
		same               bool
	}{
		{"later_turn", 10, 20, 30, `{"prompt_cache_key":"shared-private-id","input":"second turn"}`, true},
		{"other_project", 10, 21, 30, `{"prompt_cache_key":"shared-private-id"}`, false},
		{"other_workspace", 11, 20, 30, `{"prompt_cache_key":"shared-private-id"}`, false},
		{"other_key", 10, 20, 31, `{"prompt_cache_key":"shared-private-id"}`, false},
		{"other_conversation", 10, 20, 30, `{"prompt_cache_key":"different-id"}`, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			later := build(t, newCommandCodeSessionTestContext(t, tt.workspace, tt.project, tt.key), account, tt.body)
			require.Equal(t, tt.same, later == id)
		})
	}
	t.Run("legacy_key", func(t *testing.T) {
		legacy := func(key int64) *gin.Context {
			c := newOpenCodeSessionTestContext(t, "shared-private-id")
			c.Set("api_key", &APIKey{ID: key})
			return c
		}
		id := build(t, legacy(30), account, "")
		require.Equal(t, id, build(t, legacy(30), account, ""))
		require.NotEqual(t, id, build(t, legacy(31), account, ""))
	})
}

func TestCommandCodeSessionOverride(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const target = "https://api.commandcode.ai/provider/v1/responses"
	t.Run("account_override_at_max_length", func(t *testing.T) {
		override := strings.Repeat("o", 256)
		account := &Account{
			Platform: PlatformCommandCode,
			Type:     AccountTypeAPIKey,
			Credentials: map[string]any{
				"base_url":                   "https://api.commandcode.ai/provider/v1",
				credKeyHeaderOverrideEnabled: true,
				credKeyHeaderOverrides:       map[string]any{"commandcode-session-id": override},
			},
		}
		c := newCommandCodeSessionTestContext(t, 10, 20, 30)
		c.Request.Header.Set("CommandCode-Session-Id", "ignored-inbound")
		req, err := openCodeSessionTestService().buildUpstreamRequest(context.Background(), c, account,
			[]byte(`{"model":"gpt-5","prompt_cache_key":"ignored-body"}`), "synthetic-token", false, "", false)
		require.NoError(t, err)
		t.Cleanup(func() { _ = req.Body.Close() })
		require.Equal(t, override, requireCommandCodeSession(t, req.Header))
	})
	t.Run("folded_duplicates", func(t *testing.T) {
		headers := http.Header{
			"Commandcode-Session-Id": {"configured value", "extra value"},
			"commandcode-session-id": {"invalid\r\nvalue"},
		}
		applyOpenCodeSessionHeader(nil, &Account{Type: AccountTypeAPIKey}, target, headers)
		require.Equal(t, "configured value", requireCommandCodeSession(t, headers))
	})
	t.Run("invalid_override_uses_explicit_session", func(t *testing.T) {
		c := newCommandCodeSessionTestContext(t, 10, 20, 30)
		c.Request.Header.Set("Session-Id", "explicit-session")
		account := &Account{Type: AccountTypeAPIKey}
		headers := http.Header{"commandcode-session-id": {strings.Repeat("o", 257)}}
		applyOpenCodeSessionHeader(c, account, target, headers)
		want := http.Header{}
		applyOpenCodeSessionHeader(newCommandCodeSessionTestContextWithID(t, "explicit-session"), account, target, want)
		require.Equal(t, requireCommandCodeSession(t, want), requireCommandCodeSession(t, headers))
	})
}

func newCommandCodeSessionTestContextWithID(t *testing.T, id string) *gin.Context {
	t.Helper()
	c := newCommandCodeSessionTestContext(t, 10, 20, 30)
	c.Request.Header.Set("Session-Id", id)
	return c
}

func TestCommandCodeSessionFallback(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const target = "https://api.commandcode.ai/provider/v1/responses"
	body := []byte(`{"model":"gpt-5","input":[{"role":"user","content":"same prompt"}],"previous_response_id":"resp_example"}`)
	account := &Account{Type: AccountTypeAPIKey}
	build := func(t *testing.T, c *gin.Context) string {
		t.Helper()
		headers := http.Header{}
		applyOpenCodeSessionHeader(c, account, target, headers, body)
		id := requireCommandCodeSession(t, headers)
		require.Regexp(t, `^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`, id)
		return id
	}
	for _, tt := range []struct{ name, id string }{
		{"missing", ""},
		{"blank", "   "},
		{"control", "split\r\nvalue"},
		{"delete", "split\x7fvalue"},
		{"non_ascii", "non-ASCII-会话"},
		{"too_long", strings.Repeat("a", 257)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := newCommandCodeSessionTestContext(t, 10, 20, 30)
			c.Request.Header.Set("CommandCode-Session-Id", tt.id)
			first := build(t, c)
			require.Equal(t, first, build(t, c))
			later := newCommandCodeSessionTestContext(t, 10, 20, 30)
			later.Request.Header.Set("CommandCode-Session-Id", tt.id)
			require.NotEqual(t, first, build(t, later))
		})
	}
	t.Run("no_authenticated_scope", func(t *testing.T) {
		require.NotEqual(t, build(t, newOpenCodeSessionTestContext(t, "same-id")), build(t, newOpenCodeSessionTestContext(t, "same-id")))
	})
	t.Run("probe_without_context", func(t *testing.T) {
		require.NotEqual(t, build(t, nil), build(t, nil))
	})
}
