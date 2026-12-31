package resources

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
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

func TestScopedSkillSourceCollision(t *testing.T) {
	project := &library.Project{Dir: t.TempDir(), Copy: true}
	d, h := editorFixture(t, &library.Library{Projects: []*library.Project{project}})
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	dir := t.TempDir()
	writeFixtureSkill(t, dir, "review", "Original")
	if err := libraryResult(library.InstallSkills(dir, []string{""}, []string{"claude"})); err != nil {
		t.Fatal(err)
	}
	lib := readCatalog(t)
	before := onlyRow(t, lib, "技能")
	if !slices.Equal(before.Agents, []string{"claude"}) {
		t.Fatal("unexpected initial targets", before.Agents)
	}
	d.OpenResourceKind("技能")
	d.SetResourceFilters(project.Dir, "")
	d.OpenResourceImport(lib, "技能")
	if h.sheet.Title != "安装项目技能" {
		t.Fatal("filtered install dropped the project")
	}
	other := t.TempDir()
	writeFixtureSkill(t, other, "review", "Unrelated")
	readSourceForm(t, h, other)
	if h.sheet.SubmitLocal != nil {
		t.Fatal("a different local folder was offered as an existing skill")
	}
	clickAccount(t, h, "已跳过")
	if !strings.Contains(strings.Join(editorView(h.sheet).Texts(), ""), "同名技能") {
		t.Fatal("skipped skill is unexplained")
	}
	h.back(t)
	h.back(t)
	d.OpenResourceImport(lib, "技能")
	readSourceForm(t, h, dir)
	clickAccount(t, h, "选择技能 review")
	clickAccount(t, h, "选择 codex")
	h.sheet.SubmitLocal()
	h.submit("确认导入")
	saved, err := storedLibrary()
	if err != nil || len(saved.Skills) != 1 || !slices.Equal(saved.Skills[0].Agents, []string{"claude"}) ||
		!slices.Equal(saved.Projects[0].Skills["review"], []string{"codex"}) {
		t.Fatal("project reuse lost the project grant or changed global targets", err)
	}
}

func TestSourceProjectSkillException(t *testing.T) {
	project := &library.Project{Dir: t.TempDir(), Copy: true}
	d, h := editorFixture(t, &library.Library{Projects: []*library.Project{project}})
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	dir := t.TempDir()
	writeFixtureSkill(t, dir, "review", "Original")
	if err := libraryResult(library.InstallSkills(dir, []string{""}, []string{"claude"})); err != nil {
		t.Fatal(err)
	}
	if err := libraryResult(library.ProjectSkillsOff(project.Dir, []string{"review"}, []string{"claude"})); err != nil {
		t.Fatal(err)
	}
	lib := readCatalog(t)
	d.projectFilter = project.Dir
	d.OpenResourceImport(lib, "技能")
	readSourceForm(t, h, dir)
	clickAccount(t, h, "选择技能 review")
	clickAccount(t, h, "选择 claude")
	h.sheet.SubmitLocal()
	if !strings.Contains(h.sheet.Issue, "项目内禁用") {
		t.Fatal("source picker ignored project exception", h.sheet.Issue)
	}
	clickAccount(t, h, "选择 claude")
	clickAccount(t, h, "选择 codex")
	h.sheet.SubmitLocal()
	h.submit("确认导入")
	saved, err := storedLibrary()
	if err != nil || !slices.Equal(saved.Projects[0].SkillsOff["review"], []string{"claude"}) ||
		!slices.Equal(saved.Projects[0].Skills["review"], []string{"codex"}) {
		t.Fatal("project reuse changed the exception", err)
	}
}

func TestProjectMarketKeepsScope(t *testing.T) {
	project := &library.Project{Dir: t.TempDir(), Copy: true}
	d, h := editorFixture(t, &library.Library{Projects: []*library.Project{project}})
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	if err := libraryResult(library.CreateSkill("review", "Review", []string{"claude"})); err != nil {
		t.Fatal(err)
	}
	lib := readCatalog(t)
	d.project(lib, project)
	clickAccount(t, h, "安装项目技能")
	clickAccount(t, h, "技能市场")
	if h.sheet.FullBody == nil || h.sheet.Title != "技能市场" {
		t.Fatal("missing project market")
	}
	returned := false
	d.assignMarketSkill(lib, project, "review", func(string) { returned = true })
	if h.sheet.Title != "项目分配" || !editorView(h.sheet).HasText(project.Dir) {
		t.Fatal("existing market skill did not open project assignment")
	}
	clickAccount(t, h, "选择 codex")
	h.submit("应用到项目")
	saved, err := storedLibrary()
	if err != nil || !returned || !slices.Equal(saved.Skills[0].Agents, []string{"claude"}) ||
		!slices.Equal(saved.Projects[0].Skills["review"], []string{"codex"}) {
		t.Fatal("market changed the global grant or lost the project", err)
	}
}

func TestSkillDownloadCancelThenRetry(t *testing.T) {
	_, h := editorFixture(t, &library.Library{})
	started := make(chan struct{})
	result := make(chan error, 1)
	first := true
	form := &core.Sheet{Title: "安装技能", Apply: func(ctx context.Context) (string, error) {
		if first {
			first = false
			close(started)
			<-ctx.Done()
			return "", errors.New("failed")
		}
		return "saved", ctx.Err()
	}}
	trackSkillDownload(form)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		_, err := form.Apply(ctx)
		result <- err
	}()
	<-started
	h.PromptSheet(&core.Sheet{Body: form.Progress})
	drawMCPPreview(t, h.sheet, "skill-download", 245)
	clickAccount(t, h, "取消下载")
	select {
	case err := <-result:
		if err == nil || !strings.Contains(err.Error(), "已取消") {
			t.Fatal("no cancellation feedback", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the download did not stop")
	}
	if message, err := form.Apply(ctx); err != nil || message != "saved" {
		t.Fatal("retry inherited cancellation", err)
	}
}
