//go:build unit

package service

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestValidateGeminiTextReplyAcceptsImagesAndSignatureOnlyThinking(t *testing.T) {
	require.NoError(t, validateGeminiTextReply(map[string]any{
		"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{
			map[string]any{"thought": true, "thoughtSignature": "sig"},
		}}}},
	}))
	require.NoError(t, validateGeminiTextReply(map[string]any{
		"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{
			map[string]any{"inlineData": map[string]any{"mimeType": "image/png", "data": "aW1hZ2U="}},
			map[string]any{"fileData": map[string]any{"mimeType": "image/png", "fileUri": "https://example.com/img.png"}},
		}}}},
	}))
	require.EqualError(t, validateGeminiTextReply(map[string]any{
		"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{
			map[string]any{"executableCode": map[string]any{"language": "PYTHON", "code": "print(1)"}},
		}}}},
	}), "Gemini returned a content part that this text bridge cannot represent")
}

func TestGeminiMessagesNonStreamKeepsGeneratedImagesAndSignatureOnlyThinking(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

	_, err := (&GeminiMessagesCompatService{}).handleNonStreamingResponse(c, &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(`{"candidates":[{"content":{"parts":[{"thought":true,"thoughtSignature":"sig-only"},{"inlineData":{"mimeType":"image/png","data":"aW1hZ2U="}},{"fileData":{"mimeType":"image/png","fileUri":"https://example.com/img.png"}}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":4,"candidatesTokenCount":2}}`)),
	}, "gemini-2.5-flash", nil)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "thinking", gjson.Get(rec.Body.String(), "content.0.type").String())
	require.Equal(t, "sig-only", gjson.Get(rec.Body.String(), "content.0.signature").String())
	require.Contains(t, rec.Body.String(), `![image](data:image/png;base64,aW1hZ2U=)`)
	require.Contains(t, rec.Body.String(), `![image](https://example.com/img.png)`)
	require.NotContains(t, rec.Body.String(), "text bridge cannot represent")
	require.NotContains(t, rec.Body.String(), "unsupported Gemini response part")
}

func TestGeminiMessagesStreamKeepsGeneratedImagesAndSignatureOnlyThinking(t *testing.T) {
	gin.SetMode(gin.TestMode)
	upstream := `data: {"candidates":[{"content":{"parts":[{"thought":true,"thoughtSignature":"sig-only"}]}}]}` + "\n\n" +
		`data: {"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":"aW1hZ2U="}}]}}]}` + "\n\n" +
		`data: {"candidates":[{"content":{"parts":[{"fileData":{"mimeType":"image/png","fileUri":"https://example.com/img.png"}}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":4,"candidatesTokenCount":2}}` + "\n\n"
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

	_, err := (&GeminiMessagesCompatService{}).handleStreamingResponse(c, &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(upstream)),
	}, time.Now(), "gemini-2.5-flash", nil)
	require.NoError(t, err)
	body := rec.Body.String()
	require.Contains(t, body, `"type":"thinking"`)
	require.Contains(t, body, "sig-only")
	require.Contains(t, body, `![image](data:image/png;base64,aW1hZ2U=)`)
	require.Contains(t, body, `![image](https://example.com/img.png)`)
	require.Contains(t, body, "event: message_stop")
	require.NotContains(t, body, "unsupported Gemini response part")
}

func TestGeminiResponsesKeepsGeneratedImages(t *testing.T) {
	reply := `{"candidates":[{"content":{"parts":[{"fileData":{"mimeType":"image/png","fileUri":"https://example.com/img.png"}}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":4,"candidatesTokenCount":1}}`
	svc, _, account := geminiResponsesFixture(t, io.NopCloser(strings.NewReader(reply)), false)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	_, err := svc.ForwardAsResponses(c.Request.Context(), c, account, []byte(`{"model":"gemini-2.5-flash","input":"draw"}`), "public")
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `![image](https://example.com/img.png)`)
	require.NotContains(t, rec.Body.String(), "text bridge cannot represent")
}
