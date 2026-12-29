//go:build unit

package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"testing"
	"time"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/config"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/xai"
	"github.com/stretchr/testify/require"
)

type grokOAuthClientStub struct {
	refreshResponse     *xai.TokenResponse
	ssoResponse         *xai.TokenResponse
	loginResult         *GrokPasswordLoginResult
	loginEmail          string
	loginPassword       string
	exchangeCalls       int
	exchangeRedirectURI string
	exchangeVerifier    string
	exchangeProxyURLs   []string
	exchangeErr         error
}

func (s *grokOAuthClientStub) ExchangeCode(_ context.Context, _, verifier, redirectURI, proxyURL, _ string) (*xai.TokenResponse, error) {
	s.exchangeCalls++
	s.exchangeRedirectURI = redirectURI
	s.exchangeVerifier = verifier
	s.exchangeProxyURLs = append(s.exchangeProxyURLs, proxyURL)
	if s.exchangeErr != nil {
		return nil, s.exchangeErr
	}
	return &xai.TokenResponse{AccessToken: "access-token"}, nil
}

func (s *grokOAuthClientStub) RefreshToken(context.Context, string, string, string) (*xai.TokenResponse, error) {
	return s.refreshResponse, nil
}

func (s *grokOAuthClientStub) LoginWithPassword(_ context.Context, email, password, _ string) (*GrokPasswordLoginResult, error) {
	s.loginEmail = email
	s.loginPassword = password
	return s.loginResult, nil
}

func (s *grokOAuthClientStub) ConvertSSOToBuild(context.Context, string, string) (*xai.TokenResponse, error) {
	return s.ssoResponse, nil
}

type grokOAuthNetworkWarningStub struct {
	grokOAuthClientStub
	warning   string
	probeURLs []string
	cancel    context.CancelFunc
}

func (s *grokOAuthNetworkWarningStub) NetworkWarning(_ context.Context, proxyURL string) string {
	s.probeURLs = append(s.probeURLs, proxyURL)
	if s.cancel != nil {
		s.cancel()
	}
	return s.warning
}

func TestGrokOAuthServiceCanceledProbeDoesNotIssueAuthorization(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	client := &grokOAuthNetworkWarningStub{warning: "GROK_OAUTH_DIRECT_UNAVAILABLE", cancel: cancel}
	svc := NewGrokOAuthService(nil, client)
	t.Cleanup(svc.Stop)
	result, err := svc.GenerateAuthURL(ctx, nil, "")
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, result)
}

func TestGrokOAuthServiceNetworkWarningAllowsFreshSessionAfterExchangeFailure(t *testing.T) {
	ctx := t.Context()
	client := &grokOAuthNetworkWarningStub{warning: "GROK_OAUTH_DIRECT_UNAVAILABLE"}
	svc := NewGrokOAuthService(nil, client)
	t.Cleanup(svc.Stop)

	first, err := svc.GenerateAuthURL(ctx, nil, "")
	require.NoError(t, err)
	require.Zero(t, client.exchangeCalls)
	client.exchangeErr = io.EOF
	initialExchange := &GrokExchangeCodeInput{SessionID: first.SessionID, Code: "fixture-first-code", State: first.State}

	token, err := svc.ExchangeCode(ctx, initialExchange)
	require.ErrorIs(t, err, io.EOF)
	require.Nil(t, token)
	require.Equal(t, []string{""}, client.exchangeProxyURLs)

	_, err = svc.ExchangeCode(ctx, initialExchange)
	require.ErrorContains(t, err, "GROK_OAUTH_SESSION_NOT_FOUND")
	require.Equal(t, []string{""}, client.exchangeProxyURLs)

	client.warning = ""
	client.exchangeErr = nil
	fresh, err := svc.GenerateAuthURL(ctx, nil, "")
	require.NoError(t, err)
	require.NotEqual(t, first.SessionID, fresh.SessionID)
	require.NotEqual(t, first.State, fresh.State)
	firstURL, err := url.Parse(first.AuthURL)
	require.NoError(t, err)
	freshURL, err := url.Parse(fresh.AuthURL)
	require.NoError(t, err)
	require.Equal(t, "S256", freshURL.Query().Get("code_challenge_method"))
	require.Equal(t, fresh.State, freshURL.Query().Get("state"))
	require.NotEqual(t, firstURL.Query().Get("code_challenge"), freshURL.Query().Get("code_challenge"))

	token, err = svc.ExchangeCode(ctx, &GrokExchangeCodeInput{
		SessionID: fresh.SessionID, Code: "fixture-fresh-code", State: fresh.State,
	})
	require.NoError(t, err)
	require.NotEmpty(t, token.AccessToken)
	require.Equal(t, xai.GenerateCodeChallenge(client.exchangeVerifier), freshURL.Query().Get("code_challenge"))
	require.Equal(t, []string{"", ""}, client.exchangeProxyURLs)

	payload, err := json.Marshal(first)
	require.NoError(t, err)
	require.Contains(t, string(payload), `"network_warning":"GROK_OAUTH_DIRECT_UNAVAILABLE"`)
	payload, err = json.Marshal(fresh)
	require.NoError(t, err)
	require.NotContains(t, string(payload), "network_warning")
	require.Equal(t, []string{"", ""}, client.probeURLs)
}

