package resources

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/skillscan"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

func dependencyFixture(t *testing.T, agents []string, body string) (*Library, *resourceDialog, string) {
	t.Helper()
	d, h, _ := skillManagerFixture(t)
	// The shared fixture points Claude and Codex at the same directory.
	// Separate them so Magpie can retain distinct grants.
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	root := t.TempDir()
	writeFixtureSkill(t, filepath.Join(root, "caller"), "caller", body)
	for _, name := range []string{"first", "second", "other"} {
		writeFixtureSkill(t, filepath.Join(root, "skills", name), name, "helper")
	}
	if _, err := library.InstallSkills(root, []string{"caller"}, agents); err != nil {
		t.Fatal(err)
	}
	d.Shelf.Data = readCatalog(t)
	return d, h, root
}

func dependencySkill(t *testing.T, saved *library.Library, name string) *library.Skill {
	t.Helper()
	for _, s := range saved.Skills {
		if s.Name == name {
			return s
		}
	}
	t.Fatal("missing skill", name)
	return nil
}

func TestSkillDependenciesGlobal(t *testing.T) {
	d, h, root := dependencyFixture(t, []string{"test-a", "test-b"}, "Call the Skill tool twice, for \"first\" and ‘second’.\nCall the Skill tool with 'other'.")
	if _, err := library.InstallSkills(root, []string{"skills/other"}, []string{"test-b", "offline"}); err != nil {
		t.Fatal(err)
	}
	// Compare against the upstream view in the sandbox. Looking at
	// dependencies in the app itself should leave the revision alone.
	view, err := library.Glance(nil)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(view.Skills, func(s library.SkillView) bool { return s.Name == "caller" })
	if i < 0 {
		t.Fatal("caller missing from Magpie")
	}
	missing, ungiven, agents := library.CallsApart(view.Skills[i].Calls)
	if !slices.Equal(missing, []string{"first", "second"}) || !slices.Equal(ungiven, []string{"other"}) || !slices.Equal(agents, []string{"test-a"}) {
		t.Fatal("unexpected Magpie calls", view.Skills[i].Calls)
	}
	d.Shelf.Data = readCatalog(t)
	d.editSkill("caller", "")
	clickAccount(t, h, "技能设置")
	clickAccount(t, h, "技能依赖")
	before := h.sheet
	drawMCPPreview(t, h.sheet, "skill-dependencies", 370)
	clickAccount(t, h, "添加缺失技能")
	text := strings.Join(editorView(h.sheet).Texts(), " ")
	for _, expected := range []string{"first", "second", "test-a、test-b", "全局分配"} {
		if !strings.Contains(text, expected) || strings.Contains(text, root) || strings.Contains(text, "other") {
			t.Fatal("wrong global preview", text)
		}
	}
	h.back(t)
	if _, err := d.Shelf.Data.current(); err != nil || h.sheet != before {
		t.Fatal("preview changed the catalog or lost its opener", err)
	}
	clickAccount(t, h, "添加缺失技能")
	stale := h.sheet
	h.submit("确认添加缺失技能")
	if _, err := stale.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted replay", err)
	}
	if h.sheet.Title != "技能依赖" || editorView(h.sheet).HasText("添加缺失技能") {
		t.Fatal("missing dependencies were not refreshed")
	}
	saved, err := storedLibrary()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range missing {
		s := dependencySkill(t, saved, name)
		if !slices.Equal(s.Agents, []string{"test-a", "test-b"}) || s.Source.Dir != filepath.Join(root, "skills", name) {
			t.Fatal("wrong global inheritance", s)
		}
	}
	if slices.Contains(dependencySkill(t, saved, "other").Agents, "test-a") {
		t.Fatal("installation also modified an existing skill")
	}
	clickAccount(t, h, "补全分配")
	if v := editorView(h.sheet); !v.HasText("test-a") || !v.HasText("other") || v.HasText("test-b") {
		t.Fatal("wrong missing pairing", v.Texts())
	}
	h.submit("确认补全分配")
	saved, err = storedLibrary()
	if err != nil || !slices.Equal(dependencySkill(t, saved, "other").Agents, []string{"offline", "test-a", "test-b"}) {
		t.Fatal("lost existing assignments", err)
	}
	if v := editorView(h.sheet); v.HasText("补全分配") || v.HasText("添加缺失技能") || !v.HasText("other · 已有技能，分配齐全") {
		t.Fatal("stale action after completing assignments", v.Texts())
	}
}

