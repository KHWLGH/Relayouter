package resources

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func resourcePage(t *testing.T, d *Library) *ui.Tester {
	t.Helper()
	d.Section, d.ContentWidth, d.Shelf.Data = "Library", 720, readCatalog(t)
	return ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { d.LibraryView(c, d.Shelf.Data) })
	}, 720, 600)
}

func TestResourceCategoryFallback(t *testing.T) {
	d, h := editorFixture(t, &library.Library{
		Projects: []*library.Project{{Dir: t.TempDir()}},
		Rules:    []*library.Rule{{Name: "review", Body: "rule text"}},
		Plugins:  []*library.Plugin{{Name: "bundle"}},
	})
	page := resourcePage(t, d)
	d.OpenResourceKind("技能")
	d.SetResourceFilters(d.Shelf.Data.projects[0].Dir, "off")
	d.ResourceQuery = "old search"
	d.ResourceMenu.Search = "规则"
	page.Frame()
	if d.Sub != "规则" || d.ResourceMenu.Selected != "规则" || d.ResourceMenu.Search != "规则" || d.filteredView() {
		t.Fatalf("filtered category kept old state: %q %q %q %v", d.Sub, d.ResourceMenu.Selected, d.ResourceMenu.Search, d.listKey("规则"))
	}
	groupTestClick(t, page, "编辑 review")
	if h.sheet == nil || h.sheet.Title != "编辑规则" {
		t.Fatal("opened the wrong editor")
	}
	h.PromptSheet(nil)

	groupTestClick(t, page, "选择 规则")
	groupTestClick(t, page, "选择 "+otherBundleKind)
	d.ResourceQuery = "bundle"
	page.Frame()
	groupTestClick(t, page, "移入回收站 bundle")
	h.submit("移入回收站")
	d.Shelf.Data = readCatalog(t)
	page.Frame()
	if d.Sub != "技能" || d.ResourceMenu.Selected != "技能" || d.ResourceQuery != "" {
		t.Fatal("removed category still selected after refresh", d.Sub, d.ResourceMenu.Selected, d.ResourceQuery)
	}
}

func TestResourceRefreshReplacedRow(t *testing.T) {
	saved := &library.Library{Rules: []*library.Rule{{Name: "review", Body: "first"}}}
	d, h := editorFixture(t, saved)
	d.OpenResourceKind("规则")
	page := resourcePage(t, d)
	groupTestClick(t, page, "资源操作 review")
	if !page.HasText("移入回收站") {
		t.Fatal("missing removal menu")
	}
	saved.Rules[0].Body = "replacement"
	writeCatalog(t, saved)
	d.Shelf.Data = readCatalog(t)
	page.Frame()
	if page.HasText("移入回收站") {
		t.Fatal("the old menu can remove a replacement with the same name")
	}
	edit, ok := page.Find("编辑 review")
	if !ok {
		t.Fatal("missing edit action after refresh")
	}
	x, y := edit.X+edit.W/2, edit.Y+edit.H/2
	page.Press(x, y)
	saved.Rules[0].Body = "latest"
	writeCatalog(t, saved)
	d.Shelf.Data = readCatalog(t)
	page.Frame()
	page.Release(x, y)
	if h.sheet != nil {
		t.Fatal("a press before refresh opened the replacement")
	}
	groupTestClick(t, page, "编辑 review")
	enterEditorText(t, editorView(h.sheet), "内容", "latest")
	if h.sheet.Dirty() {
		t.Fatal("fresh edit did not use the new definition")
	}
}
