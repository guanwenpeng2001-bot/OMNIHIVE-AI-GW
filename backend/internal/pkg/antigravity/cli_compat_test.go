package antigravity

import "testing"

func TestBuildUserAgentCLICompat(t *testing.T) {
	t.Setenv(AntigravityCLICompatEnv, "true")
	t.Setenv(AntigravityUserAgentVersionEnv, "1.6.4")
	want := "antigravity/cli/1.6.4 (aidev_client; os_type=windows; arch=amd64; cl=1051926885; auth_method=consumer; datacollection_opt_in=false; telemetry_force_disabled=true)"
	if got := BuildUserAgent("1.6.4"); got != want {
		t.Fatalf("BuildUserAgent() = %q, want %q", got, want)
	}
	if !UseAntigravityCLICompat() {
		t.Fatal("expected CLI compatibility mode")
	}
	t.Setenv(AntigravityCLICompatEnv, "")
	if got := BuildUserAgent("2.22.0"); got != "antigravity/2.22.0 windows/amd64" {
		t.Fatalf("BuildUserAgent() = %q, want default app user agent", got)
	}
}
