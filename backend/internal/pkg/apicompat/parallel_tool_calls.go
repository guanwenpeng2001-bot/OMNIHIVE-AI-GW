package apicompat

import (
	"encoding/json"
	"fmt"
)

// applyResponsesParallelToolCalls maps Responses/Chat Completions
// parallel_tool_calls=false onto Anthropic tool_choice.disable_parallel_tool_use.
func applyResponsesParallelToolCalls(req *ResponsesRequest, out *AnthropicRequest) error {
	if req == nil || out == nil || req.ParallelToolCalls == nil || *req.ParallelToolCalls || len(out.Tools) == 0 {
		return nil
	}
	choice := map[string]any{}
	if len(out.ToolChoice) > 0 {
		if err := json.Unmarshal(out.ToolChoice, &choice); err != nil {
			return fmt.Errorf("tool_choice must be an object to disable parallel tool use")
		}
	}
	if _, ok := choice["type"]; !ok {
		choice["type"] = "auto"
	}
	choice["disable_parallel_tool_use"] = true
	encoded, err := json.Marshal(choice)
	if err != nil {
		return err
	}
	out.ToolChoice = encoded
	return nil
}

func anthropicDisableParallelToolUse(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var choice struct {
		DisableParallelToolUse *bool `json:"disable_parallel_tool_use"`
	}
	if err := json.Unmarshal(raw, &choice); err != nil || choice.DisableParallelToolUse == nil {
		return false
	}
	return *choice.DisableParallelToolUse
}
