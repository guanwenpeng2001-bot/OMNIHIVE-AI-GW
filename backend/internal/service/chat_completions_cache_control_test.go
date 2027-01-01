//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/config"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/apicompat"
	"github.com/stretchr/testify/require"
)

func applyChatCompletionsAnthropicAutoCache(
	account *Account,
	mappedModel string,
	chatBody []byte,
	anthropicReq *apicompat.AnthropicRequest,
) {
	applyChatCompletionsAnthropicAutoCacheWithPricing(context.Background(), nil, nil, account, mappedModel, chatBody, anthropicReq)
}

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

	t.Run("gates injection on resolved cache_write and explicit 1h pricing", func(t *testing.T) {
		billing := NewBillingService(&config.Config{}, nil)
		inPrice, outPrice, cw5m, cw1h := 1e-6, 2e-6, 1.25e-6, 2e-6

		unpricedCWGroup := &Group{ID: 1, Platform: PlatformAnthropic, ModelPricing: []ChannelModelPricing{
			{Platform: PlatformAnthropic, Models: []string{"claude-sonnet-4-6"}, BillingMode: BillingModeToken, InputPrice: &inPrice, OutputPrice: &outPrice},
		}}
		planNoCW := NewGatewayRequestPlan(GatewayRequestSpec{Model: "claude-sonnet-4-6"})
		planNoCW.budgetEstimate = &RequestBudgetEstimate{Group: unpricedCWGroup}
		reqNoCW := &apicompat.AnthropicRequest{Model: "claude-sonnet-4-6"}
		applyChatCompletionsAnthropicAutoCacheWithPricing(WithGatewayRequestPlan(context.Background(), planNoCW), billing, nil, apiKeyAcc, "claude-sonnet-4-6", plainBody, reqNoCW)
		require.Nil(t, reqNoCW.CacheControl, "must skip auto-cache when cache_write_price is nil")

		only5mGroup := &Group{ID: 2, Platform: PlatformAnthropic, ModelPricing: []ChannelModelPricing{
			{Platform: PlatformAnthropic, Models: []string{"claude-sonnet-4-6"}, BillingMode: BillingModeToken, InputPrice: &inPrice, OutputPrice: &outPrice, CacheWritePrice: &cw5m},
		}}
		plan5m := NewGatewayRequestPlan(GatewayRequestSpec{Model: "claude-sonnet-4-6"})
		plan5m.budgetEstimate = &RequestBudgetEstimate{Group: only5mGroup}
		body1h := []byte(`{"model":"claude-sonnet-4-6","cache_control":{"type":"ephemeral","ttl":"1h"}}`)
		req5m := &apicompat.AnthropicRequest{Model: "claude-sonnet-4-6"}
		applyChatCompletionsAnthropicAutoCacheWithPricing(WithGatewayRequestPlan(context.Background(), plan5m), billing, nil, apiKeyAcc, "claude-sonnet-4-6", body1h, req5m)
		require.NotNil(t, req5m.CacheControl)
		require.Equal(t, "ephemeral", req5m.CacheControl.Type)
		require.Empty(t, req5m.CacheControl.TTL, "must downgrade 1h TTL to default 5m when cache_write_1h_price is absent")

		bothGroup := &Group{ID: 3, Platform: PlatformAnthropic, ModelPricing: []ChannelModelPricing{
			{Platform: PlatformAnthropic, Models: []string{"claude-sonnet-4-6"}, BillingMode: BillingModeToken, InputPrice: &inPrice, OutputPrice: &outPrice, CacheWritePrice: &cw5m, CacheWrite1hPrice: &cw1h},
		}}
		planBoth := NewGatewayRequestPlan(GatewayRequestSpec{Model: "claude-sonnet-4-6"})
		planBoth.budgetEstimate = &RequestBudgetEstimate{Group: bothGroup}
		reqBoth := &apicompat.AnthropicRequest{Model: "claude-sonnet-4-6"}
		applyChatCompletionsAnthropicAutoCacheWithPricing(WithGatewayRequestPlan(context.Background(), planBoth), billing, nil, apiKeyAcc, "claude-sonnet-4-6", body1h, reqBoth)
		require.NotNil(t, reqBoth.CacheControl)
		require.Equal(t, "1h", reqBoth.CacheControl.TTL)
	})
}

func TestMergeAnthropicUsageAndClaudeUsageToOpenAIUsagePreserveTTLBreakdown(t *testing.T) {
	t.Parallel()

	var dst ClaudeUsage
	mergeAnthropicUsage(&dst, apicompat.AnthropicUsage{
		InputTokens:              100,
		OutputTokens:             50,
		CacheReadInputTokens:     20,
		CacheCreationInputTokens: 300,
		CacheCreation: &apicompat.AnthropicCacheCreation{
			Ephemeral5mInputTokens: 100,
			Ephemeral1hInputTokens: 200,
		},
	})
	require.Equal(t, 100, dst.CacheCreation5mTokens)
	require.Equal(t, 200, dst.CacheCreation1hTokens)

	oai := claudeUsageToOpenAIUsage(&dst)
	require.Equal(t, 420, oai.InputTokens)
	require.Equal(t, 300, oai.CacheCreationInputTokens)
	require.Equal(t, 100, oai.CacheCreation5mTokens)
	require.Equal(t, 200, oai.CacheCreation1hTokens)
	require.Equal(t, 20, oai.CacheReadInputTokens)
}

func TestMergeAnthropicUsageAppliesExplicitCacheCreationZeros(t *testing.T) {
	t.Parallel()

	var dst ClaudeUsage
	mergeAnthropicUsage(&dst, apicompat.AnthropicUsage{
		CacheCreationInputTokens: 463184,
		CacheCreation: &apicompat.AnthropicCacheCreation{
			Ephemeral5mInputTokens: 0,
			Ephemeral1hInputTokens: 463184,
		},
	})
	require.Equal(t, 0, dst.CacheCreation5mTokens)
	require.Equal(t, 463184, dst.CacheCreation1hTokens)

	mergeAnthropicUsage(&dst, apicompat.AnthropicUsage{
		CacheCreationInputTokens: 463184,
		CacheCreation: &apicompat.AnthropicCacheCreation{
			Ephemeral5mInputTokens: 463184,
			Ephemeral1hInputTokens: 0,
		},
	})
	require.Equal(t, 463184, dst.CacheCreationInputTokens)
	require.Equal(t, 463184, dst.CacheCreation5mTokens)
	require.Equal(t, 0, dst.CacheCreation1hTokens)
}

func TestStripAnthropicCacheControl(t *testing.T) {
	t.Parallel()

	raw := []byte(`{"model":"m","cache_control":{"type":"ephemeral"},"system":[{"type":"text","text":"sys","cache_control":{"type":"ephemeral"}}],"tools":[{"name":"t","cache_control":{"type":"ephemeral"}}],"messages":[{"role":"user","content":[{"type":"text","text":"literal cache_control stays","cache_control":{"type":"ephemeral"}}]}]}`)
	require.True(t, wireBodyHasCacheControl(raw))
	stripped, changed := stripAnthropicCacheControl(raw)
	require.True(t, changed)
	require.False(t, wireBodyHasCacheControl(stripped))
	require.Contains(t, string(stripped), "literal cache_control stays")
}
