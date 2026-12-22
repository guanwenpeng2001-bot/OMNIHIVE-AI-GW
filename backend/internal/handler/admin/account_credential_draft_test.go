package admin

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/gin-gonic/gin"
	dbent "github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/ent"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/ent/enttest"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/service"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func TestExistingAccountDraftMappingIntent(t *testing.T) {
	draft := map[string]any{"access_token": "fixture", "model_mapping": map[string]any{"stale": "target"}}
	require.NotContains(t, existingAccountDraftCredentials(draft, nil), "model_mapping")
	require.NotContains(t, existingAccountDraftCredentials(draft, map[string]any{"model_mapping": nil}), "model_mapping")
	clear := existingAccountDraftCredentials(draft, map[string]any{"model_mapping": map[string]any{}})
	require.Equal(t, map[string]any{}, clear["model_mapping"])
	require.Equal(t, "fixture", clear["access_token"])
	require.Equal(t, map[string]any{"stale": "target"}, draft["model_mapping"])
}

func credentialDraftTestStore(t *testing.T) *service.AuthPendingIdentityService {
	pending, _ := credentialDraftTestClient(t)
	return pending
}

func credentialDraftTestClient(t *testing.T) (*service.AuthPendingIdentityService, *dbent.Client) {
	t.Helper()
	database, err := sql.Open("sqlite", "file:"+t.Name()+"?mode=memory&cache=shared&_pragma=foreign_keys(1)")
	require.NoError(t, err)
	client := enttest.NewClient(t, enttest.WithOptions(dbent.Driver(entsql.OpenDB(dialect.SQLite, database))))
	t.Cleanup(func() { _ = client.Close() })
	require.NoError(t, client.Workspace.Create().SetName("Default").SetIsDefault(true).Exec(t.Context()))
	return service.NewAuthPendingIdentityService(client), client
}

func issueHTTPCredentialDraft(t *testing.T, pending *service.AuthPendingIdentityService, platform, accountType string, credentials map[string]any) (*http.Cookie, *service.AccountCredentialDraft) {
	t.Helper()
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/exchange", nil)
	respondCredentialDraft(ctx, pending, platform, accountType, credentials)
	require.Equal(t, http.StatusOK, recorder.Code)
	var envelope struct {
		Data service.AccountCredentialDraft `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &envelope))
	require.NotEmpty(t, envelope.Data.Reference)
	return recorder.Result().Cookies()[0], &envelope.Data
}

func TestCredentialDraftHTTPBoundary(t *testing.T) {
	gin.SetMode(gin.TestMode)
	pending := credentialDraftTestStore(t)
	router := gin.New()
	router.POST("/exchange", func(ctx *gin.Context) {
		respondCredentialDraft(ctx, pending, service.PlatformAnthropic, service.AccountTypeOAuth, map[string]any{"access_token": "access-secret", "refresh_token": "refresh-secret"})
	})
	handler := &OAuthHandler{}
	handler.SetCredentialDraftService(pending)
	router.GET("/drafts/:draft", handler.PreviewCredentialDraft)
	router.DELETE("/drafts/:draft", handler.CancelCredentialDraft)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/exchange", nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	require.NotContains(t, recorder.Body.String(), "secret")
	var envelope struct {
		Data service.AccountCredentialDraft `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &envelope))
	cookie := recorder.Result().Cookies()[0]
	require.True(t, cookie.HttpOnly)
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		foreign := httptest.NewRecorder()
		router.ServeHTTP(foreign, httptest.NewRequest(method, "/drafts/"+envelope.Data.Reference, nil))
		require.Equal(t, http.StatusUnauthorized, foreign.Code)
	}
	for _, method := range []string{http.MethodGet, http.MethodDelete, http.MethodDelete} {
		request := httptest.NewRequest(method, "/drafts/"+envelope.Data.Reference, nil)
		request.AddCookie(cookie)
		recorder = httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		require.Equal(t, http.StatusOK, recorder.Code, "%s: %s", method, recorder.Body.String())
		require.NotContains(t, recorder.Body.String(), "secret")
	}
}

