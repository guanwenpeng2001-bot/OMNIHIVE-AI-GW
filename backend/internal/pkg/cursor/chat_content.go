package cursor

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// ErrNonTextContent reports a content part the Run contract cannot carry:
// remote images, unsupported image types, audio, video and files. The gateway
// rejects such a request instead of silently dropping media input.
var ErrNonTextContent = errors.New("cursor: only text and inline png, jpeg, gif or webp image content is supported")

// Chat Completions accepts two content shapes: a plain string and an ordered
// array of typed parts. Text parts are concatenated in order; inline images on
// user messages are collected in order into Images. Every other part type stays
// rejected. Remaining message fields keep the plain decoder behaviour, and an
// absent or empty content (assistant tool-call history) stays valid empty text.
func (message *ChatMessage) UnmarshalJSON(payload []byte) error {
	var decoded struct {
		Role       string          `json:"role"`
		Content    json.RawMessage `json:"content"`
		ToolCalls  json.RawMessage `json:"tool_calls"`
		ToolCallID string          `json:"tool_call_id"`
		ToolExecID string          `json:"cursor_exec_id"`
	}
	if err := json.Unmarshal(payload, &decoded); err != nil {
		return err
	}
	content, images, err := chatMessageContent(decoded.Content, decoded.Role == "user")
	if err != nil {
		return err
	}
	message.Role = decoded.Role
	message.Content = content
	message.Images = images
	message.ToolCalls = decoded.ToolCalls
	message.ToolCallID = decoded.ToolCallID
	message.ToolExecID = decoded.ToolExecID
	return nil
}

// chatMessageContent splits one content field into Run text and inline images.
func chatMessageContent(raw json.RawMessage, allowImages bool) (string, []Image, error) {
	if len(raw) == 0 {
		return "", nil, nil
	}
	// A JSON null is valid empty text for every message role.
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text, nil, nil
	}
	var parts []contentPart
	if json.Unmarshal(raw, &parts) != nil {
		return "", nil, fmt.Errorf("cursor: content must be a string or an array of content parts")
	}
	var joined strings.Builder
	var images []Image
	for _, part := range parts {
		if part.Type == "text" {
			_, _ = joined.WriteString(part.Text)
			continue
		}
		mimeType, encoded, inline := part.inlineImage()
		if !allowImages || !inline {
			return "", nil, fmt.Errorf("%w: %q", ErrNonTextContent, part.Type)
		}
		image, err := decodeImage(mimeType, encoded)
		if err != nil {
			return "", nil, err
		}
		images = append(images, image)
	}
	return joined.String(), images, nil
}
