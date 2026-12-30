//go:build unit

package service

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestStreamRawChatCompletions_InStreamErrorIsNotTruncation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stream := strings.Join([]string{
		`data: {"id":"chatcmpl_err","object":"chat.completion.chunk","model":"gpt-5.4","choices":[{"index":0,"delta":{"content":"hello"},"finish_reason":null}]}`,
		"",
		`data: {"error":{"type":"server_error","message":"The engine stopped"}}`,
		"",
	}, "\n")

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(nil))

	result, err := (&OpenAIGatewayService{}).streamRawChatCompletions(
		c,
		&http.Response{Header: http.Header{"x-request-id": []string{"rid-stream-error"}}, Body: io.NopCloser(strings.NewReader(stream))},
		&Account{ID: 1, Platform: PlatformOpenAI},
		"gpt-5.4", "gpt-5.4", "gpt-5.4", nil, nil, time.Now(), 0,
	)
	require.Error(t, err)
	require.NotNil(t, result)
	require.Contains(t, rec.Body.String(), `"content":"hello"`)
	require.NotContains(t, rec.Body.String(), OpenAIUpstreamStreamTruncatedCode)

	code, message, ok := OpenAIUpstreamStreamReadErrorDetails(err)
	require.True(t, ok)
	require.Equal(t, "upstream_error", code)
	require.Equal(t, "The engine stopped", message)
	require.NotEqual(t, OpenAIUpstreamStreamTruncatedCode, code)

	rawEvents, exists := c.Get(OpsUpstreamErrorsKey)
	require.True(t, exists)
	events := rawEvents.([]*OpsUpstreamErrorEvent)
	require.Len(t, events, 1)
	require.Equal(t, "The engine stopped", events[0].Message)
	require.NotContains(t, events[0].Message, "ended before any terminal chunk")
}

func TestStreamRawChatCompletions_InStreamErrorThenDoneKeepsUpstreamError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stream := strings.Join([]string{
		`data: {"error":{"type":"server_error","message":"The engine stopped"}}`,
		"",
		"data: [DONE]",
		"",
	}, "\n")

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	_, err := (&OpenAIGatewayService{}).streamRawChatCompletions(
		c,
		&http.Response{Header: http.Header{}, Body: io.NopCloser(strings.NewReader(stream))},
		&Account{ID: 1, Platform: PlatformOpenAI},
		"gpt-5.4", "gpt-5.4", "gpt-5.4", nil, nil, time.Now(), 0,
	)
	require.Error(t, err)
	var streamErr *openAIChatCompletionsStreamError
	require.True(t, errors.As(err, &streamErr))
	require.Equal(t, "The engine stopped", streamErr.Error())
	_, _, classifiedTruncated := func() (string, string, bool) {
		code, message, ok := OpenAIUpstreamStreamReadErrorDetails(err)
		return code, message, ok && code == OpenAIUpstreamStreamTruncatedCode
	}()
	require.False(t, classifiedTruncated)
}
