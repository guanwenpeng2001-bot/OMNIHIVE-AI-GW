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
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestCollectGeminiSSEKeepsImageOutputTokensAcrossUsageFrames(t *testing.T) {
	wire := strings.Join([]string{
		`data: {"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":"aW1hZ2U="}}]}}],"usageMetadata":{"promptTokenCount":4,"candidatesTokenCount":2,"candidatesTokensDetails":[{"modality":"IMAGE","tokenCount":1120}]}}`,
		`data: {"candidates":[{"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":4,"candidatesTokenCount":2}}`,
		``,
	}, "\n\n")

	_, usage, err := collectGeminiSSE(nil, strings.NewReader(wire), false)
	require.NoError(t, err)
	require.Equal(t, 1120, usage.ImageOutputTokens)
	require.Equal(t, 2, usage.OutputTokens)
}

func TestPreferGeminiObservedUsageKeepsConvertedImageTokens(t *testing.T) {
	converted := &ClaudeUsage{InputTokens: 4, OutputTokens: 2, ImageOutputTokens: 1120}
	streamed := &ClaudeUsage{InputTokens: 4, OutputTokens: 2}
	got := preferGeminiObservedUsage(converted, streamed)
	require.Equal(t, 1120, got.ImageOutputTokens)
}

func TestGeminiResponsesKeepsHTTPSImagesAndReasoningReplay(t *testing.T) {
	reply := `{"candidates":[{"content":{"parts":[{"text":"ok"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":4,"candidatesTokenCount":1}}`
	svc, upstream, account := geminiResponsesFixture(t, io.NopCloser(strings.NewReader(reply)), false)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	body := []byte(`{"model":"gemini-2.5-flash","input":[{"role":"user","content":[{"type":"input_text","text":"look"},{"type":"input_image","image_url":"https://example.com/image.png"},{"type":"input_image","image_url":{"url":"https://example.com/object.png"}},{"type":"input_file","filename":"note.pdf","file_data":"data:application/pdf;base64,JVBERi0="}]},{"type":"reasoning","summary":[{"type":"summary_text","text":"plan"}],"encrypted_content":"sig-gemini-1"},{"role":"assistant","content":[{"type":"output_text","text":"done"}]},{"type":"function_call","call_id":"call_1","name":"lookup","arguments":"{}"},{"type":"function_call_output","call_id":"call_1","output":[{"type":"input_text","text":"see"},{"type":"input_image","image_url":"https://example.com/tool.png"}]}]}`)
	_, err := svc.ForwardAsResponses(context.Background(), c, account, body, "public")
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, 1, upstream.calls)

	sent, err := io.ReadAll(upstream.lastReq.Body)
	require.NoError(t, err)
	require.Contains(t, string(sent), `"fileUri":"https://example.com/image.png"`)
	require.Contains(t, string(sent), `"fileUri":"https://example.com/object.png"`)
	require.Contains(t, string(sent), `"fileUri":"https://example.com/tool.png"`)
	require.Contains(t, string(sent), `"thoughtSignature":"sig-gemini-1"`)
	require.Equal(t, "plan", gjson.GetBytes(sent, `contents.#(role=="model").parts.#(thought==true).text`).String())
}
