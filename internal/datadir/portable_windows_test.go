package datadir

import (
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestPortableMarker(t *testing.T) {
	testenv.IsolateAccounts(t)
	base := t.TempDir()
	exe := filepath.Join(base, "Relayouter.exe")
	magpie := settings.Dir()
	put(t, base, ".portable", "")
	put(t, base, "data/settings.json", "{}")
	UseExecutable(exe)
	if err := state(t).Select(Shared); err != nil {
		t.Fatal(err)
	}
	if _, err := Start(true); err != nil || Portable() || settings.Dir() != magpie {
		t.Fatal("a data folder or .portable changed the installed configuration", err)
	}
	put(t, base, "portable.txt/child", "")
	if dir, err := portableDir(exe); err != nil || dir != "" {
		t.Fatal("unrelated folder enabled portable mode", dir, err)
	}
	put(t, base, "other/portable.txt", "")
	if dir, err := portableDir(filepath.Join(base, "other", "child", "Relayouter.exe")); err != nil || dir != "" {
		t.Fatal("inherited marker from an unrelated parent", dir, err)
	}
	put(t, base, "other/data", "occupied")
	if _, err := portableDir(filepath.Join(base, "other", "Relayouter.exe")); err == nil {
		t.Fatal("unusable portable directory fell back to installed data")
	}
}

func TestPortableProfiles(t *testing.T) {
	home := testenv.IsolateAccounts(t)
	base := t.TempDir()
	exe := filepath.Join(base, "Relayouter.exe")
	worker := filepath.Join(base, ".relayouter-previous", "Relayouter.exe")
	magpie := settings.Dir()
	put(t, magpie, "settings.json", `{"noWSLAgents":true}`)
	put(t, home, "Relayouter/storage.json", "broken")
	put(t, base, "portable.txt", "")
	t.Cleanup(func() { UseExecutable(filepath.Join(home, "Relayouter.exe")) })

	UseExecutable(worker)
	if _, err := Start(false); err != nil {
		t.Fatal(err)
	}
	s := state(t)
	dir := s.Dir(s.Active)
	if !Independent() || s.root != filepath.Join(base, "data") || len(s.Profiles) != 1 ||
		dir != filepath.Join(s.root, "profiles", s.Active, "data") || s.Dir(Shared) != magpie {
		t.Fatal("wrong portable selection or import source", s)
	}
	if settings.Dir() != dir || settings.Ref().NoWSLAgents || filepath.Dir(usage.Path()) != dir ||
		filepath.Dir(plugin.Dir()) != dir || filepath.Dir(backup.AutoDefaultDir()) != dir || filepath.Dir(appdir.Cache()) != dir {
		t.Fatal("profile paths escaped the portable directory", dir, settings.Dir(), appdir.Cache())
	}
	if err := s.Select(Shared); err == nil {
		t.Fatal("allowed direct access to Magpie")
	}
	p, err := Scan(t.Context(), s.Dir(Shared))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Import(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	pending := state(t)
	UseExecutable(worker)
	if _, err := Start(false); err != nil || settings.Dir() != dir || state(t).Pending == "" {
		t.Fatal("helper consumed pending switch", err)
	}
	UseExecutable(exe)
	if _, err := Start(true); err != nil || settings.Dir() != pending.Dir(pending.Pending) || !settings.Ref().NoWSLAgents {
		t.Fatal("desktop did not switch to imported copy", err)
	}
	if contents(t, magpie, "settings.json") != `{"noWSLAgents":true}` || contents(t, home, "Relayouter/storage.json") != "broken" {
		t.Fatal("changed installed data")
	}
	put(t, s.root, "storage.json", `{"active":"shared"}`)
	if _, err := Start(false); err == nil {
		t.Fatal("accepted a shared selector in portable mode")
	}
}
