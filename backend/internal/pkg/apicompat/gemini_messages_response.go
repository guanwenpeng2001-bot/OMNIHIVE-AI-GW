package apicompat

import (
	"encoding/base64"
	"fmt"
	"strings"
)

func GeminiToMessages(geminiResp map[string]any, model, messageID string, includeInlineData bool, toolID func(map[string]any) string, usage map[string]any) map[string]any {
	contentBlocks := make([]any, 0)
	sawToolUse := false
	if candidates, ok := geminiResp["candidates"].([]any); ok && len(candidates) > 0 {
		if cand, ok := candidates[0].(map[string]any); ok {
			if content, ok := cand["content"].(map[string]any); ok {
				if parts, ok := content["parts"].([]any); ok {
					for _, part := range parts {
						pm, ok := part.(map[string]any)
						if !ok {
							continue
						}
						text, _ := pm["text"].(string)
						thought, _ := pm["thought"].(bool)
						signature, _ := pm["thoughtSignature"].(string)
						if thought && (text != "" || signature != "") {
							block := map[string]any{"type": "thinking", "thinking": text, "signature": signature}
							contentBlocks = append(contentBlocks, block)
						} else if text != "" {
							contentBlocks = append(contentBlocks, map[string]any{"type": "text", "text": text})
						}
						if includeInlineData {
							if markdown := GeminiPartImageMarkdown(pm); markdown != "" {
								contentBlocks = append(contentBlocks, map[string]any{
									"type": "text",
									"text": markdown,
								})
							}
						}
						if fc, ok := pm["functionCall"].(map[string]any); ok {
							name, _ := fc["name"].(string)
							if strings.TrimSpace(name) == "" {
								name = "tool"
							}
							args := fc["args"]
							sawToolUse = true
							toolUse := map[string]any{
								"type":  "tool_use",
								"id":    toolID(fc),
								"name":  name,
								"input": args,
							}
							if signature != "" {
								toolUse["signature"] = signature
							}
							contentBlocks = append(contentBlocks, toolUse)
						}
					}
				}
			}
		}
	}

	finishReason := GeminiFinishReason(geminiResp)
	if finishReason == "" {
		finishReason = GeminiPromptBlockReason(geminiResp)
	}
	stopReason := GeminiMessagesStopReason(finishReason, sawToolUse)

	return map[string]any{
		"id":            messageID,
		"type":          "message",
		"role":          "assistant",
		"model":         model,
		"content":       contentBlocks,
		"stop_reason":   stopReason,
		"stop_sequence": nil,
		"usage":         usage,
	}
}

// GeminiMessagesHaveVisibleOutput reports whether converted Messages content
// includes assistant text or a tool call. Thinking-only replies do not count.
func GeminiMessagesHaveVisibleOutput(claudeResp map[string]any) bool {
	blocks, _ := claudeResp["content"].([]any)
	return geminiContentBlocksHaveVisibleOutput(blocks)
}

// GeminiPartImageMarkdown renders a Gemini image part as Chat Completions
// markdown. inlineData wins over a mirrored fileData part of the same payload.
func GeminiPartImageMarkdown(part map[string]any) string {
	if part == nil {
		return ""
	}
	if inline, ok := part["inlineData"].(map[string]any); ok {
		mimeType, _ := inline["mimeType"].(string)
		data, _ := inline["data"].(string)
		if IsGeminiInlineImageMIMEType(mimeType) && IsValidGeminiInlineBase64(data) {
			return fmt.Sprintf("![image](data:%s;base64,%s)", mimeType, data)
		}
	}
	file, _ := part["fileData"].(map[string]any)
	if file == nil {
		file, _ = part["file_data"].(map[string]any)
	}
	if file == nil {
		return ""
	}
	mimeType, _ := file["mimeType"].(string)
	if mimeType == "" {
		mimeType, _ = file["mime_type"].(string)
	}
	uri, _ := file["fileUri"].(string)
	if uri == "" {
		uri, _ = file["file_uri"].(string)
	}
	uri = strings.TrimSpace(uri)
	if uri == "" {
		return ""
	}
	normalizedMIME := strings.ToLower(strings.TrimSpace(mimeType))
	if normalizedMIME != "" && !strings.HasPrefix(normalizedMIME, "image/") {
		return ""
	}
	return fmt.Sprintf("![image](%s)", uri)
}

func IsGeminiInlineImageMIMEType(mimeType string) bool {
	switch mimeType {
	case "image/gif", "image/jpeg", "image/png", "image/webp":
		return true
	default:
		return false
	}
}

func IsValidGeminiInlineBase64(data string) bool {
	if data == "" {
		return false
	}
	_, err := base64.StdEncoding.DecodeString(data)
	return err == nil
}

func GeminiFinishReason(geminiResp map[string]any) string {
	if candidates, ok := geminiResp["candidates"].([]any); ok && len(candidates) > 0 {
		if cand, ok := candidates[0].(map[string]any); ok {
			if fr, ok := cand["finishReason"].(string); ok {
				return fr
			}
		}
	}
	return ""
}

// GeminiPromptBlockReason returns promptFeedback.blockReason when the prompt
// was rejected before generation.
func GeminiPromptBlockReason(geminiResp map[string]any) string {
	feedback, _ := geminiResp["promptFeedback"].(map[string]any)
	if feedback == nil {
		return ""
	}
	reason, _ := feedback["blockReason"].(string)
	return strings.TrimSpace(reason)
}

func GeminiFinishReasonToMessagesStopReason(finishReason string) string {
	switch strings.ToUpper(strings.TrimSpace(finishReason)) {
	case "MAX_TOKENS":
		return "max_tokens"
	case "STOP", "":
		return "end_turn"
	case "SAFETY", "RECITATION", "LANGUAGE", "BLOCKLIST", "PROHIBITED_CONTENT", "SPII",
		"IMAGE_SAFETY", "IMAGE_PROHIBITED_CONTENT", "IMAGE_RECITATION":
		return "refusal"
	default:
		return "end_turn"
	}
}

// GeminiMessagesStopReason maps a Gemini finish or prompt-block reason onto an
// Anthropic stop_reason. Content-filter refusals win over tool_use so clients
// do not continue a blocked turn as a successful tool call.
func GeminiMessagesStopReason(finishReason string, sawToolUse bool) string {
	stopReason := GeminiFinishReasonToMessagesStopReason(finishReason)
	if stopReason == "refusal" {
		return stopReason
	}
	if sawToolUse {
		return "tool_use"
	}
	return stopReason
}

// GeminiMalformedFunctionCallWithoutContent reports an empty invalid tool-call
// finish. Retrying another account is useful; reporting end_turn is not.
func GeminiMalformedFunctionCallWithoutContent(finishReason string, sawVisibleContent bool) bool {
	return strings.EqualFold(strings.TrimSpace(finishReason), "MALFORMED_FUNCTION_CALL") && !sawVisibleContent
}

func geminiContentBlocksHaveVisibleOutput(blocks []any) bool {
	for _, block := range blocks {
		item, ok := block.(map[string]any)
		if !ok {
			continue
		}
		switch item["type"] {
		case "text":
			if text, _ := item["text"].(string); strings.TrimSpace(text) != "" {
				return true
			}
		case "tool_use":
			return true
		}
	}
	return false
}
