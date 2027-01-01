package connections

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func setupRoster(t *testing.T) (*Manager, *providerEditorHost) {
	t.Helper()
	groupRedactionFixture(t)
	widgets.LoadDesign()
	t.Cleanup(func() { widgets.Theme(false) })
	host := &providerEditorHost{t: t}
	d := &Manager{Runtime: &core.Runtime{Ctx: t.Context()}, Host: host}
	for _, id := range []string{"alpha", "beta"} {
		if err := provider.SaveGroup(provider.Group{ID: id, Name: id, Members: []string{"first/first-model"}}); err != nil {
			t.Fatal(err)
		}
	}
	d.OpenGroupManager()
	return d, host
}

func mustRoster(t *testing.T) *groupRoster {
	t.Helper()
	v, err := readGroupRoster(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func groupSheetFrame(t *testing.T, s *core.Sheet, width int, name string) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).FillWidth().FillHeight().PaddingX(21).Background(widgets.Paper).Font(widgets.Tokens.Font.En).Children(func() {
			widgets.Row(c, 56).Children(func() { widgets.Label(c, s.Title, 22, widgets.Ink).FontWeight(700) })
			widgets.Rule(c)
			widgets.ScrollPage(c, "form", func() { ui.Box(c).Height(14); s.Body(c) })
			widgets.Rule(c)
			widgets.Row(c, 62).Gap(10).Justify(ui.End).Children(func() {
				if issue := s.Problem(); issue != "" {
					widgets.Flex(widgets.Label(c, issue, 12, widgets.Body))
				}
				widgets.Button(c, "返回", false, func() {})
				if s.Apply != nil || s.SubmitLocal != nil {
					widgets.Button(c, widgets.Fallback(s.Submit, "保存"), true, func() {}).Disabled(s.Problem() != "")
				}
			})
		})
	}, width, 690)
	tt.Frame()
	if name != "" {
		saveRoutePreview(t, name, tt)
	}
	return tt
}

func TestGroupManagerOrderAndReset(t *testing.T) {
	d, h := setupRoster(t)
	tt := groupSheetFrame(t, h.sheet, 490, "group-manager")
	editorClick(t, tt, "调整组顺序")
	tt = groupSheetFrame(t, h.sheet, 390, "group-order")
	before := mustRoster(t).rows()
	if len(before) < 3 {
		t.Fatalf("missing groups: %+v", before)
	}
	editorClick(t, tt, "下移路由组 "+before[0].id)
	if !h.sheet.Dirty() || !slices.Equal(before, mustRoster(t).rows()) {
		t.Fatal("move should be local")
	}
	editorClick(t, tt, "撤销调整")
	if h.sheet.Dirty() {
		t.Fatal("undo retained draft")
	}
	editorClick(t, tt, "上移路由组 "+before[1].id)
	if _, err := h.sheet.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	after := mustRoster(t)
	if after.rows()[0] != before[1] || len(after.order) < len(before) {
		t.Fatalf("order missing: %v", after.order)
	}
	d.OpenGroupManager()
	editorClick(t, groupSheetFrame(t, h.sheet, 360, "group-manager-narrow"), "调整组顺序")
	editorClick(t, groupSheetFrame(t, h.sheet, 410, ""), "恢复默认顺序")
	if _, err := h.sheet.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	if v := mustRoster(t); len(v.order) != 0 || !slices.Equal(before, v.rows()) {
		t.Fatal("default order not restored")
	}
}

func TestGroupManagerSelectionAndRestore(t *testing.T) {
	d, h := setupRoster(t)
	v := mustRoster(t)
	editorClick(t, groupSheetFrame(t, h.sheet, 492, ""), "批量移除")
	remove := h.sheet
	tt := groupSheetFrame(t, remove, 380, "group-remove")
	if remove.Problem() == "" {
		t.Fatal("allowed empty batch")
	}
	editorClick(t, tt, "选择路由组 alpha")
	if remove.Problem() != "" {
		t.Fatal(remove.Problem())
	}
	changeCredentialField(t, tt, "筛选要移除的组", "beta")
	if remove.Problem() == "" {
		t.Fatal("filter left hidden selections")
	}
	editorClick(t, tt, "全选")
	editorClick(t, tt, "清除路由组筛选")
	if remove.Problem() == "" {
		t.Fatal("clearing query left selection")
	}
	editorClick(t, tt, "自动发现")
	editorClick(t, tt, "全选")
	remove.SubmitLocal()
	confirm := h.sheet
	groupSheetFrame(t, confirm, 456, "group-remove-preview")
	if confirm.Problem() != "" || !confirm.CommitsParent || !confirm.Back {
		t.Fatal("cannot commit preview", confirm.Problem())
	}
	if err := v.verify(t.Context()); err != nil {
		t.Fatal("preview wrote to disk", err)
	}
	if _, err := confirm.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	after := mustRoster(t)
	id := provider.AutoGroupID("shared")
	if after.auto || !groupByID(after.stored, id).Hidden || groupByID(after.live, "alpha").ID == "" {
		t.Fatalf("bad removal: %+v", after.rows())
	}
	d.OpenGroupManager()
	editorClick(t, groupSheetFrame(t, h.sheet, 440, ""), "已移除的自动组")
	editorClick(t, groupSheetFrame(t, h.sheet, 440, ""), id)
	if _, err := h.sheet.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	after = mustRoster(t)
	if groupByID(after.stored, id).Hidden || after.auto {
		t.Fatal("restore must not enable global auto discovery")
	}
	d.reviewGroupChange(after, groupChange{op: discoveryChange, on: true})
	if _, err := h.sheet.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !groupByID(mustRoster(t).live, id).Auto {
		t.Fatal("automatic group not restored")
	}
}