func TestGrokOAuthServiceNetworkWarningUsesSessionEgress(t *testing.T) {
	node := &Proxy{ID: 41, Protocol: "http", Host: "node.test", Port: 8080}
	runtime, groups, _, account := runtimeFixture()
	for _, tc := range []struct {
		name      string
		proxyID   *int64
		groupID   *int64
		validURLs []string
	}{
		{name: "node", proxyID: &node.ID, validURLs: []string{"http://node.test:8080"}},
		{name: "group", groupID: account.ProxyGroupID, validURLs: []string{"http://proxy.test:11", "http://proxy.test:12", "http://proxy.test:13"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &grokOAuthNetworkWarningStub{warning: "GROK_OAUTH_PROXY_UNAVAILABLE"}
			svc := NewGrokOAuthService(&grokCredentialProxyRepoStub{proxy: node}, client)
			svc.egressRuntime = runtime
			t.Cleanup(svc.Stop)

			auth, err := svc.GenerateAuthURL(t.Context(), tc.proxyID, "", tc.groupID)
			require.NoError(t, err)
			if tc.groupID != nil {
				_, err = svc.ExchangeCode(t.Context(), &GrokExchangeCodeInput{
					SessionID: auth.SessionID, Code: "fixture-code", State: auth.State, ProxyID: &node.ID,
				})
				require.ErrorIs(t, err, ErrProxyBindingConflict)
				require.Empty(t, client.exchangeProxyURLs)
			}
			_, err = svc.ExchangeCode(t.Context(), &GrokExchangeCodeInput{
				SessionID: auth.SessionID, Code: "fixture-code", State: auth.State, ProxyGroupID: tc.groupID,
			})
			require.NoError(t, err)
			require.Len(t, client.exchangeProxyURLs, 1)
			require.Contains(t, tc.validURLs, client.exchangeProxyURLs[0])
			require.Equal(t, client.exchangeProxyURLs, client.probeURLs)
			if tc.groupID != nil {
				require.Equal(t, 1, groups.reads)
			}
		})
	}
}

func TestGrokOAuthServiceRefreshTokenPreservesOriginalRefreshTokenWhenNotRotated(t *testing.T) {
	svc := NewGrokOAuthService(nil, &grokOAuthClientStub{
		refreshResponse: &xai.TokenResponse{
			AccessToken: "new-access-token",
			TokenType:   "Bearer",
			ExpiresIn:   3600,
		},
	})
	defer svc.Stop()

	info, err := svc.RefreshToken(context.Background(), "original-refresh-token", "", "client-id")
	require.NoError(t, err)
	require.Equal(t, "new-access-token", info.AccessToken)
	require.Equal(t, "original-refresh-token", info.RefreshToken)
	require.Equal(t, "client-id", info.ClientID)
}

