package connections

import (
	"errors"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestProviderFallbacks(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	p := provider.Provider{
		ID: "source", Name: "Primary", Chat: "http://127.0.0.1:1/v1", Key: "example",
		Models: []string{"demo"}, NoBalanceProbe: true, Fallback: []string{"old/offline"},
	}
	other := provider.Provider{
		ID: "spare", Name: "Spare", Chat: "http://127.0.0.1:2/v1", Key: "example-spare",
		Models: []string{"a", "b", "c"}, NoBalanceProbe: true,
	}
	for _, source := range []provider.Provider{p, other} {
		if err := provider.Save(source); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{ID: "pool", Name: "Pool", Members: []string{"spare/b", "spare/c"}}); err != nil {
		t.Fatal(err)
	}
	info := ProviderInfo{ID: p.ID, Host: p.Host()}
	read := func(source ProviderInfo) *fallbackEditor {
		t.Helper()
		editor, err := readFallbacks(t.Context(), source)
		if err != nil {
			t.Fatal(err)
		}
		return editor
	}
	save := func(editor *fallbackEditor) {
		t.Helper()
		if _, err := editor.save(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	global, previous := read(ProviderInfo{}), read(ProviderInfo{})
	global.appendModel("spare/a")
	global.appendModel("spare/c")
	save(global)
	if _, err := previous.save(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("overwrote the shared list", err)
	}
	edit, stale := read(info), read(info)
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).FillWidth().Children(func() { edit.view(c) })
	}, 458, 600)
	if !tt.HasText("old/offline") || !tt.HasText("当前模型列表中未列出") {
		t.Fatal("existing offline fallback missing")
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("添加备用模型")
	for _, id := range []string{"spare/a", "group/pool"} {
		click("选择添加备用模型 " + id)
	}
	if len(edit.order) != 1 {
		t.Fatal("multi-select updated the model order before confirmation")
	}
	click("添加")
	edit.appendModel("spare/a")
	if len(edit.order) != 3 || edit.after != "spare/c" {
		t.Fatalf("duplicated local or inherited route: %v, %q", edit.order, edit.after)
	}
	from, ok := tt.Find("拖动排序 group/pool")
	to, found := tt.Find("拖动排序 old/offline")
	if !ok || !found {
		t.Fatal("missing drag handles")
	}
	tt.Press(from.X+8, from.Y+from.H/2)
	tt.Move(from.X+8, from.Y)
	tt.Move(to.X+8, to.Y+2)
	tt.Release(to.X+8, to.Y+2)
	tt.Frame()
	if err := provider.SetRouting(p.ID, provider.Ordered); err != nil {
		t.Fatal(err)
	}
	save(edit)
	saved, err := provider.Find(p.ID)
	if err != nil || saved.Routing != provider.Ordered || !slices.Equal(saved.Fallback, []string{"group/pool", "old/offline", "spare/a"}) {
		t.Fatal("failed to persist order or preserve concurrent changes", err, edit.order)
	}
	if _, err := stale.save(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale changes accepted", err)
	}
	if !slices.Equal(provider.Fallbacks(*saved), []string{"group/pool", "old/offline", "spare/a", "spare/c"}) {
		t.Fatal("global order merged incorrectly", provider.Fallbacks(*saved))
	}
	var routed []string
	for _, m := range provider.FallbackModels(*saved) {
		routed = append(routed, m.Provider.ID+"/"+m.Model)
	}
	if !slices.Equal(routed, []string{"spare/b", "spare/c", "spare/a"}) {
		t.Fatal("routing group expansion lost order", routed)
	}
	edit = read(info)
	tt.Frame()
	click("移除备用模型 old/offline")
	click("备用模型移到首位 spare/a")
	click("备用模型编辑 手动")
	if edit.text != "spare/a\ngroup/pool" {
		t.Fatal("manual view lost changes", edit.text)
	}
	edit.text = "spare/b\nspare/b\n group/pool\r\n"
	click("备用模型编辑 列表")
	save(edit)
	if !slices.Equal(read(info).order, []string{"spare/b", "group/pool"}) {
		t.Fatal("manual edit corrupted list")
	}
	edit = read(info)
	edit.changeMode("text")
	edit.text = ""
	save(edit)
	if e := read(info); len(e.order) != 0 || e.after != "spare/a  →  spare/c" {
		t.Fatal("clearing local rules also changed shared rules", e.order, e.after)
	}
	edit = read(ProviderInfo{})
	edit.changeMode("text")
	edit.text = ""
	save(edit)
	if len(settings.Ref().Fallback) != 0 {
		t.Fatal("clearing global entries did not persist")
	}
	edit = read(info)
	edit.appendModel("spare/b")
	if err := provider.SetOff(other.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := edit.save(t.Context()); err == nil || len(read(info).order) != 0 {
		t.Fatal("newly disabled model was added")
	}
	edit = read(info)
	edit.appendModel("group/pool")
	edit.changeMode("text")
	edit.text = "group/pool"
	if err := provider.SwitchGroup("pool", false); err != nil {
		t.Fatal(err)
	}
	if _, err := edit.save(t.Context()); err == nil || len(read(info).order) != 0 {
		t.Fatal("newly disabled group was added")
	}
}
