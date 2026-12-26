package service

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"strings"

	"github.com/tidwall/gjson"
)

const omittedCorruptedImageText = "[omitted corrupted image]"

// SanitizeCorruptBase64Images validates inline base64 image payloads across
// Anthropic, OpenAI Chat Completions, OpenAI Responses, and Gemini request
// bodies without full pixel decoding.
//
// Fast path: when no inline base64 images are present, or when every inline
// base64 image has valid structural framing (PNG IHDR..IEND, JPEG SOI..EOI,
// GIF 0x3B trailer, WebP RIFF length), the original body slice is returned
// byte-for-byte unchanged so prompt cache prefixes are never perturbed.
//
// Structurally truncated or corrupted inline base64 images are replaced in
// place with a neutral text block so poisoned conversation history cannot
// permanently trigger upstream HTTP 400 rejections. Only the corrupt block's
// byte span is rewritten: key order, number precision, and every byte before
// it are preserved. Remote URL images are never touched.
func SanitizeCorruptBase64Images(body []byte) ([]byte, bool) {
	if len(body) == 0 {
		return body, false
	}
	if !bytes.Contains(body, []byte("base64")) &&
		!bytes.Contains(body, []byte("inlineData")) &&
		!bytes.Contains(body, []byte("inline_data")) {
		return body, false
	}
	root := gjson.ParseBytes(body)
	if !root.IsObject() {
		return body, false
	}
	var edits []imageSpanEdit
	root.ForEach(func(key, value gjson.Result) bool {
		switch key.String() {
		case "messages", "input", "contents":
			if value.IsArray() {
				collectCorruptImageEdits(body, value, "", &edits)
			}
		}
		return true
	})
	if len(edits) == 0 {
		return body, false
	}
	out := make([]byte, 0, len(body))
	cursor := 0
	for _, edit := range edits {
		if edit.start < cursor {
			// Overlapping spans cannot happen for well-formed JSON; refuse to
			// rewrite rather than risk producing invalid output.
			return body, false
		}
		out = append(out, body[cursor:edit.start]...)
		out = append(out, edit.replacement...)
		cursor = edit.end
	}
	out = append(out, body[cursor:]...)
	if !gjson.ValidBytes(out) {
		return body, false
	}
	return out, true
}

type imageSpanEdit struct {
	start, end  int
	replacement []byte
}

// collectCorruptImageEdits walks v in document order and records a span edit
// for every corrupt inline image block. role carries the enclosing message
// role so OpenAI Responses assistant items receive output_text blocks.
func collectCorruptImageEdits(body []byte, v gjson.Result, role string, edits *[]imageSpanEdit) {
	if v.IsArray() {
		v.ForEach(func(_, child gjson.Result) bool {
			collectCorruptImageEdits(body, child, role, edits)
			return true
		})
		return
	}
	if !v.IsObject() {
		return
	}
	if r := v.Get("role"); r.Type == gjson.String {
		role = r.String()
	}
	if replacement, corrupt := corruptImageReplacement(v, role); corrupt {
		start, end := v.Index, v.Index+len(v.Raw)
		if start > 0 && end <= len(body) && string(body[start:end]) == v.Raw {
			*edits = append(*edits, imageSpanEdit{start: start, end: end, replacement: replacement})
		}
		return
	}
	// Only protocol content containers can hold image blocks. Tool arguments
	// and structured results may contain arbitrary image-shaped user data.
	v.ForEach(func(key, child gjson.Result) bool {
		switch key.String() {
		case "content", "parts", "functionResponse", "function_response":
			collectCorruptImageEdits(body, child, role, edits)
		case "output":
			if child.IsArray() && (v.Get("type").String() == "function_call_output" || v.Get("type").String() == "custom_tool_call_output") {
				collectCorruptImageEdits(body, child, role, edits)
			}
		}
		return true
	})
}

