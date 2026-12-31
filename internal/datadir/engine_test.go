//go:build packedassets

package datadir

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/backup"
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

func TestStorageFreshXDG(t *testing.T) {
	testenv.IsolateAccounts(t)
	t.Cleanup(func() { selectDir("") })
	source := installedDir()
	put(t, source, "gateway.lock", "")
	put(t, source, "cache/icons", "cache")
	put(t, state(t).root, "display.json", "{}")
	if _, err := Start(false); err != nil {
		t.Fatal(err)
	}
	s := state(t)
	if s.Active == "" || s.Active == Shared || len(s.Profiles) != 1 || !Independent() || settings.Dir() != s.Dir(s.Active) {
		t.Fatal("unexpected first helper profile", s)
	}
	put(t, source, "settings.json", "{}")
	if _, err := Start(true); err != nil || settings.Dir() != s.Dir(s.Active) {
		t.Fatal("desktop abandoned the helper's selection", err)
	}
}

func TestStorageFirstImportBackups(t *testing.T) {
	for _, include := range []bool{false, true} {
		name := "defaults"
		if include {
			name = "with backups"
		}
		t.Run(name, func(t *testing.T) {
			testenv.IsolateAccounts(t)
			t.Cleanup(func() { selectDir("") })
			source := installedDir()
			const cfg = `{"off":true,"hours":6,"Dir":"old-location"}`
			const snapshot = "auto-backups/magpie-20050101-010203-auto.json"
			put(t, source, "settings.json", `{"noWSLAgents":true}`)
			put(t, source, "autobackup.json", cfg)
			put(t, source, snapshot, "old")
			s := firstChoice(t, true)
			p, err := Scan(t.Context(), source)
			if err != nil {
				t.Fatal(err)
			}
			if include {
				for i := range p.Groups {
					p.Groups[i].Selected = true
				}
			}
			if err := s.Import(t.Context(), p); err != nil {
				t.Fatal(err)
			}
			after := state(t)
			dir := after.Dir(after.Active)
			if after.Active == Shared || after.Pending != "" || len(after.Profiles) != 1 {
				t.Fatal("copy was not immediately active", after)
			}
			for _, desktop := range []bool{true, false} {
				if notice, err := Start(desktop); err != nil || notice != "" || settings.Dir() != dir || !settings.Ref().NoWSLAgents {
					t.Fatal("wrong imported settings", notice, err)
				}
			}
			got, err := backup.LoadAuto()
			if err != nil || got.Dir != "" || got.Off != include || backup.AutoDefaultDir() != filepath.Join(dir, "auto-backups") {
				t.Fatal("unexpected copy schedule", got, err)
			}
			if _, err := os.Stat(filepath.Join(dir, snapshot)); include && err != nil || !include && !os.IsNotExist(err) {
				t.Fatal("unexpected snapshot selection", err)
			}
			if contents(t, source, "autobackup.json") != cfg || contents(t, source, snapshot) != "old" {
				t.Fatal("changed original backup data")
			}
			if _, err := os.Stat(filepath.Join(source, "relayouter-autobackup.json")); !os.IsNotExist(err) {
				t.Fatal("migrated backup schedule in the original profile", err)
			}
		})
	}
}
