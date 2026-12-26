//go:build unit

package service

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func validMinimalPNG() string {
	// 8-byte PNG signature + minimal 13-byte IHDR chunk + 0-byte IEND chunk
	var buf bytes.Buffer
	buf.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	_ = binary.Write(&buf, binary.BigEndian, uint32(13))
	buf.WriteString("IHDR")
	buf.Write(make([]byte, 13))
	buf.Write([]byte{0, 0, 0, 0}) // CRC placeholder
	_ = binary.Write(&buf, binary.BigEndian, uint32(0))
	buf.WriteString("IEND")
	buf.Write([]byte{0xae, 0x42, 0x60, 0x82})
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func validMinimalJPEG() string {
	return base64.StdEncoding.EncodeToString([]byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0xff, 0xd9})
}

func validMinimalGIF() string {
	data := append([]byte("GIF89a"), make([]byte, 10)...)
	data = append(data, 0x3b)
	return base64.StdEncoding.EncodeToString(data)
}

func validMinimalWebP() string {
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(12))
	buf.WriteString("WEBP")
	buf.Write(make([]byte, 8))
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestSanitizeCorruptBase64Images_FastPathPreservesValidAndRemote(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		body string
	}{
		{
			name: "no images",
			body: `{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"hello"}]}`,
		},
		{
			name: "remote URL untouched",
			body: `{"model":"gpt-5","messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"https://example.com/a.png"}}]}]}`,
		},
		{
			name: "valid PNG Anthropic byte-for-byte unchanged",
			body: `{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + validMinimalPNG() + `"}}]}]}`,
		},
		{
			name: "valid JPEG Chat Completions byte-for-byte unchanged",
			body: `{"model":"gpt-5","messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:image/jpeg;base64,` + validMinimalJPEG() + `"}}]}]}`,
		},
		{
			name: "valid GIF Responses byte-for-byte unchanged",
			body: `{"model":"gpt-5","input":[{"role":"user","content":[{"type":"input_image","image_url":"data:image/gif;base64,` + validMinimalGIF() + `"}]}]}`,
		},
		{
			name: "valid WebP Gemini byte-for-byte unchanged",
			body: `{"contents":[{"role":"user","parts":[{"inlineData":{"mimeType":"image/webp","data":"` + validMinimalWebP() + `"}}]}]}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(tc.body)
			out, changed := SanitizeCorruptBase64Images(raw)
			require.False(t, changed)
			require.Equal(t, raw, out)
		})
	}
}

func TestSanitizeCorruptBase64Images_ReplacesTruncatedPayloads(t *testing.T) {
	t.Parallel()

	truncatedPNG := base64.StdEncoding.EncodeToString([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13, 'I', 'H', 'D', 'R'})
	truncatedJPEG := base64.StdEncoding.EncodeToString([]byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F'})
	truncatedGIF := base64.StdEncoding.EncodeToString(append([]byte("GIF89a"), make([]byte, 10)...))
	var shortWebP bytes.Buffer
	shortWebP.WriteString("RIFF")
	_ = binary.Write(&shortWebP, binary.LittleEndian, uint32(100))
	shortWebP.WriteString("WEBP")
	shortWebP.Write([]byte{1, 2, 3})
	truncatedWebP := base64.StdEncoding.EncodeToString(shortWebP.Bytes())

	t.Run("Anthropic truncated PNG replaced with text block while keeping valid JPEG", func(t *testing.T) {
		raw := []byte(`{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + truncatedPNG + `"}},{"type":"image","source":{"type":"base64","media_type":"image/jpeg","data":"` + validMinimalJPEG() + `"}}]}]}`)
		out, changed := SanitizeCorruptBase64Images(raw)
		require.True(t, changed)
		require.Contains(t, string(out), omittedCorruptedImageText)
		require.Contains(t, string(out), validMinimalJPEG())
		require.NotContains(t, string(out), truncatedPNG)
	})

	t.Run("Chat Completions truncated JPEG replaced with text block", func(t *testing.T) {
		raw := []byte(`{"model":"gpt-5","messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:image/jpeg;base64,` + truncatedJPEG + `"}}]}]}`)
		out, changed := SanitizeCorruptBase64Images(raw)
		require.True(t, changed)
		require.Contains(t, string(out), omittedCorruptedImageText)
		require.NotContains(t, string(out), truncatedJPEG)
	})

	t.Run("Responses truncated GIF replaced with input_text block", func(t *testing.T) {
		raw := []byte(`{"model":"gpt-5","input":[{"role":"user","content":[{"type":"input_image","image_url":"data:image/gif;base64,` + truncatedGIF + `"}]}]}`)
		out, changed := SanitizeCorruptBase64Images(raw)
		require.True(t, changed)
		require.Contains(t, string(out), `"input_text"`)
		require.Contains(t, string(out), omittedCorruptedImageText)
	})

	t.Run("Gemini truncated WebP replaced with text part", func(t *testing.T) {
		raw := []byte(`{"contents":[{"role":"user","parts":[{"inlineData":{"mimeType":"image/webp","data":"` + truncatedWebP + `"}}]}]}`)
		out, changed := SanitizeCorruptBase64Images(raw)
		require.True(t, changed)
		require.Contains(t, string(out), omittedCorruptedImageText)
		require.NotContains(t, string(out), truncatedWebP)
	})
}

