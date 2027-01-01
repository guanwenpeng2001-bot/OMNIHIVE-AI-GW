//go:build unit

package apicompat

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChatUsageToResponsesUsagePreservesAudioAndPredictionTokens(t *testing.T) {
	converted := ChatUsageToResponsesUsage(&ChatUsage{
		PromptTokens:     40,
		CompletionTokens: 12,
		TotalTokens:      52,
		PromptTokensDetails: &ChatTokenDetails{
			AudioTokens: 4,
		},
		CompletionTokensDetails: &ChatTokenDetails{
			ReasoningTokens:          3,
			AudioTokens:              2,
			AcceptedPredictionTokens: 10,
			RejectedPredictionTokens: 1,
		},
	})
	require.NotNil(t, converted)
	require.NotNil(t, converted.InputTokensDetails)
	require.Equal(t, 4, converted.InputTokensDetails.AudioTokens)
	require.NotNil(t, converted.OutputTokensDetails)
	require.Equal(t, 3, converted.OutputTokensDetails.ReasoningTokens)
	require.Equal(t, 2, converted.OutputTokensDetails.AudioTokens)
	require.Equal(t, 10, converted.OutputTokensDetails.AcceptedPredictionTokens)
	require.Equal(t, 1, converted.OutputTokensDetails.RejectedPredictionTokens)

	roundTrip := chatUsageFromResponsesUsage(converted)
	require.NotNil(t, roundTrip.PromptTokensDetails)
	require.Equal(t, 4, roundTrip.PromptTokensDetails.AudioTokens)
	require.NotNil(t, roundTrip.CompletionTokensDetails)
	require.Equal(t, 2, roundTrip.CompletionTokensDetails.AudioTokens)
	require.Equal(t, 10, roundTrip.CompletionTokensDetails.AcceptedPredictionTokens)
	require.Equal(t, 1, roundTrip.CompletionTokensDetails.RejectedPredictionTokens)
}
