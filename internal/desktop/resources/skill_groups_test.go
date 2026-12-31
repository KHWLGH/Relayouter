package resources

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agentenv"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func skillGroupFixture(t *testing.T) *library.Library {
	t.Helper()
	for _, key := range agentenv.Vars {
		t.Setenv(key, "")
	}
	isolateResources(t)
	widgets.LoadDesign()
	catalog := &library.Library{
		Skills: []*library.Skill{
			{Name: "alpha", Agents: []string{"offline", "test-a"}},
			{Name: "beta", Agents: []string{"test-b"}, OffHere: true},
			{Name: "gamma", Agents: []string{"test-a"}},
			{Name: "delta"},
		},
		SkillGroups: []*library.SkillGroup{
			{Name: "Docs", Skills: []string{"alpha", "beta"}},
			{Name: "Other", Skills: []string{"gamma"}},
		},
	}
	for _, s := range catalog.Skills {
		if err := edit.WritePrivate(filepath.Join(library.SkillPath(s.Name), "SKILL.md"), []byte("# "+s.Name+"\n")); err != nil {
			t.Fatal(err)
		}
	}
	writeCatalog(t, catalog)
	return catalog
}

func groupTestCatalog(t *testing.T) *ResourceLibrary {
	t.Helper()
	lib := readCatalog(t)
	lib.Targets["技能"] = []widgets.Item{{ID: "test-a", Name: "A"}, {ID: "test-b", Name: "B"}}
	return lib
}

func groupTestView(sheet *core.Sheet) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { sheet.Body(c) })
	}, 458, 740)
}

func groupTestClick(t *testing.T, v *ui.Tester, label string) {
	t.Helper()
	if err := v.Click(label); err != nil {
		t.Fatal(label, err, v.Texts())
	}
	v.Frame()
}

func TestSkillGroupsEntryAndStalePreview(t *testing.T) {
	catalog := skillGroupFixture(t)
	lib := groupTestCatalog(t)
	h := &resourceDialog{t: t}
	d := &Library{Runtime: &core.Runtime{ContentWidth: 536, Section: "Library"}, Host: h}
	d.Shelf.Data = lib
	d.OpenResourceKind("技能")
	d.ResourceQuery = "Other"
	page := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().PaddingX(12).PaddingTop(117).Children(func() { d.LibraryView(c, lib) })
	}, 560, 420)
	groupTestClick(t, page, "技能选项")
	groupTestClick(t, page, "技能分组")
	if h.sheet == nil || h.sheet.Title != "技能分组" {
		t.Fatal("missing skill group panel")
	}
	list := groupTestView(h.sheet)
	if !list.HasText("Docs") || !list.HasText("Other") {
		t.Fatal("page filter hid a group from the manager")
	}
	for _, action := range []string{groupWithdraw, groupAssign} {
		var count int
		for _, label := range list.Texts() {
			if label == action {
				count++
			}
		}
		if count != len(catalog.SkillGroups) {
			t.Fatal("expected only group operations", action, list.Texts())
		}
	}
	d.editSkillGroup(lib, "", groupWithdraw)
	editor := groupTestView(h.sheet)
	groupTestClick(t, editor, "选择技能 alpha")
	groupTestClick(t, editor, "选择 offline")
	previewSkills(t, h)
	if _, err := lib.current(); err != nil {
		t.Fatal("preview wrote the catalog", err)
	}
	catalog.Skills[0].Agents = []string{"test-b"}
	writeCatalog(t, catalog)
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("preview overwrote new assignments", err)
	}
	if d.ResourceQuery != "Other" {
		t.Fatal("group management changed page scope")
	}
}