func TestCredentialAuthorizationBoundToInitiatingBrowserAndPurpose(t *testing.T) {
	pending := credentialDraftTestStore(t)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/start", nil)
	reference, err := beginCredentialAuthorization(ctx, pending, "anthropic:oauth", "upstream-session")
	require.NoError(t, err)
	cookie := recorder.Result().Cookies()[0]
	other, _ := gin.CreateTestContext(httptest.NewRecorder())
	other.Request = httptest.NewRequest(http.MethodPost, "/exchange", nil)
	_, err = consumeCredentialAuthorization(other, pending, "anthropic:oauth", reference)
	require.ErrorIs(t, err, service.ErrPendingAuthBrowserMismatch)
	other.Request.AddCookie(cookie)
	_, err = consumeCredentialAuthorization(other, pending, "anthropic:setup", reference)
	require.ErrorIs(t, err, service.ErrPendingAuthCodeInvalid)
	session, err := consumeCredentialAuthorization(other, pending, "anthropic:oauth", reference)
	require.NoError(t, err)
	require.Equal(t, "upstream-session", session)
	_, err = consumeCredentialAuthorization(other, pending, "anthropic:oauth", reference)
	require.ErrorIs(t, err, service.ErrPendingAuthCodeConsumed)
	_, err = pending.PreviewAccountCredentialDraft(context.Background(), reference, strings.Repeat("a", 64))
	require.Error(t, err)
}

func TestCredentialDraftPreviewRejectsForeignIdentityAndSecretOverrides(t *testing.T) {
	pending := credentialDraftTestStore(t)
	cookie, draft := issueHTTPCredentialDraft(t, pending, service.PlatformOpenAI, service.AccountTypeOAuth, map[string]any{"access_token": "server-secret"})
	handler := &AccountHandler{}
	handler.SetCredentialDraftService(pending)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/preview", nil)
	ctx.Request.AddCookie(cookie)
	request := SyncUpstreamModelsPreviewRequest{Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, CredentialDraft: draft.Reference, CredentialDraftRevision: draft.Revision, ModelMapping: map[string]string{"public": "upstream"}}
	account := &service.Account{}
	require.NoError(t, handler.resolveCredentialDraftPreview(ctx, request, account))
	require.Equal(t, "server-secret", account.GetCredential("access_token"))
	request.Credentials = map[string]any{"access_token": "browser-secret"}
	require.ErrorIs(t, handler.resolveCredentialDraftPreview(ctx, request, account), service.ErrAccountCredentialDraftConflict)
	request.Credentials = nil
	request.Platform = service.PlatformAnthropic
	require.ErrorIs(t, handler.resolveCredentialDraftPreview(ctx, request, account), service.ErrAccountCredentialDraftConflict)
}

func TestRefreshUnsupportedAccountNeverClaimsSuccess(t *testing.T) {
	handler := &AccountHandler{}
	for _, account := range []*service.Account{{Platform: service.PlatformAnthropic, Type: service.AccountTypeSetupToken}, {Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey}, {Platform: service.PlatformKimi, Type: service.AccountTypeOAuth}} {
		updated, _, err := handler.refreshSingleAccount(context.Background(), account)
		require.Error(t, err)
		require.Nil(t, updated)
	}
}

type credentialPrivacyAdmin struct {
	service.AdminService
	calls int
}

func (admin *credentialPrivacyAdmin) ForceOpenAIPrivacy(context.Context, *service.Account) string {
	admin.calls++
	return "disabled"
}

func TestCredentialPrivacyReplaysSameLogicalAction(t *testing.T) {
	previous := service.DefaultIdempotencyCoordinator()
	service.SetDefaultIdempotencyCoordinator(service.NewIdempotencyCoordinator(newMemoryIdempotencyRepoStub(), service.DefaultIdempotencyConfig()))
	t.Cleanup(func() { service.SetDefaultIdempotencyCoordinator(previous) })
	admin := &credentialPrivacyAdmin{}
	handler := &AccountHandler{adminService: admin}
	account := &service.Account{ID: 42, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Credentials: map[string]any{"access_token": "secret"}}
	for range 2 {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Request = httptest.NewRequest(http.MethodPost, "/accounts/42/set-privacy", nil)
		ctx.Request.Header.Set("Idempotency-Key", "privacy-account-42")
		mode, err := handler.setCredentialPrivacy(ctx, account)
		require.NoError(t, err)
		require.Equal(t, "disabled", mode)
	}
	require.Equal(t, 1, admin.calls)
}

