package cursor

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const (
	// MaxImageBytes bounds one decoded image.
	MaxImageBytes = 5 << 20
	// MaxRequestImageBytes bounds all decoded images of one request, history
	// included. Images share the single first Run frame.
	MaxRequestImageBytes = 10 << 20
)

// ErrInvalidImage reports an inline image that no retry can fix: undecodable,
// not one of the supported formats, or above a size limit. Its text is safe to
// return to the client.
var ErrInvalidImage = errors.New("cursor: invalid image")

// Image is one decoded inline image of a user message.
type Image struct {
	MimeType string
	Data     []byte
}

type contentPart struct {
	Type     string          `json:"type"`
	Text     string          `json:"text"`
	ImageURL json.RawMessage `json:"image_url"`
	Source   json.RawMessage `json:"source"`
}

// inlineImage returns the declared type and base64 payload of a Chat image_url,
// Responses input_image or Anthropic image part. Remote references are not
// inline: fetching them here would be a server-side request to a caller's URL.
func (part contentPart) inlineImage() (mimeType, encoded string, ok bool) {
	switch part.Type {
	case "image_url", "input_image":
		var url string
		if json.Unmarshal(part.ImageURL, &url) != nil {
			var nested struct {
				URL string `json:"url"`
			}
			if json.Unmarshal(part.ImageURL, &nested) != nil {
				return "", "", false
			}
			url = nested.URL
		}
		header, payload, found := strings.Cut(url, ",")
		if !found || len(header) < len("data:") || !strings.EqualFold(header[:len("data:")], "data:") {
			return "", "", false
		}
		parameters := strings.Split(header[len("data:"):], ";")
		if !strings.EqualFold(strings.TrimSpace(parameters[len(parameters)-1]), "base64") {
			return "", "", false
		}
		mimeType, encoded = parameters[0], payload
	case "image":
		var source struct {
			Type      string `json:"type"`
			MediaType string `json:"media_type"`
			Data      string `json:"data"`
		}
		if json.Unmarshal(part.Source, &source) != nil || source.Type != "base64" {
			return "", "", false
		}
		mimeType, encoded = source.MediaType, source.Data
	default:
		return "", "", false
	}
	switch mimeType = strings.ToLower(strings.TrimSpace(mimeType)); mimeType {
	case "image/png", "image/jpeg", "image/jpg", "image/gif", "image/webp":
		return mimeType, encoded, true
	}
	return "", "", false
}

func decodeImage(declared, encoded string) (Image, error) {
	// Reject by encoded length first so an oversized payload is never decoded.
	if base64.RawStdEncoding.DecodedLen(len(encoded)) > MaxImageBytes+2 {
		return Image{}, errImageTooLarge()
	}
	encoding := base64.StdEncoding
	if !strings.HasSuffix(strings.TrimRight(encoded, "\r\n"), "=") {
		encoding = base64.RawStdEncoding
	}
	data, err := encoding.DecodeString(encoded)
	if err != nil {
		return Image{}, fmt.Errorf("%w: data is not valid base64", ErrInvalidImage)
	}
	if len(data) > MaxImageBytes {
		return Image{}, errImageTooLarge()
	}
	// The bytes decide the type, as in Cursor's own client; callers mislabel images.
	mimeType := sniffImage(data)
	if mimeType == "" {
		return Image{}, fmt.Errorf("%w: data declared as %s is not a png, jpeg, gif or webp image", ErrInvalidImage, declared)
	}
	return Image{MimeType: mimeType, Data: data}, nil
}

func errImageTooLarge() error {
	return fmt.Errorf("%w: an image exceeds the %d MiB limit", ErrInvalidImage, MaxImageBytes>>20)
}

func sniffImage(data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}):
		return "image/jpeg"
	case bytes.HasPrefix(data, []byte("GIF8")):
		return "image/gif"
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "image/webp"
	}
	return ""
}

// CheckImageBudget enforces the per-request limit across the whole history.
func CheckImageBudget(messages []ChatMessage) error {
	total := 0
	for _, item := range messages {
		for _, image := range item.Images {
			total += len(image.Data)
		}
	}
	if total > MaxRequestImageBytes {
		return fmt.Errorf("%w: images in one request exceed the %d MiB total limit", ErrInvalidImage, MaxRequestImageBytes>>20)
	}
	return nil
}