func TestGroupManagerDependenciesAndConflicts(t *testing.T) {
	d, h := setupRoster(t)
	if err := provider.SaveGroup(provider.Group{ID: "outer", Name: "主路由", Members: []string{"group/alpha", "second/shared"}}); err != nil {
		t.Fatal(err)
	}
	v := mustRoster(t)
	d.reviewOneGroup(groupByID(v.live, "alpha"), groupByID(v.stored, "alpha"))
	groupSheetFrame(t, h.sheet, 430, "group-blocked")
	if h.sheet.Problem() == "" {
		t.Fatal("nested member not protected")
	}
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("removed while nested")
	}
	change := groupChange{op: removeGroups, ids: []string{"alpha", "outer"}}
	d.reviewGroupChange(v, change)
	if h.sheet.Problem() != "" {
		t.Fatal(h.sheet.Problem())
	}
	cfg := settings.Load()
	cfg.Vision = "group/alpha"
	if err := settings.Save(cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("missed stale job references", err)
	}
	d.reviewGroupChange(v, change)
	if h.sheet.Problem() == "" {
		t.Fatal("missing vision dependency")
	}
	cfg.Vision = ""
	if err := settings.Save(cfg); err != nil {
		t.Fatal(err)
	}
	if err := access.Restore([]access.Key{{ID: "one", Name: "fixture", Secret: "synthetic-secret-0000", Models: []string{"group/alpha"}}}); err != nil {
		t.Fatal(err)
	}
	p, err := readGroupImpact(t.Context(), v, change)
	if err != nil || p.keys != 1 || strings.Contains(fmt.Sprint(p), "synthetic") {
		t.Fatalf("key preview %+v, %v", p, err)
	}
	if _, err := change.apply(t.Context(), v, p); err != nil {
		t.Fatal(err)
	}
	after := mustRoster(t)
	if groupByID(after.live, "alpha").ID != "" || groupByID(after.live, "outer").ID != "" {
		t.Fatal("nested batch not removed")
	}
	if _, err := change.apply(t.Context(), v, p); !errors.Is(err, core.ErrChanged) {
		t.Fatal("reused stale snapshot", err)
	}
}

func TestGroupManagerFallbackReferences(t *testing.T) {
	d, h := setupRoster(t)
	p, err := provider.Find("first")
	if err != nil {
		t.Fatal(err)
	}
	p.Models = append(p.Models, "alpha", "group/alpha")
	p.Fallback = []string{"second/shared", "group/beta"}
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	g := storedRouteGroup(t, "alpha")
	g.ListedAs = "public-alpha"
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	cfg := settings.Load()
	cfg.Fallback = []string{"first/alpha", "first/group/alpha"}
	if err := settings.Save(cfg); err != nil {
		t.Fatal(err)
	}
	v := mustRoster(t)
	change := groupChange{op: removeGroups, ids: []string{"alpha"}}
	d.reviewGroupChange(v, change)
	if issue := h.sheet.Problem(); issue != "" {
		t.Fatal("a provider's own model was treated as a group", issue)
	}
	cfg.Fallback = append(cfg.Fallback, "group/alpha", "group/public-alpha")
	if err := settings.Save(cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("missing reference added after preview", err)
	}
	change.ids = append(change.ids, "beta")
	d.reviewGroupChange(v, change)
	tt := groupSheetFrame(t, h.sheet, 410, "group-fallback-blocked")
	for _, want := range []string{"仍有 2 处引用", "全局备用模型", "first · 备用模型"} {
		if !tt.HasText(want) {
			t.Fatal("missing or duplicated fallback reference", want, tt.Texts())
		}
	}
	if _, err := h.sheet.Apply(t.Context()); err == nil || h.sheet.Problem() == "" {
		t.Fatal("accepted a batch with a live fallback dependency")
	}
	if err := v.verify(t.Context()); err != nil {
		t.Fatal("blocked removal changed the catalog", err)
	}
}

func TestGroupManagerAutoFallback(t *testing.T) {
	_, _ = setupRoster(t)
	cfg := settings.Load()
	cfg.Fallback = []string{"auto/shared", "group/auto-shared"}
	if err := settings.Save(cfg); err != nil {
		t.Fatal(err)
	}
	v := mustRoster(t)
	for _, change := range []groupChange{
		{op: discoveryChange, on: false},
		{op: sourceChange, ids: []string{"first"}},
		{op: removeGroups, ids: []string{provider.AutoGroupID("shared")}},
	} {
		impact, err := readGroupImpact(t.Context(), v, change)
		if err != nil || len(impact.blocked) != 1 || impact.blocked[0].title != "全局备用模型" {
			t.Fatalf("unprotected or duplicated automatic fallback for %+v: %+v, %v", change, impact.blocked, err)
		}
	}
}

