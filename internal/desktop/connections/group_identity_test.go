package connections

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/agentenv"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func groupIdentityFixture(t *testing.T) *Manager {
	t.Helper()
	groupRedactionFixture(t)
	root := os.Getenv("USERPROFILE")
	for _, key := range agentenv.Vars {
		t.Setenv(key, "")
	}
	t.Setenv("PATH", root)
	t.Setenv("CODEX_HOME", filepath.Join(root, ".codex"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(root, ".claude"))
	t.Setenv("MAGPIE_NO_STATS", "1")
	agent.Rescan()
	t.Cleanup(agent.Rescan)
	widgets.LoadDesign()
	return &Manager{
		Runtime: &core.Runtime{Ctx: t.Context(), Sub: "路由组", ContentWidth: 536},
		Host:    &providerEditorHost{t: t},
	}
}

func groupIdentityOpen(t *testing.T, d *Manager, id, action string) (*core.Sheet, *ui.Tester) {
	t.Helper()
	cat, err := ReadProviders(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	d.Providers.Data = cat
	d.GroupMenu = core.Collection{Selected: id}
	h := d.Host.(*providerEditorHost)
	h.sheet = nil
	page := groupIdentityPage(d, 560, 420)
	if err := page.Click("路由组更多操作"); err != nil {
		t.Fatal(err)
	}
	if err := page.Click(action); err != nil || h.sheet == nil || h.sheet.Title != action {
		t.Fatal("group menu action did not open", action, err)
	}
	form := groupEditorTester(h.sheet, 560, 420)
	if strings.Contains(strings.Join(form.Texts(), ""), "synthetic-") {
		t.Fatal("private data in group sheet")
	}
	return h.sheet, form
}

func applyGroupIdentity(t *testing.T, d *Manager, sheet *core.Sheet, want string) {
	t.Helper()
	id, err := sheet.Apply(t.Context())
	if err != nil || id != want {
		t.Fatalf("saving %s got %q, want %q, error %v", sheet.Title, id, want, err)
	}
	sheet.Success(id)
	if d.GroupMenu.Selected != want || d.GroupMenu.Search != "" || d.Notice == "" {
		t.Fatal("did not select the saved group and report the result")
	}
	if _, err := sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted a repeated submission", err)
	}
}

func TestGroupIdentityCopyAndRename(t *testing.T) {
	d := groupIdentityFixture(t)
	g := provider.Group{
		ID: "pool", Name: "Pool", ListedAs: "Preferred", Note: "synthetic-private-note",
		Members: []string{"first/first-model", "second/second-model"},
		Redact:  provider.RedactOn, Routing: provider.Ordered,
		Rules: []provider.Rule{{Use: "second/second-model", Tokens: 100}},
	}
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	if err := provider.PinGroup(g.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := provider.SwitchGroup(g.ID, false); err != nil {
		t.Fatal(err)
	}
	parent := provider.Group{
		ID: "parent", ListedAs: "Other-Name", Members: []string{"first/shared", "group/pool"},
		Rules: []provider.Rule{{Use: "group/pool", Tokens: 10}},
	}
	if err := provider.SaveGroup(parent); err != nil {
		t.Fatal(err)
	}
	original := storedRouteGroup(t, g.ID)
	competing, _ := groupIdentityOpen(t, d, g.ID, "复制路由组")
	sheet, form := groupIdentityOpen(t, d, g.ID, "复制路由组")
	changeModelField(t, form, "输入副本名称", " ")
	if _, err := sheet.Apply(t.Context()); err == nil {
		t.Fatal("empty copy name accepted")
	}
	changeModelField(t, form, "输入副本名称", "Pool")
	d.GroupMenu.Search = "old filter"
	applyGroupIdentity(t, d, sheet, "pool-2")
	if _, err := competing.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("copy ignored a changed group list", err)
	}
	copy := storedRouteGroup(t, "pool-2")
	if copy.Auto || copy.Disabled || copy.Pinned || copy.ListedAs != "" || copy.Name != "Pool 2" ||
		copy.Note != original.Note || copy.Redact != original.Redact || !reflect.DeepEqual(copy.Rules, original.Rules) ||
		!slices.Equal(copy.Members, original.Members) || !reflect.DeepEqual(original, storedRouteGroup(t, g.ID)) {
		t.Fatal("copy did not preserve group settings and independent state")
	}
	order, err := provider.StoredGroupOrder()
	i := slices.Index(order, g.ID)
	if err != nil || i < 0 || i+1 >= len(order) || order[i+1] != copy.ID {
		t.Fatal("copy not placed next to its source", err)
	}
	s := settings.Load()
	s.PickedModels = map[string][]string{"fixture": {"group/pool"}}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	sheet, form = groupIdentityOpen(t, d, g.ID, "修改路由组 ID")
	for _, invalid := range []string{"pool", "bad/id", "a..b", "pool-2", "OTHER-NAME", "auto-shared"} {
		changeModelField(t, form, "输入新路由组 ID", invalid)
		if _, err := sheet.Apply(t.Context()); err == nil {
			t.Fatal("invalid ID accepted", invalid)
		}
	}
	changeModelField(t, form, "输入新路由组 ID", "Pool.v2")
	applyGroupIdentity(t, d, sheet, "pool.v2")
	renamed, parent := storedRouteGroup(t, "pool.v2"), storedRouteGroup(t, parent.ID)
	if !renamed.Pinned || !renamed.Disabled || renamed.ListedAs != g.ListedAs || !slices.Contains(renamed.Former, g.ID) ||
		!slices.Contains(parent.Members, "group/pool.v2") || parent.Rules[0].Use != "group/pool.v2" ||
		!slices.Equal(settings.Load().PickedModels["fixture"], []string{"group/Preferred"}) {
		t.Fatal("rename lost group state, aliases, nested references or model choices")
	}
}

