//go:build unit

package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const grokInputTooLargeBody = `{"code":"invalid-argument","error":"Failed to start sampling: [input_too_large] The prompt is too long for this model’s context window (612345 tokens > 500000 tokens)"}`

const grokInputTooLargeNoCountsBody = `{"code":"invalid-argument","error":"Failed to start sampling: [input_too_large] The prompt is too long for this model’s context window"}`

const grokGenericInvalidArgumentBody = `{"code":"invalid-argument","error":"Failed to start sampling: invalid tool schema"}`

func TestDetectGrokContextLengthExceeded(t *testing.T) {
	got, ok := detectGrokContextLengthExceeded(http.StatusBadRequest, []byte(grokInputTooLargeBody))
	require.True(t, ok)
	require.Equal(t, "The prompt is too long for this model's context window (612345 tokens > 500000 tokens)", got.Message)
	require.Equal(t, int64(500000), got.Window)

	got, ok = detectGrokContextLengthExceeded(http.StatusBadRequest, []byte(grokInputTooLargeNoCountsBody))
	require.True(t, ok)
	require.Equal(t, "The prompt is too long for this model's context window", got.Message)
	require.Zero(t, got.Window)

	nested := `{"error":{"code":"invalid_argument","message":"[input_too_large] prompt exceeds window (12 tokens > 10 tokens)"}}`
	got, ok = detectGrokContextLengthExceeded(http.StatusBadRequest, []byte(nested))
	require.True(t, ok)
	require.Equal(t, int64(10), got.Window)

	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{name: "generic invalid argument", status: http.StatusBadRequest, body: grokGenericInvalidArgumentBody},
		{name: "context words without the explicit tag", status: http.StatusBadRequest, body: `{"code":"invalid-argument","error":"The prompt is too long for this model’s context window"}`},
		{name: "tag on a non-400", status: http.StatusInternalServerError, body: grokInputTooLargeBody},
		{name: "empty body", status: http.StatusBadRequest, body: ``},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, ok := detectGrokContextLengthExceeded(tc.status, []byte(tc.body))
			require.False(t, ok)
		})
	}
}

func TestGrokMessagesChatAndResponsesKeepUpstreamContextError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	account := &Account{ID: 8244, Platform: PlatformGrok, Type: AccountTypeOAuth}
	svc := &OpenAIGatewayService{}

	for _, tc := range []struct {
		name        string
		body        string
		wantMessage string
	}{
		{
			name:        "with token counts",
			body:        grokInputTooLargeBody,
			wantMessage: "The prompt is too long for this model's context window (612345 tokens > 500000 tokens)",
		},
		{
			name:        "without token counts",
			body:        grokInputTooLargeNoCountsBody,
			wantMessage: "The prompt is too long for this model's context window",
		},
		{
			name:        "other invalid argument",
			body:        grokGenericInvalidArgumentBody,
			wantMessage: "Upstream error: 400",
		},
	} {
		t.Run(tc.name+"/messages", func(t *testing.T) {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
			_, err := svc.handleCompatErrorResponseWithCode(
				newOpenAIUpstreamErrorResponse(http.StatusBadRequest, tc.body),
				c, account, writeAnthropicError, writeAnthropicErrorWithCode, "grok-4.6",
			)
			require.Error(t, err)
			require.Equal(t, http.StatusBadRequest, rec.Code)
			require.Equal(t, tc.wantMessage, gjson.Get(rec.Body.String(), "error.message").String())
		})
		t.Run(tc.name+"/chat", func(t *testing.T) {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			_, err := svc.handleCompatErrorResponse(
				newOpenAIUpstreamErrorResponse(http.StatusBadRequest, tc.body),
				c, account, writeChatCompletionsError, "grok-4.6",
			)
			require.Error(t, err)
			require.Equal(t, http.StatusBadRequest, rec.Code)
			require.Equal(t, tc.wantMessage, gjson.Get(rec.Body.String(), "error.message").String())
		})
		t.Run(tc.name+"/responses", func(t *testing.T) {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
			want := tc.wantMessage
			if want == "Upstream error: 400" {
				want = openAIUpstreamClientErrorFallbackMessage
			}
			_, err := svc.handleErrorResponse(
				context.Background(),
				newOpenAIUpstreamErrorResponse(http.StatusBadRequest, tc.body),
				c, account, nil, "grok-4.6",
			)
			require.Error(t, err)
			require.Equal(t, http.StatusBadRequest, rec.Code)
			require.Equal(t, want, gjson.Get(rec.Body.String(), "error.message").String())
		})
	}
}