func TestGrokOAuthServiceRefreshAccountTokenProxyResolution(t *testing.T) {
	proxyID := int64(41)
	proxy := &Proxy{ID: proxyID, Protocol: "http", Host: "127.0.0.1", Port: 8080}
	for _, tt := range []struct {
		name       string
		repo       ProxyRepository
		hydrated   *Proxy
		wantCode   string
		wantReason GatewayFailureReason
		wantScope  GatewayFailureScope
	}{
		{name: "repository outage", repo: &grokCredentialProxyRepoStub{err: errors.New("database unavailable")}, hydrated: proxy, wantCode: "GROK_OAUTH_PROXY_LOOKUP_FAILED", wantReason: GrokCredentialReasonProviderDown, wantScope: GatewayFailureScopeProvider},
		{name: "repository error cannot impersonate credential revocation", repo: &grokCredentialProxyRepoStub{err: errors.New("invalid_grant internal diagnostic")}, hydrated: proxy, wantCode: "GROK_OAUTH_PROXY_LOOKUP_FAILED", wantReason: GrokCredentialReasonProviderDown, wantScope: GatewayFailureScopeProvider},
		{name: "missing node", repo: &grokCredentialProxyRepoStub{err: ErrProxyNotFound}, hydrated: proxy, wantCode: "GROK_OAUTH_PROXY_NOT_FOUND", wantReason: GrokCredentialReasonProxyInvalid, wantScope: GatewayFailureScopeAccount},
		{name: "nil node", repo: &grokCredentialProxyRepoStub{}, hydrated: proxy, wantCode: "GROK_OAUTH_PROXY_NOT_FOUND", wantReason: GrokCredentialReasonProxyInvalid, wantScope: GatewayFailureScopeAccount},
		{name: "repository unavailable", wantCode: "GROK_OAUTH_PROXY_NOT_AVAILABLE", wantReason: GrokCredentialReasonProviderConfig, wantScope: GatewayFailureScopeProvider},
		{name: "mismatched hydrated node", hydrated: &Proxy{ID: 42}, wantCode: "GROK_OAUTH_PROXY_NOT_AVAILABLE", wantReason: GrokCredentialReasonProviderConfig, wantScope: GatewayFailureScopeProvider},
		{name: "repository node", repo: &grokCredentialProxyRepoStub{proxy: proxy}},
		{name: "hydrated node without repository", hydrated: proxy},
	} {
		t.Run(tt.name, func(t *testing.T) {
			account := expiredGrokOAuthAccountForCredentialTest(709)
			account.ProxyID, account.Proxy = &proxyID, tt.hydrated
			client := &egressGrokOAuthClient{}
			svc := NewGrokOAuthService(tt.repo, client)
			defer svc.Stop()
			info, err := svc.RefreshAccountToken(context.Background(), account)
			if tt.wantCode == "" {
				require.NoError(t, err)
				require.NotNil(t, info)
				require.Equal(t, []string{proxy.URL()}, client.urls)
				return
			}
			require.ErrorContains(t, err, tt.wantCode)
			require.Nil(t, info)
			require.Empty(t, client.urls, "proxy resolution failure must not contact the token endpoint directly")
			class := classifyGrokCredentialFailure(account, err)
			require.Equal(t, tt.wantScope, class.scope)
			require.Equal(t, tt.wantReason, class.reason)
			if tt.wantScope == GatewayFailureScopeProvider {
				require.Equal(t, NextAccountStop, class.action)
				require.False(t, class.permanent)
				require.False(t, class.transient)
			} else {
				require.Equal(t, NextAccountRetry, class.action)
				require.True(t, class.permanent)
			}
		})
	}
}

func TestGrokOAuthServiceRefreshTokenRejectsEmptyUpstreamResponse(t *testing.T) {
	svc := NewGrokOAuthService(nil, &grokOAuthClientStub{})
	defer svc.Stop()

	require.NotPanics(t, func() {
		info, err := svc.RefreshToken(context.Background(), "refresh-token", "", "client-id")
		require.Nil(t, info)
		require.Error(t, err)
		require.Contains(t, err.Error(), "GROK_OAUTH_INVALID_TOKEN_RESPONSE")
	})
}

