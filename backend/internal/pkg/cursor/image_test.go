package cursor

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

var imageFixtures = map[string][]byte{
	"image/png":  []byte("\x89PNG\r\n\x1a\npng-pixels"),
	"image/jpeg": append([]byte{0xff, 0xd8, 0xff, 0xe0}, "jpeg-pixels"...),
	"image/gif":  []byte("GIF89agif-pixels"),
	"image/webp": []byte("RIFF\x10\x00\x00\x00WEBPwebp-pixels"),
}

func imagePart(mimeType string, data []byte) string {
	return `{"type":"image_url","image_url":{"url":"data:` + mimeType + `;base64,` + base64.StdEncoding.EncodeToString(data) + `"}}`
}

func decodeMessage(t *testing.T, body string) ChatMessage {
	t.Helper()
	var item ChatMessage
	require.NoError(t, json.Unmarshal([]byte(body), &item))
	return item
}

// wireImages reads UserMessage.selected_context.selected_images.
func wireImages(t *testing.T, userMessage []byte) []Image {
	t.Helper()
	decoded, err := fields(userMessage)
	require.NoError(t, err)
	selected, err := fields(findField(decoded, 3).data)
	require.NoError(t, err)
	var images []Image
	for _, item := range selected {
		require.EqualValues(t, 1, item.number)
		image, err := fields(item.data)
		require.NoError(t, err)
		require.NotEmpty(t, findField(image, 2).data)
		images = append(images, Image{MimeType: string(findField(image, 7).data), Data: findField(image, 8).data})
	}
	return images
}

func TestCursorRunCarriesInlineImages(t *testing.T) {
	for mimeType, data := range imageFixtures {
		encoded := base64.StdEncoding.EncodeToString(data)
		for shape, part := range map[string]string{
			"image_url":        imagePart(mimeType, data),
			"image_url string": `{"type":"image_url","image_url":"data:` + mimeType + `;base64,` + encoded + `"}`,
			"input_image":      `{"type":"input_image","image_url":"data:` + mimeType + `;base64,` + encoded + `"}`,
			"anthropic":        `{"type":"image","source":{"type":"base64","media_type":"` + mimeType + `","data":"` + encoded + `"}}`,
		} {
			t.Run(mimeType+" "+shape, func(t *testing.T) {
				history := decodeMessage(t, `{"role":"user","content":[{"type":"text","text":"before"},`+part+`]}`)
				current := decodeMessage(t, `{"role":"user","content":[`+part+`,{"type":"text","text":"now"},`+part+`]}`)
				client, _ := encodeRun([]ChatMessage{history, {Role: "assistant", Content: "ok"}, current}, "default")

				run := runFieldsOf(t, client)
				prepends, action := userActionParts(t, run)
				require.Equal(t, []string{"before", "assistant: ok"}, prepends)
				require.Equal(t, "now", action)
				require.EqualValues(t, 1, findField(run, 19).integer)

				outer, err := fields(findField(run, 2).data)
				require.NoError(t, err)
				userAction, err := fields(findField(outer, 1).data)
				require.NoError(t, err)
				want := Image{MimeType: mimeType, Data: data}
				require.Equal(t, []Image{want}, wireImages(t, findField(userAction, 4).data))
				require.Equal(t, []Image{want, want}, wireImages(t, findField(userAction, 1).data))
			})
		}
	}
}

func TestCursorTextOnlyRunHasNoImageFields(t *testing.T) {
	client, _ := encodeRun([]ChatMessage{{Role: "user", Content: "hello"}}, "default")
	run := runFieldsOf(t, client)
	require.Zero(t, findField(run, 19).number)
	outer, err := fields(findField(run, 2).data)
	require.NoError(t, err)
	userAction, err := fields(findField(outer, 1).data)
	require.NoError(t, err)
	decoded, err := fields(findField(userAction, 1).data)
	require.NoError(t, err)
	require.Zero(t, findField(decoded, 3).number)
}

func TestCursorImageTypeFollowsBytes(t *testing.T) {
	data := imageFixtures["image/jpeg"]
	item := decodeMessage(t, `{"role":"user","content":[`+imagePart("image/png", data)+`]}`)
	require.Equal(t, []Image{{MimeType: "image/jpeg", Data: data}}, item.Images)
}

func TestCursorImagesRejectedOutsideUserMessages(t *testing.T) {
	part := imagePart("image/png", imageFixtures["image/png"])
	for _, role := range []string{"system", "developer", "assistant", "tool"} {
		var item ChatMessage
		require.ErrorIs(t, json.Unmarshal([]byte(`{"role":"`+role+`","content":[`+part+`]}`), &item), ErrNonTextContent, role)
	}
}

func TestCursorInvalidImages(t *testing.T) {
	oversized := append(append([]byte(nil), imageFixtures["image/png"]...), bytes.Repeat([]byte{0}, MaxImageBytes)...)
	for name, scenario := range map[string]struct{ part, message string }{
		"bad base64":    {`{"type":"image_url","image_url":{"url":"data:image/png;base64,@@@@"}}`, "not valid base64"},
		"not an image":  {imagePart("image/png", []byte("plain text")), "not a png"},
		"empty":         {imagePart("image/png", nil), "not a png"},
		"far too large": {imagePart("image/png", oversized), "5 MiB"},
		"one over":      {imagePart("image/png", oversized[:MaxImageBytes+1]), "5 MiB"},
	} {
		var item ChatMessage
		err := json.Unmarshal([]byte(`{"role":"user","content":[`+scenario.part+`]}`), &item)
		require.ErrorIs(t, err, ErrInvalidImage, name)
		require.NotErrorIs(t, err, ErrNonTextContent, name)
		require.ErrorContains(t, err, scenario.message, name)
	}
	exact := decodeMessage(t, `{"role":"user","content":[`+imagePart("image/png", oversized[:MaxImageBytes])+`]}`)
	require.Len(t, exact.Images[0].Data, MaxImageBytes)

	require.NoError(t, CheckImageBudget([]ChatMessage{exact, {Role: "assistant", Content: "ok"}, exact}))
	extra := ChatMessage{Role: "user", Images: []Image{{MimeType: "image/png", Data: imageFixtures["image/png"]}}}
	require.ErrorIs(t, CheckImageBudget([]ChatMessage{exact, exact, extra}), ErrInvalidImage)
}
