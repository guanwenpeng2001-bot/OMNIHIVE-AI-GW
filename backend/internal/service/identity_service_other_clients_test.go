//go:build unit

package service

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/guanwenpeng2001-bot/OMNIHIVE-AI-GW/backend/internal/pkg/claude"
	"github.com/stretchr/testify/require"
)

func TestGetOrCreateFingerprintIgnoresOtherClientsOnCreate(t *testing.T) {
	cache := &stubIdentityCache{}
	svc := NewIdentityService(cache)

	headers := http.Header{}
	headers.Set("User-Agent", "curl/8.14.1")
	headers.Set("X-Stainless-Lang", "python")
	headers.Set("X-Stainless-Runtime", "CPython")

	fp, err := svc.GetOrCreateFingerprint(context.Background(), 1, headers)
	require.NoError(t, err)
	require.Equal(t, defaultFingerprint.UserAgent, fp.UserAgent)
	require.Equal(t, defaultFingerprint.StainlessLang, fp.StainlessLang)
	require.Equal(t, defaultFingerprint.StainlessRuntime, fp.StainlessRuntime)
	require.Equal(t, defaultFingerprint.UserAgent, cache.lastSet.UserAgent)
}

func TestGetOrCreateFingerprintHealsOtherClientCache(t *testing.T) {
	cache := &stubIdentityCache{fingerprint: &Fingerprint{
		UserAgent:               "curl/8.14.1",
		ClientID:                "cid-1",
		StainlessLang:           "python",
		StainlessPackageVersion: "0.200.0",
		StainlessOS:             "MacOS",
		StainlessArch:           "x64",
		StainlessRuntime:        "CPython",
		StainlessRuntimeVersion: "3.14.0",
		UpdatedAt:               time.Now().Unix(),
	}}
	svc := NewIdentityService(cache)

	fp, err := svc.GetOrCreateFingerprint(
		context.Background(), 1,
		headersWithUA("claude-cli/"+claude.CLICurrentVersion+" (external, cli)"),
	)
	require.NoError(t, err)
	require.Equal(t, "claude-cli/"+claude.CLICurrentVersion+" (external, cli)", fp.UserAgent)
	require.Equal(t, "cid-1", fp.ClientID)
	require.Equal(t, defaultFingerprint.StainlessLang, fp.StainlessLang)
	require.Equal(t, defaultFingerprint.StainlessRuntime, fp.StainlessRuntime)
	require.Equal(t, 1, cache.setCalls)
}

func TestGetOrCreateFingerprintRejectsClaudeCLIWithForeignSDKLang(t *testing.T) {
	cache := &stubIdentityCache{}
	svc := NewIdentityService(cache)

	headers := headersWithUA("claude-cli/" + claude.CLICurrentVersion + " (external, cli)")
	headers.Set("X-Stainless-Lang", "python")

	fp, err := svc.GetOrCreateFingerprint(context.Background(), 1, headers)
	require.NoError(t, err)
	require.Equal(t, defaultFingerprint.UserAgent, fp.UserAgent)
	require.Equal(t, defaultFingerprint.StainlessLang, fp.StainlessLang)
}

func TestIsAnotherClientFingerprint(t *testing.T) {
	require.True(t, isAnotherClientFingerprint("curl/8.14.1", "js"))
	require.True(t, isAnotherClientFingerprint("claude-cli/"+claude.CLICurrentVersion+" (external, cli)", "python"))
	require.False(t, isAnotherClientFingerprint("claude-cli/"+claude.CLICurrentVersion+" (external, cli)", "js"))
	require.False(t, isAnotherClientFingerprint("claude-cli/"+claude.CLICurrentVersion+" (external, cli)", ""))
}
