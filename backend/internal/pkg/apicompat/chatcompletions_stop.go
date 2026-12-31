package apicompat

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ChatStopSequences parses a Chat Completions `stop` value, which may be a
// string or an array of strings.
func ChatStopSequences(raw json.RawMessage) ([]string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		single = strings.TrimSpace(single)
		if single == "" {
			return nil, nil
		}
		return []string{single}, nil
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err != nil {
		return nil, fmt.Errorf("stop must be a string or array of strings")
	}
	out := make([]string, 0, len(many))
	for _, item := range many {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		out = append(out, item)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// PreserveChatCompletionStopSequences copies Chat Completions stop sequences
// onto an Anthropic request after the Responses bridge, which has no stop field.
func PreserveChatCompletionStopSequences(req *ChatCompletionsRequest, anthropicReq *AnthropicRequest) error {
	if req == nil || anthropicReq == nil {
		return nil
	}
	seqs, err := ChatStopSequences(req.Stop)
	if err != nil {
		return err
	}
	if len(seqs) > 0 {
		anthropicReq.StopSeqs = seqs
	}
	return nil
}
