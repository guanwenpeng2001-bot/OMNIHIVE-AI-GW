//go:build unit

package service

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/cursor"
	"github.com/stretchr/testify/require"
)

var cursorTestPNG = []byte("\x89PNG\r\n\x1a\npixels")

// runCursorImageRequest returns the messages handed to the native Run, or nil
// when no Run started.
func runCursorImageRequest(t *testing.T, ctx context.Context, protocol, body string) ([]cursor.ChatMessage, *httptest.ResponseRecorder, error) {
	t.Helper()
	var received []cursor.ChatMessage
	gateway, account, _ := cursorTestGateway()
	gateway.native = cursorDriverStub{run: func(_ context.Context, _ cursor.Credentials, messages []cursor.ChatMessage, _ string, emit func(cursor.StreamEvent) error) (cursor.TokenUsage, error) {
		received = messages
		_ = emit(cursor.StreamEvent{Type: "text", Text: "ok"})
		return cursor.TokenUsage{InputTokens: 1, OutputTokens: 1}, nil
	}}
	writer := httptest.NewRecorder()
	requestContext, _ := gin.CreateTestContext(writer)
	forward := gateway.ForwardAsChatCompletions
	switch protocol {
	case APIProtocolAnthropic:
		forward = gateway.ForwardAsAnthropic
	case APIProtocolResponses:
		forward = gateway.ForwardAsResponses
	}
	_, err := forward(ctx, requestContext, account, []byte(body))
	return received, writer, err
}

func TestCursorInlineImagesReachRunOnEveryIngress(t *testing.T) {
	data := base64.StdEncoding.EncodeToString(cursorTestPNG)
	block := `{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + data + `"}}`
	for name, scenario := range map[string]struct{ protocol, body string }{
		"chat":                  {"", `{"model":"default","messages":[{"role":"user","content":[{"type":"text","text":"describe"},{"type":"image_url","image_url":{"url":"data:image/png;base64,` + data + `"}}]}]}`},
		"anthropic":             {APIProtocolAnthropic, `{"model":"default","max_tokens":100,"messages":[{"role":"user","content":[{"type":"text","text":"describe"},` + block + `]}]}`},
		"anthropic text around": {APIProtocolAnthropic, `{"model":"default","max_tokens":100,"messages":[{"role":"user","content":[{"type":"text","text":"before"},` + block + `,{"type":"text","text":"after"}]}]}`},
		"anthropic tool result": {APIProtocolAnthropic, `{"model":"default","max_tokens":100,"messages":[{"role":"user","content":"look"},{"role":"assistant","content":[{"type":"tool_use","id":"call-1","name":"shot","input":{}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"call-1","content":[` + block + `]},{"type":"text","text":"describe"}]}]}`},
		"responses":             {APIProtocolResponses, `{"model":"default","input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"describe"},{"type":"input_image","image_url":"data:image/png;base64,` + data + `"}]}]}`},
	} {
		t.Run(name, func(t *testing.T) {
			messages, writer, err := runCursorImageRequest(t, context.Background(), scenario.protocol, scenario.body)
			require.NoError(t, err)
			require.Equal(t, http.StatusOK, writer.Code)
			require.NotEmpty(t, messages)
			last := messages[len(messages)-1]
			want := "describe"
			if name == "anthropic text around" {
				want = "before\n\nafter"
			}
			require.Equal(t, want, last.Content)
			require.Equal(t, []cursor.Image{{MimeType: "image/png", Data: cursorTestPNG}}, last.Images)
		})
	}
}

