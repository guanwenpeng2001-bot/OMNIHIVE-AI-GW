//go:build unit

package service

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestCursorRelayStreamCompletedRecognizesTerminalEvents(t *testing.T) {
	require.True(t, cursorRelayStreamCompleted("response.done", `{"type":"response.done"}`))
	require.True(t, cursorRelayStreamCompleted("", `{"type":"response.completed"}`))
	require.True(t, cursorRelayStreamCompleted("message_stop", `{"type":"message_stop"}`))
	require.True(t, cursorRelayStreamCompleted("", `{"choices":[{"delta":{},"finish_reason":"stop"}]}`))
	require.False(t, cursorRelayStreamCompleted("", `{"choices":[{"delta":{"content":"hi"},"finish_reason":null}]}`))
}

func TestCursorChatRelayAcceptsResponsesDoneWithoutCompleted(t *testing.T) {
	gin.SetMode(gin.TestMode)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(writer, "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\n")
		_, _ = io.WriteString(writer, "event: response.done\ndata: {\"type\":\"response.done\",\"response\":{\"id\":\"resp_done\",\"status\":\"completed\",\"output\":[{\"type\":\"message\",\"role\":\"assistant\",\"content\":[{\"type\":\"output_text\",\"text\":\"hello\"}]}],\"usage\":{\"input_tokens\":3,\"output_tokens\":1}}}\n\n")
	}))
	defer server.Close()

	account := &Account{Type: AccountTypeUpstream, Platform: PlatformCursor, Credentials: map[string]any{
		"base_url": "http://invalid.example", "api_base_urls": map[string]any{APIProtocolResponses: server.URL},
		"api_protocol": APIProtocolResponses, "api_key": "synthetic-relay-key",
		"model_mapping": map[string]any{"default": "mapped-model"},
	}}
	gateway := NewCursorGatewayService(nil, nil)
	gateway.relayClient = server.Client()
	recorder := httptest.NewRecorder()
	requestContext, _ := gin.CreateTestContext(recorder)
	requestContext.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	_, err := callCursorProtocol(gateway, requestContext, account, cursorProtocolRequest(APIProtocolChatCompletions, true), APIProtocolChatCompletions)
	require.NoError(t, err)
	require.Contains(t, recorder.Body.String(), "hello")
	require.Contains(t, recorder.Body.String(), `"finish_reason":"stop"`)
	require.NotContains(t, recorder.Body.String(), "unexpected EOF")
}

func TestCursorChatRelayAcceptsFinishReasonWithoutDoneMarker(t *testing.T) {
	gin.SetMode(gin.TestMode)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(writer, "data: {\"id\":\"chatcmpl_1\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"hello\"},\"finish_reason\":null}]}\n\n")
		_, _ = io.WriteString(writer, "data: {\"id\":\"chatcmpl_1\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":1,\"total_tokens\":4}}\n\n")
	}))
	defer server.Close()

	account := &Account{Type: AccountTypeUpstream, Platform: PlatformCursor, Credentials: map[string]any{
		"base_url": server.URL, "api_protocol": APIProtocolChatCompletions, "api_key": "synthetic-relay-key",
		"model_mapping": map[string]any{"default": "mapped-model"},
	}}
	gateway := NewCursorGatewayService(nil, nil)
	gateway.relayClient = server.Client()
	recorder := httptest.NewRecorder()
	requestContext, _ := gin.CreateTestContext(recorder)
	requestContext.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	_, err := callCursorProtocol(gateway, requestContext, account, cursorProtocolRequest(APIProtocolChatCompletions, true), APIProtocolChatCompletions)
	require.NoError(t, err)
	require.Contains(t, recorder.Body.String(), "hello")
	require.Contains(t, recorder.Body.String(), `"finish_reason":"stop"`)
}
