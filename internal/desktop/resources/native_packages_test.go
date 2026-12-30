package resources

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestNativePackageClaude(t *testing.T) {
	isolateResources(t)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	widgets.LoadDesign()
	t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())
	dir := t.TempDir()
	writeCatalog(t, &library.Library{Projects: []*library.Project{{Dir: dir, MainOnly: true}}})
	lib := readCatalog(t)
	record := filepath.Join(appdir.ClaudeDir(), "plugins", "installed_plugins.json")
	put := func(s string) {
		t.Helper()
		if err := edit.WritePrivate(record, []byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	const installed = `{"plugins":{"fmt@demo":[],"url:https://secret@host":[]}}`
	put(installed)
	rows := nativeClaudePackages(lib.projects)
	if len(rows) != 2 || rows[0].name != "fmt@demo" || strings.Contains(rows[1].name, "secret") {
		t.Fatal("unexpected plugin list")
	}
	put("{")
	if _, err := rows[0].save(t.Context(), lib, lib.projects[0]); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted stale source", err)
	}
	put(installed)
	h := &resourceDialog{t: t}
	d := &Library{Runtime: &core.Runtime{}, Host: h}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() {
			if h.sheet != nil {
				h.sheet.Body(c)
				return
			}
			for i, row := range rows {
				d.nativePackageRow(c.Key(i), lib, row)
			}
		})
	}, 260, 640)
	for _, label := range []string{"fmt@demo", "在项目中启用"} {
		if err := view.Click(label); err != nil {
			t.Fatal(err, view.Texts())
		}
	}
	view.Frame()
	if h.sheet.Apply == nil || !strings.Contains(strings.Join(view.Texts(), ""), dir) {
		t.Fatal("missing scope confirmation", view.Texts())
	}
	h.submit("在项目中启用")
	lib = readCatalog(t)
	rows = nativeClaudePackages(lib.projects)
	view.Frame()
	if h.sheet != nil || d.Notice == "" || !view.HasText("已分配 1 个项目") {
		t.Fatal("missing refreshed row or success notice", view.Texts())
	}
	local := filepath.Join(dir, ".claude", "settings.local.json")
	if data, err := os.ReadFile(local); err != nil || !strings.Contains(string(data), "fmt@demo") {
		t.Fatal("project missing grant", err)
	}
	put("{")
	rows = nativeClaudePackages(lib.projects)
	if len(rows) != 1 || !rows[0].missing || rows[0].assigned(lib.projects[0]) != "on" {
		t.Fatal("lost prior grant")
	}
	if _, err := rows[0].save(t.Context(), lib, lib.projects[0]); err != nil {
		t.Fatal(err)
	}
	if len(readCatalog(t).projects[0].ClaudePlugins) != 0 {
		t.Fatal("grant still present")
	}
	if _, err := rows[0].save(t.Context(), lib, lib.projects[0]); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted stale catalog", err)
	}
}

func TestNativePackagePi(t *testing.T) {
	isolateResources(t)
	t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())
	pi := library.PiHere{ID: "pi", Dir: t.TempDir(), Packages: []library.PiPackage{
		{Source: "npm:@demo/tools@1.2.3", On: true, Installed: true},
		{Source: "https://secret@host/repo?token=secret", Kind: "git", Name: "repo?token=secret", Filtered: true},
		{Source: "npm:twice"}, {Source: "npm:twice"},
	}}
	rows := nativePiPackages(pi)
	if len(rows) != 4 || !strings.Contains(rows[0].name, "@demo/tools@1.2.3") || !rows[0].on || rows[0].missing {
		t.Fatal("lost package state")
	}
	if !rows[1].filtered || strings.Contains(rows[1].name+rows[1].status(nil), "secret") || !rows[2].duplicate || !rows[3].duplicate {
		t.Fatal("unsafe package display or switch")
	}
	for _, p := range rows[1:] {
		if _, err := p.save(t.Context(), &ResourceLibrary{}, nil); !errors.Is(err, core.ErrChanged) {
			t.Fatal("accepted protected package", err)
		}
	}
	pi.ID = "pi@wsl:Debian"
	if nativePiPackages(pi)[0] == rows[0] {
		t.Fatal("instances merged")
	}
	pi.Err = "secret"
	if len(nativePiPackages(pi)) != 0 {
		t.Fatal("exposed unreadable instance")
	}
	pi.Err, pi.Asleep = "", true
	if len(nativePiPackages(pi)) != 0 {
		t.Fatal("exposed sleeping instance")
	}
}
