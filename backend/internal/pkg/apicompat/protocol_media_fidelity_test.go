package apicompat

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestAnthropicToResponsesKeepsURLImagesAndDocuments(t *testing.T) {
	req := &AnthropicRequest{
		Model:     "gpt-5.2",
		MaxTokens: 64,
		Messages: []AnthropicMessage{{
			Role: "user",
			Content: json.RawMessage(`[
				{"type":"text","text":"inspect"},
				{"type":"image","source":{"type":"url","url":"https://example.com/a.png"}},
				{"type":"document","source":{"type":"base64","media_type":"application/pdf","data":"JVBERi0="}}
			]`),
		}},
	}

	resp, err := AnthropicToResponses(req)
	require.NoError(t, err)

	var items []ResponsesInputItem
	require.NoError(t, json.Unmarshal(resp.Input, &items))
	require.Len(t, items, 1)

	var parts []ResponsesContentPart
	require.NoError(t, json.Unmarshal(items[0].Content, &parts))
	require.Len(t, parts, 3)
	require.Equal(t, "input_image", parts[1].Type)
	require.Equal(t, "https://example.com/a.png", parts[1].ImageURL)
	require.Equal(t, "input_file", parts[2].Type)
	require.Equal(t, "data:application/pdf;base64,JVBERi0=", parts[2].FileData)
}

func TestAnthropicToChatCompletionsKeepsURLImagesAndDocuments(t *testing.T) {
	req := &AnthropicRequest{
		Model:     "gpt-4o",
		MaxTokens: 64,
		Messages: []AnthropicMessage{{
			Role: "user",
			Content: json.RawMessage(`[
				{"type":"text","text":"inspect"},
				{"type":"image","source":{"type":"url","url":"https://example.com/a.png"}},
				{"type":"document","source":{"type":"base64","media_type":"application/pdf","data":"JVBERi0="}}
			]`),
		}},
	}

	out, err := AnthropicToChatCompletionsRequest(req)
	require.NoError(t, err)
	require.Len(t, out.Messages, 1)

	var parts []ChatContentPart
	require.NoError(t, json.Unmarshal(out.Messages[0].Content, &parts))
	require.Len(t, parts, 3)
	require.Equal(t, "image_url", parts[1].Type)
	require.Equal(t, "https://example.com/a.png", parts[1].ImageURL.URL)
	require.Equal(t, "file", parts[2].Type)
	require.Equal(t, "data:application/pdf;base64,JVBERi0=", parts[2].File.FileData)
}

func TestResponsesToAnthropicKeepsRemoteImageURLs(t *testing.T) {
	messages := responsesToAnthropicMessages(t, `[
		{"type":"message","role":"user","content":[
			{"type":"input_text","text":"see"},
			{"type":"input_image","image_url":"https://example.com/a.png"}
		]}
	]`)
	require.Len(t, messages, 1)
	require.Contains(t, string(messages[0].Content), `"type":"url"`)
	require.Contains(t, string(messages[0].Content), `"url":"https://example.com/a.png"`)
}

func TestResponsesToAnthropicKeepsToolOutputMedia(t *testing.T) {
	messages := responsesToAnthropicMessages(t, `[
		{"type":"function_call","call_id":"call_1","name":"shot","arguments":"{}"},
		{"type":"function_call_output","call_id":"call_1","output":[
			{"type":"input_text","text":"shot"},
			{"type":"input_image","image_url":"https://example.com/tool.png"},
			{"type":"input_file","filename":"a.pdf","file_data":"data:application/pdf;base64,JVBERi0="}
		]}
	]`)
	require.GreaterOrEqual(t, len(messages), 2)
	toolResult := string(messages[len(messages)-1].Content)
	require.Contains(t, toolResult, `"type":"image"`)
	require.Contains(t, toolResult, `"url":"https://example.com/tool.png"`)
	require.Contains(t, toolResult, `"type":"document"`)
	require.Contains(t, toolResult, `"data":"JVBERi0="`)
}

func TestResponsesContentPartAcceptsObjectImageURL(t *testing.T) {
	messages := responsesToAnthropicMessages(t, `[
		{"type":"message","role":"user","content":[
			{"type":"input_text","text":"see"},
			{"type":"input_image","image_url":{"url":"https://example.com/object.png"}}
		]}
	]`)
	require.Len(t, messages, 1)
	require.Contains(t, string(messages[0].Content), `"url":"https://example.com/object.png"`)
}

func TestResponsesToAnthropicMapsJSONSchemaFormat(t *testing.T) {
	out, err := ResponsesToAnthropicRequest(&ResponsesRequest{
		Model: "claude-sonnet-4-6",
		Input: json.RawMessage(`"hi"`),
		Text: &ResponsesText{Format: json.RawMessage(`{
			"type":"json_schema",
			"name":"answer",
			"schema":{"type":"object","properties":{"ok":{"type":"boolean"}},"required":["ok"]},
			"strict":true
		}`)},
	})
	require.NoError(t, err)
	require.NotNil(t, out.OutputConfig)
	require.JSONEq(t, `{
		"type":"json_schema",
		"schema":{"type":"object","properties":{"ok":{"type":"boolean"}},"required":["ok"]}
	}`, string(out.OutputConfig.Format))
}

