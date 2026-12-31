package desktop

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/relayouter/internal/datadir"
	"github.com/yetone/magpie/relayouter/internal/stats"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestPortablePreferencesAndIndex(t *testing.T) {
	home := testenv.IsolateAccounts(t)
	base := t.TempDir()
	if err := os.WriteFile(filepath.Join(base, "portable.txt"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	for _, key := range []string{"APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME"} {
		env[key] = os.Getenv(key)
	}
	datadir.UseExecutable(filepath.Join(base, "Relayouter.exe"))
	t.Cleanup(func() { datadir.UseExecutable(filepath.Join(home, "Relayouter.exe")) })
	if _, err := datadir.Start(true); err != nil {
		t.Fatal(err)
	}
	d := newDesktop()
	d.loadPreferences()
	d.readDisplay()
	for _, name := range []string{"storage.json", "window.json", "display.json"} {
		if _, err := os.Stat(filepath.Join(base, "data", name)); err != nil {
			t.Fatal(err)
		}
	}
	cache, err := stats.Open()
	if err != nil {
		t.Fatal(err)
	}
	idx, err := cache.Index()
	if err != nil {
		t.Fatal(err)
	}
	if err := idx.Close(); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(appdir.Cache(), "*", "usage-v3.sqlite"))
	if err != nil || len(files) != 1 {
		t.Fatal("missing portable database", files, err)
	}
	if _, err := os.Stat(filepath.Join(home, "Relayouter")); !os.IsNotExist(err) {
		t.Fatal("wrote into the installed client", err)
	}
	for key, value := range env {
		if os.Getenv(key) != value {
			t.Fatal("changed Agent environment", key)
		}
	}
}
