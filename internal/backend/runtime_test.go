package backend

import (
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

func TestCodexRestartPolicy(t *testing.T) {
	route := provider.CodexAppRoute
	t.Cleanup(func() {
		provider.CodexAppRoute = route
		allowCodexRestart.Store(false)
	})
	t.Setenv("RELAYOUTER_NO_CODEX_RESTART", "")
	calls := 0
	provider.CodexAppRoute = func() (string, bool, bool) {
		calls++
		return "isolated", true, true
	}
	installCodexRestartPolicy()
	if _, _, known := provider.CodexAppRoute(); known || calls != 0 {
		t.Fatal("a fresh installation must not restart a running Codex session")
	}
	AllowCodexRestart(true)
	if r, out, known := provider.CodexAppRoute(); r != "isolated" || !out || !known || calls != 1 {
		t.Fatal("opt-in lost Magpie's route")
	}
	AllowCodexRestart(false)
	if _, _, known := provider.CodexAppRoute(); known || calls != 1 {
		t.Fatal("turning the setting off still exposed the route")
	}
	t.Setenv("RELAYOUTER_NO_CODEX_RESTART", "1")
	installCodexRestartPolicy()
	AllowCodexRestart(true)
	if provider.CodexAppRoute != nil || allowCodexRestart.Load() {
		t.Fatal("local preferences overrode test isolation")
	}
}