func TestGroupIdentityAutoAndPartialCopy(t *testing.T) {
	d := groupIdentityFixture(t)
	id := provider.AutoGroupOf("first", "shared")
	history, empty := groupIdentityOpen(t, d, id, "版本历史")
	if history.Apply != nil || !strings.Contains(strings.Join(empty.Texts(), ""), "暂无历史版本") {
		t.Fatal("expected empty history for a discovered group")
	}
	// Simulate the groups plugin being off in this process. A found group
	// can still be copied, but SetGroupOrder cannot see the saved copy.
	release := provider.GateGroups(nil)
	t.Cleanup(release)
	sheet, form := groupIdentityOpen(t, d, id, "复制路由组")
	changeModelField(t, form, "输入副本名称", "Found copy")
	applyGroupIdentity(t, d, sheet, "found-copy")
	if !strings.Contains(d.Notice, "排序") {
		t.Fatal("unreported partial save", d.Notice)
	}
	// The copy is on disk but still absent from the resolved catalog.
	sheet, form = groupIdentityOpen(t, d, id, "复制路由组")
	changeModelField(t, form, "输入副本名称", "found-copy")
	if _, err := sheet.Apply(t.Context()); err == nil {
		t.Fatal("attempted copy over a group missing from the gated catalog")
	}
	release()
	groups, err := provider.StoredGroups()
	if err != nil || len(groups) != 1 || groups[0].Name != "Found copy" || groups[0].Auto || len(groups[0].Members) != 2 {
		t.Fatal("expected exactly one independent copy of discovered members", err)
	}
	sheet, form = groupIdentityOpen(t, d, id, "修改路由组 ID")
	if !strings.Contains(strings.Join(form.Texts(), ""), "自定义组") {
		t.Fatal("missing auto conversion notice")
	}
	changeModelField(t, form, "输入新路由组 ID", "shared.v1")
	applyGroupIdentity(t, d, sheet, "shared.v1")
	if g := storedRouteGroup(t, "shared.v1"); g.Auto || !slices.Contains(provider.RemovedGroups(), id) || !slices.Contains(g.Former, id) {
		t.Fatal("renamed auto group did not replace the discovered group")
	}
	sheet, form = groupIdentityOpen(t, d, "shared.v1", "修改路由组 ID")
	changeModelField(t, form, "输入新路由组 ID", id)
	if _, err := sheet.Apply(t.Context()); err == nil {
		t.Fatal("renamed onto a hidden group")
	}
}

func TestGroupIdentityStaleAndUnreadable(t *testing.T) {
	d := groupIdentityFixture(t)
	g := provider.Group{ID: "pool", Name: "Pool", Members: []string{"first/first-model"}}
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	cp, _ := groupIdentityOpen(t, d, g.ID, "复制路由组")
	move, form := groupIdentityOpen(t, d, g.ID, "修改路由组 ID")
	changeModelField(t, form, "输入新路由组 ID", "replacement")
	g.Note = "synthetic-later-change"
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	for _, sheet := range []*core.Sheet{cp, move} {
		if _, err := sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
			t.Fatal("stale group was accepted", err)
		}
	}
	move, form = groupIdentityOpen(t, d, g.ID, "修改路由组 ID")
	changeModelField(t, form, "输入新路由组 ID", "replacement")
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := move.Apply(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatal("ignored cancellation", err)
	}
	if err := os.WriteFile(settings.Path(), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := move.Apply(t.Context()); err == nil || strings.Contains(err.Error(), settings.Path()) {
		t.Fatal("unreadable settings accepted or raw error exposed")
	}
	groups, err := provider.StoredGroups()
	if err != nil || len(groups) != 1 || groups[0].ID != g.ID || groups[0].Note != g.Note {
		t.Fatal("saved after rejected operation", err)
	}
}

