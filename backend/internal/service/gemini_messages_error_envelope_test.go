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

func TestGeminiMessagesNonStreamSurfacesErrorEnvelope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

	_, err := (&GeminiMessagesCompatService{}).handleNonStreamingResponse(c, &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(`{"error":{"code":400,"message":"invalid tool schema","status":"INVALID_ARGUMENT"}}`)),
	}, "gemini-2.5-flash", nil)
	require.Error(t, err)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Equal(t, "invalid tool schema", gjson.Get(rec.Body.String(), "error.message").String())
	require.NotContains(t, rec.Body.String(), "upstream returned a Gemini error response")
}

func TestGeminiMessagesStreamSurfacesErrorEnvelope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

	_, err := (&GeminiMessagesCompatService{}).handleStreamingResponse(c, &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader("data: {\"error\":{\"code\":503,\"message\":\"The model is overloaded.\",\"status\":\"UNAVAILABLE\"}}\n\n")),
	}, time.Now(), "gemini-2.5-flash", nil)
	require.EqualError(t, err, "The model is overloaded.")
	require.Contains(t, rec.Body.String(), "event: error")
	require.Contains(t, rec.Body.String(), "The model is overloaded.")
	require.NotContains(t, rec.Body.String(), "event: message_stop")
}

func TestGeminiResponsesNonStreamSurfacesErrorEnvelope(t *testing.T) {
	svc, _, account := geminiResponsesFixture(t, io.NopCloser(strings.NewReader(`{"error":{"code":400,"message":"invalid tool schema","status":"INVALID_ARGUMENT"}}`)), false)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	_, err := svc.ForwardAsResponses(c.Request.Context(), c, account, []byte(`{"model":"gemini-2.5-flash","input":"hi"}`), "public")
	require.Error(t, err)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Contains(t, rec.Body.String(), "invalid tool schema")
	require.NotContains(t, rec.Body.String(), `"status":"completed"`)
}
