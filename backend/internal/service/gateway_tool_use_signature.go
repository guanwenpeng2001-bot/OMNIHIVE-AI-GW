package service

import (
	"bytes"
	"fmt"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// StripAnthropicToolUseSignatures removes Gemini/Antigravity thought signatures
// that were copied onto Messages tool_use blocks. Anthropic and Bedrock reject
// that extra field with HTTP 400 "Extra inputs are not permitted". Thinking
// block signatures are left untouched.
func StripAnthropicToolUseSignatures(body []byte) []byte {
	if !bytes.Contains(body, []byte(`"tool_use"`)) || !bytes.Contains(body, []byte(`"signature"`)) {
		return body
	}
	messages := gjson.GetBytes(body, "messages")
	if !messages.IsArray() {
		return body
	}

	out := body
	for i, msg := range messages.Array() {
		content := msg.Get("content")
		if !content.IsArray() {
			continue
		}
		for j, block := range content.Array() {
			if block.Get("type").String() != "tool_use" || !block.Get("signature").Exists() {
				continue
			}
			next, err := sjson.DeleteBytes(out, fmt.Sprintf("messages.%d.content.%d.signature", i, j))
			if err != nil {
				return body
			}
			out = next
		}
	}
	return out
}

// sanitizeAnthropicCompatibleHistory strips history that Anthropic-compatible
// upstreams cannot accept: emulated web-search blocks and tool_use signatures.
func sanitizeAnthropicCompatibleHistory(body []byte, mappedModel string) []byte {
	body = FilterWebSearchHistoryBlocks(body, mappedModel)
	return StripAnthropicToolUseSignatures(body)
}