// corruptImageReplacement reports whether v is a corrupt inline image block
// and returns the protocol-appropriate text block that replaces it.
func corruptImageReplacement(v gjson.Result, role string) ([]byte, bool) {
	textBlock := func(blockType string) []byte {
		out, _ := json.Marshal(map[string]string{"type": blockType, "text": omittedCorruptedImageText})
		return out
	}
	switch v.Get("type").String() {
	case "image":
		// Anthropic: {"type":"image","source":{"type":"base64","media_type":"...","data":"..."}}
		if v.Get("source.type").String() == "base64" &&
			!isValidInlineBase64Image(v.Get("source.data").String(), false) {
			return textBlock("text"), true
		}
	case "image_url":
		// Chat Completions: {"type":"image_url","image_url":{"url":"data:image/...;base64,..."}}
		urlStr := v.Get("image_url.url").String()
		if urlStr == "" && v.Get("image_url").Type == gjson.String {
			urlStr = v.Get("image_url").String()
		}
		if _, b64, ok := parseBase64ImageDataURI(urlStr); ok && !isValidInlineBase64Image(b64, false) {
			return textBlock("text"), true
		}
	case "input_image":
		// Responses: {"type":"input_image","image_url":"data:image/...;base64,..."}
		if _, b64, ok := parseBase64ImageDataURI(v.Get("image_url").String()); ok && !isValidInlineBase64Image(b64, false) {
			if role == "assistant" {
				return textBlock("output_text"), true
			}
			return textBlock("input_text"), true
		}
	}
	// Gemini part: {"inlineData":{"mimeType":"...","data":"..."}}
	for _, key := range []string{"inlineData", "inline_data"} {
		inline := v.Get(key)
		if !inline.IsObject() {
			continue
		}
		mimeType := inline.Get("mimeType").String()
		if mimeType == "" {
			mimeType = inline.Get("mime_type").String()
		}
		if !strings.HasPrefix(strings.ToLower(mimeType), "image/") {
			continue
		}
		if !isValidInlineBase64Image(inline.Get("data").String(), true) {
			out, _ := json.Marshal(map[string]string{"text": omittedCorruptedImageText})
			return out, true
		}
	}
	return nil, false
}

func parseBase64ImageDataURI(uri string) (mediaType, payload string, ok bool) {
	trimmed := strings.TrimSpace(uri)
	if !strings.HasPrefix(strings.ToLower(trimmed), "data:image/") {
		return "", "", false
	}
	comma := strings.IndexByte(trimmed, ',')
	if comma < 0 {
		return "", "", false
	}
	meta := strings.ToLower(trimmed[len("data:"):comma])
	if !strings.Contains(meta, ";base64") {
		return "", "", false
	}
	mt, _, _ := strings.Cut(meta, ";")
	return strings.TrimSpace(mt), trimmed[comma+1:], true
}

// isValidInlineBase64Image decodes rawB64 and checks structural framing.
// allowURLSafe additionally accepts URL-safe base64, which protobuf JSON
// (Gemini inlineData) permits.
func isValidInlineBase64Image(rawB64 string, allowURLSafe bool) bool {
	cleaned := stripBase64Whitespace(rawB64)
	if cleaned == "" {
		return false
	}
	decoded, ok := decodeInlineBase64(cleaned, allowURLSafe)
	if !ok {
		return false
	}

	// Detect structural format by magic bytes (handles mislabeled MIME types
	// such as a valid JPEG labeled image/png). Only recognized PNG/JPEG/GIF/WebP
	// payloads are checked for truncation; other valid base64 payloads (exotic
	// formats like HEIC/AVIF/BMP/SVG or minimal fixtures) are left untouched so
	// we never falsely discard valid images.
	if hasPNGHeader(decoded) {
		return isValidPNGFraming(decoded)
	}
	if hasJPEGHeader(decoded) {
		return isValidJPEGFraming(decoded)
	}
	if hasGIFHeader(decoded) {
		return isValidGIFFraming(decoded)
	}
	if hasWebPHeader(decoded) {
		return isValidWebPFraming(decoded)
	}
	return true
}

func decodeInlineBase64(cleaned string, allowURLSafe bool) ([]byte, bool) {
	if decoded, err := base64.StdEncoding.DecodeString(cleaned); err == nil {
		return decoded, true
	}
	unpadded := strings.TrimRight(cleaned, "=")
	if decoded, err := base64.RawStdEncoding.DecodeString(unpadded); err == nil {
		return decoded, true
	}
	if allowURLSafe {
		if decoded, err := base64.RawURLEncoding.DecodeString(unpadded); err == nil {
			return decoded, true
		}
	}
	return nil, false
}

