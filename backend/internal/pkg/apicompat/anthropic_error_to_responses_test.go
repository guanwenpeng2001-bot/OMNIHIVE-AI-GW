package apicompat

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAnthropicEventToResponsesEventsMapsStreamError(t *testing.T) {
	state := NewAnthropicEventToResponsesState()
	state.Model = "claude-sonnet-4-5"

	created := AnthropicEventToResponsesEvents(&AnthropicStreamEvent{
		Type:    "message_start",
		Message: &AnthropicResponse{ID: "msg_err", Model: "claude-sonnet-4-5"},
	}, state)
	require.NotEmpty(t, created)

	events := AnthropicEventToResponsesEvents(&AnthropicStreamEvent{
		Type:  "error",
		Error: &AnthropicStreamError{Type: "overloaded_error", Message: "Overloaded"},
	}, state)
	require.Len(t, events, 1)
	require.Equal(t, "response.failed", events[0].Type)
	require.NotNil(t, events[0].Response)
	require.Equal(t, "failed", events[0].Response.Status)
	require.Equal(t, "Overloaded", events[0].Response.Error.Message)
	require.Empty(t, FinalizeAnthropicResponsesStream(state))
}
