package resources

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestBundleViewNativeAndManaged(t *testing.T) {
	pis := []library.PiHere{{ID: "pi", Name: "Pi", Packages: []library.PiPackage{{Source: "npm:pi-notes", Version: "2.1.0", Kind: "npm", On: true, Installed: true}}, Extensions: []library.PiExt{{Name: "tools.ts", On: true}}}, {ID: "pi-work", Name: "Work", Asleep: true}}
	d, _, lib := piFixture(t, pis...)
	lib.projects[0].Pi = map[string]string{"npm:pi-notes": "on"}
	lib.native.Busy = true
	lib.Categories[piKind] = []Resource{{Name: "审查工具", Note: "1.2.0", bundleKind: piKind}}
	d.ContentWidth = 640
	d.OpenResourceKind(piKind)
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().PaddingX(12).Background(widgets.Paper).Children(func() { d.LibraryView(c, lib) })
	}, 664, 580)
	tt.Frame()
	before, ok := tt.Find("移入回收站 审查工具")
	if !ok {
		t.Fatal("managed packages unavailable during native discovery")
	}
	lib.native.Data = nativeRows(lib.projects, []nativePackage{{name: "fmt@demo", source: "fmt@demo", on: true}}, pis)
	lib.native.Busy = false
	tt.Frame()
	if after, found := tt.Find("移入回收站 审查工具"); !found || before != after {
		t.Fatal("native discovery moved a managed action under the pointer", before, after)
	}
	if !tt.HasText("pi-notes") || !tt.HasText("tools.ts") || !tt.HasText("审查工具") || tt.HasText("fmt@demo") {
		t.Fatal(tt.Texts())
	}
	if folder := os.Getenv("RELAYOUTER_PREVIEWS"); folder != "" {
		if err := os.MkdirAll(folder, 0700); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(filepath.Join(folder, "library-native.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err = png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	d.projectFilter = lib.projects[0].Dir
	tt.Frame()
	if !tt.HasText("pi-notes") || tt.HasText("tools.ts") || tt.HasText("审查工具") {
		t.Fatal(tt.Texts())
	}
	d.projectFilter = ""
	d.OpenResourceKind(claudeKind)
	tt.Frame()
	if !tt.HasText("fmt@demo") || tt.HasText("pi-notes") {
		t.Fatal(tt.Texts())
	}
}

func TestNativePartScope(t *testing.T) {
	plugin := library.NativePlugin{Agent: "claude", Name: "demo", Dir: "sample", Project: "repo", Parts: []library.NativePart{{Kind: "mcp", Name: "docs", Detail: "private-test-text"}, {Kind: "hook", Name: "OnStart", Detail: "private-command"}}}
	plugins := []library.NativePlugin{plugin}
	parts := nativeComponents(plugins, nil, "MCP 服务", "claude", "repo")
	if len(parts) != 1 || parts[0].server != "docs" || strings.Contains(parts[0].origin, "private") {
		t.Fatal(parts)
	}
	if len(nativeComponents(plugins, nil, "Hooks", "pi", "")) != 0 || len(nativeComponents(plugins, nil, "Hooks", "", "elsewhere")) != 0 || len(nativeComponents(plugins, []string{"claude"}, "Hooks", "", "")) != 0 {
		t.Fatal("unexpected plugin component outside the scope")
	}
}

func TestResourceMarketOffline(t *testing.T) {
	d, h, lib := piFixture(t)
	entries, err := readMarket("MCP 服务", "")
	if err != nil || len(entries) == 0 {
		t.Fatal("missing built-in catalog", err)
	}
	for _, item := range entries {
		if item.have != "" || len(item.server.Inputs) != 0 || item.server.Transport == "stdio" {
			continue
		}
		d.reviewMarket(lib, item, nil, "", d.Tell)
		h.submit("确认安装")
		saved, err := storedLibrary()
		if err != nil || len(saved.MCP) != 1 || len(saved.MCP[0].Agents) != 0 {
			t.Fatal("expected an unassigned service", err)
		}
		return
	}
	t.Fatal("no local market entry available to exercise")
}
