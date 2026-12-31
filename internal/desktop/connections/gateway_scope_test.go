package connections

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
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
	read := func(kind scopeKind) *keyScope {
		t.Helper()
		keys, err := access.List()
		if err != nil || len(keys) != 1 {
			t.Fatal("expected isolated gateway key", err)
		}
		items, err := scopeCatalog(t.Context(), kind, false)
		if err != nil {
			t.Fatal(err)
		}
		return newKeyScope(Caller{Key: keys[0]}, kind, items)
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
	mcp := read(scopeMCP)
	mcp.choose("notes/read", "notes/read")
	save(mcp)
	if who := identity(); !who.MCPAllows("notes", "read") || who.MCPAllows("notes", "write") || who.MCPAllows("docs", "read") {
		t.Fatal("tool permission widened")
	}
	mcp = read(scopeMCP)
	if !slices.Contains(mcp.values, "notes/read") {
		t.Fatal("unknown tool was discarded")
	}
	mcp.choose("notes", "notes")
	if !slices.Equal(mcp.values, []string{"notes"}) {
		t.Fatal("redundant tool when server selected")
	}
	save(mcp)
	if who := identity(); !who.MCPAllows("notes", "write") || who.MCPAllows("docs", "read") {
		t.Fatal("server restriction lost")
	}
	mcp = read(scopeMCP)
	mcp.changeMode("text")
	mcp.text = " \r\n "
	if _, err := mcp.save(t.Context()); err == nil || identity().MCPAllows("docs", "read") {
		t.Fatal("empty manual list restored full access")
	}
	mcp.text = " notes/find all,here \r\n\n"
	mcp.changeMode("list")
	if !slices.Equal(mcp.values, []string{"notes/find all,here"}) {
		t.Fatal("manual tool name split into multiple rules")
	}
	save(mcp)
	if who := identity(); !who.MCPAllows("notes", "find all,here") || who.MCPAllows("here", "read") {
		t.Fatal("manual MCP rule changed")
	}
	mcp = read(scopeMCP)
	mcp.changeMode("off")
	save(mcp)
	if !identity().MCPOff() {
		t.Fatal("MCP not disabled")
	}
	mcp = read(scopeMCP)
	mcp.changeMode("")
	save(mcp)
	if !identity().MCPAllows("docs", "read") {
		t.Fatal("MCP access not restored")
	}
	edit, stale := read(scopeModels), read(scopeAccounts)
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
	edit = read(scopeAccounts)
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
	edit = read(scopeAccounts)
	tt.Frame()
	if err := tt.Click("授权账号 relay/" + work + " 排除"); err != nil {
		t.Fatal(err)
	}
	save(edit)
	who = identity()
	if who.AllowsAccount("relay", work) || !who.AllowsAccount("relay", primary) {
		t.Fatal("exclude kept previous positive grant")
	}
	edit = read(scopeAccounts)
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
	edit = read(scopeAccounts)
	edit.choose("@"+g.ID, "")
	if _, err := edit.save(t.Context()); err == nil || identity().AllowsAccount("relay", work) {
		t.Fatal("empty selection removed all restrictions", err)
	}
	edit.changeMode("")
	save(edit)
	if !identity().AllowsAccount("relay", work) || identity().Allows("relay/other") {
		t.Fatal("default account scope did not preserve model rules")
	}
	edit = read(scopeModels)
	edit.changeMode("text")
	edit.text = "re:^model[0-9]{2,4}$\nrelay/other\nunknown/old"
	edit.changeMode("list")
	edit.query = "old"
	edit.filter()
	if len(edit.filtered) != 1 || edit.items[edit.filtered[0]].ID != "unknown/old" {
		t.Fatal("unlisted rule unavailable")
	}
	save(edit)
	if got := read(scopeModels).values; !slices.Equal(got, []string{"re:^model[0-9]{2,4}$", "relay/other", "unknown/old"}) {
		t.Fatal("round-trip changed regex or unlisted rules", got)
	}
	edit = read(scopeModels)
	edit.changeMode("off")
	save(edit)
	if !identity().ModelsOff() {
		t.Fatal("key still allowed models")
	}
	edit = read(scopeModels)
	edit.changeMode("")
	save(edit)
	if !identity().Allows("relay/other") || !identity().Allows("relay/demo") {
		t.Fatal("default scope did not restore access")
	}
}

