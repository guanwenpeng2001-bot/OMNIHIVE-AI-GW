package apicompat

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChatCompletionsToResponsesPreservesInputAudio(t *testing.T) {
	req := &ChatCompletionsRequest{
		Model: "gpt-4o-audio-preview",
		Messages: []ChatMessage{{
			Role:    "user",
			Content: json.RawMessage(`[{"type":"text","text":"transcribe"},{"type":"input_audio","input_audio":{"data":"YXVkaW8=","format":"wav"}}]`),
		}},
	}

	resp, err := ChatCompletionsToResponses(req)
	require.NoError(t, err)

	var items []ResponsesInputItem
	require.NoError(t, json.Unmarshal(resp.Input, &items))
	require.Len(t, items, 1)

	var parts []ResponsesContentPart
	require.NoError(t, json.Unmarshal(items[0].Content, &parts))
	require.Len(t, parts, 2)
	require.Equal(t, "input_text", parts[0].Type)
	require.Equal(t, "input_audio", parts[1].Type)
	require.NotNil(t, parts[1].InputAudio)
	require.Equal(t, "YXVkaW8=", parts[1].InputAudio.Data)
	require.Equal(t, "wav", parts[1].InputAudio.Format)
}

func TestChatCompletionsToResponsesRejectsInvalidInputAudio(t *testing.T) {
	req := &ChatCompletionsRequest{
		Model: "gpt-4o-audio-preview",
		Messages: []ChatMessage{{
			Role:    "user",
			Content: json.RawMessage(`[{"type":"input_audio","input_audio":{"data":"","format":"wav"}}]`),
		}},
	}
	_, err := ChatCompletionsToResponses(req)
	require.ErrorContains(t, err, "input_audio.data is required")
}

func TestResponsesToAnthropicRequestKeepsInputAudioAsDocument(t *testing.T) {
	out, err := ResponsesToAnthropicRequest(&ResponsesRequest{
		Model: "gemini-3.1-pro",
		Input: json.RawMessage(`[{"role":"user","content":[{"type":"input_audio","input_audio":{"data":"YXVkaW8=","format":"mp3"}}]}]`),
	})
	require.NoError(t, err)
	require.Len(t, out.Messages, 1)

	var blocks []AnthropicContentBlock
	require.NoError(t, json.Unmarshal(out.Messages[0].Content, &blocks))
	require.Len(t, blocks, 1)
	require.Equal(t, "document", blocks[0].Type)
	require.NotNil(t, blocks[0].Source)
	require.Equal(t, "audio/mpeg", blocks[0].Source.MediaType)
	require.Equal(t, "YXVkaW8=", blocks[0].Source.Data)
}

func TestResponsesContentPartsToChatContentRestoresInputAudio(t *testing.T) {
	raw, err := responsesContentPartsToChatContent([]json.RawMessage{
		json.RawMessage(`{"type":"input_text","text":"listen"}`),
		json.RawMessage(`{"type":"input_audio","input_audio":{"data":"YXVkaW8=","format":"wav"}}`),
	}, "user")
	require.NoError(t, err)

	var parts []ChatContentPart
	require.NoError(t, json.Unmarshal(raw, &parts))
	require.Len(t, parts, 2)
	require.Equal(t, "input_audio", parts[1].Type)
	require.Equal(t, "YXVkaW8=", parts[1].InputAudio.Data)
	require.Equal(t, "wav", parts[1].InputAudio.Format)
}
