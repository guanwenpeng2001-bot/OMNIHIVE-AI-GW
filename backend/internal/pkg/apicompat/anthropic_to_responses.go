package apicompat

import (
	"encoding/json"
	"fmt"
	"strings"
)

// AnthropicToResponses converts an Anthropic Messages request directly into
// a Responses API request. This preserves fields that would be lost in a
// Chat Completions intermediary round-trip (e.g. thinking, cache_control,
// structured system prompts).
func AnthropicToResponses(req *AnthropicRequest) (*ResponsesRequest, error) {
	return anthropicToResponses(req, false)
}

// AnthropicToResponsesWithCacheControl opts into public Responses text boundaries.
// The caller must verify the transport; the default converter never injects them.
func AnthropicToResponsesWithCacheControl(req *AnthropicRequest) (*ResponsesRequest, error) {
	return anthropicToResponses(req, true)
}

func anthropicToResponses(req *AnthropicRequest, mapCacheControl bool) (*ResponsesRequest, error) {
	if req == nil {
		return nil, fmt.Errorf("anthropic request is nil")
	}
	// These controls are supported by Messages, but the selected Responses
	// trunk has no equivalent. Keep the rejection at this conversion boundary.
	if len(req.StopSeqs) > 0 {
		return nil, fmt.Errorf("stop_sequences cannot be represented by the Responses upstream protocol")
	}
	if req.TopK != nil {
		return nil, fmt.Errorf("top_k cannot be represented by the Responses upstream protocol")
	}
	if err := validateAnthropicReasoningForOpenAI(req); err != nil {
		return nil, err
	}
	input, err := convertAnthropicToResponsesInput(req.System, req.Messages, mapCacheControl)
	if err != nil {
		return nil, err
	}

	inputJSON, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}

	out := &ResponsesRequest{
		Model:   req.Model,
		Input:   inputJSON,
		Stream:  req.Stream,
		Include: []string{"reasoning.encrypted_content"},
	}

	// Reasoning models (gpt-5.x) served via the Responses API do not accept
	// sampling parameters. Sending temperature or top_p causes a 400
	// "Unsupported parameter" error, so we only forward them for non-reasoning
	// models.
	if !isReasoningModel(req.Model) {
		out.Temperature = req.Temperature
		out.TopP = req.TopP
	}

	storeFalse := false
	out.Store = &storeFalse
	parallelToolCalls := !anthropicDisableParallelToolUse(req.ToolChoice)
	out.ParallelToolCalls = &parallelToolCalls
	out.Text = &ResponsesText{Verbosity: "medium"}
	if req.OutputConfig != nil {
		out.Text.Format, err = anthropicOutputFormatToResponses(req.OutputConfig.Format)
		if err != nil {
			return nil, err
		}
	}

	if req.MaxTokens > 0 {
		v := req.MaxTokens
		out.MaxOutputTokens = &v
	}

	if len(req.Tools) > 0 {
		out.Tools = convertAnthropicToolsToResponses(req.Tools)
	}

	// Only translate an actual preference; otherwise let the upstream use its
	// native default rather than inventing an effort unsupported by that model.
	effort := anthropicReasoningEffort(req)
	if effort != "" {
		out.Reasoning = &ResponsesReasoning{Effort: effort}
		if effort != "none" {
			out.Reasoning.Summary = "auto"
		}
	}

	// Convert tool_choice
	if len(req.ToolChoice) > 0 {
		tc, err := convertAnthropicToolChoiceToResponses(req.ToolChoice)
		if err != nil {
			return nil, fmt.Errorf("convert tool_choice: %w", err)
		}
		out.ToolChoice = tc
	}

	if mapCacheControl && HasResponsesPromptCacheBreakpoint(out.Input) {
		out.PromptCacheOptions = json.RawMessage(`{"mode":"explicit"}`)
	}
	return out, nil
}

