package gemini

import "testing"

func TestExtractUsageRecoversZeroPromptTokenCountFromTotal(t *testing.T) {
	usage := ExtractUsage([]byte(`{"usageMetadata":{"promptTokenCount":0,"candidatesTokenCount":1258,"thoughtsTokenCount":178,"totalTokenCount":1947,"candidatesTokensDetails":[{"modality":"IMAGE","tokenCount":1120}]}}`))
	if usage == nil {
		t.Fatal("expected usage")
	}
	if usage.InputTokens != 511 {
		t.Fatalf("InputTokens=%d, want 511", usage.InputTokens)
	}
	if usage.OutputTokens != 1436 {
		t.Fatalf("OutputTokens=%d, want 1436", usage.OutputTokens)
	}
	if usage.ImageOutputTokens != 1120 {
		t.Fatalf("ImageOutputTokens=%d, want 1120", usage.ImageOutputTokens)
	}
}

func TestExtractUsageKeepsReportedPromptAndAddsToolUsePrompt(t *testing.T) {
	usage := ExtractUsage([]byte(`{"usageMetadata":{"promptTokenCount":100,"candidatesTokenCount":20,"cachedContentTokenCount":30,"toolUsePromptTokenCount":13,"totalTokenCount":133}}`))
	if usage == nil {
		t.Fatal("expected usage")
	}
	if usage.InputTokens != 83 {
		t.Fatalf("InputTokens=%d, want 83", usage.InputTokens)
	}
	if usage.CacheReadInputTokens != 30 {
		t.Fatalf("CacheReadInputTokens=%d, want 30", usage.CacheReadInputTokens)
	}
	if usage.OutputTokens != 20 {
		t.Fatalf("OutputTokens=%d, want 20", usage.OutputTokens)
	}
}

func TestExtractUsageLeavesZeroPromptWhenTotalDoesNotReconcile(t *testing.T) {
	usage := ExtractUsage([]byte(`{"usageMetadata":{"promptTokenCount":0,"candidatesTokenCount":0,"cachedContentTokenCount":0}}`))
	if usage == nil {
		t.Fatal("expected usage")
	}
	if usage.InputTokens != 0 {
		t.Fatalf("InputTokens=%d, want 0", usage.InputTokens)
	}
}