func TestSanitizeCorruptBase64Images_PreservesSurroundingBytes(t *testing.T) {
	t.Parallel()

	truncatedPNG := base64.StdEncoding.EncodeToString([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13, 'I', 'H', 'D', 'R'})
	prefix := `{"model":"claude-sonnet-4-6","system":"z first","tools":[{"name":"t","input_schema":{"b":1,"a":2}}],"metadata":{"id":9007199254740993},"messages":[{"role":"user","content":[`
	suffix := `,{"type":"text","text":"after"}]}]}`
	raw := []byte(prefix + `{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + truncatedPNG + `"}}` + suffix)

	out, changed := SanitizeCorruptBase64Images(raw)
	require.True(t, changed)
	require.Equal(t, prefix+`{"text":"[omitted corrupted image]","type":"text"}`+suffix, string(out))
}

func TestSanitizeCorruptBase64Images_ResponsesAssistantUsesOutputText(t *testing.T) {
	t.Parallel()

	truncatedJPEG := base64.StdEncoding.EncodeToString([]byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F'})
	raw := []byte(`{"model":"gpt-5","input":[{"role":"assistant","content":[{"type":"input_image","image_url":"data:image/jpeg;base64,` + truncatedJPEG + `"}]},{"role":"user","content":[{"type":"input_image","image_url":"data:image/jpeg;base64,` + truncatedJPEG + `"}]}]}`)

	out, changed := SanitizeCorruptBase64Images(raw)
	require.True(t, changed)
	require.Contains(t, string(out), `{"role":"assistant","content":[{"text":"[omitted corrupted image]","type":"output_text"}]}`)
	require.Contains(t, string(out), `{"role":"user","content":[{"text":"[omitted corrupted image]","type":"input_text"}]}`)
}

func TestSanitizeCorruptBase64Images_NestedGeminiFunctionResponseParts(t *testing.T) {
	t.Parallel()

	truncatedPNG := base64.StdEncoding.EncodeToString([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13, 'I', 'H', 'D', 'R'})
	raw := []byte(`{"contents":[{"role":"user","parts":[{"functionResponse":{"name":"shot","response":{},"parts":[{"inlineData":{"mimeType":"image/png","data":"` + truncatedPNG + `"}}]}}]}]}`)

	out, changed := SanitizeCorruptBase64Images(raw)
	require.True(t, changed)
	require.NotContains(t, string(out), truncatedPNG)
	require.Contains(t, string(out), `{"text":"[omitted corrupted image]"}`)
}

func TestSanitizeCorruptBase64Images_PreservesOpaqueToolData(t *testing.T) {
	const image = `{"type":"image","source":{"type":"base64","media_type":"image/png","data":"not-base64"}}`
	const part = `{"inlineData":{"mimeType":"image/png","data":"not-base64"}}`
	for _, input := range []string{
		`{"messages":[{"role":"assistant","content":[{"type":"tool_use","input":{"attachment":` + image + `}}]}]}`,
		`{"input":[{"type":"function_call","arguments":{"content":[` + image + `]}}]}`,
		`{"contents":[{"parts":[{"functionCall":{"args":{"image":` + part + `}}}]}]}`,
		`{"contents":[{"parts":[{"functionResponse":{"response":{"example":` + part + `}}}]}]}`,
	} {
		out, changed := SanitizeCorruptBase64Images([]byte(input))
		require.False(t, changed, input)
		require.Equal(t, input, string(out))
	}

	raw := []byte(`{"messages":[{"role":"user","content":[{"type":"tool_result","content":[` + image + `]}]}]}`)
	out, changed := SanitizeCorruptBase64Images(raw)
	require.True(t, changed)
	require.Contains(t, string(out), omittedCorruptedImageText)
}

func TestSanitizeCorruptBase64Images_ToleratesValidVariants(t *testing.T) {
	t.Parallel()

	jpegWithTrailer := append([]byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x04, 0x00, 0x00, 0xff, 0xda, 0x00, 0x02, 0x11, 0x22, 0xff, 0x00, 0x33, 0xff, 0xd9}, []byte("ftypmp42 motion photo trailer")...)
	jpegWithWhitespace := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0xff, 0xd9, '\r', '\n'}
	gifWithWhitespace := append(append([]byte("GIF89a"), make([]byte, 10)...), 0x3b, '\n')
	var pngBytes bytes.Buffer
	pngBytes.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	_ = binary.Write(&pngBytes, binary.BigEndian, uint32(13))
	pngBytes.WriteString("IHDR")
	pngBytes.Write(bytes.Repeat([]byte{0xff}, 13))
	pngBytes.Write([]byte{0xfb, 0xff, 0xbf, 0xfe})
	_ = binary.Write(&pngBytes, binary.BigEndian, uint32(0))
	pngBytes.WriteString("IEND")
	pngBytes.Write([]byte{0xae, 0x42, 0x60, 0x82})
	urlSafePNG := base64.RawURLEncoding.EncodeToString(pngBytes.Bytes())
	require.True(t, strings.ContainsAny(urlSafePNG, "-_"), "fixture must exercise URL-safe characters")

	for name, body := range map[string]string{
		"jpeg with appended trailer": `{"messages":[{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/jpeg","data":"` + base64.StdEncoding.EncodeToString(jpegWithTrailer) + `"}}]}]}`,
		"jpeg with trailing newline": `{"messages":[{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/jpeg","data":"` + base64.StdEncoding.EncodeToString(jpegWithWhitespace) + `"}}]}]}`,
		"gif with trailing newline":  `{"messages":[{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/gif","data":"` + base64.StdEncoding.EncodeToString(gifWithWhitespace) + `"}}]}]}`,
		"gemini url-safe base64":     `{"contents":[{"role":"user","parts":[{"inlineData":{"mimeType":"image/png","data":"` + urlSafePNG + `"}}]}]}`,
		"non-magic valid base64":     `{"messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:image/png;base64,AQID"}}]}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			raw := []byte(body)
			out, changed := SanitizeCorruptBase64Images(raw)
			require.False(t, changed)
			require.Equal(t, raw, out)
		})
	}

	t.Run("invalid or empty base64 is still sanitized", func(t *testing.T) {
		for _, bad := range []string{"", "!!!not-base64!!!"} {
			raw := []byte(`{"messages":[{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + bad + `"}}]}]}`)
			out, changed := SanitizeCorruptBase64Images(raw)
			require.True(t, changed)
			require.Contains(t, string(out), omittedCorruptedImageText)
		}
	})
}
