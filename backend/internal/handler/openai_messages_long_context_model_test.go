package handler

import (
	"testing"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
	"github.com/stretchr/testify/require"
)

func TestOpenAIMessagesRequestModelStripsLongContextSuffix(t *testing.T) {
	openAIKey := &service.APIKey{Group: &service.Group{Platform: service.PlatformOpenAI}}
	require.Equal(t, "gpt-5.4", openAIMessagesRequestModel(openAIKey, "gpt-5.4[1m]"))
	require.Equal(t, "gpt-5.4", openAIMessagesRequestModel(openAIKey, "gpt-5.4[1M][1m]"))
	require.Equal(t, "gpt-5.4[1m]-preview", openAIMessagesRequestModel(openAIKey, "gpt-5.4[1m]-preview"))
	require.Equal(t, "[1m]", openAIMessagesRequestModel(openAIKey, "[1m]"))

	compositeKey := &service.APIKey{Group: &service.Group{Platform: service.PlatformComposite}}
	require.Equal(t, "gpt-5.4[1m]", openAIMessagesRequestModel(compositeKey, "gpt-5.4[1m]"))
}