func TestWorkBuddyCredentialDraftIssueRejectsUnsupportedFieldsAndLeaksNoSecrets(t *testing.T) {
	pending := credentialDraftTestStore(t)
	handler := &AccountHandler{adminService: newStubAdminService()}
	handler.SetCredentialDraftService(pending)
	router := gin.New()
	router.POST("/drafts", handler.IssueCursorCredentialDraft)
	router.POST("/drafts/:draft/review", handler.ReviewCredentialDraft)
	router.POST("/accounts", handler.Create)

	valid := map[string]any{
		"platform": service.PlatformWorkBuddy,
		"type":     service.AccountTypeOAuth,
		"credentials": map[string]any{
			"site": "global", "domain": "www.workbuddy.ai", "uid": "wb-user",
			"enterprise_id": "team-1", "access_token": "wb-access-secret",
			"refresh_token": "wb-refresh-secret", "expires_at": "2026-12-31T00:00:00Z",
		},
	}
	encoded, err := json.Marshal(valid)
	require.NoError(t, err)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/drafts", strings.NewReader(string(encoded)))
	request.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(recorder, request)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.NotContains(t, recorder.Body.String(), "wb-access-secret")
	require.NotContains(t, recorder.Body.String(), "wb-refresh-secret")
	require.NotContains(t, recorder.Body.String(), "wb-user")
	cookies := recorder.Result().Cookies()
	require.NotEmpty(t, cookies)
	cookie := cookies[0]
	var envelope struct {
		Data service.AccountCredentialDraft `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &envelope))
	require.Equal(t, service.PlatformWorkBuddy, envelope.Data.Platform)
	require.Equal(t, service.AccountTypeOAuth, envelope.Data.Type)
	require.NotEmpty(t, envelope.Data.Reference)

	for _, invalid := range []map[string]any{
		{"platform": service.PlatformWorkBuddy, "credentials": map[string]any{"access_token": "token", "password": "must-not-draft"}},
		{"platform": service.PlatformWorkBuddy, "type": service.AccountTypeAPIKey, "credentials": map[string]any{"access_token": "token"}},
		{"platform": service.PlatformAnthropic, "credentials": map[string]any{"access_token": "token"}},
		{"platform": service.PlatformWorkBuddy, "credentials": map[string]any{"site": "cn"}},
		{"platform": service.PlatformWorkBuddy, "credentials": map[string]any{"access_token": "token", "expires_at": "not-a-time"}},
	} {
		payload, err := json.Marshal(invalid)
		require.NoError(t, err)
		recorder = httptest.NewRecorder()
		request = httptest.NewRequest(http.MethodPost, "/drafts", strings.NewReader(string(payload)))
		request.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(recorder, request)
		require.Equal(t, http.StatusBadRequest, recorder.Code, string(payload))
		require.NotContains(t, recorder.Body.String(), "must-not-draft")
	}

	reviewRecorder := httptest.NewRecorder()
	reviewRequest := httptest.NewRequest(http.MethodPost, "/drafts/"+envelope.Data.Reference+"/review",
		strings.NewReader(`{"name":"WorkBuddy OAuth","platform":"workbuddy","type":"oauth","credentials":{},"credential_draft_revision":"`+envelope.Data.Revision+`"}`))
	reviewRequest.Header.Set("Content-Type", "application/json")
	reviewRequest.AddCookie(cookie)
	router.ServeHTTP(reviewRecorder, reviewRequest)
	require.Equal(t, http.StatusOK, reviewRecorder.Code, reviewRecorder.Body.String())
	var reviewed struct {
		Data service.AccountCredentialDraft `json:"data"`
	}
	require.NoError(t, json.Unmarshal(reviewRecorder.Body.Bytes(), &reviewed))
	require.Equal(t, service.PlatformWorkBuddy, reviewed.Data.Platform)

	createRecorder := httptest.NewRecorder()
	createRequest := httptest.NewRequest(http.MethodPost, "/accounts",
		strings.NewReader(`{"name":"WorkBuddy OAuth","platform":"workbuddy","type":"oauth","credentials":{},"credential_draft":"`+envelope.Data.Reference+`","credential_draft_revision":"`+reviewed.Data.Revision+`"}`))
	createRequest.Header.Set("Content-Type", "application/json")
	createRequest.Header.Set("Idempotency-Key", "workbuddy-draft-create")
	createRequest.AddCookie(cookie)
	router.ServeHTTP(createRecorder, createRequest)
	require.Equal(t, http.StatusOK, createRecorder.Code, createRecorder.Body.String())
	require.NotContains(t, createRecorder.Body.String(), "wb-access-secret")
	require.Len(t, handler.adminService.(*stubAdminService).createdAccounts, 1)
	created := handler.adminService.(*stubAdminService).createdAccounts[0]
	require.Equal(t, service.PlatformWorkBuddy, created.Platform)
	require.Equal(t, service.AccountTypeOAuth, created.Type)
	require.Equal(t, "wb-access-secret", created.Credentials["access_token"])
	require.Equal(t, "wb-refresh-secret", created.Credentials["refresh_token"])
}