func TestResponsesToChatCompletionsKeepsInputFile(t *testing.T) {
	out, err := ResponsesToChatCompletionsRequest(&ResponsesRequest{
		Model: "gpt-4o",
		Input: json.RawMessage(`[
			{"type":"message","role":"user","content":[
				{"type":"input_text","text":"summarize"},
				{"type":"input_file","filename":"a.pdf","file_data":"data:application/pdf;base64,JVBERi0="}
			]}
		]`),
	})
	require.NoError(t, err)
	require.Len(t, out.Messages, 1)

	var parts []ChatContentPart
	require.NoError(t, json.Unmarshal(out.Messages[0].Content, &parts))
	require.Len(t, parts, 2)
	require.Equal(t, "file", parts[1].Type)
	require.Equal(t, "a.pdf", parts[1].File.Filename)
	require.Equal(t, "data:application/pdf;base64,JVBERi0=", parts[1].File.FileData)
}

func TestChatCompletionsToResponsesLiftsToolResultMedia(t *testing.T) {
	resp, err := ChatCompletionsToResponses(&ChatCompletionsRequest{
		Model: "gpt-5.2",
		Messages: []ChatMessage{
			{Role: "assistant", ToolCalls: []ChatToolCall{{
				ID: "call_1", Type: "function", Function: ChatFunctionCall{Name: "shot", Arguments: "{}"},
			}}},
			{Role: "tool", ToolCallID: "call_1", Content: json.RawMessage(`[
				{"type":"text","text":"ok"},
				{"type":"image_url","image_url":{"url":"data:image/png;base64,AQID"}}
			]`)},
		},
	})
	require.NoError(t, err)

	var items []ResponsesInputItem
	require.NoError(t, json.Unmarshal(resp.Input, &items))
	require.Len(t, items, 3)
	require.Equal(t, "function_call_output", items[1].Type)
	require.Equal(t, "ok", items[1].Output)
	require.Equal(t, "user", items[2].Role)

	var parts []ResponsesContentPart
	require.NoError(t, json.Unmarshal(items[2].Content, &parts))
	require.Len(t, parts, 1)
	require.Equal(t, "input_image", parts[0].Type)
	require.Equal(t, "data:image/png;base64,AQID", parts[0].ImageURL)
}

func TestAnthropicToolResultErrorStaysVisibleOnOpenAIBridges(t *testing.T) {
	req := &AnthropicRequest{
		Model:     "gpt-5.2",
		MaxTokens: 32,
		Messages: []AnthropicMessage{
			{Role: "assistant", Content: json.RawMessage(`[{"type":"tool_use","id":"toolu_1","name":"lookup","input":{}}]`)},
			{Role: "user", Content: json.RawMessage(`[{"type":"tool_result","tool_use_id":"toolu_1","content":"denied","is_error":true}]`)},
		},
	}

	responses, err := AnthropicToResponses(req)
	require.NoError(t, err)
	var items []ResponsesInputItem
	require.NoError(t, json.Unmarshal(responses.Input, &items))
	require.Equal(t, "function_call_output", items[1].Type)
	require.Equal(t, "Error: denied", items[1].Output)

	chat, err := AnthropicToChatCompletionsRequest(req)
	require.NoError(t, err)
	require.Equal(t, "tool", chat.Messages[1].Role)
	require.JSONEq(t, `"Error: denied"`, string(chat.Messages[1].Content))
}

func TestMessagesToGeminiKeepsURLImagesAndToolResultMedia(t *testing.T) {
	body, err := MessagesToGemini([]byte(`{
		"model":"gemini-2.5-pro",
		"messages":[
			{"role":"user","content":[
				{"type":"text","text":"see"},
				{"type":"image","source":{"type":"url","url":"https://example.com/a.png","media_type":"image/png"}}
			]},
			{"role":"assistant","content":[{"type":"tool_use","id":"call_1","name":"shot","input":{}}]},
			{"role":"user","content":[{"type":"tool_result","tool_use_id":"call_1","content":[
				{"type":"text","text":"captured"},
				{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AQID"}}
			]}]}
		]
	}`), func(map[string]any) error { return nil })
	require.NoError(t, err)
	require.Equal(t, "https://example.com/a.png", gjson.GetBytes(body, "contents.0.parts.1.fileData.fileUri").String())
	require.Equal(t, "captured", gjson.GetBytes(body, "contents.2.parts.0.functionResponse.response.content").String())
	require.Equal(t, "AQID", gjson.GetBytes(body, "contents.2.parts.1.inlineData.data").String())
}
