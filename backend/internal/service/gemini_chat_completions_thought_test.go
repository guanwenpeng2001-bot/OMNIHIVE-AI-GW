//go:build unit

package service

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/config"
	"github.com/stretchr/testify/require"
)

func TestGeminiResponseToChatCompletionsKeepsThoughtsOutOfContent(t *testing.T) {
	raw := []byte(`{"candidates":[{"content":{"role":"model","parts":[{"text":"plan the answer","thought":true},{"text":"42"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":8,"candidatesTokenCount":1,"thoughtsTokenCount":4}}`)
	var geminiResp map[string]any
	require.NoError(t, json.Unmarshal(raw, &geminiResp))

	got, _, err := geminiResponseToChatCompletions(geminiResp, "gemini-test", raw, nil)
	require.NoError(t, err)
	require.Len(t, got.Choices, 1)
	var content string
	require.NoError(t, json.Unmarshal(got.Choices[0].Message.Content, &content))
	require.Equal(t, "42", content)
	require.Equal(t, "plan the answer", got.Choices[0].Message.ReasoningContent)
	require.Equal(t, "stop", got.Choices[0].FinishReason)
}

func TestGeminiChatCompletionsStreamSeparatesThoughtsFromContent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	upstream := `data: {"candidates":[{"content":{"parts":[{"text":"plan","thought":true}]}}]}` + "\n\n" +
		`data: {"candidates":[{"content":{"parts":[{"text":"answer"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":4,"candidatesTokenCount":1,"thoughtsTokenCount":1}}` + "\n\n"
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(nil))

	_, err := (&GeminiMessagesCompatService{cfg: &config.Config{}}).handleChatCompletionsStreamingResponseFromGemini(
		c,
		&http.Response{Body: io.NopCloser(strings.NewReader(upstream)), Header: make(http.Header)},
		time.Now(),
		"gemini-2.5-flash",
		nil,
		false,
		false,
	)
	require.NoError(t, err)
	body := rec.Body.String()
	require.Contains(t, body, `"reasoning_content":"plan"`)
	require.Contains(t, body, `"content":"answer"`)
	require.NotContains(t, body, `"content":"plan"`)
}

func TestGeminiChatCompletionsStreamKeepsGeneratedImages(t *testing.T) {
	gin.SetMode(gin.TestMode)
	upstream := `data: {"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":"aW1hZ2U="}}]}}]}` + "\n\n" +
		`data: {"candidates":[{"content":{"parts":[{"fileData":{"mimeType":"image/png","fileUri":"https://example.com/img.png"}}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":4,"candidatesTokenCount":1}}` + "\n\n"
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(nil))

	_, err := (&GeminiMessagesCompatService{cfg: &config.Config{}}).handleChatCompletionsStreamingResponseFromGemini(
		c,
		&http.Response{Body: io.NopCloser(strings.NewReader(upstream)), Header: make(http.Header)},
		time.Now(),
		"gemini-2.5-flash",
		nil,
		false,
		false,
	)
	require.NoError(t, err)
	body := rec.Body.String()
	require.Contains(t, body, `![image](data:image/png;base64,aW1hZ2U=)`)
	require.Contains(t, body, `![image](https://example.com/img.png)`)
}

func TestGeminiForwardAsChatCompletionsMapsSafetyToContentFilter(t *testing.T) {
	gin.SetMode(gin.TestMode)
	upstreamBody := `{"candidates":[{"content":{"parts":[{"text":"blocked"}]},"finishReason":"SAFETY"}],"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":1}}`
	svc := &GeminiMessagesCompatService{
		httpUpstream: &geminiCompatHTTPUpstreamStub{response: &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(upstreamBody)),
		}},
		cfg: &config.Config{},
	}
	account := &Account{
		ID: 201, Platform: PlatformGemini, Type: AccountTypeAPIKey,
		Credentials: map[string]any{"api_key": "gemini-api-key"}, Concurrency: 1,
	}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	body := []byte(`{"model":"gemini-2.5-flash","messages":[{"role":"user","content":"hi"}]}`)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))

	_, err := svc.ForwardAsChatCompletions(context.Background(), c, account, body)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"finish_reason":"content_filter"`)
}

func TestGeminiChatCompletionsMalformedEmptyReplyIsBadGateway(t *testing.T) {
	raw := []byte(`{"candidates":[{"content":{"parts":[]},"finishReason":"MALFORMED_FUNCTION_CALL"}],"usageMetadata":{"promptTokenCount":3}}`)
	var geminiResp map[string]any
	require.NoError(t, json.Unmarshal(raw, &geminiResp))
	_, _, err := geminiResponseToChatCompletions(geminiResp, "gemini-test", raw, nil)
	require.EqualError(t, err, "upstream returned MALFORMED_FUNCTION_CALL")
}