func TestSkillGroupsPanel(t *testing.T) {
	skillGroupFixture(t)
	h := &resourceDialog{t: t}
	d := &Library{Runtime: &core.Runtime{}, Host: h}
	open := func(action string) *ui.Tester {
		t.Helper()
		d.skillGroups(groupTestCatalog(t))
		view := groupTestView(h.sheet)
		if !view.HasText("Docs") {
			t.Fatal("missing group list")
		}
		groupTestClick(t, view, action)
		return groupTestView(h.sheet)
	}
	preview := func(want string) {
		t.Helper()
		if !h.sheet.Transient {
			t.Fatal("preview should not refresh the catalog")
		}
		previewSkills(t, h)
		v := groupTestView(h.sheet)
		if !strings.Contains(strings.Join(v.Texts(), " "), want) || h.sheet.Transient {
			t.Fatal("missing preview or refresh", v.Texts())
		}
	}
	v := open("新建分组")
	groupTestClick(t, v, "输入分组名称")
	v.Type("  Tools  ")
	groupTestClick(t, v, "选择技能 gamma")
	groupTestClick(t, v, "筛选技能")
	v.Type("delta")
	groupTestClick(t, v, "全选匹配")
	preview("原分组将自动解散")
	if got := readCatalog(t).Categories["技能"]; got[2].group != "Other" || got[3].group != "" {
		t.Fatal("preview wrote group membership")
	}
	h.back(t)
	if !groupTestView(h.sheet).HasText("已选 2") {
		t.Fatal("lost selected skills across filter and preview")
	}
	preview("从「Other」移入")
	h.submit("确认新建分组")
	if h.sheet == nil || h.sheet.Title != "技能分组" || !groupTestView(h.sheet).HasText("Tools") {
		t.Fatal("group list was not refreshed after saving")
	}
	v = open("重命名 Tools")
	groupTestClick(t, v, "输入分组名称")
	v.Key(ui.Cmd, ui.KeyA)
	v.Type("Renamed")
	preview("重命名为「Renamed」")
	h.submit("确认重命名")
	v = open("添加成员 Renamed")
	groupTestClick(t, v, "选择技能 beta")
	preview("从「Docs」移入")
	h.submit("确认添加成员")
	v = open("移出成员 Renamed")
	groupTestClick(t, v, "选择技能 delta")
	preview("移出 1 个技能")
	h.submit("确认移出成员")
	saved, err := storedLibrary()
	if err != nil || len(saved.SkillGroups) != 2 || !slices.Equal(saved.SkillGroups[0].Skills, []string{"alpha"}) || !slices.Equal(saved.SkillGroups[1].Skills, []string{"gamma", "beta"}) {
		t.Fatal("incorrect additive or subtractive group edit", err)
	}
	open("解散分组 Renamed")
	preview("保留全部技能文件和分配")
	h.submit("确认解散分组")
	saved, err = storedLibrary()
	if err != nil || len(saved.Skills) != 4 || len(saved.SkillGroups) != 1 || saved.SkillGroups[0].Name != "Docs" {
		t.Fatal("dissolve affected skills or another group", err)
	}
	for _, s := range saved.Skills {
		data, err := os.ReadFile(filepath.Join(library.SkillPath(s.Name), "SKILL.md"))
		if err != nil || string(data) != "# "+s.Name+"\n" {
			t.Fatal("skill file changed", s.Name, err)
		}
		if s.Name == "beta" && (!s.OffHere || !slices.Equal(s.Agents, []string{"test-b"})) {
			t.Fatal("group change replaced agent settings")
		}
	}
}