func TestSkillDependenciesProjectAndAgentScope(t *testing.T) {
	d, h, root := dependencyFixture(t, []string{"test-a", "test-b"}, "Use the Skill tool with \"first\" and \"second\".")
	if _, err := library.InstallSkills(root, []string{"skills/second"}, []string{"claude", "offline"}); err != nil {
		t.Fatal(err)
	}
	saved, err := storedLibrary()
	if err != nil {
		t.Fatal(err)
	}
	project, other := t.TempDir(), t.TempDir()
	saved.Projects = []*library.Project{
		{Dir: project, Copy: true, Skills: map[string][]string{"caller": {"claude", "codex"}, "second": {"omp"}}, SkillsOff: map[string][]string{"second": {"claude"}}},
		{Dir: other, Copy: true, Skills: map[string][]string{"caller": {"claude"}}},
	}
	writeCatalog(t, saved)
	d.projectFilter = project
	d.skillSettings(readCatalog(t), "caller")
	clickAccount(t, h, "技能依赖")
	text := strings.Join(editorView(h.sheet).Texts(), " ")
	if !strings.Contains(text, "项目内禁用 claude") || strings.Contains(text, "test-a") || strings.Contains(text, other) {
		t.Fatal("wrong scope", text)
	}
	groupTestClick(t, editorView(h.sheet), "补全分配")
	if v := editorView(h.sheet); !v.HasText("codex") || v.HasText("claude") || !v.HasText(project) {
		t.Fatal("grants beyond project", v.Texts())
	}
	h.submit("确认补全分配")
	d.AgentFilter = "codex"
	d.OpenSkillDependencies(readCatalog(t), "caller")
	clickAccount(t, h, "添加缺失技能")
	h.submit("确认添加缺失技能")
	saved, err = storedLibrary()
	if err != nil {
		t.Fatal(err)
	}
	if len(dependencySkill(t, saved, "first").Agents) != 0 || !slices.Equal(dependencySkill(t, saved, "second").Agents, []string{"claude", "offline"}) {
		t.Fatal("project changed global assignments")
	}
	for _, p := range saved.Projects {
		if p.Dir == project {
			if !slices.Equal(p.Skills["first"], []string{"codex"}) || !sameAgents(p.Skills["second"], []string{"omp", "codex"}) || !slices.Equal(p.SkillsOff["second"], []string{"claude"}) {
				t.Fatal("lost project assignments or exception", p.Skills, p.SkillsOff)
			}
		} else if len(p.Skills) != 1 {
			t.Fatal("granted in another project", p.Skills)
		}
	}
	d.AgentFilter = "test-a"
	d.OpenSkillDependencies(readCatalog(t), "caller")
	if v := editorView(h.sheet); v.HasText("补全分配") || v.HasText("添加缺失技能") {
		t.Fatal("project filter fell back to global")
	}
}

