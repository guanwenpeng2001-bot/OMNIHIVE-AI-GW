//go:build unit

package service

import (
	"testing"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/apicompat"
	"github.com/stretchr/testify/require"
)

func TestApplyChatCompletionsAnthropicAutoCache(t *testing.T) {
	t.Parallel()

	apiKeyAcc := &Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey}
	oauthAcc := &Account{Platform: PlatformAnthropic, Type: AccountTypeOAuth}
	plainBody := []byte(`{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"hi"}]}`)

	t.Run("injects ephemeral cache_control for API-key Claude requests", func(t *testing.T) {
		req := &apicompat.AnthropicRequest{Model: "claude-sonnet-4-6"}
		applyChatCompletionsAnthropicAutoCache(apiKeyAcc, "claude-sonnet-4-6", plainBody, req)
		require.NotNil(t, req.CacheControl)
		require.Equal(t, "ephemeral", req.CacheControl.Type)
		require.Empty(t, req.CacheControl.TTL)
	})

	t.Run("preserves custom ephemeral TTL from chat payload", func(t *testing.T) {
		req := &apicompat.AnthropicRequest{Model: "claude-opus-4-6"}
		body := []byte(`{"model":"claude-opus-4-6","cache_control":{"type":" ephemeral ","ttl":" 1h "}}`)
		applyChatCompletionsAnthropicAutoCache(apiKeyAcc, "claude-opus-4-6", body, req)
		require.NotNil(t, req.CacheControl)
		require.Equal(t, "ephemeral", req.CacheControl.Type)
		require.Equal(t, "1h", req.CacheControl.TTL)
	})

	t.Run("skips injection when caller explicitly sets cache_control null or false", func(t *testing.T) {
		for _, body := range [][]byte{
			[]byte(`{"model":"claude-sonnet-4-6","cache_control":null}`),
			[]byte(`{"model":"claude-sonnet-4-6","cache_control":false}`),
		} {
			req := &apicompat.AnthropicRequest{Model: "claude-sonnet-4-6"}
			applyChatCompletionsAnthropicAutoCache(apiKeyAcc, "claude-sonnet-4-6", body, req)
			require.Nil(t, req.CacheControl)
		}
	})

	t.Run("skips OAuth accounts and non-Claude models", func(t *testing.T) {
		reqOAuth := &apicompat.AnthropicRequest{Model: "claude-sonnet-4-6"}
		applyChatCompletionsAnthropicAutoCache(oauthAcc, "claude-sonnet-4-6", plainBody, reqOAuth)
		require.Nil(t, reqOAuth.CacheControl)

		reqNonClaude := &apicompat.AnthropicRequest{Model: "deepseek-chat"}
		applyChatCompletionsAnthropicAutoCache(apiKeyAcc, "deepseek-chat", plainBody, reqNonClaude)
		require.Nil(t, reqNonClaude.CacheControl)
	})
}
