//go:build unit

package repository

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	infraerrors "github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/errors"
	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/xai"
	"github.com/stretchr/testify/require"
)

func grokOAuthTransport(t *testing.T, proxyURL string, rt http.RoundTripper) {
	t.Helper()
	key := buildReqClientKey(reqClientOptions{ProxyURL: proxyURL, Timeout: time.Minute})
	sharedReqClientsMu.Lock()
	old, exists := sharedReqClients[key]
	sharedReqClients[key] = reqClientEntry{client: newTestReqClient(rt), lastUsed: time.Now()}
	sharedReqClientsMu.Unlock()
	t.Cleanup(func() {
		sharedReqClientsMu.Lock()
		defer sharedReqClientsMu.Unlock()
		if exists {
			sharedReqClients[key] = old
		} else {
			delete(sharedReqClients, key)
		}
	})
}

func TestGrokOAuthClientTransportFailure(t *testing.T) {
	const proxy = "http://proxy.invalid:8888"
	for _, tt := range []struct {
		name, proxyURL, wantReason string
		refresh, cancel            bool
		failure                    error
	}{
		{name: "direct EOF", failure: io.EOF, wantReason: "GROK_OAUTH_DIRECT_UNAVAILABLE"},
		{name: "selected proxy", proxyURL: proxy, failure: errors.New("proxyconnect tcp: connection refused invalid_grant diagnostic"), wantReason: "GROK_OAUTH_PROXY_UNAVAILABLE"},
		{name: "client timeout", failure: context.DeadlineExceeded, wantReason: "GROK_OAUTH_DIRECT_UNAVAILABLE"},
		{name: "caller canceled", cancel: true, failure: context.Canceled, wantReason: "GROK_OAUTH_REQUEST_FAILED"},
		{name: "refresh direct", refresh: true, failure: errors.New("connection refused invalid_grant diagnostic"), wantReason: "GROK_OAUTH_REQUEST_FAILED"},
		{name: "refresh proxy", refresh: true, proxyURL: proxy, failure: errors.New("proxyconnect tcp: connection refused access_denied diagnostic"), wantReason: "GROK_OAUTH_REQUEST_FAILED"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			requests := 0
			grokOAuthTransport(t, tt.proxyURL, roundTripFunc(func(r *http.Request) (*http.Response, error) {
				requests++
				require.Equal(t, http.MethodPost, r.Method)
				require.Equal(t, xai.DefaultTokenURL, r.URL.String())
				return nil, tt.failure
			}))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tt.cancel {
				cancel()
			}
			client := &grokOAuthClient{tokenURL: xai.DefaultTokenURL}
			var err error
			if tt.refresh {
				_, err = client.RefreshToken(ctx, "fixture-refresh", tt.proxyURL, "")
			} else {
				_, err = client.ExchangeCode(ctx, "fixture-code", "fixture-verifier", "", tt.proxyURL, "")
			}
			if !tt.cancel {
				require.Equal(t, 1, requests)
			}
			require.Equal(t, http.StatusBadGateway, infraerrors.Code(err))
			require.Equal(t, tt.wantReason, infraerrors.Reason(err))
			require.NotContains(t, err.Error(), "diagnostic")
			require.NotContains(t, err.Error(), "invalid_grant")
			require.NotContains(t, err.Error(), "access_denied")
			require.NotContains(t, err.Error(), "https://")
			if tt.refresh {
				require.Contains(t, err.Error(), "connection refused")
				require.Equal(t, tt.proxyURL != "", strings.Contains(err.Error(), "proxyconnect"))
			}
		})
	}
}

func TestGrokOAuthClientExchangeResponseIsNotANetworkFailure(t *testing.T) {
	for _, test := range []struct {
		status       int
		body, reason string
	}{
		{200, "{", "GROK_OAUTH_REQUEST_FAILED"},
		{400, `{"error":"invalid_grant"}`, "GROK_OAUTH_TOKEN_EXCHANGE_FAILED"},
		{403, `{"error":"access_denied"}`, "GROK_OAUTH_ENTITLEMENT_DENIED"},
		{429, "busy", "GROK_OAUTH_TOKEN_EXCHANGE_FAILED"},
		{502, "upstream unavailable", "GROK_OAUTH_TOKEN_EXCHANGE_FAILED"},
	} {
		t.Run(http.StatusText(test.status), func(t *testing.T) {
			transport := newInProcessTransport(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			}, nil)
			grokOAuthTransport(t, "", transport)
			client := &grokOAuthClient{tokenURL: xai.DefaultTokenURL}
			_, err := client.ExchangeCode(context.Background(), "fixture-code", "verifier", "", "", "client-id")
			require.Equal(t, test.reason, infraerrors.Reason(err))
		})
	}
}