func TestSkillDependenciesProjectOnlyAndFilteredGlobal(t *testing.T) {
	d, h, _ := dependencyFixture(t, nil, "Call the Skill tool with \"first\".")
	project := t.TempDir()
	if _, err := library.AddProject(project); err != nil {
		t.Fatal(err)
	}
	if _, err := library.ProjectSkill(project, "caller", []string{"codex"}); err != nil {
		t.Fatal(err)
	}
	d.OpenSkillDependencies(readCatalog(t), "caller")
	if v := editorView(h.sheet); v.HasText("全局") || !v.HasText(project) {
		t.Fatal("project-only caller", v.Texts())
	}
	clickAccount(t, h, "添加缺失技能")
	h.submit("确认添加缺失技能")
	if _, err := library.SkillAgents("caller", []string{"one", "two"}); err != nil {
		t.Fatal(err)
	}
	d.AgentFilter = "one"
	d.OpenSkillDependencies(readCatalog(t), "caller")
	clickAccount(t, h, "补全分配")
	h.submit("确认补全分配")
	saved, err := storedLibrary()
	if err != nil || !slices.Equal(dependencySkill(t, saved, "first").Agents, []string{"one"}) || !slices.Equal(saved.Projects[0].Skills["first"], []string{"codex"}) {
		t.Fatal("Agent filter leaked", err)
	}
}

func TestSkillDependenciesStale(t *testing.T) {
	d, h, root := dependencyFixture(t, []string{"one", "two"}, "Call the Skill tool with \"first\".")
	d.AgentFilter = "one"
	open := func() {
		d.OpenSkillDependencies(d.Shelf.Data, "caller")
		clickAccount(t, h, "添加缺失技能")
	}
	open()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := h.sheet.Apply(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("cancel ignored", err)
	}
	writeFixtureSkill(t, filepath.Join(root, "skills", "first"), "first", "changed")
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted changed dependency files", err)
	}
	open()
	writeFixtureSkill(t, library.SkillPath("caller"), "caller", "Call the Skill tool with \"other\".")
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted changed caller", err)
	}
	writeFixtureSkill(t, library.SkillPath("caller"), "caller", "Call the Skill tool with \"first\".")
	open()
	if _, err := library.SkillHere("caller", false); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted stale catalog", err)
	}
	d.OpenSkillDependencies(readCatalog(t), "caller")
	if !editorView(h.sheet).HasText("本机已禁用") {
		t.Fatal("disabled caller was actionable")
	}
	if _, err := os.Stat(library.SkillPath("first")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("changed files were installed", err)
	}
}

func TestSkillDependenciesLocalWarningAndFilteredInstall(t *testing.T) {
	d, h, root := dependencyFixture(t, []string{"one", "two"}, "Call the Skill tool with 'first'.")
	writeFixtureSkill(t, filepath.Join(root, "skills", "first"), "first", "<span hidden>private instruction</span>")
	d.AgentFilter = "two"
	d.OpenSkillDependencies(d.Shelf.Data, "caller")
	clickAccount(t, h, "添加缺失技能")
	text := strings.Join(editorView(h.sheet).Texts(), " ")
	if !strings.Contains(text, "隐藏文本") || strings.Contains(text, "private instruction") || strings.Contains(text, "one") {
		t.Fatal("unsafe or unscoped local warning", text)
	}
	h.submit("确认警告并添加")
	saved, err := storedLibrary()
	if err != nil || !slices.Equal(dependencySkill(t, saved, "first").Agents, []string{"two"}) {
		t.Fatal("filtered installation inherited all global agents", err)
	}
}

