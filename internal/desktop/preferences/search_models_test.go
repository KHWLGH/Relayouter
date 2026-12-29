package preferences

import (
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestSearchModelPicker(t *testing.T) {
	testenv.IsolateAccounts(t)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	widgets.LoadDesign()
	if err := provider.Save(provider.Provider{
		ID: "relay", Name: "Example Relay", Anthropic: "http://127.0.0.1:1", Key: "example",
		Searches: true, Models: []string{"main", "other", "fast"}, NoBalanceProbe: true,
	}); err != nil {
		t.Fatal(err)
	}
	s := settings.Defaults()
	s.Searcher = "relay/main"
	s.SearcherThen = []string{"gone/old", "relay"}
	s.ModelNames = map[string]string{"relay/fast": "Quick lookup"}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	host := &maskFormHost{t: t}
	d := Editor{Host: host, Runtime: &core.Runtime{Ctx: t.Context()}}
	for _, field := range SettingsFields(settings.Load()) {
		if field.Key == "searcherThen" {
			d.editPreference(field)
		}
	}
	if host.form == nil || host.form.Title != "备用搜索模型" {
		t.Fatal("missing search fallback setting")
	}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { host.form.Body(c) })
	}, 458, 600)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
	}
	if !tt.HasText("gone/old") || !tt.HasText("当前搜索模型列表中未列出") || !tt.HasText("relay/other") || tt.HasText("relay/main") {
		t.Fatal("wrong initial selection or choices", tt.Texts())
	}
	click("查找备用搜索模型")
	tt.Type("qUiCk")
	if tt.HasText("relay/other") || !tt.HasText("relay/fast") || !tt.HasText("gone/old") {
		t.Fatal("search should only filter candidates", tt.Texts())
	}
	click("添加备用搜索模型 relay/fast")
	if _, ok := tt.Find("添加备用搜索模型 relay/fast"); ok {
		t.Fatal("selected model is still offered")
	}
	click("清除模型搜索")
	click("移除备用搜索模型 relay")
	click("添加备用搜索模型 relay")
	from, ok := tt.Find("拖动排序 relay/fast")
	to, found := tt.Find("拖动排序 gone/old")
	if !ok || !found {
		t.Fatal("missing drag handles", tt.Texts())
	}
	tt.Press(from.X+8, from.Y+from.H/2)
	tt.Move(from.X+8, from.Y)
	tt.Move(to.X+8, to.Y+2)
	tt.Release(to.X+8, to.Y+2)
	tt.Frame()
	click("备用搜索模型编辑 手动")
	click("备用搜索模型编辑 列表")
	if !slices.Equal(settings.Load().SearcherThen, s.SearcherThen) {
		t.Fatal("draft modified saved order")
	}
	if err := provider.SetOff("relay", true); err != nil {
		t.Fatal(err)
	}
	if _, err := host.form.Apply(t.Context()); err == nil || !slices.Equal(settings.Load().SearcherThen, s.SearcherThen) {
		t.Fatal("accepted a new entry after its provider went offline", err)
	}
	if err := provider.SetOff("relay", false); err != nil {
		t.Fatal(err)
	}
	if err := settings.Edit(func(s *settings.Settings) error {
		s.OpenInTray = !s.OpenInTray
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := host.form.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	saved := settings.Load()
	if !slices.Equal(saved.SearcherThen, []string{"relay/fast", "gone/old", "relay"}) || saved.Searcher != s.Searcher || saved.OpenInTray == s.OpenInTray {
		t.Fatal("wrong order or unrelated change lost", saved.SearcherThen, saved.Searcher, saved.OpenInTray)
	}
	click("清空列表")
	if _, err := host.form.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted a stale list", err)
	}
	e := newSearchModelEditor(saved, gateway.Searchers())
	e.changeMode("text")
	e.text += "\nrelay/unlisted/model"
	if _, err := e.save(t.Context()); err != nil || !slices.Contains(settings.Load().SearcherThen, "relay/unlisted/model") {
		t.Fatal("lost a manually named model on an available searcher", err)
	}
}

func TestSearchModelLegacyChoices(t *testing.T) {
	testenv.IsolateAccounts(t)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	// Simulate an older file before Magpie's save-time normalization.
	if err := os.MkdirAll(settings.Dir(), 0700); err != nil {
		t.Fatal(err)
	}
	raw := `{"searcher":"main","searcherThen":[" unknown ","relay/retired","main","off","","relay/retired"]}`
	if err := os.WriteFile(settings.Path(), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := settings.LoadChecked()
	if err != nil {
		t.Fatal(err)
	}
	e := newSearchModelEditor(s, []gateway.SearcherChoice{
		{Provider: provider.Provider{ID: "service", Name: "Direct"}, Service: true},
		{Provider: provider.Provider{ID: "relay", Name: "Local"}, Search: true, Models: []catalog.Model{{ID: "vendor/a"}, {ID: "vendor/a"}}},
	})
	if !slices.Equal(e.matches, []string{"service", "relay", "relay/@search", "relay/vendor/a"}) {
		t.Fatal("wrong searcher references", e.matches)
	}
	want := []string{"unknown", "relay/retired"}
	if !slices.Equal(e.order, want) {
		t.Fatal("wrong legacy order", e.order)
	}
	e.query = "LOCAL"
	e.filter()
	if !slices.Equal(e.matches, []string{"relay", "relay/@search", "relay/vendor/a"}) {
		t.Fatal("provider name search", e.matches)
	}
	e.changeMode("text")
	e.text = "  unknown \r\nrelay/retired\nmain\noff\nunknown\n"
	e.changeMode("")
	if !slices.Equal(e.order, want) {
		t.Fatal("manual mode changed old IDs or kept duplicates", e.order)
	}
	e.selected.Reorder([]int{0}, 2)
	if _, err := e.save(t.Context()); err != nil || !slices.Equal(settings.Load().SearcherThen, []string{"relay/retired", "unknown"}) {
		t.Fatal("could not reorder unavailable models", e.order, err)
	}
	e = newSearchModelEditor(settings.Load(), nil)
	e.changeMode("text")
	e.text = "absent/new"
	if _, err := e.save(t.Context()); err == nil || !slices.Equal(settings.Load().SearcherThen, e.original) {
		t.Fatal("accepted an unavailable new provider or lost previous settings", err)
	}
	e.text = ""
	if err := settings.Edit(func(s *settings.Settings) error {
		s.Searcher = "off"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.save(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("ignored a change of primary searcher", err)
	}
	e = newSearchModelEditor(settings.Load(), nil)
	e.changeMode("text")
	e.text = ""
	if _, err := e.save(t.Context()); err != nil || len(settings.Load().SearcherThen) != 0 {
		t.Fatal("manual clear did not persist", err)
	}
}
