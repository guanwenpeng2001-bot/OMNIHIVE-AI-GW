package handler

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/server/middleware"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestPublicModelListAndDetailExposeFirstPartyVendor(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		name, platform, publicID, upstreamID, want string
	}{
		{"openai family", service.PlatformOpenAI, "gpt-5.5", "gpt-5.5", "openai"},
		{"kimi family", service.PlatformKimi, "kimi-k2", "kimi-k2", "moonshot"},
		{"qwen family", service.PlatformQianwen, "qwen-max", "qwen-max", "alibaba"},
		{"hy family", service.PlatformHunyuan, "hy-3", "hy-3", "tencent"},
		{"relay name stays hidden", service.PlatformOpenRouter, "custom-relay-model", "custom-relay-model", "omnihive"},
		{"prefixed relay id uses the maker", service.PlatformOpenRouter, "deepseek/deepseek-chat", "deepseek-chat", "deepseek"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			account := publicMetadataAccount()
			account.Platform = tc.platform
			account.Credentials["base_url"] = "https://models.example/v1"
			account.Credentials["model_mapping"] = map[string]any{tc.publicID: tc.upstreamID}
			account.Extra[service.UpstreamModelCatalogExtraKey] = service.AccountModelCatalogSnapshot{
				Complete: true, Revision: 1, DiscoveredModels: []string{tc.upstreamID},
				EligibleModels: []service.AccountCatalogModel{{ID: tc.upstreamID, Endpoints: []string{"chat_completions", "messages"}, EvidenceKind: "synthetic-contract"}},
			}

			group := &service.Group{ID: 31, Platform: tc.platform}
			gateway := newGatewayModelsHandlerForTest(&publicMetadataRepository{accounts: []service.Account{account}})
			request := func(path, model, protocol string, catalogView bool) *httptest.ResponseRecorder {
				recorder := httptest.NewRecorder()
				ctx, _ := gin.CreateTestContext(recorder)
				ctx.Request = httptest.NewRequest("GET", path, nil)
				if protocol != "" {
					ctx.Request.Header.Set("anthropic-version", protocol)
				}
				ctx.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{ID: 17, GroupID: &group.ID, Group: group})
				if model != "" {
					ctx.Params = gin.Params{{Key: "model", Value: model}}
				}
				switch {
				case catalogView:
					gateway.ModelCatalog(ctx)
				case protocol != "":
					gateway.Models(ctx)
				default:
					gateway.Models(ctx)
				}
				return recorder
			}

			list := request("/v1/models", "", "", false)
			require.Equal(t, 200, list.Code, list.Body.String())
			require.Equal(t, tc.publicID, gjson.Get(list.Body.String(), "data.0.id").String())
			require.Equal(t, tc.want, gjson.Get(list.Body.String(), "data.0.owned_by").String())
			require.Equal(t, tc.want, gjson.Get(list.Body.String(), "data.0.vendor").String())
			for _, relay := range []string{"openrouter", "kilo", "workbuddy", "opencode_go", "composite", "antigravity"} {
				require.NotContains(t, list.Body.String(), `"`+relay+`"`)
			}

			detail := request("/v1/models/"+tc.publicID, tc.publicID, "", false)
			require.Equal(t, 200, detail.Code, detail.Body.String())
			require.Contains(t, detail.Body.String(), `"owned_by":"`+tc.want+`"`)
			require.Contains(t, detail.Body.String(), `"vendor":"`+tc.want+`"`)

			catalogView := request("/v1/models/catalog", "", "", true)
			require.Equal(t, 200, catalogView.Code, catalogView.Body.String())
			require.Contains(t, catalogView.Body.String(), `"vendor":"`+tc.want+`"`)

			anthropic := request("/v1/models", "", "2023-06-01", false)
			require.Equal(t, 200, anthropic.Code, anthropic.Body.String())
			require.Contains(t, anthropic.Body.String(), `"vendor":"`+tc.want+`"`)
			require.NotContains(t, anthropic.Body.String(), `"owned_by"`)
		})
	}
}

