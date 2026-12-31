package antigravity

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStreamingProcessorKeepsGroundingSourcesFromEveryChunk(t *testing.T) {
	processor := NewStreamingProcessor("gemini-2.5-flash")
	processor.ProcessLine(`data: {"candidates":[{"content":{"role":"model","parts":[{"text":"hello"}]},"groundingMetadata":{"webSearchQueries":["first"],"groundingChunks":[{"web":{"title":"One","uri":"https://one.example"}}]}}]}`)
	processor.ProcessLine(`data: {"candidates":[{"groundingMetadata":{"webSearchQueries":["second"],"groundingChunks":[{"web":{"title":"Two","uri":"https://two.example"}},{"web":{"title":"One","uri":"https://one.example"}}]},"finishReason":"STOP"}]}`)

	out, _ := processor.Finish()
	body := string(out)
	require.Contains(t, body, "https://one.example")
	require.Contains(t, body, "https://two.example")
	require.Contains(t, body, "first")
	require.Contains(t, body, "second")
	require.Equal(t, 1, strings.Count(body, "https://one.example"))
}
