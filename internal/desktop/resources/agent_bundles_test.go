package resources

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestAgentBundleTypesAndTrash(t *testing.T) {
	isolateResources(t)
	widgets.LoadDesign()
	name := "daybook"
	piSource := t.TempDir()
	manifest := filepath.Join(piSource, "package.json")
	if err := edit.WritePrivate(manifest, []byte(`{"name":"daybook","version":"1.0.0","pi":{"extensions":["index.ts"]}}`)); err != nil {
		t.Fatal(err)
	}
	if err := edit.WritePrivate(filepath.Join(piSource, "index.ts"), []byte("// test only")); err != nil {
		t.Fatal(err)
	}
	writeCatalog(t, &library.Library{Plugins: []*library.Plugin{{Name: "review", Agents: []string{"pi"}}}})
	if err := edit.WritePrivate(filepath.Join(library.Dir(), "plugins", "review", ".claude-plugin", "plugin.json"), []byte("{}")); err != nil {
		t.Fatal(err)
	}
	lib := readCatalog(t)
	h := &resourceDialog{t: t}
	d := &Library{Runtime: &core.Runtime{Section: "Library", ContentWidth: 536}, Host: h}
	for _, kind := range []string{claudeKind, piKind} {
		d.OpenResourceKind(kind)
		d.addBundle(lib, kind)
		v := editorView(h.sheet)
		if err := v.Click("输入插件包来源"); err != nil {
			t.Fatal(err)
		}
		v.Type(piSource)
		if kind == claudeKind {
			if _, err := h.sheet.Apply(t.Context()); err == nil || !strings.Contains(err.Error(), piKind) {
				t.Fatal("accepted Pi in Claude", err)
			}
			continue
		}
		h.submit("读取插件包")
		h.submit("安装 Pi 包")
	}
	lib = readCatalog(t)
	if onlyRow(t, lib, piKind).Name != name || onlyRow(t, lib, claudeKind).Name != "review" {
		t.Fatal("packages mixed")
	}
	for _, kind := range []string{piKind, claudeKind} {
		if err := lib.remove("插件", onlyRow(t, lib, kind)); err != nil {
			t.Fatal(err)
		}
		lib = readCatalog(t)
	}
	d.Sub = trashKind
	d.Shelf.Data = lib
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().PaddingX(12).PaddingTop(117).Children(func() { d.LibraryView(c, lib) })
	}, 560, 420)
	tt.Frame()
	for _, pair := range []struct{ kind, show, hide string }{{piKind, name, "review"}, {claudeKind, "review", name}, {"全部", name, ""}} {
		if err := tt.Click("回收站类型 " + pair.kind); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
		if !tt.HasText(pair.show) || pair.hide != "" && tt.HasText(pair.hide) || pair.kind == "全部" && !tt.HasText("review") {
			t.Fatal(pair, tt.Texts())
		}
	}
	for _, item := range lib.Categories[trashKind] {
		record, _, err := loadRecord(item.trash.ID)
		if err != nil {
			t.Fatal(err)
		}
		record.BundleKind = ""
		legacy, err := record.row(item.trash.Hash)
		if err != nil || legacy.bundleKind != item.bundleKind {
			t.Fatal("legacy package lost its type", legacy.bundleKind, err)
		}
		if item.bundleKind == piKind {
			if err := lib.restore(item, false); err != nil {
				t.Fatal(err)
			}
		}
	}
	lib = readCatalog(t)
	if onlyRow(t, lib, piKind).Name != name || onlyRow(t, lib, trashKind).bundleKind != claudeKind {
		t.Fatal("restore affected wrong group")
	}
}

func TestAgentBundleLifecycle(t *testing.T) {
	isolateResources(t)
	widgets.LoadDesign()
	writeCatalog(t, &library.Library{})
	source := t.TempDir()
	manifest := filepath.Join(source, ".claude-plugin", "plugin.json")
	if err := edit.WritePrivate(manifest, []byte(`{"name":"notebook","version":"1.0.0","description":"notes"}`)); err != nil {
		t.Fatal(err)
	}
	skill := filepath.Join(source, "skills", "meeting", "SKILL.md")
	if err := edit.WritePrivate(skill, []byte("---\nname: meeting\ndescription: note\n---\n# meeting")); err != nil {
		t.Fatal(err)
	}
	h := &resourceDialog{t: t}
	d := &Library{Runtime: &core.Runtime{}, Host: h}
	d.Section = "Library"
	d.OpenResourceKind(claudeKind)
	lib := readCatalog(t)
	d.addBundle(lib, claudeKind)
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { h.sheet.Body(c) })
	}, 480, 360)
	tt.Frame()
	if err := tt.Click("输入插件包来源"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Focused("输入插件包来源") {
		t.Fatal("input not focused", tt.Texts())
	}
	tt.Type(source)
	tt.Frame()
	h.submit("读取插件包")
	if h.sheet.Title != "notebook" || len(readCatalog(t).Categories[claudeKind]) > 0 {
		t.Fatal("wrong package or premature install")
	}
	h.submit("安装 Claude 插件")
	lib = readCatalog(t)
	r := onlyRow(t, lib, claudeKind)
	part := onlyRow(t, lib, "技能")
	if r.Name != "notebook" || r.Note != "1.0.0" || part.bundle != r.Name || !lib.matches(part, r.Name) || slices.ContainsFunc(lib.Menu, func(item widgets.Item) bool { return item.ID == "插件" || item.ID == trashKind }) {
		t.Fatal("incorrect package projection", r, part, lib.Menu)
	}
	tt = ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { d.LibraryView(c, lib) })
	}, 750, 480)
	tt.Frame()
	if err := tt.Click("查看Claude 插件 notebook"); err != nil || h.sheet == nil {
		t.Fatal(err, tt.Texts())
	}
	if !strings.Contains(lib.bundles[r.Name].components, part.Name) {
		t.Fatal("missing component")
	}
	if err := os.WriteFile(manifest, []byte(`{"name":"notebook","version":"2.0.0"}`), 0600); err != nil {
		t.Fatal(err)
	}
	d.checkBundles(lib, claudeKind)
	tt = ui.NewTester(h.sheet.Body, 480, 360)
	tt.Frame()
	if !tt.HasText("可更新") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click(r.Name); err != nil {
		t.Fatal(err)
	}
	h.submit("更新 Claude 插件")
	d.reviewBundle(lib, bundleChange{name: r.Name})
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale update", err)
	}
	lib = readCatalog(t)
	r = onlyRow(t, lib, claudeKind)
	if r.Note != "2.0.0" {
		t.Fatal("update failed", r.Note)
	}
	d.confirmEnabled(lib, "插件", r)
	h.submit("禁用")
	lib = readCatalog(t)
	if !onlyRow(t, lib, claudeKind).disabled {
		t.Fatal("package still enabled")
	}
	d.confirmRemove(lib, "插件", onlyRow(t, lib, claudeKind))
	h.submit("移入回收站")
	lib = readCatalog(t)
	if len(lib.Categories[claudeKind]) != 0 || len(lib.Categories["技能"]) != 0 {
		t.Fatal("active components after removal")
	}
	if onlyRow(t, lib, trashKind).bundleKind != claudeKind {
		t.Fatal("missing trash classification")
	}
	if err := lib.restore(onlyRow(t, lib, trashKind), false); err != nil {
		t.Fatal(err)
	}
	if !onlyRow(t, readCatalog(t), claudeKind).disabled {
		t.Fatal("lost package state")
	}
}