func TestGrokOAuthClientDiscovery(t *testing.T) {
	const discovery = `{"issuer":"https://auth.x.ai","token_endpoint":"https://auth.x.ai/oauth2/token"}`
	for _, tt := range []struct {
		name, proxyURL, body, want string
		status                     int
	}{
		{name: "matched", status: 200, body: discovery},
		{name: "redirect", status: 302, want: "GROK_OAUTH_DIRECT_UNAVAILABLE"},
		{name: "wrong issuer", status: 200, body: strings.Replace(discovery, "auth.x.ai", "other.invalid", 1), want: "GROK_OAUTH_DIRECT_UNAVAILABLE"},
		{name: "wrong endpoint", status: 200, body: strings.Replace(discovery, "/token", "/other", 1), want: "GROK_OAUTH_DIRECT_UNAVAILABLE"},
		{name: "oversize", status: 200, body: discovery + strings.Repeat(" ", 300000), want: "GROK_OAUTH_DIRECT_UNAVAILABLE"},
		{name: "unavailable", status: 503, want: "GROK_OAUTH_DIRECT_UNAVAILABLE"},
		{name: "proxy EOF", proxyURL: "http://proxy.invalid:8888", want: "GROK_OAUTH_PROXY_UNAVAILABLE"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			requests := 0
			grokOAuthTransport(t, tt.proxyURL, roundTripFunc(func(req *http.Request) (*http.Response, error) {
				requests++
				require.Equal(t, xai.DiscoveryURL, req.URL.String())
				require.Equal(t, http.MethodGet, req.Method)
				require.Empty(t, req.Header.Get("Authorization"))
				require.Empty(t, req.Header.Get("Cookie"))
				require.Nil(t, req.Body)
				deadline, ok := req.Context().Deadline()
				require.True(t, ok)
				require.LessOrEqual(t, time.Until(deadline), 3*time.Second)
				if tt.status == 0 {
					return nil, io.EOF
				}
				h := make(http.Header)
				h.Set("Location", "https://other.invalid/")
				return &http.Response{StatusCode: tt.status, Header: h, Body: io.NopCloser(strings.NewReader(tt.body))}, nil
			}))
			diagnostics, ok := NewGrokOAuthClient().(interface {
				NetworkWarning(context.Context, string) string
			})
			require.True(t, ok, "the OAuth client must support a non-blocking network warning")
			require.Equal(t, tt.want, diagnostics.NetworkWarning(context.Background(), tt.proxyURL))
			require.Equal(t, 1, requests)
		})
	}
}

func TestGrokOAuthClientExchangeAndRefreshUseFormFields(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.NoError(t, r.ParseForm())
		require.Equal(t, "client-id", r.Form.Get("client_id"))

		switch r.Form.Get("grant_type") {
		case "authorization_code":
			require.Equal(t, "auth-code", r.Form.Get("code"))
			require.Equal(t, "http://127.0.0.1:56121/callback", r.Form.Get("redirect_uri"))
			require.Equal(t, "verifier", r.Form.Get("code_verifier"))
			require.Empty(t, r.Form.Get("code_challenge"))
			require.Empty(t, r.Form.Get("code_challenge_method"))
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "exchange-access",
				"refresh_token": "exchange-refresh",
				"token_type":    "Bearer",
				"expires_in":    3600,
				"scope":         "openid api:access",
			})
		case "refresh_token":
			require.Equal(t, "refresh-token", r.Form.Get("refresh_token"))
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "refresh-access",
				"refresh_token": "refresh-rotated",
				"token_type":    "Bearer",
				"expires_in":    7200,
			})
		default:
			http.Error(w, "unexpected grant_type", http.StatusBadRequest)
		}
	}))
	defer server.Close()
	// Tests inject a loopback token endpoint; allowlist requires unsafe override.
	t.Setenv(xai.EnvAllowUnsafeURLOverrides, "true")
	t.Setenv(xai.EnvTokenURL, server.URL)

	client := NewGrokOAuthClient()
	exchanged, err := client.ExchangeCode(context.Background(), "auth-code", "verifier", "http://127.0.0.1:56121/callback", "", "client-id")
	require.NoError(t, err)
	require.Equal(t, "exchange-access", exchanged.AccessToken)
	require.Equal(t, "exchange-refresh", exchanged.RefreshToken)
	require.Equal(t, int64(3600), exchanged.ExpiresIn)
	require.Equal(t, "openid api:access", exchanged.Scope)

	refreshed, err := client.RefreshToken(context.Background(), "refresh-token", "", "client-id")
	require.NoError(t, err)
	require.Equal(t, "refresh-access", refreshed.AccessToken)
	require.Equal(t, "refresh-rotated", refreshed.RefreshToken)
	require.Equal(t, int64(7200), refreshed.ExpiresIn)
}

