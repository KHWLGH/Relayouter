//go:build packedassets

package datadir

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestStorageEnginePaths(t *testing.T) {
	testenv.IsolateAccounts(t)
	t.Cleanup(func() { selectDir("") })
	t.Setenv("XDG_CONFIG_HOME", "")
	if _, err := Start(true); err != nil {
		t.Fatal(err)
	}
	first := state(t)
	if first.Active == Shared || !Independent() || settings.Dir() != first.Dir(first.Active) {
		t.Fatal(first, settings.Dir())
	}
	if _, err := os.Stat(installedDir()); !os.IsNotExist(err) {
		t.Fatal("created Magpie profile")
	}
	put(t, settings.Dir(), "settings.json", `{"noWSLAgents":true}`)
	if !settings.Ref().NoWSLAgents {
		t.Fatal("wrong initial settings")
	}
	if err := first.Select(Shared); err != nil {
		t.Fatal(err)
	}
	if _, err := Start(false); err != nil || !Independent() || state(t).Pending != Shared {
		t.Fatal("helper switched before desktop", err)
	}
	put(t, first.Dir(Shared), "settings.json", `{"noWSLAgents":false}`)
	if _, err := Start(true); err != nil || Independent() || settings.Ref().NoWSLAgents {
		t.Fatal("cached settings still private", err)
	}
	if err := state(t).Select(first.Active); err != nil {
		t.Fatal(err)
	}
	if _, err := Start(true); err != nil || !settings.Ref().NoWSLAgents {
		t.Fatal("failed to return", err)
	}
	if filepath.Dir(usage.Path()) != first.Dir(first.Active) || os.Getenv("XDG_CONFIG_HOME") != "" || appdir.Portable() != "" {
		t.Fatal("unexpected environment or ledger", usage.Path())
	}
}

func TestStorageLegacyInstall(t *testing.T) {
	testenv.IsolateAccounts(t)
	t.Setenv("XDG_CONFIG_HOME", "")
	put(t, installedDir(), "settings.json", "{}")
	if _, err := Start(true); err != nil || Independent() || state(t).Active != Shared {
		t.Fatal("legacy directory changed", err)
	}
}