func stripBase64Whitespace(s string) string {
	if !strings.ContainsAny(s, " \t\r\n") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ' ', '\t', '\r', '\n':
			continue
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

var pngMagic = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

func hasPNGHeader(data []byte) bool {
	return len(data) >= 4 && bytes.Equal(data[:4], pngMagic[:4])
}

func isValidPNGFraming(data []byte) bool {
	// Minimal valid PNG: 8-byte signature + 25-byte IHDR + 12-byte IEND = 45 bytes
	if len(data) < 33 || !bytes.Equal(data[:len(pngMagic)], pngMagic) {
		return false
	}
	if string(data[12:16]) != "IHDR" {
		return false
	}
	// Walk chunk headers cleanly to verify IEND exists and isn't truncated.
	offset := 8
	for offset+12 <= len(data) {
		chunkLen := int(binary.BigEndian.Uint32(data[offset : offset+4]))
		chunkType := string(data[offset+4 : offset+8])
		next := offset + 12 + chunkLen
		if chunkLen < 0 || next > len(data) || next < offset {
			return false
		}
		if chunkType == "IEND" {
			return true
		}
		offset = next
	}
	return false
}

func hasJPEGHeader(data []byte) bool {
	return len(data) >= 2 && data[0] == 0xff && data[1] == 0xd8
}

// isValidJPEGFraming accepts a JPEG when its top-level marker segments lead to
// an EOI marker, which tolerates trailing padding and appended trailers such as
// motion-photo payloads. When the marker walk cannot complete it falls back to
// an EOI at the end of the data after trimming padding bytes.
func isValidJPEGFraming(data []byte) bool {
	if len(data) < 4 {
		return false
	}
	if jpegMarkerWalkReachesEOI(data) {
		return true
	}
	end := len(data)
	for end > 2 && isImageTrailingPadding(data[end-1]) {
		end--
	}
	return end >= 4 && data[end-2] == 0xff && data[end-1] == 0xd9
}

func jpegMarkerWalkReachesEOI(data []byte) bool {
	i := 2
	for i+1 < len(data) {
		if data[i] != 0xff {
			return false
		}
		marker := data[i+1]
		switch {
		case marker == 0xff:
			i++ // fill byte
			continue
		case marker == 0xd9:
			return true
		case marker == 0x01 || (marker >= 0xd0 && marker <= 0xd7):
			i += 2
			continue
		}
		if i+3 >= len(data) {
			return false
		}
		segLen := int(data[i+2])<<8 | int(data[i+3])
		next := i + 2 + segLen
		if segLen < 2 || next > len(data) {
			return false
		}
		if marker != 0xda {
			i = next
			continue
		}
		// Skip entropy-coded data after SOS until the next real marker.
		j := next
		for {
			if j+1 >= len(data) {
				return false
			}
			if data[j] != 0xff {
				j++
				continue
			}
			m := data[j+1]
			if m == 0x00 || m == 0xff || (m >= 0xd0 && m <= 0xd7) {
				j++
				continue
			}
			break
		}
		i = j
	}
	return false
}

func isImageTrailingPadding(b byte) bool {
	switch b {
	case 0x00, ' ', '\t', '\r', '\n':
		return true
	}
	return false
}

func hasGIFHeader(data []byte) bool {
	return len(data) >= 6 && (bytes.Equal(data[:6], []byte("GIF87a")) || bytes.Equal(data[:6], []byte("GIF89a")))
}

func isValidGIFFraming(data []byte) bool {
	if len(data) < 14 {
		return false
	}
	end := len(data)
	for end > 6 && isImageTrailingPadding(data[end-1]) {
		end--
	}
	return end >= 14 && data[end-1] == 0x3b
}

func hasWebPHeader(data []byte) bool {
	return len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP"))
}

func isValidWebPFraming(data []byte) bool {
	if len(data) < 12 {
		return false
	}
	declared := uint64(binary.LittleEndian.Uint32(data[4:8]))
	return declared >= 4 && uint64(len(data)) >= 8+declared
}