func TestGrokOAuthClientRefreshForbiddenClassifiesOnlyExplicitEntitlement(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		wantReason string
	}{
		{name: "explicit entitlement", body: `{"error":"access_denied"}`, wantReason: "GROK_OAUTH_ENTITLEMENT_DENIED"},
		{name: "generic forbidden", body: `{"error":"forbidden"}`, wantReason: "GROK_OAUTH_TOKEN_REFRESH_FAILED"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer server.Close()
			t.Setenv(xai.EnvAllowUnsafeURLOverrides, "true")
			t.Setenv(xai.EnvTokenURL, server.URL)

			client := NewGrokOAuthClient()
			_, err := client.RefreshToken(context.Background(), "refresh-token", "", "client-id")
			require.Error(t, err)
			require.Contains(t, strings.ToUpper(err.Error()), tt.wantReason)
		})
	}
}

func TestGrokOAuthClientStatusErrorRedactsSensitiveResponseBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant","access_token":"access-secret","refresh_token":"refresh-secret","code_verifier":"verifier-secret"}`))
	}))
	defer server.Close()
	t.Setenv(xai.EnvAllowUnsafeURLOverrides, "true")
	t.Setenv(xai.EnvTokenURL, server.URL)

	client := NewGrokOAuthClient()
	_, err := client.RefreshToken(context.Background(), "refresh-secret", "", "client-id")
	require.Error(t, err)

	errText := err.Error()
	require.Contains(t, errText, "status 400")
	require.Contains(t, errText, `\"refresh_token\":\"***\"`)
	require.NotContains(t, errText, "access-secret")
	require.NotContains(t, errText, "refresh-secret")
	require.NotContains(t, errText, "verifier-secret")
}

func TestGrokOAuthEntitlementDenialRequiresExplicitEvidence(t *testing.T) {
	t.Parallel()

	require.True(t, grokOAuthHasExplicitEntitlementDenial(`{"error":"access_denied"}`))
	require.True(t, grokOAuthHasExplicitEntitlementDenial(`{"code":"entitlement_denied"}`))
	require.True(t, grokOAuthHasExplicitEntitlementDenial(`{"message":"no active Grok subscription"}`))
	require.False(t, grokOAuthHasExplicitEntitlementDenial(`{"error":"forbidden","message":"request forbidden"}`))
	require.False(t, grokOAuthHasExplicitEntitlementDenial(`<html>403 Forbidden</html>`))
	require.False(t, grokOAuthHasExplicitEntitlementDenial(`{"error":"access_denied","message":"You have run out of credits"}`))
	require.False(t, grokOAuthHasExplicitEntitlementDenial(`{"code":"subscription_required","message":"included free usage exhausted"}`))
}

func TestNewGrokOAuthClient_UnvalidatedTokenURLFallsBackToDefault(t *testing.T) {
	// Without unsafe overrides, a random env TokenURL must not be used (fail-closed).
	t.Setenv(xai.EnvAllowUnsafeURLOverrides, "")
	t.Setenv(xai.EnvTokenURL, "https://evil.example/oauth/token")

	client := NewGrokOAuthClient().(*grokOAuthClient)
	require.Equal(t, xai.DefaultTokenURL, client.tokenURL)
}