// Every unsupported part must be rejected, or fail over when another platform
// is configured; no protocol conversion may drop it silently.
func TestCursorUnsupportedMediaRejectedOnEveryIngress(t *testing.T) {
	anthropic := func(part string) string {
		return `{"model":"default","max_tokens":100,"messages":[{"role":"user","content":[{"type":"text","text":"describe"},` + part + `]}]}`
	}
	responses := func(part string) string {
		return `{"model":"default","input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"describe"},` + part + `]}]}`
	}
	chat := func(part string) string {
		return `{"model":"default","messages":[{"role":"user","content":[{"type":"text","text":"describe"},` + part + `]}]}`
	}
	composite := WithCompositeRouteTargets(context.Background(), []CompositeRouteTarget{
		{TargetPlatform: PlatformCursor, UpstreamModel: "default", Enabled: true},
		{TargetPlatform: PlatformAnthropic, UpstreamModel: "default", Enabled: true},
	})
	for name, scenario := range map[string]struct{ protocol, body string }{
		"anthropic url image":        {APIProtocolAnthropic, anthropic(`{"type":"image","source":{"type":"url","url":"https://example.test/a.png"}}`)},
		"anthropic document":         {APIProtocolAnthropic, anthropic(`{"type":"document","source":{"type":"base64","media_type":"application/pdf","data":"AAAA"}}`)},
		"anthropic nested url image": {APIProtocolAnthropic, anthropic(`{"type":"tool_result","tool_use_id":"call-1","content":[{"type":"image","source":{"type":"url","url":"https://example.test/a.png"}}]}`)},
		"responses url image":        {APIProtocolResponses, responses(`{"type":"input_image","image_url":"https://example.test/a.png"}`)},
		"responses image file_id":    {APIProtocolResponses, responses(`{"type":"input_image","file_id":"file-1"}`)},
		"responses file":             {APIProtocolResponses, responses(`{"type":"input_file","file_id":"file-1"}`)},
		"responses audio":            {APIProtocolResponses, responses(`{"type":"input_audio","input_audio":{"data":"AAAA","format":"wav"}}`)},
		"chat url image":             {"", chat(`{"type":"image_url","image_url":{"url":"https://example.test/a.png"}}`)},
		"chat audio":                 {"", chat(`{"type":"input_audio","input_audio":{"data":"AAAA","format":"wav"}}`)},
		"chat video":                 {"", chat(`{"type":"video_url","video_url":{"url":"data:video/mp4;base64,AAAA"}}`)},
		"chat file":                  {"", chat(`{"type":"file","file":{"file_id":"file-1"}}`)},
	} {
		t.Run(name, func(t *testing.T) {
			messages, writer, err := runCursorImageRequest(t, context.Background(), scenario.protocol, scenario.body)
			require.Error(t, err)
			require.Nil(t, messages, "no Run may start")
			require.Equal(t, http.StatusBadRequest, writer.Code)
			require.Contains(t, writer.Body.String(), cursorNonTextMessage)

			messages, _, err = runCursorImageRequest(t, composite, scenario.protocol, scenario.body)
			var failover *UpstreamFailoverError
			require.ErrorAs(t, err, &failover)
			require.True(t, failover.ExcludePlatformOnFailover)
			require.Nil(t, messages)
		})
	}
}

func TestCursorImageLimitsReturnInvalidRequest(t *testing.T) {
	encode := func(size int) string {
		return base64.StdEncoding.EncodeToString(append(append([]byte(nil), cursorTestPNG...), make([]byte, size-len(cursorTestPNG))...))
	}
	chatPart := func(size int) string {
		return `{"type":"image_url","image_url":{"url":"data:image/png;base64,` + encode(size) + `"}}`
	}
	full := chatPart(cursor.MaxImageBytes)
	for name, scenario := range map[string]struct{ protocol, content, message string }{
		"per image":           {"", chatPart(cursor.MaxImageBytes + 1), "an image exceeds the 5 MiB limit"},
		"per image anthropic": {APIProtocolAnthropic, `{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + encode(cursor.MaxImageBytes+1) + `"}}`, "an image exceeds the 5 MiB limit"},
		"per request":         {"", strings.Join([]string{full, full, chatPart(64)}, ","), "exceed the 10 MiB total limit"},
	} {
		messages, writer, err := runCursorImageRequest(t, context.Background(), scenario.protocol, `{"model":"default","max_tokens":100,"messages":[{"role":"user","content":[`+scenario.content+`]}]}`)
		require.Error(t, err, name)
		require.Nil(t, messages, name)
		require.Equal(t, http.StatusBadRequest, writer.Code, name)
		require.Contains(t, writer.Body.String(), "invalid_request_error", name)
		require.Contains(t, writer.Body.String(), scenario.message, name)
	}
}