func TestSkillDependenciesCurrentCallsAndSource(t *testing.T) {
	d, h, saved := skillManagerFixture(t)
	caller := saved.Skills[0]
	caller.Source = &library.Source{Kind: "github", Repo: "team/tools", Path: "skills/alpha"}
	caller.Calls = []library.SkillCall{
		{Name: "old", Path: "skills/old"},
		{Name: "delta", Path: "skills/delta"},
		{Name: "new", Path: "skills/new"},
	}
	saved.Skills[1].Source = &library.Source{Kind: "github", Repo: "team/tools", Path: "skills/beta"}
	// gamma predates Calls and was installed under a different name.
	saved.Skills[2].Source = &library.Source{Kind: "git", Repo: "git@github.com:team/tools.git", Path: "skills/renamed"}
	saved.Skills[2].Called = "original"
	saved.Skills[3].Source = &library.Source{Kind: "github", Repo: "elsewhere/tools", Path: "skills/delta"}
	writeCatalog(t, saved)
	body := "~~~\nCall the Skill tool with 'old'.\n~~~\nREQUIRED SUB-SKILL: unrelated:old tools:original\n" +
		"Call the Skill tool with 'beta', 'delta' and 'new'."
	writeFixtureSkill(t, library.SkillPath("alpha"), "alpha", body)
	d.OpenSkillDependencies(readCatalog(t), "alpha")
	text := strings.Join(editorView(h.sheet).Texts(), " ")
	for _, part := range []string{"beta · 本机已禁用", "delta · 同名技能来自其他位置", "gamma · offline", "new"} {
		if !strings.Contains(text, part) || strings.Contains(text, "old") {
			t.Fatal("stale or cross-source dependency", text)
		}
	}
	clickAccount(t, h, "添加缺失技能")
	if h.sheet.Progress == nil {
		t.Fatal("missing remote download controls")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := h.sheet.Apply(ctx); err == nil || !strings.Contains(err.Error(), "取消") {
		t.Fatal("cancel did not stop the download", err)
	}
	h.back(t)
	clickAccount(t, h, "补全分配")
	h.submit("确认补全分配")
	current, err := storedLibrary()
	if err != nil || !sameAgents(dependencySkill(t, current, "gamma").Agents, caller.Agents) ||
		len(dependencySkill(t, current, "delta").Agents) != 0 || !dependencySkill(t, current, "beta").OffHere {
		t.Fatal("an unrelated or disabled skill was changed", err)
	}
	caller.Calls[2].Path = "../outside"
	writeCatalog(t, saved)
	d.OpenSkillDependencies(readCatalog(t), "alpha")
	if v := editorView(h.sheet); v.HasText("添加缺失技能") || !strings.Contains(strings.Join(v.Texts(), " "), "路径无效") {
		t.Fatal("unsafe source path accepted", v.Texts())
	}
}

func TestSkillDependenciesWarningReview(t *testing.T) {
	d, h, _ := dependencyFixture(t, []string{"one"}, "Call the Skill tool with \"first\".")
	lib := d.Shelf.Data
	plan, err := (dependencyRequest{name: "caller"}).read(t.Context(), lib)
	if err != nil {
		t.Fatal(err)
	}
	scope := plan.scopes[0]
	v := dependencyPreview{plan: plan, dir: scope.dir, change: scope.changes[0]}
	held := library.HeldUpdate{Name: "first", Seen: "reviewed", Report: &skillscan.Report{Findings: []skillscan.Finding{
		{Kind: skillscan.Download, Level: skillscan.Warn, File: "setup.sh", Text: "private-command"},
	}}}
	for _, invalid := range []library.HeldUpdate{
		{Name: "other", Seen: held.Seen, Report: held.Report},
		{Name: "first", Report: held.Report},
		{Name: "first", Seen: held.Seen},
		{Name: "first", Seen: held.Seen, Report: &skillscan.Report{More: 1, Findings: held.Report.Findings}},
	} {
		if _, _, err := v.review(&library.UnseenError{Held: []library.HeldUpdate{invalid}}); err == nil {
			t.Fatal("incomplete or unrelated warning was accepted")
		}
	}
	_, v.held, err = v.review(&library.UnseenError{Held: []library.HeldUpdate{held}})
	if err != nil {
		t.Fatal(err)
	}
	h.PromptSheet(d.confirmDependency(lib, v))
	text := strings.Join(editorView(h.sheet).Texts(), " ")
	if h.sheet.Submit != "确认警告并添加" || !strings.Contains(text, "setup.sh") || strings.Contains(text, held.Seen) || strings.Contains(text, "private-command") {
		t.Fatal("missing or unsafe warning review", text)
	}
}
