//go:build unit

package service

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestCursorChatRelayRejectsFailedResponses(t *testing.T) {
	gin.SetMode(gin.TestMode)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"id":"resp_failed","object":"response","status":"failed","model":"default","output":[],"error":{"code":"server_error","message":"Overloaded"}}`))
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

	_, err := callCursorProtocol(gateway, requestContext, account, cursorProtocolRequest(APIProtocolChatCompletions, false), APIProtocolChatCompletions)
	require.Error(t, err)
	require.NotContains(t, recorder.Body.String(), `"finish_reason":"stop"`)
	require.NotContains(t, recorder.Body.String(), `"object":"chat.completion"`)
}
