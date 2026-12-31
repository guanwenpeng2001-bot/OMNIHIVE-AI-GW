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
	"github.com/tidwall/gjson"
)

func TestGeminiForwardAsChatCompletionsRejectsErrorEnvelope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	upstreamBody := `{"error":{"code":400,"message":"invalid tool schema","status":"INVALID_ARGUMENT"}}`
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
	require.Error(t, err)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Contains(t, rec.Body.String(), `"error"`)
	require.NotContains(t, rec.Body.String(), `"finish_reason":"stop"`)
}

func TestGeminiChatCompletionsStreamSurfacesErrorEnvelope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	upstream := `data: {"error":{"code":503,"message":"The model is overloaded.","status":"UNAVAILABLE"}}` + "\n\n"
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
	require.EqualError(t, err, "The model is overloaded.")
	require.Contains(t, rec.Body.String(), `"message":"The model is overloaded."`)
	require.NotContains(t, rec.Body.String(), "data: [DONE]")
}

func TestGeminiForwardAsChatCompletionsPreservesStopSequences(t *testing.T) {
	gin.SetMode(gin.TestMode)
	upstreamBody := `{"candidates":[{"content":{"parts":[{"text":"ok"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":1}}`
	stub := &geminiCompatHTTPUpstreamStub{response: &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(upstreamBody)),
	}}
	svc := &GeminiMessagesCompatService{httpUpstream: stub, cfg: &config.Config{}}
	account := &Account{
		ID: 201, Platform: PlatformGemini, Type: AccountTypeAPIKey,
		Credentials: map[string]any{"api_key": "gemini-api-key"}, Concurrency: 1,
	}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	body := []byte(`{"model":"gemini-2.5-flash","messages":[{"role":"user","content":"hi"}],"stop":["END"]}`)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))

	_, err := svc.ForwardAsChatCompletions(context.Background(), c, account, body)
	require.NoError(t, err)
	require.NotNil(t, stub.lastReq)
	require.NotNil(t, stub.lastReq.GetBody)
	rc, err := stub.lastReq.GetBody()
	require.NoError(t, err)
	raw, err := io.ReadAll(rc)
	require.NoError(t, err)
	require.Equal(t, "END", gjson.GetBytes(raw, "generationConfig.stopSequences.0").String())
}

func TestGeminiResponseToChatCompletionsRejectsErrorEnvelope(t *testing.T) {
	raw := []byte(`{"error":{"code":429,"message":"quota","status":"RESOURCE_EXHAUSTED"}}`)
	var geminiResp map[string]any
	require.NoError(t, json.Unmarshal(raw, &geminiResp))
	_, _, err := geminiResponseToChatCompletions(geminiResp, "gemini-test", raw, nil)
	require.EqualError(t, err, "upstream returned a Gemini error response")
}