func TestProviderKeyAccess(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	p := provider.Provider{ID: "relay", Name: "Relay", Chat: "http://127.0.0.1:1/v1", NoBalanceProbe: true, Models: []string{"demo"}, Key: "fixture-private"}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "next", Name: "Next", Chat: "http://127.0.0.1:2/v1", Models: []string{"other"}, Key: "fixture-next"}); err != nil {
		t.Fatal(err)
	}
	token, err := access.Update("add-key", access.Change{Name: "Demo"})
	if err != nil {
		t.Fatal(err)
	}
	h := &gatewayGuideHost{t: t}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	live, err := provider.Find(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	pick := func() *core.Sheet {
		d.ProviderKeyAccess(ProviderInfo{ID: p.ID, Host: live.Host(), Name: p.Name})
		text := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			ui.Column(c).Fill().Children(func() { h.sheet.Body(c) })
		}, 458, 600)
		if text.HasText(token) || text.HasText(p.Key) {
			t.Fatal("secret appeared in authorization picker")
		}
		if h.sheet.Dirty == nil || h.sheet.Dirty() {
			t.Fatal("initial key access should be clean")
		}
		if err := text.Click("授权 Demo"); err != nil {
			t.Fatal(err)
		}
		if !h.sheet.Dirty() {
			t.Fatal("authorization change could be lost on close")
		}
		h.sheet.SubmitLocal()
		if h.sheet.Apply == nil || !h.sheet.CommitsParent {
			t.Fatal("missing confirmation", h.sheet.Issue)
		}
		return h.sheet
	}
	stale := pick()
	if _, err := stale.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	if who, err := access.Check(token); err != nil || who.Allows("relay/demo") || !who.Allows("next/other") {
		t.Fatal("wrong authorization after removal", err)
	}
	if _, err := stale.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted stale key list", err)
	}
	if _, err := pick().Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	if who, err := access.Check(token); err != nil || !who.Allows("relay/demo") || !who.Allows("next/other") {
		t.Fatal("wrong authorization after restoring", err)
	}
}

func TestProviderKeyGroupBoundaries(t *testing.T) {
	read := modelFixture(t, "http://127.0.0.1:1", []string{"demo"}, nil)
	widgets.LoadDesign()
	p := read()
	// Older stores may still name the same group on the default key.
	keys := []access.Key{
		{ID: "one", Name: "One", Secret: "fixture-one-1111"},
		{ID: "two", Name: "Two", Secret: "fixture-two-2222", Off: true},
		{ID: "shared", Name: "Shared", Secret: "fixture-shared-3333"},
	}
	for i := range keys {
		keys[i].Group = "Team"
		keys[i].Models = []string{"other/*"}
	}
	if err := access.Restore(keys); err != nil {
		t.Fatal(err)
	}
	if err := settings.Edit(func(s *settings.Settings) error {
		s.LANKeyID = "shared"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h := &gatewayGuideHost{t: t}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	review := func() *core.Sheet {
		t.Helper()
		d.ProviderKeyAccess(p)
		clickModelControl(t, modelSheetTester(h.sheet), "授权 One")
		h.sheet.SubmitLocal()
		if h.sheet.Apply == nil {
			t.Fatal("expected a review sheet")
		}
		return h.sheet
	}
	for _, next := range []string{"fixture-next-4444", "fixture-same-4444"} {
		stale := review()
		if _, err := access.Update("rotate-key", access.Change{Key: "one", Secret: next}); err != nil {
			t.Fatal(err)
		}
		if _, err := stale.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
			t.Fatalf("a review for the old credential could grant the rotated key access: %v", err)
		}
	}
	s := review()
	if modelSheetTester(s).HasText("Shared") {
		t.Error("default key included in the personal group's grant")
	}
	if _, err := s.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, k := range keys {
		row := gatewayKeyRow(t, k.ID)
		allowed := access.ModelAllowed(row.Models, p.ID+"/demo")
		if allowed != (k.ID != "shared") || row.Off != k.Off || !access.ModelAllowed(row.Models, "other/test") {
			t.Errorf("unexpected permission or switch for %s", k.ID)
		}
	}
}

func TestKeyScopeRemoteAndPatternRules(t *testing.T) {
	e := newKeyScope(Caller{Key: access.Key{Accounts: []string{"remote/codex/!abc", "!@one", "relay/xyz"}}}, scopeAccounts, nil)
	if excludeAccount(e.items[0].ID) != "remote/codex/!abc" || e.items[1].ID != "@one" || !strings.Contains(accountScopeSummary(e.values), "排除 2") {
		t.Fatal("lost remote or group exclusion")
	}
	e.choose("relay/xyz", "")
	e.changeMode("text")
	if e.text != "remote/codex/!abc\n!@one" {
		t.Fatal("editing one entry discarded another")
	}
	if v := scopeLines("one/a,two/b\r\nre:^x{1,8}$", scopeModels); !slices.Equal(v, []string{"one/a", "two/b", "re:^x{1,8}$"}) {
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
