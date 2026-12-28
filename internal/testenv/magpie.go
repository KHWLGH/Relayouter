package testenv

import (
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/settings"
)

// These tests exercise the same save calls as the native controls. Fail
// before the first write if Magpie resolved a portable or installed home.
func IsolateMagpie(t *testing.T) {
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
