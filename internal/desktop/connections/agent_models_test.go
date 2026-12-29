package connections

import (
	"errors"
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
	if got := provider.ModelListOf("codex"); got.Only || len(got.Hidden) != 0 || len(provider.ShownFor("codex")) != 4 {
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
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).FillWidth().Children(func() { edit.view(c) })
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
	if !slices.Equal(edit.order, []int{1, 2, 0}) {
		t.Fatalf("drag-to-end order: %v", edit.order)
	}
	if err := tt.Click("切换列表模型 relay/second"); err != nil || !tt.HasText("显示 3 / 3") {
		t.Fatal("selection lost after a move", err)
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
	if _, err := edit.save(t.Context()); err != nil {
		t.Fatal(err)
	}
	stored := provider.ModelListOf("codex")
	if !slices.Equal(stored.Order, []string{"relay/third", "relay/offline", "relay/second", "relay/first"}) ||
		!slices.Contains(stored.Picked, "relay/offline") || !stored.Only {
		t.Fatalf("order or offline picks lost: %+v", stored)
	}
	edit = read()
	tt.Frame()
	if edit.models[0].ID != "relay/third" || edit.selected != 3 {
		t.Fatal("model moved back on reopen")
	}
	if err := tt.Click("恢复默认模型顺序"); err != nil {
		t.Fatal(err)
	}
	if _, err := edit.save(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := provider.ModelListOf("codex"); !slices.Equal(got.Order, []string{"relay/offline"}) || !slices.Equal(got.Picked, stored.Picked) || read().models[0].ID != "relay/first" {
		t.Fatal("sort reset lost unavailable model, changed picks or kept visible overrides", got)
	}
}
