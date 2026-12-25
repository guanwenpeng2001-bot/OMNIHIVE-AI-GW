package antigravity

import "testing"

func TestBuildUserAgentCLICompat(t *testing.T) {
	t.Setenv(AntigravityCLICompatEnv, "true")
	t.Setenv(AntigravityUserAgentVersionEnv, "1.6.2")
	if got := BuildUserAgent("1.6.2"); got != "antigravity-cli/1.6.2" {
		t.Fatalf("BuildUserAgent() = %q, want antigravity-cli/1.6.2", got)
	}
	if !UseAntigravityCLICompat() {
		t.Fatal("expected CLI compatibility mode")
	}
	t.Setenv(AntigravityCLICompatEnv, "")
	if got := BuildUserAgent("2.22.0"); got != "antigravity/2.22.0 windows/amd64" {
		t.Fatalf("BuildUserAgent() = %q, want default app user agent", got)
	}
}
