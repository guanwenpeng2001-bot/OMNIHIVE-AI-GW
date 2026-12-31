package gemini

import "github.com/tidwall/gjson"

type Usage struct {
	InputTokens          int
	OutputTokens         int
	CacheReadInputTokens int
	ImageOutputTokens    int
}

func ExtractUsage(data []byte) *Usage {
	usage := gjson.GetBytes(data, "usageMetadata")
	if !usage.Exists() {
		return nil
	}
	prompt := int(usage.Get("promptTokenCount").Int())
	cand := int(usage.Get("candidatesTokenCount").Int())
	cached := int(usage.Get("cachedContentTokenCount").Int())
	thoughts := int(usage.Get("thoughtsTokenCount").Int())
	toolUse := int(usage.Get("toolUsePromptTokenCount").Int())
	total := int(usage.Get("totalTokenCount").Int())
	// Some Gemini image inputs report promptTokenCount=0 while totalTokenCount
	// still reconciles. Recover the missing prompt side from the total.
	if prompt == 0 && total > 0 {
		if recovered := total - cand - thoughts; recovered > 0 {
			prompt = recovered
		}
	} else {
		prompt += toolUse
	}

	// 从 candidatesTokensDetails 提取 IMAGE 模态 token 数
	imageTokens := 0
	candidateDetails := usage.Get("candidatesTokensDetails")
	if candidateDetails.Exists() {
		candidateDetails.ForEach(func(_, detail gjson.Result) bool {
			if detail.Get("modality").String() == "IMAGE" {
				imageTokens = int(detail.Get("tokenCount").Int())
				return false
			}
			return true
		})
	}

	// 注意：Gemini 的 promptTokenCount 包含 cachedContentTokenCount，
	// 但 Claude 的 input_tokens 不包含 cache_read_input_tokens，需要减去
	input := prompt - cached
	if input < 0 {
		input = 0
	}
	return &Usage{
		InputTokens:          input,
		OutputTokens:         cand + thoughts,
		CacheReadInputTokens: cached,
		ImageOutputTokens:    imageTokens,
	}
}
