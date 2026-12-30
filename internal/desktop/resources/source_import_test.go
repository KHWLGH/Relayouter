package resources

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
)

func readSourceForm(t *testing.T, h *resourceDialog, path string) {
	t.Helper()
	v := editorView(h.sheet)
	groupTestClick(t, v, "输入资源来源")
	v.Type(path)
	h.sheet.SubmitLocal()
	if !h.sheet.Back || !strings.HasPrefix(h.sheet.Title, "选择") {
		t.Fatal("no selection", h.sheet.Title, h.sheet.Issue)
	}
}

func TestSourceSubagentImport(t *testing.T) {
	d, h := editorFixture(t, &library.Library{})
	dir := t.TempDir()
	file := filepath.Join(dir, "review.md")
	write := func(prompt string) {
		t.Helper()
		if err := edit.WritePrivate(file, []byte("---\nname: reviewer\ndescription: Review a change\n---\n"+prompt+"\n")); err != nil {
			t.Fatal(err)
		}
	}
	open := func() {
		d.OpenResourceImport(readCatalog(t), "子 Agent")
		readSourceForm(t, h, dir)
	}
	write("First prompt")
	open()
	h.sheet.SubmitLocal()
	if h.sheet.Issue == "" {
		t.Fatal("empty selection would import every file")
	}
	clickAccount(t, h, "选择子 Agent reviewer")
	clickAccount(t, h, "选择 claude")
	h.sheet.SubmitLocal()
	write("Other prompt")
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("prompt changed after confirmation")
	}
	h.back(t)
	if !editorView(h.sheet).HasText("已选 1") {
		t.Fatal("lost selection")
	}
	write("First prompt")
	h.sheet.SubmitLocal()
	h.submit("确认导入")
	write("New prompt")
	open()
	clickAccount(t, h, "选择子 Agent reviewer")
	h.sheet.SubmitLocal()
	h.submit("确认导入")
	saved, err := storedLibrary()
	if err != nil || len(saved.Subagents) != 1 || saved.Subagents[0].Prompt != "New prompt" || !slices.Equal(saved.Subagents[0].Agents, []string{"claude"}) {
		t.Fatal("reimport changed agent assignment or lost the update", err)
	}
	saved.Subagents[0].Prompt = "Local edit"
	writeCatalog(t, saved)
	write("Later prompt")
	open()
	if h.sheet.SubmitLocal != nil {
		t.Fatal("local edit became selectable")
	}
	clickAccount(t, h, "已跳过")
	if !strings.Contains(strings.Join(editorView(h.sheet).Texts(), ""), "保留本地修改") {
		t.Fatal("missing reason for skipped item")
	}
}

func TestSourceSkillSelection(t *testing.T) {
	d, h := editorFixture(t, &library.Library{})
	dir := t.TempDir()
	for i := range 25 {
		name := fmt.Sprintf("example-%02d", i)
		writeFixtureSkill(t, filepath.Join(dir, name), name, "Example")
	}
	d.OpenResourceImport(readCatalog(t), "技能")
	readSourceForm(t, h, dir)
	v := editorView(h.sheet)
	groupTestClick(t, v, "选择技能 example-00")
	groupTestClick(t, v, "筛选技能")
	v.Type("example-24")
	groupTestClick(t, v, "全选匹配")
	h.sheet.SubmitLocal()
	h.submit("确认导入")
	entries := readCatalog(t).Categories["技能"]
	if len(entries) != 2 || entries[0].Name != "example-00" || entries[1].Name != "example-24" {
		t.Fatal("filter discarded selection or included hidden rows")
	}

	root := t.TempDir()
	writeFixtureSkill(t, root, "single", "Root skill")
	d.OpenResourceImport(readCatalog(t), "技能")
	readSourceForm(t, h, root)
	clickAccount(t, h, "选择技能 single")
	h.sheet.SubmitLocal()
	h.submit("确认导入")
	if len(readCatalog(t).Categories["技能"]) != 3 {
		t.Fatal("root skill lost its empty path")
	}
}

func TestSourceProjectSkills(t *testing.T) {
	project := &library.Project{Dir: t.TempDir(), Copy: true}
	d, h := editorFixture(t, &library.Library{Projects: []*library.Project{project}})
	dir := t.TempDir()
	for _, name := range []string{"review", "design"} {
		writeFixtureSkill(t, filepath.Join(dir, name), name, "Project skill")
	}
	d.project(readCatalog(t), project)
	clickAccount(t, h, "安装项目技能")
	readSourceForm(t, h, dir)
	clickAccount(t, h, "选择技能 review")
	h.sheet.SubmitLocal()
	if h.sheet.Issue == "" {
		t.Fatal("project installation without an agent")
	}
	clickAccount(t, h, "选择 claude")
	drawMCPPreview(t, h.sheet, "project-skills", 452)
	h.sheet.SubmitLocal()
	file := filepath.Join(dir, "review", "notes.txt")
	if err := edit.WritePrivate(file, []byte("changed")); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("source changed after preview")
	}
	h.back(t)
	h.sheet.SubmitLocal()
	h.submit("确认导入")
	saved, err := storedLibrary()
	if err != nil || len(saved.Skills) != 1 || saved.Skills[0].Name != "review" || len(saved.Skills[0].Agents) != 0 ||
		!slices.Equal(saved.Projects[0].Skills["review"], []string{"claude"}) || h.sheet.Title != filepath.Base(project.Dir) {
		t.Fatal("project-only install failed", err)
	}
}
