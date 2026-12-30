package service

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/config"
	"github.com/stretchr/testify/require"
)

func TestGeminiForwardNativeStreamKeepsObservedUsageOnReadError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	body := io.NopCloser(strings.NewReader("data: " + boundedGeminiChunk + "\n\n" + "data: " + strings.Repeat("x", 513)))
	svc := &GeminiMessagesCompatService{
		cfg: &config.Config{Gateway: config.GatewayConfig{MaxLineSize: 512}},
		httpUpstream: &geminiCompatHTTPUpstreamStub{response: &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"text/event-stream"}, "X-Request-Id": {"native-partial"}},
			Body:       body,
		}},
	}
	account := &Account{ID: 1, Platform: PlatformGemini, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "fixture"}}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1beta/models/gemini-2.5-pro:streamGenerateContent?alt=sse", nil)

	result, err := svc.ForwardNative(context.Background(), c, account, "gemini-2.5-pro", "streamGenerateContent", true, []byte(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`))

	require.ErrorIs(t, err, bufio.ErrTooLong)
	require.NotNil(t, result)
	require.True(t, result.UsageIncomplete)
	require.Equal(t, 10, result.Usage.InputTokens)
	require.Equal(t, 4, result.Usage.OutputTokens)
	require.Equal(t, "native-partial", result.RequestID)
	require.True(t, result.Stream)
}