func TestSkillGroupsBatchAssignments(t *testing.T) {
	skillGroupFixture(t)
	h := &resourceDialog{t: t}
	d := &Library{Runtime: &core.Runtime{}, Host: h}
	d.skillGroups(groupTestCatalog(t))
	groupTestClick(t, groupTestView(h.sheet), "批量分配 Docs")
	view := groupTestView(h.sheet)
	if !view.HasText("已选 2") || view.HasText("gamma") || view.HasText("offline") {
		t.Fatal("incorrect group scope or target list", view.Texts())
	}
	groupTestClick(t, view, "选择 test-a")
	groupTestClick(t, view, "选择 test-b")
	previewSkills(t, h)
	text := strings.Join(groupTestView(h.sheet).Texts(), " ")
	if !strings.Contains(text, "test-a  1 个技能　beta（本机禁用）") || !strings.Contains(text, "test-b  1 个技能　alpha") {
		t.Fatal("preview should show only changed pairs", text)
	}
	h.submit("确认批量分配")
	verify := func(want map[string][]string) {
		t.Helper()
		saved, err := storedLibrary()
		if err != nil || len(saved.Skills) != 4 || len(saved.SkillGroups) != 2 {
			t.Fatal(err)
		}
		for _, s := range saved.Skills {
			if !slices.Equal(s.Agents, want[s.Name]) || s.OffHere != (s.Name == "beta") {
				t.Fatal("unexpected agent or enabled state", s.Name, s.Agents)
			}
		}
	}
	verify(map[string][]string{"alpha": {"offline", "test-a", "test-b"}, "beta": {"test-a", "test-b"}, "gamma": {"test-a"}})
	d.skillGroups(groupTestCatalog(t))
	groupTestClick(t, groupTestView(h.sheet), "批量撤下 Docs")
	view = groupTestView(h.sheet)
	groupTestClick(t, view, "选择 offline")
	groupTestClick(t, view, "选择 test-a")
	previewSkills(t, h)
	h.submit("确认批量撤下")
	verify(map[string][]string{"alpha": {"test-b"}, "beta": {"test-b"}, "gamma": {"test-a"}})
	d.editSkillGroup(groupTestCatalog(t), "", groupAssign)
	view = groupTestView(h.sheet)
	groupTestClick(t, view, "选择技能 alpha")
	groupTestClick(t, view, "选择技能 delta")
	groupTestClick(t, view, "选择 test-a")
	previewSkills(t, h)
	h.submit("确认批量分配")
	verify(map[string][]string{"alpha": {"test-a", "test-b"}, "beta": {"test-b"}, "gamma": {"test-a"}, "delta": {"test-a"}})
}

func TestSkillGroupsValidation(t *testing.T) {
	catalog := skillGroupFixture(t)
	lib := groupTestCatalog(t)
	for _, change := range []skillGroupChange{
		{action: groupCreate, name: "Docs", skills: []string{"delta"}},
		{action: groupCreate, name: " ", skills: []string{"delta"}},
		{action: groupCreate, name: "Empty"},
		{action: groupRename, group: "Docs", name: "Other"},
		{action: groupAdd, group: "Other", skills: []string{"unknown"}},
		{action: groupAdd, group: "Docs", skills: []string{"alpha"}},
		{action: groupAdd, group: "Docs", skills: []string{"delta", "delta"}},
		{action: groupRemove, group: "Docs"},
		{action: groupRemove, group: "Docs", skills: []string{"alpha", "beta"}},
		{action: groupRemove, group: "Docs", skills: []string{"gamma"}},
		{action: groupDissolve, group: "missing"},
		{action: groupAssign, skills: []string{"alpha"}},
		{action: groupAssign, agents: []string{"test-a"}},
		{action: groupAssign, skills: []string{"alpha"}, agents: []string{"test-a"}},
		{action: groupAssign, skills: []string{"beta"}, agents: []string{"offline"}},
		{action: groupWithdraw, skills: []string{"alpha"}, agents: []string{"test-b"}},
	} {
		if _, err := lib.applySkillGroup(t.Context(), change); err == nil {
			t.Fatal("invalid change accepted", change)
		}
	}
	if _, err := lib.current(); err != nil {
		t.Fatal("validation wrote the catalog", err)
	}
	change := skillGroupChange{action: groupDissolve, group: "Docs"}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := lib.applySkillGroup(ctx, change); !errors.Is(err, context.Canceled) {
		t.Fatal("ignored cancellation", err)
	}
	if _, err := lib.skillGroupPreview(t.Context(), change); err != nil {
		t.Fatal(err)
	}
	catalog.Skills[0].Note = "concurrent edit"
	writeCatalog(t, catalog)
	if _, err := lib.applySkillGroup(t.Context(), change); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale confirmation accepted", err)
	}
	catalog.SkillGroups[1].Skills = append(catalog.SkillGroups[1].Skills, "alpha")
	writeCatalog(t, catalog)
	lib = groupTestCatalog(t)
	if _, err := lib.applySkillGroup(t.Context(), change); err == nil {
		t.Fatal("ambiguous membership accepted")
	}
	if _, err := lib.current(); err != nil {
		t.Fatal("invalid catalog overwritten", err)
	}
}
