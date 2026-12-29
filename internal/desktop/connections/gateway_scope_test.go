package connections

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestKeyScopeRules(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	p := provider.Provider{
		ID: "relay", Name: "Relay", Chat: "http://127.0.0.1:1/v1", NoBalanceProbe: true,
		Models: []string{"demo", "other"}, Key: "example-primary", KeyName: "Primary",
		Keys: []provider.KeyAccount{{Key: "example-work", Name: "Work"}},
	}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	primary, work := provider.KeyID(p.Key), provider.KeyID(p.Keys[0].Key)
	g, err := access.SaveAccountGroup(access.AccountGroup{Name: "Team", Accounts: []string{"relay/" + work}})
	if err != nil {
		t.Fatal(err)
	}
	token, err := access.Update("add-key", access.Change{Name: "Test"})
	if err != nil {
		t.Fatal(err)
	}
	read := func(accounts bool) *keyScope {
		t.Helper()
		keys, err := access.List()
		if err != nil || len(keys) != 1 {
			t.Fatal("expected isolated gateway key", err)
		}
		items, err := scopeCatalog(t.Context(), accounts, false)
		if err != nil {
			t.Fatal(err)
		}
		return newKeyScope(Caller{Key: keys[0]}, accounts, items)
	}
	identity := func() access.Identity {
		t.Helper()
		who, err := access.Check(token)
		if err != nil {
			t.Fatal(err)
		}
		return who
	}
	save := func(e *keyScope) {
		t.Helper()
		if _, err := e.save(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	edit, stale := read(false), read(true)
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).FillWidth().Children(func() { edit.view(c) })
	}, 458, 600)
	if err := tt.Click("切换授权模型 relay/demo"); err != nil {
		t.Fatal(err)
	}
	save(edit)
	if !identity().Allows("relay/demo") || identity().Allows("relay/other") {
		t.Fatal("gateway key did not narrow its models")
	}
	stale.choose("relay/"+work, "relay/"+work)
	if _, err := stale.save(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale key edit not rejected", err)
	}
	edit = read(true)
	tt.Frame()
	if !tt.HasText("Work") || tt.HasText(p.Key) || tt.HasText(p.Keys[0].Key) || tt.HasText(token) {
		t.Fatal("upstream key label missing or credentials visible")
	}
	if err := tt.Click("授权账号 relay/" + work + " 指定"); err != nil {
		t.Fatal(err)
	}
	save(edit)
	who := identity()
	if !who.AllowsAccount("relay", work) || who.AllowsAccount("relay", primary) || who.Allows("relay/other") {
		t.Fatal("authorization on one axis widened the other")
	}
	edit = read(true)
	tt.Frame()
	if err := tt.Click("授权账号 relay/" + work + " 排除"); err != nil {
		t.Fatal(err)
	}
	save(edit)
	who = identity()
	if who.AllowsAccount("relay", work) || !who.AllowsAccount("relay", primary) {
		t.Fatal("exclude kept previous positive grant")
	}
	edit = read(true)
	edit.changeMode("text")
	if edit.text != "relay/!"+work {
		t.Fatal("lost excluded account in manual mode")
	}
	edit.text = "!@" + g.ID
	edit.changeMode("list")
	if edit.items[0].Name != "Team" || excludeAccount(edit.items[0].ID) != "!@"+g.ID {
		t.Fatal("account group not restored in list mode")
	}
	save(edit)
	if identity().AllowsAccount("relay", work) || !identity().AllowsAccount("relay", primary) {
		t.Fatal("account group exclusion was not applied")
	}
	edit = read(true)
	edit.choose("@"+g.ID, "")
	if _, err := edit.save(t.Context()); err == nil || identity().AllowsAccount("relay", work) {
		t.Fatal("empty selection removed all restrictions", err)
	}
	edit.changeMode("")
	save(edit)
	if !identity().AllowsAccount("relay", work) || identity().Allows("relay/other") {
		t.Fatal("default account scope did not preserve model rules")
	}
	edit = read(false)
	edit.changeMode("text")
	edit.text = "re:^model[0-9]{2,4}$\nrelay/other\nunknown/old"
	edit.changeMode("list")
	edit.query = "old"
	edit.filter()
	if len(edit.filtered) != 1 || edit.items[edit.filtered[0]].ID != "unknown/old" {
		t.Fatal("unlisted rule unavailable")
	}
	save(edit)
	if got := read(false).values; !slices.Equal(got, []string{"re:^model[0-9]{2,4}$", "relay/other", "unknown/old"}) {
		t.Fatal("round-trip changed regex or unlisted rules", got)
	}
	edit = read(false)
	edit.changeMode("off")
	save(edit)
	if !identity().ModelsOff() {
		t.Fatal("key still allowed models")
	}
	edit = read(false)
	edit.changeMode("")
	save(edit)
	if !identity().Allows("relay/other") || !identity().Allows("relay/demo") {
		t.Fatal("default scope did not restore access")
	}
}

func TestKeyScopeRemoteAndPatternRules(t *testing.T) {
	e := newKeyScope(Caller{Key: access.Key{Accounts: []string{"remote/codex/!abc", "!@one", "relay/xyz"}}}, true, nil)
	if excludeAccount(e.items[0].ID) != "remote/codex/!abc" || e.items[1].ID != "@one" || !strings.Contains(accountScopeSummary(e.values), "排除 2") {
		t.Fatal("lost remote or group exclusion")
	}
	e.choose("relay/xyz", "")
	e.changeMode("text")
	if e.text != "remote/codex/!abc\n!@one" {
		t.Fatal("editing one entry discarded another")
	}
	if v := scopeLines("one/a,two/b\r\nre:^x{1,8}$"); !slices.Equal(v, []string{"one/a", "two/b", "re:^x{1,8}$"}) {
		t.Fatal("comma-separated model rules or regex quantifier corrupted")
	}
	e.text = "codex/me@example.test\ncodex/me@example.test"
	e.changeMode("list")
	e.query = "me@example"
	e.filter()
	if len(e.items) != 1 || len(e.values) != 1 || len(e.filtered) != 0 || strings.Contains(e.items[0].Name, "@") {
		t.Fatal("legacy account duplicated or exposed in list search")
	}
}