func TestPublicGoogleModelListExposesFirstPartyVendor(t *testing.T) {
	gin.SetMode(gin.TestMode)
	account := publicMetadataAccount()
	account.Platform = service.PlatformGemini
	account.Credentials["base_url"] = "https://generativelanguage.googleapis.com"
	account.Credentials["model_mapping"] = map[string]any{"gemini-2.5-pro": "gemini-2.5-pro"}
	account.Extra[service.UpstreamModelCatalogExtraKey] = service.AccountModelCatalogSnapshot{
		Complete: true, Revision: 1, DiscoveredModels: []string{"gemini-2.5-pro"},
		EligibleModels: []service.AccountCatalogModel{{ID: "gemini-2.5-pro", Endpoints: []string{"generate_content"}, EvidenceKind: "synthetic-contract"}},
	}
	group := &service.Group{ID: 31, Platform: service.PlatformGemini}
	gateway := newGatewayModelsHandlerForTest(&publicMetadataRepository{accounts: []service.Account{account}})

	list := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(list)
	ctx.Request = httptest.NewRequest("GET", "/v1beta/models", nil)
	ctx.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{ID: 17, GroupID: &group.ID, Group: group})
	gateway.GeminiV1BetaListModels(ctx)
	require.Equal(t, 200, list.Code, list.Body.String())
	require.Contains(t, list.Body.String(), `"vendor":"google"`)
	require.NotContains(t, list.Body.String(), `"vendor":"gemini"`)
	require.NotContains(t, list.Body.String(), `"vendor":"antigravity"`)

	detail := httptest.NewRecorder()
	detailCtx, _ := gin.CreateTestContext(detail)
	detailCtx.Request = httptest.NewRequest("GET", "/v1beta/models/gemini-2.5-pro", nil)
	detailCtx.Params = gin.Params{{Key: "model", Value: "gemini-2.5-pro"}}
	detailCtx.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{ID: 17, GroupID: &group.ID, Group: group})
	gateway.GeminiV1BetaListModels(detailCtx)
	require.Equal(t, 200, detail.Code, detail.Body.String())
	require.Contains(t, detail.Body.String(), `"vendor":"google"`)
}

func TestModelListMediaKindsAndTransport(t *testing.T) {
	for _, tc := range []struct{ id, endpoint, kind, output string }{
		{"grok-imagine-video", "grok_media_generation", "video", "video"},
		{"grok-imagine-image", "grok_media_generation", "image", "image"},
		{"gpt-image-2", "images", "image", "image"},
		{"voice", "speech", "speech", "audio"},
		{"transcribe", "transcriptions", "transcription", "text"},
		{"reranker", "rerank", "rerank", "score"},
	} {
		meta := publicClientModelMetadata{}
		require.Equal(t, tc.kind, clientModelKind(tc.id, []string{tc.endpoint}, &meta))
		require.NotNil(t, meta.OutputModalities)
		require.Equal(t, []string{tc.output}, *meta.OutputModalities)
	}
	for id, kind := range map[string]string{"nemotron-3.5-embed-1b": "embedding", "nemotron-3.5-rerank-8b": "rerank", "gemini-3.1-flash-image": "image"} {
		meta := publicClientModelMetadata{}
		require.Equal(t, kind, clientModelKind(id, []string{"chat_completions", "embeddings", "rerank", "speech", "transcriptions", "gemini"}, &meta))
		require.NotNil(t, meta.OutputModalities)
		require.Empty(t, clientModelKind(id, []string{"chat_completions"}, &publicClientModelMetadata{}))
	}
	chat := publicClientModelMetadata{InputModalities: &[]string{"text", "image", "video"}, OutputModalities: &[]string{"text"}}
	require.Empty(t, clientModelKind("vision-model", []string{"chat_completions"}, &chat))
	for _, id := range []string{"grok-4.7", "glm-5.3", "gemma-4-31b-it"} {
		require.Empty(t, clientModelKind(id, []string{"chat_completions", "speech", "transcriptions", "rerank"}, &chat))
		require.Empty(t, clientModelKind(id, []string{"chat_completions", "speech", "transcriptions", "rerank"}, &publicClientModelMetadata{}))
	}
	key := &service.APIKey{Group: &service.Group{Platform: service.PlatformComposite}}
	a := &service.Account{Platform: service.PlatformCommandCode, Type: service.AccountTypeAPIKey}
	for _, action := range []string{"messages", "responses", "chat"} {
		require.True(t, compatibleCompositeAdapter(key, a, action), action)
	}
	a.Platform = service.PlatformAnthropic
	require.False(t, compatibleCompositeAdapter(key, a, "messages"))
}
