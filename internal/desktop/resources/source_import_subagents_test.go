package resources

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

func writeSourceRole(t *testing.T, dir, name, model, prompt string) {
	t.Helper()
	source := "---\nname: " + name + "\ndescription: Check changes\nmodel: " + model + "\n---\n" + prompt + "\n"
	if err := edit.WritePrivate(filepath.Join(dir, name+".md"), []byte(source)); err != nil {
		t.Fatal(err)
	}
}

func TestSourceProjectSubagentImportAndUpdate(t *testing.T) {
	project, other := &library.Project{Dir: t.TempDir()}, &library.Project{Dir: t.TempDir()}
	d, h := editorFixture(t, &library.Library{Projects: []*library.Project{project, other}})
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	dir := t.TempDir()
	writeSourceRole(t, dir, "reviewer", "sonnet", "Review the changes.")
	d.OpenResourceKind("子 Agent")
	d.SetResourceFilters(project.Dir, "")
	d.OpenResourceImport(readCatalog(t), "子 Agent")
	if !editorView(h.sheet).HasText(project.Dir) {
		t.Fatal("import did not inherit the project")
	}
	readSourceForm(t, h, dir)
	clickAccount(t, h, "选择子 Agent reviewer")
	h.sheet.SubmitLocal()
	if h.sheet.Issue == "" {
		t.Fatal("empty project assignment accepted")
	}
	clickAccount(t, h, "选择 claude")
	h.sheet.SubmitLocal()
	view := editorView(h.sheet)
	if !view.HasText(project.Dir) || !view.HasText("写入 sonnet") {
		t.Fatal("preview lacks project or model", view.Texts())
	}
	h.submit("确认导入")
	saved, err := storedLibrary()
	if err != nil || len(saved.Subagents) != 1 || len(saved.Subagents[0].Agents) != 0 || !slices.Equal(saved.Projects[0].Subagents["reviewer"], []string{"claude"}) || len(saved.Projects[1].Subagents) != 0 {
		t.Fatal("project-only import", err, d.Notice)
	}
	if _, err := os.Stat(filepath.Join(project.Dir, ".claude", "agents", "reviewer.md")); err != nil {
		t.Fatal("missing project role file", err)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "agents", "reviewer.md")); !os.IsNotExist(err) {
		t.Fatal("project-only role leaked to the user profile", err)
	}
	if err := libraryResult(library.SubagentAgentsSet("reviewer", []string{"claude"})); err != nil {
		t.Fatal(err)
	}
	if err := libraryResult(library.ProjectSubagents(other.Dir, []string{"reviewer"}, []string{"codex"})); err != nil {
		t.Fatal(err)
	}
	writeSourceRole(t, dir, "reviewer", "opus", "Review edge cases.")
	writeSourceRole(t, dir, "tester", "codex/demo", "Run checks.")
	d.OpenResourceImport(readCatalog(t), "子 Agent")
	readSourceForm(t, h, dir)
	clickAccount(t, h, "全选匹配")
	clickAccount(t, h, "选择 codex")
	h.sheet.SubmitLocal()
	text := strings.Join(editorView(h.sheet).Texts(), " ")
	if !strings.Contains(text, "更新共享定义") || !strings.Contains(text, other.Dir) || !strings.Contains(text, "写入 codex/demo") {
		t.Fatal("mixed update hides affected targets", text)
	}
	h.submit("确认导入")
	saved, err = storedLibrary()
	if err != nil || len(saved.Subagents) != 2 || !sameAgents(saved.Projects[0].Subagents["reviewer"], []string{"claude", "codex"}) ||
		!slices.Equal(saved.Projects[0].Subagents["tester"], []string{"codex"}) || !slices.Equal(saved.Projects[1].Subagents["reviewer"], []string{"codex"}) {
		t.Fatal("assignment union crossed role or project boundaries", err, d.Notice)
	}
	for _, role := range saved.Subagents {
		if role.Name == "reviewer" && (role.Model != "opus" || !slices.Equal(role.Agents, []string{"claude"})) || role.Name == "tester" && len(role.Agents) > 0 {
			t.Fatal("mixed import changed global recipients", role.Name, role.Agents)
		}
	}
	d.SetResourceFilters(other.Dir, "")
	d.OpenResourceImport(readCatalog(t), "子 Agent")
	readSourceForm(t, h, dir)
	clickAccount(t, h, "选择子 Agent tester")
	clickAccount(t, h, "选择 claude")
	h.sheet.SubmitLocal()
	h.submit("确认导入")
	saved, err = storedLibrary()
	if err != nil || len(saved.Subagents) != 2 || !slices.Equal(saved.Projects[1].Subagents["tester"], []string{"claude"}) {
		t.Fatal("could not reuse identical import for another project", err)
	}
}