// convertAnthropicToolChoiceToResponses maps Anthropic tool_choice to Responses format.
//
//	{"type":"auto"}            → "auto"
//	{"type":"any"}             → "required"
//	{"type":"none"}            → "none"
//	{"type":"tool","name":"X"} → {"type":"function","name":"X"}
func convertAnthropicToolChoiceToResponses(raw json.RawMessage) (json.RawMessage, error) {
	var tc struct {
		Type string `json:"type"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(raw, &tc); err != nil {
		return nil, err
	}

	switch tc.Type {
	case "auto":
		return json.Marshal("auto")
	case "any":
		return json.Marshal("required")
	case "none":
		return json.Marshal("none")
	case "tool":
		return json.Marshal(map[string]any{
			"type": "function",
			"name": tc.Name,
		})
	default:
		// Pass through unknown types as-is
		return raw, nil
	}
}

// convertAnthropicToResponsesInput builds the Responses API input items array
// from the Anthropic system field and message list.
func convertAnthropicToResponsesInput(system json.RawMessage, msgs []AnthropicMessage, mapCacheControl bool) ([]ResponsesInputItem, error) {
	var out []ResponsesInputItem

	// System prompt → developer role input item. ChatGPT Codex SSE behaves like
	// Codex CLI here: keeping Anthropic system text in input preserves the
	// conversation/cache shape better than moving it into instructions.
	if len(system) > 0 {
		sysParts, err := parseAnthropicSystemContentPartsWithCacheControl(system, mapCacheControl)
		if err != nil {
			return nil, err
		}
		if len(sysParts) > 0 {
			content, _ := json.Marshal(sysParts)
			out = append(out, ResponsesInputItem{
				Type:    "message",
				Role:    "developer",
				Content: content,
			})
		}
	}

	for _, m := range msgs {
		items, err := anthropicMsgToResponsesItems(m, mapCacheControl)
		if err != nil {
			return nil, err
		}
		out = append(out, items...)
	}
	return out, nil
}

// parseAnthropicSystemContentParts handles the Anthropic system field which can
// be a plain string or an array of text blocks. Claude Code may include an
// x-anthropic-billing-header block; airgate drops it before sending to Codex.
func parseAnthropicSystemContentParts(raw json.RawMessage) ([]ResponsesContentPart, error) {
	return parseAnthropicSystemContentPartsWithCacheControl(raw, false)
}
func parseAnthropicSystemContentPartsWithCacheControl(raw json.RawMessage, mapCacheControl bool) ([]ResponsesContentPart, error) {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		if isAnthropicBillingHeaderText(s) || s == "" {
			return nil, nil
		}
		return []ResponsesContentPart{{Type: "input_text", Text: s}}, nil
	}
	var blocks []AnthropicContentBlock
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return nil, err
	}
	var parts []ResponsesContentPart
	for _, b := range blocks {
		if b.Type == "text" && b.Text != "" && !isAnthropicBillingHeaderText(b.Text) {
			parts = append(parts, anthropicTextPartWithCacheControl("input_text", b, mapCacheControl))
		}
	}
	return parts, nil
}

func isAnthropicBillingHeaderText(text string) bool {
	return strings.HasPrefix(text, "x-anthropic-billing-header: ")
}

// anthropicMsgToResponsesItems converts a single Anthropic message into one
// or more Responses API input items.
func anthropicMsgToResponsesItems(m AnthropicMessage, mapCacheControl bool) ([]ResponsesInputItem, error) {
	switch m.Role {
	case "user":
		return anthropicUserToResponses(m.Content, mapCacheControl)
	case "assistant":
		return anthropicAssistantToResponses(m.Content, mapCacheControl)
	default:
		return anthropicUserToResponses(m.Content, mapCacheControl)
	}
}

// anthropicUserToResponses handles an Anthropic user message. Content can be a
// plain string or an array of blocks. tool_result blocks are extracted into
// function_call_output items. Image blocks are converted to input_image parts.
func anthropicUserToResponses(raw json.RawMessage, mapCacheControl bool) ([]ResponsesInputItem, error) {
	// Try plain string.
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		parts := []ResponsesContentPart{{Type: "input_text", Text: s}}
		partsJSON, err := json.Marshal(parts)
		if err != nil {
			return nil, err
		}
		return []ResponsesInputItem{{Type: "message", Role: "user", Content: partsJSON}}, nil
	}

	var blocks []AnthropicContentBlock
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return nil, err
	}

	var out []ResponsesInputItem
	var toolResultImageParts []ResponsesContentPart

	// Extract tool_result blocks → function_call_output items.
	// Images inside tool_results are extracted separately because the
	// Responses API function_call_output.output only accepts strings.
	for _, b := range blocks {
		if b.Type != "tool_result" {
			continue
		}
		outputText, imageParts, err := convertToolResultOutput(b)
		if err != nil {
			return nil, err
		}
		out = append(out, ResponsesInputItem{
			Type:   "function_call_output",
			CallID: toResponsesCallID(b.ToolUseID),
			Output: outputText,
		})
		toolResultImageParts = append(toolResultImageParts, imageParts...)
	}

	// Remaining text + image blocks → user message with content parts.
	// Also include images extracted from tool_results so the model can see them.
	var parts []ResponsesContentPart
	for _, b := range blocks {
		switch b.Type {
		case "text":
			if b.Text != "" {
				parts = append(parts, anthropicTextPartWithCacheControl("input_text", b, mapCacheControl))
			}
		case "image":
			if uri := anthropicImageRef(b.Source); uri != "" {
				parts = append(parts, ResponsesContentPart{Type: "input_image", ImageURL: uri})
			}
		case "document":
			part, err := anthropicDocumentToResponsesFile(b.Source)
			if err != nil {
				return nil, err
			}
			if part.Type != "" {
				parts = append(parts, part)
			}
		}
	}
	parts = append(parts, toolResultImageParts...)

	if len(parts) > 0 {
		content, err := json.Marshal(parts)
		if err != nil {
			return nil, err
		}
		out = append(out, ResponsesInputItem{Type: "message", Role: "user", Content: content})
	}

	return out, nil
}

// anthropicAssistantToResponses handles an Anthropic assistant message.
// Text content → assistant message with output_text parts.
// tool_use blocks → function_call items.
// thinking blocks with signature → reasoning items (encrypted_content) so
// multi-turn Grok/Codex prompt cache can reuse prior reasoning prefixes.
// thinking without signature remains ignored (not accepted as plain text input).
func anthropicAssistantToResponses(raw json.RawMessage, mapCacheControl bool) ([]ResponsesInputItem, error) {
	// Try plain string.
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		parts := []ResponsesContentPart{{Type: "output_text", Text: s}}
		partsJSON, err := json.Marshal(parts)
		if err != nil {
			return nil, err
		}
		return []ResponsesInputItem{{Type: "message", Role: "assistant", Content: partsJSON}}, nil
	}

	var blocks []AnthropicContentBlock
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return nil, err
	}

	var items []ResponsesInputItem

	// Preserve turn order: reasoning → assistant text → tool calls. xAI/Codex
	// multi-turn cache and tool continuations expect reasoning before the
	// assistant message that followed it.
	for _, b := range blocks {
		if b.Type != "thinking" {
			continue
		}
		sig := strings.TrimSpace(b.Signature)
		// Only replay provider ciphertext. Skip GPT/Codex-style gAAAA blobs and
		// empty placeholders — xAI returns 400 on decrypt for foreign signatures.
		if sig == "" || strings.HasPrefix(sig, "gAAAA") {
			continue
		}
		items = append(items, ResponsesInputItem{
			Type:             "reasoning",
			EncryptedContent: sig,
		})
	}

	// Text content → assistant message with output_text content parts.
	text := extractAnthropicTextFromBlocks(blocks)
	if text != "" {
		parts := []ResponsesContentPart{{Type: "output_text", Text: text}}
		hasBoundary := false
		if mapCacheControl {
			for _, block := range blocks {
				if block.Type == "text" && block.Text != "" && block.CacheControl != nil && strings.TrimSpace(block.CacheControl.Type) == "ephemeral" {
					hasBoundary = true
					break
				}
			}
		}
		if hasBoundary {
			parts = nil
			for _, block := range blocks {
				if block.Type == "text" && block.Text != "" {
					parts = append(parts, anthropicTextPartWithCacheControl("output_text", block, true))
				}
			}
		}
		partsJSON, err := json.Marshal(parts)
		if err != nil {
			return nil, err
		}
		items = append(items, ResponsesInputItem{Type: "message", Role: "assistant", Content: partsJSON})
	}

	// tool_use → function_call items.
	for _, b := range blocks {
		if b.Type != "tool_use" {
			continue
		}
		args := "{}"
		if len(b.Input) > 0 {
			args = string(b.Input)
		}
		fcID := toResponsesCallID(b.ID)
		items = append(items, ResponsesInputItem{
			Type:      "function_call",
			CallID:    fcID,
			Name:      b.Name,
			Arguments: args,
		})
	}

	return items, nil
}

// toResponsesCallID preserves Anthropic tool IDs as Responses call_id values.
// Claude Code sends tool_result.tool_use_id back verbatim, and ChatGPT Codex
// continuation expects that call_id to match the original tool_use id.
func toResponsesCallID(id string) string {
	return id
}

// fromResponsesCallID reverses old prefixed IDs while preserving current IDs.
func fromResponsesCallID(id string) string {
	if after, ok := strings.CutPrefix(id, "fc_"); ok {
		// Only strip if the remainder doesn't look like it was already "fc_" prefixed.
		// E.g. "fc_toolu_xxx" → "toolu_xxx", "fc_call_xxx" → "call_xxx"
		if strings.HasPrefix(after, "toolu_") || strings.HasPrefix(after, "call_") {
			return after
		}
	}
	return id
}

// anthropicImageToDataURI converts an AnthropicImageSource to a data URI string.
// Returns "" if the source is nil or has no data.
func anthropicImageToDataURI(src *AnthropicImageSource) string {
	if src == nil || src.Data == "" {
		return ""
	}
	mediaType := src.MediaType
	if mediaType == "" {
		mediaType = "image/png"
	}
	return "data:" + mediaType + ";base64," + src.Data
}

// anthropicImageRef returns a Responses/Chat image URL for base64 or remote sources.
func anthropicImageRef(src *AnthropicImageSource) string {
	if src == nil {
		return ""
	}
	if strings.EqualFold(strings.TrimSpace(src.Type), "url") {
		return strings.TrimSpace(src.URL)
	}
	return anthropicImageToDataURI(src)
}

func anthropicDocumentToResponsesFile(src *AnthropicImageSource) (ResponsesContentPart, error) {
	if src == nil {
		return ResponsesContentPart{}, nil
	}
	if strings.EqualFold(strings.TrimSpace(src.Type), "url") && strings.TrimSpace(src.URL) != "" {
		return ResponsesContentPart{}, fmt.Errorf("document URL sources cannot be represented by the Responses upstream protocol")
	}
	if src.Data == "" {
		return ResponsesContentPart{}, nil
	}
	mediaType := src.MediaType
	if mediaType == "" {
		mediaType = "application/pdf"
	}
	return ResponsesContentPart{
		Type:     "input_file",
		FileData: "data:" + mediaType + ";base64," + src.Data,
	}, nil
}

func anthropicDocumentToChatFile(src *AnthropicImageSource) (*ChatFile, error) {
	part, err := anthropicDocumentToResponsesFile(src)
	if err != nil {
		return nil, err
	}
	if part.Type == "" {
		return nil, nil
	}
	return &ChatFile{Filename: part.Filename, FileData: part.FileData, FileID: part.FileID}, nil
}

// convertToolResultOutput extracts text and image content from a tool_result
// block. Returns the text as a string for the function_call_output Output
// field, plus any image parts that must be sent in a separate user message
// (the Responses API output field only accepts strings).
func convertToolResultOutput(b AnthropicContentBlock) (string, []ResponsesContentPart, error) {
	if len(b.Content) == 0 {
		return anthropicToolResultOutputText(b.IsError, "(empty)"), nil, nil
	}

	// Try plain string content.
	var s string
	if err := json.Unmarshal(b.Content, &s); err == nil {
		if s == "" {
			s = "(empty)"
		}
		return anthropicToolResultOutputText(b.IsError, s), nil, nil
	}

	// Array of content blocks — may contain text and/or images.
	var inner []AnthropicContentBlock
	if err := json.Unmarshal(b.Content, &inner); err != nil {
		return anthropicToolResultOutputText(b.IsError, "(empty)"), nil, nil
	}

	// Separate text (for function_call_output) from images (for user message).
	var textParts []string
	var imageParts []ResponsesContentPart
	for _, ib := range inner {
		switch ib.Type {
		case "text":
			if ib.Text != "" {
				textParts = append(textParts, ib.Text)
			}
		case "image":
			if uri := anthropicImageRef(ib.Source); uri != "" {
				imageParts = append(imageParts, ResponsesContentPart{Type: "input_image", ImageURL: uri})
			}
		case "document":
			part, err := anthropicDocumentToResponsesFile(ib.Source)
			if err != nil {
				return "", nil, err
			}
			if part.Type != "" {
				imageParts = append(imageParts, part)
			}
		}
	}

	text := strings.Join(textParts, "\n\n")
	if text == "" {
		text = "(empty)"
	}
	return anthropicToolResultOutputText(b.IsError, text), imageParts, nil
}

func anthropicToolResultOutputText(isError bool, text string) string {
	if !isError {
		return text
	}
	if strings.TrimSpace(text) == "" || text == "(empty)" {
		return "Tool execution failed with no output."
	}
	if strings.HasPrefix(text, "Error:") {
		return text
	}
	return "Error: " + text
}

// extractAnthropicTextFromBlocks joins all text blocks, ignoring thinking/
// tool_use/tool_result blocks.
func extractAnthropicTextFromBlocks(blocks []AnthropicContentBlock) string {
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" && b.Text != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n\n")
}

// Native Messages forwarding retains its own controls. Cross-protocol requests
// translate a positive token budget into an effort preference, not a token cap.
func validateAnthropicReasoningForOpenAI(req *AnthropicRequest) error {
	if req.Thinking != nil {
		switch req.Thinking.Type {
		case "enabled", "adaptive", "disabled":
		default:
			return fmt.Errorf("invalid thinking.type %q", req.Thinking.Type)
		}
	}
	if req.Thinking != nil && req.Thinking.BudgetTokens < 0 {
		return fmt.Errorf("thinking.budget_tokens must be non-negative")
	}
	return nil
}

// anthropicReasoningEffort is shared by both OpenAI bridges. Disabling thinking
// takes precedence; explicit effort outranks the approximate budget preference.
// The original budget and max_tokens are not rewritten or claimed to be exact
// OpenAI reasoning-token limits.
func anthropicReasoningEffort(req *AnthropicRequest) string {
	if req.Thinking != nil && req.Thinking.Type == "disabled" {
		return "none"
	}
	if req.Thinking == nil && (req.OutputConfig == nil || req.OutputConfig.Effort == "") {
		return ""
	}
	effort := ""
	if req.OutputConfig != nil && req.OutputConfig.Effort != "" {
		effort = req.OutputConfig.Effort
	} else if req.Thinking != nil && req.Thinking.BudgetTokens > 0 {
		switch {
		case req.Thinking.BudgetTokens <= 4096:
			effort = "low"
		case req.Thinking.BudgetTokens <= 16384:
			effort = "medium"
		default:
			effort = "high"
		}
	}
	return mapAnthropicEffortToResponses(effort)
}

// mapAnthropicEffortToResponses maps shared effort levels directly and maps
// Anthropic's max to OpenAI's xhigh.
func mapAnthropicEffortToResponses(effort string) string {
	if effort == "max" {
		return "xhigh"
	}
	return effort // low→low, medium→medium, high→high, unknown→passthrough
}

// convertAnthropicToolsToResponses maps Anthropic tool definitions to
// Responses API tools. Server-side tools like web_search are mapped to their
// OpenAI equivalents; regular tools become function tools.
func convertAnthropicToolsToResponses(tools []AnthropicTool) []ResponsesTool {
	var out []ResponsesTool
	for _, t := range tools {
		// Anthropic server tools like "web_search_20250305" → OpenAI {"type":"web_search"}
		if strings.HasPrefix(t.Type, "web_search") {
			out = append(out, ResponsesTool{Type: "web_search"})
			continue
		}
		out = append(out, ResponsesTool{
			Type:        "function",
			Name:        t.Name,
			Description: t.Description,
			Parameters:  normalizeToolParameters(t.InputSchema),
			Strict:      boolPtr(false),
		})
	}
	return out
}

func boolPtr(v bool) *bool {
	return &v
}

// isReasoningModel reports whether model is a reasoning model that does not
// support sampling parameters (temperature, top_p) via the Responses API.
// All gpt-5.x models are reasoning-only; the Responses API returns
// "Unsupported parameter: temperature" if these fields are present.
func isReasoningModel(model string) bool {
	return strings.HasPrefix(model, "gpt-5")
}

// normalizeToolParameters ensures the tool parameter schema is valid for
// OpenAI's Responses API, which requires "properties" on object schemas.
//
//   - nil/empty → {"type":"object","properties":{}}
//   - type=object without properties → adds "properties": {}
//   - otherwise → returned unchanged
func normalizeToolParameters(schema json.RawMessage) json.RawMessage {
	if len(schema) == 0 || string(schema) == "null" {
		return json.RawMessage(`{"type":"object","properties":{}}`)
	}

	var m map[string]json.RawMessage
	if err := json.Unmarshal(schema, &m); err != nil {
		return schema
	}

	typ := m["type"]
	if string(typ) != `"object"` {
		return schema
	}

	if _, ok := m["properties"]; ok {
		return schema
	}

	m["properties"] = json.RawMessage(`{}`)
	out, err := json.Marshal(m)
	if err != nil {
		return schema
	}
	return out
}

func anthropicTextPartWithCacheControl(kind string, block AnthropicContentBlock, enabled bool) ResponsesContentPart {
	part := ResponsesContentPart{Type: kind, Text: block.Text}
	if enabled && block.CacheControl != nil && strings.TrimSpace(block.CacheControl.Type) == "ephemeral" {
		part.PromptCacheBreakpoint = &ResponsesPromptCacheBreakpoint{Mode: "explicit"}
	}
	return part
}

// HasResponsesPromptCacheBreakpoint examines surviving input, after any replay trimming.
func HasResponsesPromptCacheBreakpoint(input json.RawMessage) bool {
	var items []struct {
		PromptCacheBreakpoint json.RawMessage `json:"prompt_cache_breakpoint"`
		Content               json.RawMessage `json:"content"`
	}
	if json.Unmarshal(input, &items) != nil {
		return false
	}
	for _, item := range items {
		if len(item.PromptCacheBreakpoint) > 0 && string(item.PromptCacheBreakpoint) != "null" {
			return true
		}
		var parts []ResponsesContentPart
		if json.Unmarshal(item.Content, &parts) == nil {
			for _, part := range parts {
				if part.PromptCacheBreakpoint != nil {
					return true
				}
			}
		}
	}
	return false
}
