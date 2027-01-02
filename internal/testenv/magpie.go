package testenv

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/settings"
)

// These tests exercise the same save calls as the native controls. Fail
// before the first write if Magpie resolved a portable or installed home.
func IsolateMagpie(t testing.TB) {
	t.Helper()
	root := t.TempDir()
	for _, variable := range []string{"XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME"} {
		t.Setenv(variable, root)
	}
	target := filepath.Join(root, "magpie")
	if appdir.Config() != target || appdir.Cache() != target || settings.Dir() != target || filepath.Dir(access.Path()) != target {
		t.Fatal("expected an isolated Magpie configuration")
	}
}

// IsolateAccounts also keeps agent discovery, config writers and credential
// readers inside the test's profile. The returned path is Codex's home.
func IsolateAccounts(t testing.TB) string {
	t.Helper()
	IsolateMagpie(t)
	root := t.TempDir()
	for _, key := range []string{"USERPROFILE", "HOME", "APPDATA", "LOCALAPPDATA", "CODEX_HOME", "CLAUDE_CONFIG_DIR"} {
		t.Setenv(key, root)
	}
	t.Setenv("MAGPIE_NO_KEYCHAIN", "1")
	t.Setenv("RELAYOUTER_NO_CODEX_RESTART", "1")
	t.Setenv("PATH", filepath.Join(os.Getenv("SystemRoot"), "System32"))
	return root
}