func TestSourceSubagentUpdateValidatesRetainedTargets(t *testing.T) {
	p := &library.Project{Dir: t.TempDir()}
	editorFixture(t, &library.Library{Projects: []*library.Project{p}})
	dir := t.TempDir()
	writeSourceRole(t, dir, "reviewer", "sonnet", "First")
	if err := libraryResult(library.ImportSubagentsSeen(dir, []string{"reviewer.md"}, []string{}, "")); err != nil {
		t.Fatal(err)
	}
	if err := libraryResult(library.ProjectSubagents(p.Dir, []string{"reviewer"}, []string{"codex"})); err != nil {
		t.Fatal(err)
	}
	saved, err := storedLibrary()
	if err != nil {
		t.Fatal(err)
	}
	role := *saved.Subagents[0]
	role.Effort = "high"
	if err := libraryResult(library.SaveSubagent(role.Name, role)); err != nil {
		t.Fatal(err)
	}
	writeSourceRole(t, dir, "reviewer", "group/limited", "Updated")
	plan := &sourceImport{source: dir, kind: "子 Agent"}
	if err := plan.read(t.Context()); err != nil || len(plan.items) != 1 || plan.items[0].sub.State != "update" {
		t.Fatal("missing update", err, plan.skipped)
	}
	limited := subagentChoices([]provider.Entry{{ID: "group/limited", Group: "limited", Efforts: []string{"low"}}}, "", &settings.Settings{})
	plan.models = limited
	if err := plan.checkSubagents(plan.items, []string{"claude"}, limited); err == nil || !strings.Contains(err.Error(), "high") {
		t.Fatal("update omitted retained project's effort validation", err)
	}
	plan.models = readSubagentModels()
	if err := edit.WritePrivate(filepath.Join(library.Dir(), "subagents", "reviewer.md"), []byte("Local unsynchronized edit")); err != nil {
		t.Fatal(err)
	}
	if _, err := plan.apply(t.Context(), readCatalog(t), plan.items, nil, [32]byte{}); err == nil {
		t.Fatal("source update wrote over a modified backing file")
	}
}

func TestSourceSubagentInvalidModelAndStaleProject(t *testing.T) {
	p := &library.Project{Dir: t.TempDir()}
	d, h := editorFixture(t, &library.Library{Projects: []*library.Project{p}})
	dir := t.TempDir()
	writeSourceRole(t, dir, "broken", "bad id", "Invalid")
	writeSourceRole(t, dir, "valid", "sonnet", "Valid")
	d.projectFilter = p.Dir
	d.OpenResourceImport(readCatalog(t), "子 Agent")
	readSourceForm(t, h, dir)
	if editorView(h.sheet).HasText("broken") {
		t.Fatal("invalid model offered for import")
	}
	clickAccount(t, h, "选择子 Agent valid")
	clickAccount(t, h, "选择 claude")
	h.sheet.SubmitLocal()
	writeCatalog(t, &library.Library{})
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("removed project accepted", err)
	}
	saved, err := storedLibrary()
	if err != nil || len(saved.Subagents) != 0 {
		t.Fatal("stale project submitted globally", err)
	}
}
