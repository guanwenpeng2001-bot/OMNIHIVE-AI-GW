package service

import (
	"testing"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/apicompat"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestEnsureGeminiChatThoughtSignatures(t *testing.T) {
	aiStudio := &Account{
		Platform: PlatformOpenAI,
		Type:     AccountTypeAPIKey,
		Credentials: map[string]any{
			"api_key":  "sk-test",
			"base_url": "https://generativelanguage.googleapis.com/v1beta/openai",
		},
	}
	other := &Account{
		Platform:    PlatformOpenAI,
		Type:        AccountTypeAPIKey,
		Credentials: map[string]any{"api_key": "sk-test", "base_url": "https://api.openai.com"},
	}
	missing := []byte(`{"messages":[{"role":"assistant","tool_calls":[{"id":"call_1","type":"function","function":{"name":"lookup","arguments":"{}"}}]}]}`)

	got := ensureGeminiChatThoughtSignatures(aiStudio, missing)
	require.Equal(t, apicompat.GeminiDummyThoughtSignature, gjson.GetBytes(got, "messages.0.tool_calls.0.extra_content.google.thought_signature").String())

	withSig := []byte(`{"messages":[{"role":"assistant","tool_calls":[{"id":"call_1","type":"function","function":{"name":"lookup","arguments":"{}"},"extra_content":{"google":{"thought_signature":"real-sig"}}}]}]}`)
	require.Equal(t, withSig, ensureGeminiChatThoughtSignatures(aiStudio, withSig))
	require.Equal(t, missing, ensureGeminiChatThoughtSignatures(other, missing))
}