func TestGroupManagerDiscoveryAndDefaults(t *testing.T) {
	d, h := setupRoster(t)
	v := mustRoster(t)
	editorClick(t, groupSheetFrame(t, h.sheet, 470, ""), "排除供应商")
	edit := h.sheet
	tt := groupSheetFrame(t, edit, 380, "group-skip")
	editorClick(t, tt, "排除 first")
	if !edit.Dirty() || edit.Problem() != "" {
		t.Fatal("missing skip draft")
	}
	edit.SubmitLocal()
	if _, err := h.sheet.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(provider.AutoGroupSkip(), []string{"first"}) || groupByID(mustRoster(t).live, "auto-shared").ID != "" {
		t.Fatal("auto group still active")
	}
	if !errors.Is(v.verify(t.Context()), core.ErrChanged) {
		t.Fatal("stale roster accepted")
	}
	d.reviewGroupChange(mustRoster(t), groupChange{op: singleSourceChange, on: true})
	if _, err := h.sheet.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !groupByID(mustRoster(t).live, "auto-shared").Auto {
		t.Fatal("single source group not shown")
	}
	d.OpenGroupManager()
	editorClick(t, groupSheetFrame(t, h.sheet, 490, ""), "等待与限流")
	tt = groupSheetFrame(t, h.sheet, 420, "group-defaults")
	changeCredentialField(t, tt, "首个词元超时（秒）", "-1")
	if h.sheet.Problem() == "" {
		t.Fatal("negative timeout accepted")
	}
	changeCredentialField(t, tt, "首个词元超时（秒）", "31")
	editorClick(t, tt, "自定义")
	changeCredentialField(t, tt, "默认等待秒数", "999999")
	if h.sheet.Problem() == "" {
		t.Fatal("excessive patience accepted")
	}
	changeCredentialField(t, tt, "默认等待秒数", "4")
	if _, err := h.sheet.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	cfg := settings.Load()
	if cfg.GroupFirstToken != 31 || cfg.GroupPatience != 4 {
		t.Fatal("missing default values")
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("missing settings conflict", err)
	}
}

func TestGroupMemberEffortsStaged(t *testing.T) {
	d, h := setupRoster(t)
	const model, child = "first/shared", "group/alpha"
	g := provider.Group{ID: "complex", Name: "推理测试", Members: []string{model, child, "second/shared:high"}}
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	cat, err := ReadProviders(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	parent := d.groupSheet(cat, g.ID, false)
	tt := groupEditorTester(parent, 560, 1010)
	editorClick(t, tt, "成员推理强度")
	childSheet := h.sheet
	panel := groupSheetFrame(t, childSheet, 373, "")
	editorClick(t, panel, "映射 high")
	editorClick(t, panel, "选择映射 high xhigh")
	if !childSheet.Dirty() || parent.Dirty() {
		t.Fatal("child modified the underlying draft")
	}
	saveRoutePreview(t, "group-effort", panel)
	editorClick(t, panel, "重置此成员")
	if childSheet.Dirty() {
		t.Fatal("reset did not discard mapping")
	}
	editorClick(t, panel, "映射 high")
	editorClick(t, panel, "选择映射 high xhigh")
	editorClick(t, panel, "推理成员")
	editorClick(t, panel, "选择推理成员 2")
	editorClick(t, panel, "子组推理强度")
	editorClick(t, panel, "选择子组推理强度 medium")
	editorClick(t, panel, "推理成员")
	editorClick(t, panel, "选择推理成员 3")
	if !panel.HasText("成员已指定推理强度") {
		t.Fatal("fixed member was editable")
	}
	childSheet.SubmitLocal()
	if h.sheet != parent || !parent.Dirty() || len(storedRouteGroup(t, g.ID).EffortMaps) != 0 {
		t.Fatal("expected local, unapplied changes")
	}
	if _, err := parent.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := storedRouteGroup(t, g.ID)
	if got.GroupEffort(child) != "medium" || got.MemberEffortMap(model)["high"] != "xhigh" {
		t.Fatal("missing overrides", got.EffortMaps, got.GroupEfforts)
	}
}

func TestGroupManagerMoveFeedback(t *testing.T) {
	_, _ = setupRoster(t)
	s := groupMoveSheet("已移除 2 个路由组", []agent.Move{{Agent: "Codex", Field: "model", Error: "private-key-in-error"}, {Agent: "Claude Code", Field: "haiku", To: "first/shared"}})
	tt := groupSheetFrame(t, s, 390, "group-moves")
	if strings.Contains(fmt.Sprint(tt.AccessAll()), "private-key-in-error") {
		t.Fatal("raw backend details in result")
	}
}
