package antigravity

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAntigravityTransformersKeepFileDataImages(t *testing.T) {
	payload := []byte(`{"candidates":[{"content":{"role":"model","parts":[{"fileData":{"mimeType":"image/png","fileUri":"https://example.com/img.png"}}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":1}}`)

	converted, _, err := TransformGeminiToClaude(payload, "gemini-2.5-flash")
	require.NoError(t, err)
	require.Contains(t, string(converted), `![image](https://example.com/img.png)`)

	processor := NewStreamingProcessor("gemini-2.5-flash")
	out := processor.ProcessLine("data: " + string(payload))
	finish, _ := processor.Finish()
	body := string(out) + string(finish)
	require.Contains(t, body, `![image](https://example.com/img.png)`)

	var reply GeminiResponse
	require.NoError(t, json.Unmarshal(payload, &reply))
	require.Equal(t, "![image](https://example.com/img.png)", geminiPartImageMarkdown(&reply.Candidates[0].Content.Parts[0]))
	require.Empty(t, geminiPartImageMarkdown(&GeminiPart{FileData: &GeminiFileData{MimeType: "application/pdf", FileURI: "https://example.com/doc.pdf"}}))
}
