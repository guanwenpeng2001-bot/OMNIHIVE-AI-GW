//go:build unit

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
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const anthropicHistoryWithGeminiSignatureAndSearch = `{"model":"claude-sonnet-4-6","max_tokens":32,"messages":[` +
	`{"role":"user","content":[{"type":"text","text":"search the weather"}]},` +
	`{"role":"assistant","content":[` +
	`{"type":"server_tool_use","id":"srvtoolu_ws_0123456789abcdef","name":"web_search","input":{"query":"weather"}},` +
	`{"type":"web_search_tool_result","tool_use_id":"srvtoolu_ws_0123456789abcdef","content":[{"type":"web_search_result","url":"https://example.com","title":"Weather"}]},` +
	`{"type":"tool_use","id":"toolu_1","name":"lookup","input":{"q":"weather"},"signature":"gemini-thought"},` +
	`{"type":"text","text":"Here are the search results for \"weather\":"}]},` +
	`{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"sunny"},{"type":"text","text":"thanks"}]}]}`

func TestForwardCountTokens_StripsEmulatedSearchAndToolUseSignature(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages/count_tokens", nil)

	upstream := &anthropicHTTPUpstreamRecorder{
		resp: &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"input_tokens":12}`)),
		},
	}
	svc := &GatewayService{
		cfg:              &config.Config{Gateway: config.GatewayConfig{MaxLineSize: defaultMaxLineSize}},
		httpUpstream:     upstream,
		rateLimitService: &RateLimitService{},
	}
	account := &Account{
		ID:          501,
		Name:        "count-tokens-history",
		Platform:    PlatformAnthropic,
		Type:        AccountTypeAPIKey,
		Concurrency: 1,
		Credentials: map[string]any{"api_key": "upstream-anthropic-key"},
		Status:      StatusActive,
		Schedulable: true,
	}
	parsed := &ParsedRequest{Body: NewRequestBodyRef([]byte(anthropicHistoryWithGeminiSignatureAndSearch)), Model: "claude-sonnet-4-6"}

	require.NoError(t, svc.ForwardCountTokens(context.Background(), c, account, parsed))
	require.NotContains(t, string(upstream.lastBody), "srvtoolu_ws_")
	require.NotContains(t, string(upstream.lastBody), "gemini-thought")
	require.Contains(t, string(upstream.lastBody), "Here are the search results")
	require.Equal(t, "lookup", gjson.GetBytes(upstream.lastBody, "messages.1.content.0.name").String())
}

func TestForwardCountTokensPassthrough_StripsEmulatedSearchHistory(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages/count_tokens", nil)

	upstream := &anthropicHTTPUpstreamRecorder{
		resp: &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"input_tokens":9}`)),
		},
	}
	svc := &GatewayService{
		cfg:              &config.Config{Gateway: config.GatewayConfig{MaxLineSize: defaultMaxLineSize}},
		httpUpstream:     upstream,
		rateLimitService: &RateLimitService{},
	}
	account := newAnthropicAPIKeyAccountForTest()
	parsed := &ParsedRequest{Body: NewRequestBodyRef([]byte(anthropicHistoryWithGeminiSignatureAndSearch)), Model: "claude-sonnet-4-6"}

	require.NoError(t, svc.ForwardCountTokens(context.Background(), c, account, parsed))
	require.NotContains(t, string(upstream.lastBody), "srvtoolu_ws_")
	require.NotContains(t, string(upstream.lastBody), "gemini-thought")
}

func TestBuildBedrockAdapterRequest_StripsEmulatedSearchAndToolUseSignature(t *testing.T) {
	account := &Account{Credentials: map[string]any{"api_key": "fixture-runtime-key", "aws_region": "us-east-1"}}
	request, err := BuildBedrockAdapterRequest(context.Background(), account, "anthropic.claude-sonnet-4-6-v1", []byte(anthropicHistoryWithGeminiSignatureAndSearch), false, true, "")
	require.NoError(t, err)
	payload, err := io.ReadAll(request.Body)
	require.NoError(t, err)
	require.NoError(t, request.Body.Close())
	require.NotContains(t, string(payload), "srvtoolu_ws_")
	require.NotContains(t, string(payload), "gemini-thought")
	require.Contains(t, string(payload), "Here are the search results")
}