func TestGrokOAuthServiceExchangeCodeConsumesOnlyAfterValidation(t *testing.T) {
	client := &grokOAuthClientStub{}
	svc := NewGrokOAuthService(nil, client)
	defer svc.Stop()

	auth, err := svc.GenerateAuthURL(context.Background(), nil, "")
	require.NoError(t, err)

	_, err = svc.ExchangeCode(context.Background(), &GrokExchangeCodeInput{
		SessionID: auth.SessionID,
		Code:      "http://127.0.0.1:56121/callback?code=code-without-state",
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "GROK_OAUTH_STATE_REQUIRED")
	require.Zero(t, client.exchangeCalls)

	_, err = svc.ExchangeCode(context.Background(), &GrokExchangeCodeInput{
		SessionID: auth.SessionID,
		Code:      "code-with-state",
		State:     auth.State,
	})
	require.NoError(t, err)
	require.Equal(t, 1, client.exchangeCalls)

	_, err = svc.ExchangeCode(context.Background(), &GrokExchangeCodeInput{
		SessionID: auth.SessionID,
		Code:      "replayed-code",
		State:     auth.State,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "GROK_OAUTH_SESSION_NOT_FOUND")
	require.Equal(t, 1, client.exchangeCalls)
}

func TestGrokOAuthServiceExchangeCodeRejectsMissingClientWithoutConsumingSession(t *testing.T) {
	svc := NewGrokOAuthService(nil, nil)
	defer svc.Stop()
	auth, err := svc.GenerateAuthURL(context.Background(), nil, "")
	require.NoError(t, err)

	_, err = svc.ExchangeCode(context.Background(), &GrokExchangeCodeInput{
		SessionID: auth.SessionID,
		Code:      "code",
		State:     auth.State,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "GROK_OAUTH_CLIENT_NOT_CONFIGURED")
	_, ok := svc.sessionStore.Get(auth.SessionID)
	require.True(t, ok)
}

func TestGrokOAuthServiceExchangeCodeRequiresStateForBareCode(t *testing.T) {
	client := &grokOAuthClientStub{}
	svc := NewGrokOAuthService(nil, client)
	defer svc.Stop()
	auth, err := svc.GenerateAuthURL(context.Background(), nil, "")
	require.NoError(t, err)

	_, err = svc.ExchangeCode(context.Background(), &GrokExchangeCodeInput{
		SessionID: auth.SessionID,
		Code:      "bare-authorization-code",
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "GROK_OAUTH_STATE_REQUIRED")
	require.Zero(t, client.exchangeCalls)
	_, ok := svc.sessionStore.Get(auth.SessionID)
	require.True(t, ok)
}

func TestGrokOAuthServiceExchangeCodeRejectsRedirectURIOverride(t *testing.T) {
	client := &grokOAuthClientStub{}
	svc := NewGrokOAuthService(nil, client)
	defer svc.Stop()
	auth, err := svc.GenerateAuthURL(context.Background(), nil, "")
	require.NoError(t, err)

	_, err = svc.ExchangeCode(context.Background(), &GrokExchangeCodeInput{
		SessionID:   auth.SessionID,
		Code:        "authorization-code",
		State:       auth.State,
		RedirectURI: "http://127.0.0.1:9999/callback",
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "GROK_OAUTH_REDIRECT_URI_MISMATCH")
	require.Zero(t, client.exchangeCalls)

	_, err = svc.ExchangeCode(context.Background(), &GrokExchangeCodeInput{
		SessionID:   auth.SessionID,
		Code:        "authorization-code",
		State:       auth.State,
		RedirectURI: xai.DefaultRedirectURI,
	})
	require.NoError(t, err)
	require.Equal(t, xai.DefaultRedirectURI, client.exchangeRedirectURI)
}

func TestGrokOAuthServiceExternalFlowsRejectMissingClient(t *testing.T) {
	svc := NewGrokOAuthService(nil, nil)
	defer svc.Stop()

	_, err := svc.RefreshToken(context.Background(), "refresh-token", "", "")
	require.Error(t, err)
	require.Contains(t, err.Error(), "GROK_OAUTH_CLIENT_NOT_CONFIGURED")

	_, err = svc.ValidateSSOToken(context.Background(), "sso-token", nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "GROK_OAUTH_CLIENT_NOT_CONFIGURED")
}

func TestGrokOAuthServiceBuildAccountCredentialsDefaultsToSubscriptionProxy(t *testing.T) {
	svc := NewGrokOAuthService(nil, &grokOAuthClientStub{})
	defer svc.Stop()

	credentials := svc.BuildAccountCredentials(&GrokTokenInfo{
		AccessToken: "access-token",
		ExpiresAt:   time.Now().Add(time.Hour).Unix(),
	})

	require.Equal(t, xai.DefaultCLIBaseURL, credentials["base_url"])
}

func TestGrokOAuthServiceConvertFromSSOExtractsBuildClaims(t *testing.T) {
	svc := NewGrokOAuthService(nil, &grokOAuthClientStub{
		ssoResponse: &xai.TokenResponse{
			AccessToken:  makeGrokOAuthJWT(map[string]any{"sub": "user-sub", "team_id": "team-1", "tier": 5}),
			RefreshToken: "refresh-token",
			IDToken:      makeGrokOAuthJWT(map[string]any{"email": "user@example.com"}),
			ExpiresIn:    3600,
		},
	})
	defer svc.Stop()

	info, err := svc.ConvertFromSSO(context.Background(), "sso-token", nil)
	require.NoError(t, err)
	require.Equal(t, "user@example.com", info.Email)
	require.Equal(t, "user-sub", info.Subject)
	require.Equal(t, "team-1", info.TeamID)
	require.Equal(t, "supergrok_heavy", info.SubscriptionTier)

	credentials := svc.BuildAccountCredentials(info)
	require.Equal(t, "user@example.com", credentials["email"])
	require.Equal(t, "user-sub", credentials["sub"])
	require.Equal(t, "team-1", credentials["team_id"])
	require.Equal(t, "supergrok_heavy", credentials["subscription_tier"])
	require.NotContains(t, credentials, "sso_token")
}

func TestGrokOAuthServiceRefreshAccountTokenOverwritesStaleTierFromNewJWT(t *testing.T) {
	svc := NewGrokOAuthService(nil, &grokOAuthClientStub{
		refreshResponse: &xai.TokenResponse{
			AccessToken: makeGrokOAuthJWT(map[string]any{"sub": "user-sub", "tier": 0}),
			TokenType:   "Bearer",
			ExpiresIn:   3600,
		},
	})
	defer svc.Stop()

	account := &Account{
		Platform: PlatformGrok,
		Type:     AccountTypeOAuth,
		Credentials: map[string]any{
			"refresh_token":     "refresh-token",
			"client_id":         "client-id",
			"subscription_tier": "supergrok_heavy",
		},
	}

	info, err := svc.RefreshAccountToken(context.Background(), account)
	require.NoError(t, err)
	require.Equal(t, "free", info.SubscriptionTier)

	credentials := svc.BuildAccountCredentials(info)
	require.Equal(t, "free", credentials["subscription_tier"])
}

func TestGrokOAuthServiceRefreshAccountTokenIgnoresIDTokenTierWhenAccessTokenHasNone(t *testing.T) {
	svc := NewGrokOAuthService(nil, &grokOAuthClientStub{
		refreshResponse: &xai.TokenResponse{
			AccessToken: "opaque-access-token",
			IDToken:     makeGrokOAuthJWT(map[string]any{"tier": 5}),
			TokenType:   "Bearer",
			ExpiresIn:   3600,
		},
	})
	defer svc.Stop()

	account := &Account{
		Platform: PlatformGrok,
		Type:     AccountTypeOAuth,
		Credentials: map[string]any{
			"refresh_token":     "refresh-token",
			"subscription_tier": "supergrok_lite",
		},
	}

	info, err := svc.RefreshAccountToken(context.Background(), account)
	require.NoError(t, err)
	require.Equal(t, "supergrok_lite", info.SubscriptionTier)
}

func TestGrokOAuthServiceRefreshAccountTokenKeepsStoredTierWhenJWTHasNoClaim(t *testing.T) {
	svc := NewGrokOAuthService(nil, &grokOAuthClientStub{
		refreshResponse: &xai.TokenResponse{
			AccessToken: "opaque-access-token",
			TokenType:   "Bearer",
			ExpiresIn:   3600,
		},
	})
	defer svc.Stop()

	account := &Account{
		Platform: PlatformGrok,
		Type:     AccountTypeOAuth,
		Credentials: map[string]any{
			"refresh_token":     "refresh-token",
			"subscription_tier": "supergrok_lite",
		},
	}

	info, err := svc.RefreshAccountToken(context.Background(), account)
	require.NoError(t, err)
	require.Equal(t, "supergrok_lite", info.SubscriptionTier)
}

func TestGrokOAuthServiceValidateSSOTokenReturnsOAuthTokensWithoutPersistingSSO(t *testing.T) {
	svc := NewGrokOAuthService(nil, &grokOAuthClientStub{
		ssoResponse: &xai.TokenResponse{
			AccessToken:  "access-from-sso",
			RefreshToken: "refresh-from-sso",
			TokenType:    "Bearer",
			ExpiresIn:    3600,
		},
	})
	defer svc.Stop()

	info, err := svc.ValidateSSOToken(context.Background(), "sso-token", nil)
	require.NoError(t, err)
	require.Equal(t, "access-from-sso", info.AccessToken)
	require.Equal(t, "refresh-from-sso", info.RefreshToken)

	creds := svc.BuildAccountCredentials(info)
	require.NotContains(t, creds, "sso_token")
	require.NotContains(t, creds, "password")
}

func TestGrokOAuthServiceAuthorizePasswordUsesLoginThenSSOAuthorize(t *testing.T) {
	client := &grokOAuthClientStub{
		loginResult: &GrokPasswordLoginResult{
			Email:    "user@example.com",
			SSOToken: "password-derived-sso",
		},
		ssoResponse: &xai.TokenResponse{
			AccessToken:  "access-from-password",
			RefreshToken: "refresh-from-password",
			ExpiresIn:    3600,
		},
	}
	cfg := &config.Config{}
	cfg.Gateway.Grok.PasswordAuthEnabled = true
	svc := NewGrokOAuthService(nil, client, cfg)
	defer svc.Stop()

	require.True(t, svc.GetCapabilities().PasswordAuthEnabled)
	info, err := svc.AuthorizePassword(context.Background(), " user@example.com ", "  super-secret  ", nil)
	require.NoError(t, err)
	require.Equal(t, "user@example.com", info.Email)
	require.Equal(t, "access-from-password", info.AccessToken)
	creds := svc.BuildAccountCredentials(info)
	require.NotContains(t, creds, "password")
	require.NotContains(t, creds, "sso_token")
	require.Equal(t, "user@example.com", client.loginEmail)
	require.Equal(t, "  super-secret  ", client.loginPassword)
}

func TestGrokOAuthServiceAuthorizePasswordDisabledByDefault(t *testing.T) {
	client := &grokOAuthClientStub{}
	svc := NewGrokOAuthService(nil, client)
	defer svc.Stop()

	require.False(t, svc.GetCapabilities().PasswordAuthEnabled)
	_, err := svc.AuthorizePassword(context.Background(), "user@example.com", "secret", nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "GROK_OAUTH_PASSWORD_AUTH_DISABLED")
	require.Empty(t, client.loginEmail)
}

func makeGrokOAuthJWT(claims map[string]any) string {
	payload, _ := json.Marshal(claims)
	return "header." + base64.RawURLEncoding.EncodeToString(payload) + ".signature"
}