func TestGroupIdentityPartialRenameAndRestore(t *testing.T) {
	d := groupIdentityFixture(t)
	g := provider.Group{ID: "pool", Name: "Pool", Members: []string{"first/first-model"}}
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	g.ListedAs = "Preferred"
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	// Valid JSON with a value Magpie only validates on settings.Save.
	// The group has been written when updating the model selection fails.
	failPicks := func(ref string) {
		t.Helper()
		cfg := settings.Load()
		cfg.Accent = "synthetic-private-value"
		cfg.PickedModels = map[string][]string{"fixture": {ref}}
		data, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(settings.Path(), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	failPicks("group/pool")
	move, form := groupIdentityOpen(t, d, g.ID, "修改路由组 ID")
	changeModelField(t, form, "输入新路由组 ID", "new-pool")
	applyGroupIdentity(t, d, move, "new-pool")
	if !strings.Contains(d.Notice, "失败") || strings.Contains(d.Notice, "synthetic-") {
		t.Fatal("missing or unsafe partial rename notice")
	}
	failPicks("group/Preferred")
	_, form = groupIdentityOpen(t, d, "new-pool", "版本历史")
	if err := form.Click("还原 v1"); err != nil {
		t.Fatal(err)
	}
	applyGroupIdentity(t, d, d.Host.(*providerEditorHost).sheet, "new-pool")
	if storedRouteGroup(t, "new-pool").ListedAs != "" || !strings.Contains(d.Notice, "检查") || strings.Contains(d.Notice, "synthetic-") {
		t.Fatal("missing or unsafe partial restore notice")
	}
}

func TestGroupIdentityHistoryRestore(t *testing.T) {
	d := groupIdentityFixture(t)
	g := provider.Group{ID: "pool", Name: "Pool", Members: []string{"first/first-model"}, Redact: provider.RedactOn, Note: "synthetic-hidden-v1"}
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	g.Members = append(g.Members, "second/second-model")
	g.Redact, g.Note = provider.RedactOff, "synthetic-hidden-v2"
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	if err := provider.RenameGroup("pool", "new-pool"); err != nil {
		t.Fatal(err)
	}
	if err := provider.SwitchGroup("new-pool", false); err != nil {
		t.Fatal(err)
	}
	restore := func() *core.Sheet {
		t.Helper()
		list, form := groupIdentityOpen(t, d, "new-pool", "版本历史")
		if list.Apply != nil || form.HasText("还原 v3") || !form.HasText("还原 v2") {
			t.Fatal("wrong available versions")
		}
		if err := form.Click("还原 v1"); err != nil {
			t.Fatal(err)
		}
		sheet := d.Host.(*providerEditorHost).sheet
		if sheet == list || sheet.Submit != "还原 v1" {
			t.Fatal("missing confirmation")
		}
		preview := strings.Join(groupEditorTester(sheet, 560, 420).Texts(), "")
		if strings.Contains(preview, "synthetic-") || !strings.Contains(preview, "强制脱敏") || !strings.Contains(preview, "跳过脱敏") {
			t.Fatal("unsafe or incomplete version preview")
		}
		return sheet
	}
	stale := restore()
	path := filepath.Join(filepath.Dir(provider.Path()), "group-history.json")
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	replaced := strings.Replace(string(original), "synthetic-hidden-v1", "synthetic-replaced", 1)
	if err := os.WriteFile(path, []byte(replaced), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := stale.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted replacement version", err)
	}
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	applyGroupIdentity(t, d, restore(), "new-pool")
	saved := storedRouteGroup(t, "new-pool")
	versions, err := provider.GroupHistory("new-pool")
	if err != nil || len(versions) != 4 || versions[3].Kind != "restored" || versions[3].From != 1 ||
		!saved.Disabled || saved.Redact != provider.RedactOn || len(saved.Members) != 1 || saved.Note != "synthetic-hidden-v1" || !slices.Contains(saved.Former, "pool") {
		t.Fatal("restore lost ID, history, switch state or version settings", err)
	}
}

func TestGroupIdentityRestoreFound(t *testing.T) {
	d := groupIdentityFixture(t)
	id := provider.AutoGroupOf("first", "shared")
	custom := provider.Group{ID: id, Name: "Custom", Members: []string{"first/shared"}, Redact: provider.RedactOn}
	if err := provider.SaveGroup(custom); err != nil {
		t.Fatal(err)
	}
	if err := provider.RefindGroup(id); err != nil {
		t.Fatal(err)
	}
	restore := func(label string) {
		t.Helper()
		_, list := groupIdentityOpen(t, d, id, "版本历史")
		if err := list.Click(label); err != nil {
			t.Fatal(err)
		}
		sheet := d.Host.(*providerEditorHost).sheet
		applyGroupIdentity(t, d, sheet, id)
	}
	restore("还原 v1")
	if saved := storedRouteGroup(t, id); saved.Name != custom.Name || saved.Redact != custom.Redact {
		t.Fatal("custom version did not replace automatic discovery")
	}
	restore("还原 v2")
	if g := groupByID(provider.Groups(), id); !g.Auto || len(g.Members) != 2 {
		t.Fatal("found version did not resume automatic discovery")
	}
}
