package connections

import (
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestAgentModelList(t *testing.T) {
	testenv.IsolateAccounts(t)
	p := provider.Provider{ID: "relay", Name: "Relay", Chat: "http://127.0.0.1:1/v1", Key: "sample",
		Models: []string{"first", "second", "locked"}, NoBalanceProbe: true}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	visible := []string{"relay"}
	order := []string{"relay/second", "relay/first"}
	if _, err := provider.SetModelLists(map[string]provider.ModelList{
		"codex": {Visible: &visible, Hidden: []string{"relay/offline"}, Order: order},
	}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAgentsOff([]string{"relay/locked"}, true); err != nil {
		t.Fatal(err)
	}
	read := func() *agentModelList {
		t.Helper()
		list, err := readAgentModels(t.Context(), "codex")
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	save := func(l *agentModelList) {
		t.Helper()
		if _, err := l.save(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	list, stale := read(), read()
	if len(list.models) != 3 || list.models[0].ID != "relay/second" {
		t.Fatalf("lost model order: %v", list.models)
	}
	list.query = "FIRST"
	list.filter()
	list.selectMatching(false)
	save(list)
	off := provider.HiddenModels("codex")
	if len(off) != 2 || !off["relay/offline"] || !off["relay/first"] || provider.ModelOff("claude")("relay/first") {
		t.Fatalf("changed unrelated rows or dropped unavailable picks: %v", off)
	}
	if _, err := stale.save(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("an outdated model editor could revert newer picks", err)
	}
	list = read()
	list.only = true
	list.selectMatching(false)
	save(list)
	keep := provider.ModelListOf("codex")
	if !keep.Only || !slices.Equal(keep.Picked, []string{"relay/locked"}) || keep.Visible == nil ||
		!slices.Equal(*keep.Visible, visible) || !slices.Equal(keep.Order, order) {
		t.Fatalf("lost global exclusions, family filter or ordering: %+v", keep)
	}
	if len(provider.ShownFor("codex")) != 0 {
		t.Fatal("empty list restored all models")
	}
	if err := provider.SetAgentsOff([]string{"relay/locked"}, false); err != nil {
		t.Fatal(err)
	}
	p.Models = append(p.Models, "next")
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if got := provider.ShownFor("codex"); len(got) != 1 || got[0].ID != "relay/locked" {
		t.Fatal("fixed picks included a new model or lost a globally hidden pick")
	}
	list = read()
	list.selectMatching(true)
	save(list)
	list = read()
	list.only = false
	save(list)
	if got := provider.ModelListOf("codex"); got.Only || !slices.Equal(got.Hidden, []string{"relay/offline"}) || len(provider.ShownFor("codex")) != 4 {
		t.Fatal("could not restore automatic inclusion", got)
	}
}

func TestAgentModelOrder(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	p := provider.Provider{ID: "relay", Name: "Relay", Chat: "http://127.0.0.1:1/v1", Key: "sample",
		Models: []string{"first", "second", "third"}, NoBalanceProbe: true}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.SetModelLists(map[string]provider.ModelList{
		"codex": {Only: true, Picked: []string{"relay/first", "relay/third", "relay/offline"}, Order: []string{"relay/first", "relay/offline", "relay/second"}},
	}); err != nil {
		t.Fatal(err)
	}
	read := func() *agentModelList {
		t.Helper()
		list, err := readAgentModels(t.Context(), "codex")
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	edit := read()
	edit.mode = "order"
	edit.filter()
	h := &agentPageHost{}
	d := &Manager{Runtime: &core.Runtime{Ctx: t.Context()}, Host: h}
	refresh := func(mode string) {
		t.Helper()
		if h.err != nil {
			t.Fatal(h.err)
		}
		edit = read()
		edit.mode = mode
		edit.filter()
	}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { agentModelView{edit, d, 458, false}.view(c) })
	}, 458, 600)
	from, ok := tt.Find("拖动排序 relay/first")
	to, found := tt.Find("拖动排序 relay/third")
	if !ok || !found || !tt.HasText("显示 2 / 3") {
		t.Fatal("model reorder controls missing")
	}
	tt.Press(from.X+8, from.Y+8)
	tt.Move(from.X+8, from.Y+20)
	tt.Move(to.X+8, to.Y+to.H-2)
	tt.Release(to.X+8, to.Y+to.H-2)
	tt.Frame()
	refresh("")
	tt.Frame()
	if got := provider.ModelListOf("codex"); !slices.Equal(got.Order, []string{"relay/second", "relay/offline", "relay/third", "relay/first"}) {
		t.Fatalf("drag-to-end order: %v", got.Order)
	}
	if err := tt.Click("切换列表模型 relay/second"); err != nil {
		t.Fatal("selection lost after a move", err)
	}
	refresh("order")
	tt.Frame()
	if !tt.HasText("显示 3 / 3") {
		t.Fatal("selection not persisted", tt.Texts())
	}
	if err := tt.Click("搜索模型列表"); err != nil {
		t.Fatal(err)
	}
	tt.TypeKey(0, ui.KeyT, "third")
	tt.Frame()
	if len(edit.filtered) != 1 || edit.rows.Reorder != nil {
		t.Fatal("filtered rows should only support moving to the front")
	}
	if err := tt.Click("模型移到首位 relay/third"); err != nil {
		t.Fatal(err)
	}
	if h.err != nil {
		t.Fatal(h.err)
	}
	stored := provider.ModelListOf("codex")
	if !slices.Equal(stored.Order, []string{"relay/third", "relay/offline", "relay/second", "relay/first"}) ||
		!slices.Contains(stored.Picked, "relay/offline") || !stored.Only {
		t.Fatalf("order or offline picks lost: %+v", stored)
	}
	refresh("order")
	tt.Frame()
	if edit.models[0].ID != "relay/third" || edit.selected != 3 {
		t.Fatal("model moved back on reopen")
	}
	if err := tt.Click("恢复默认模型顺序"); err != nil {
		t.Fatal(err)
	}
	if h.err != nil {
		t.Fatal(h.err)
	}
	if got := provider.ModelListOf("codex"); !slices.Equal(got.Order, []string{"relay/offline"}) || !slices.Equal(got.Picked, stored.Picked) || read().models[0].ID != "relay/first" {
		t.Fatal("sort reset lost unavailable model, changed picks or kept visible overrides", got)
	}
}

func TestAgentModelOfflineChoices(t *testing.T) {
	testenv.IsolateAccounts(t)
	const id = "codex"
	if _, err := provider.SetModelLists(map[string]provider.ModelList{id: {Only: true, Picked: []string{"relay/missing"}}}); err != nil {
		t.Fatal(err)
	}
	nextMode := func() *agentModelList {
		t.Helper()
		l, err := readAgentModels(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		l.only = !l.only
		return l
	}
	l := nextMode()
	injected := errors.New("save failed")
	err := l.saveList(t.Context(), l.nextList(), func(provider.ModelList) error { return injected })
	if !errors.Is(err, injected) {
		t.Fatal("missing write error", err)
	}
	if b, err := os.ReadFile(offlineModelsFile()); err != nil || string(b) != "{}" {
		t.Fatalf("failed write retained stale preferences: %s %v", b, err)
	}
	if _, err := l.save(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := provider.ModelListOf(id); got.Only || len(got.Hidden) != 0 {
		t.Fatalf("ordinary model mode changed %+v", got)
	}
	l = nextMode()
	if _, err := l.save(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := provider.ModelListOf(id); !got.Only || !slices.Equal(got.Picked, []string{"relay/missing"}) {
		t.Fatalf("offline pick lost %+v", got)
	}
	if err := os.WriteFile(offlineModelsFile(), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := nextMode().save(t.Context()); err == nil {
		t.Fatal("corrupt recovery record overwritten")
	}
	if got := provider.ModelListOf(id); !got.Only || !slices.Equal(got.Picked, []string{"relay/missing"}) {
		t.Fatal("mode switched despite corrupt recovery record")
	}
}

func TestAgentModelFamilyVisibility(t *testing.T) {
	testenv.IsolateAccounts(t)
	for _, id := range []string{"a", "b", "c", "secret"} {
		p := provider.Provider{ID: id, Name: id, Chat: "http://127.0.0.1:1/v1", Key: "sample", Models: []string{"gpt-demo", "claude-demo"}, NoBalanceProbe: true}
		if id == "secret" {
			p.OnlyAgents = []string{"claude"}
		}
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	visible := []string{"a"}
	if _, err := provider.SetModelLists(map[string]provider.ModelList{"codex": {Visible: &visible, Hidden: []string{"c/gpt-demo", "secret/claude-demo", "b/gpt-demo"}}}); err != nil {
		t.Fatal(err)
	}
	l, err := readAgentModels(t.Context(), "codex")
	if err != nil {
		t.Fatal(err)
	}
	// Six authorized models and two auto groups. No entry from secret.
	if len(l.models) != 8 || l.selected != 2 || len(l.groups) != 4 {
		t.Fatalf("unexpected catalog or permission leak: %+v", l.models)
	}
	l.by = "maker"
	l.filter()
	if len(l.groups) != 3 || len(l.groups[0].indices) != 3 {
		t.Fatalf("manufacturer grouping: %+v", l.groups)
	}
	l.query = "b/gpt-demo"
	l.filter()
	if len(l.filtered) != 1 || !l.models[l.filtered[0]].kept {
		t.Fatal("missing filtered-out entry")
	}
	l.selectMatching(true)
	if _, err := l.save(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, ok := provider.ShownEntry("codex", "b/gpt-demo"); !ok {
		t.Fatal("newly selected source not shown")
	}
	for _, id := range []string{"b/claude-demo", "c/gpt-demo", "c/claude-demo", "secret/gpt-demo"} {
		if _, ok := provider.ShownEntry("codex", id); ok {
			t.Fatal("unselected sibling or barred model leaked", id)
		}
	}
	hidden := provider.HiddenModels("codex")
	if !hidden["c/gpt-demo"] || !hidden["secret/claude-demo"] {
		t.Fatal("unavailable choices lost", hidden)
	}
}

func TestAgentListPanelOptions(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	p := provider.Provider{ID: "relay", Name: "Relay", Chat: "http://127.0.0.1:1/v1", Key: "sample", Models: []string{"first", "second", "third"}, NoBalanceProbe: true}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetOwnModelsHidden("claude", true); err != nil {
		t.Fatal(err)
	}
	h := &agentPageHost{}
	d := &Manager{Runtime: &core.Runtime{Ctx: t.Context()}, Host: h}
	panel := func() *ui.Tester {
		t.Helper()
		if h.err != nil {
			t.Fatal(h.err)
		}
		l, err := readAgentModels(t.Context(), "claude")
		if err != nil {
			t.Fatal(err)
		}
		l.own = true
		return ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			ui.Column(c).Fill().Children(func() { agentModelView{l, d, 318, false}.view(c) })
		}, 318, 446)
	}
	tt := panel()
	editorClick(t, tt, "只显示我勾选的模型")
	if !provider.ModelListOf("claude").Only {
		t.Fatal("mode was not applied", h.err)
	}
	for _, name := range []string{"自动加入在供应商中勾选的模型", "显示自带模型", "显示自带模型系列"} {
		tt = panel()
		editorClick(t, tt, "模型列表设置")
		editorClick(t, tt, name)
	}
	if h.err != nil || !provider.PicksJoin("claude") || provider.OwnModelsLeftOut("claude") || !provider.PickerTiersHidden("claude") || provider.PicksJoin("codex") {
		t.Fatal("preferences lost or wrong agent", h.err)
	}
}

func TestAgentInUseBulkChange(t *testing.T) {
	read := isolatedAgentCatalog(t)
	a := read().Agents["codex"]
	if err := os.WriteFile(a.path, []byte("model = \"magpie/localtest/demo\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	l, err := readAgentModelsFor(t.Context(), a)
	if err != nil {
		t.Fatal(err)
	}
	l.selectMatching(false)
	if _, err := l.save(t.Context()); err != nil {
		t.Fatal(err)
	}
	if provider.ModelOff("codex")("localtest/demo") || !provider.ModelOff("codex")("localtest/other") {
		t.Fatal("in-use model was hidden or other row left visible")
	}
	l, err = readAgentModelsFor(t.Context(), a)
	if err != nil {
		t.Fatal(err)
	}
	l.selectMatching(false)
	if err := os.WriteFile(a.path, []byte("model = \"magpie/localtest/other\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := l.save(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale active model not rechecked", err)
	}
}
