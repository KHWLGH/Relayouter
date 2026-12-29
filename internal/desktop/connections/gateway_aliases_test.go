package connections

import (
	"errors"
	"maps"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestKeyAliases(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	if err := provider.Save(provider.Provider{
		ID: "relay", Name: "Relay", Chat: "http://127.0.0.1:1/v1", Key: "sample", NoBalanceProbe: true,
		Models: []string{"one", "two", "private"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "pool", Name: "Pool", Members: []string{"relay/one", "relay/two"}}); err != nil {
		t.Fatal(err)
	}
	secret, err := access.Update("add-key", access.Change{Name: "Test"})
	if err != nil {
		t.Fatal(err)
	}
	read := func() *keyAliases {
		t.Helper()
		list, err := access.List()
		if err != nil || len(list) != 1 {
			t.Fatal("expected one test key", err)
		}
		editor, err := readKeyAliases(t.Context(), Caller{Key: list[0]})
		if err != nil {
			t.Fatal(err)
		}
		return editor
	}
	setScope := func(models ...string) {
		t.Helper()
		if _, err := read().key.update("models-key", access.Change{Models: models}); err != nil {
			t.Fatal(err)
		}
	}
	setScope("relay/one", "group/pool")
	edit, stale := read(), read()
	if len(edit.choices) != 2 {
		t.Fatal("picker offered models outside the key's grants", edit.choices)
	}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).FillWidth().Children(func() { edit.view(c) })
	}, 458, 420)
	click := func(s string) {
		t.Helper()
		if err := tt.Click(s); err != nil {
			t.Fatal(err)
		}
	}
	add := func(id, name string) {
		t.Helper()
		click("添加别名")
		click("选择添加别名 " + id)
		tt.Type(name)
		tt.Frame()
	}
	save := func(want map[string]string) {
		t.Helper()
		if _, err := edit.save(t.Context()); err != nil {
			t.Fatal(err)
		}
		who, err := access.Check(secret)
		if err != nil || !maps.Equal(who.Aliases, want) || who.Allows("relay/private") {
			t.Fatal("unexpected aliases or broadened permissions", who.Aliases, err)
		}
	}
	add("relay/one", "daily")
	add("group/pool", "coding")
	save(map[string]string{"daily": "relay/one", "coding": "group/pool"})
	if _, err := stale.save(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale alias edit accepted", err)
	}
	edit = read()
	tt.Frame()
	click("搜索模型别名")
	tt.Type("daily")
	if len(edit.visible) != 1 || edit.visible[0].name != "daily" {
		t.Fatal("alias search lost its row")
	}
	click("移除别名 2")
	click("清除别名搜索")
	click("别名目标 1")
	click("选择别名目标 1 relay/one")
	save(map[string]string{"coding": "relay/one"})
	edit = read()
	for _, name := range []string{"", "CoDing", "a b", "*", "group/pool"} {
		other := read()
		other.appendRow(name, "group/pool")
		if _, err := other.save(t.Context()); err == nil {
			t.Fatal("invalid alias accepted", name)
		}
	}
	edit.appendRow("x", "relay/private")
	if _, err := edit.save(t.Context()); err == nil {
		t.Fatal("saved a forbidden alias")
	}
	setScope(access.NoModels)
	edit = read()
	tt.Frame()
	if len(edit.choices) != 0 || len(edit.visible) != 1 {
		t.Fatal("hidden target was lost or still offered")
	}
	click("移除别名 1")
	save(nil)
}
