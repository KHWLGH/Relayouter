package resources

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

func TestProjectOwnActions(t *testing.T) {
	git, _ := exec.LookPath("git")
	for _, mode := range []string{"project", "global", "tracked"} {
		t.Run(mode, func(t *testing.T) {
			global := mode == "global"
			dir, other := filepath.Join(t.TempDir(), "workspace"), t.TempDir()
			if git != "" {
				if err := exec.Command(git, "init", "--quiet", dir).Run(); err != nil {
					t.Fatal(err)
				}
			} else if mode == "tracked" {
				t.Skip("Git required for tracking check")
			}
			item := "local-note"
			p := &library.Project{Dir: dir, Copy: true}
			d, h := editorFixture(t, &library.Library{Projects: []*library.Project{p, {Dir: other}}})
			if git != "" {
				t.Setenv("PATH", filepath.Dir(git)+string(os.PathListSeparator)+os.Getenv("PATH"))
			}
			folder := filepath.Join(dir, ".claude", "skills", item)
			if err := edit.WritePrivate(filepath.Join(folder, "SKILL.md"), []byte("---\nname: local-note\ndescription: a note\n---\nbody")); err != nil {
				t.Fatal(err)
			}
			if err := edit.WritePrivate(filepath.Join(dir, ".mcp.json"), []byte(`{"mcpServers":{"docs":{"command":"private-fixture","args":["private-fixture"]}}}`)); err != nil {
				t.Fatal(err)
			}
			if err := edit.WritePrivate(filepath.Join(dir, ".claude", "settings.json"), []byte(`{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"private-fixture"}]}]}}`)); err != nil {
				t.Fatal(err)
			}
			if err := edit.WritePrivate(filepath.Join(other, ".claude", "skills", "other", "SKILL.md"), []byte("other")); err != nil {
				t.Fatal(err)
			}
			if mode == "tracked" {
				if err := exec.Command(git, "-C", dir, "add", "--", ".claude/skills/local-note").Run(); err != nil {
					t.Fatal(err)
				}
			}
			d.project(readCatalog(t), p)
			clickAccount(t, h, "项目自有资源")
			view := accountView(t, h)
			if !view.HasText(item) || !view.HasText("docs") || view.HasText("other") {
				t.Fatal("wrong project scope", view.Texts())
			}
			drawMCPPreview(t, h.sheet, "project-own", 510)
			clickAccount(t, h, item)
			action, verb := "仅在项目内接管", "接管技能"
			if global {
				action, verb = "全局使用", "启用全局分配"
			}
			clickAccount(t, h, action)
			if err := edit.WritePrivate(filepath.Join(folder, "other.txt"), []byte("changed")); err != nil {
				t.Fatal(err)
			}
			if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
				t.Fatal("skill changed outside SKILL.md", err)
			}
			h.back(t)
			clickAccount(t, h, action)
			if mode == "tracked" {
				if _, err := h.sheet.Apply(t.Context()); err == nil || !strings.Contains(err.Error(), "Git") {
					t.Fatal("tracked skill accepted", err)
				}
				if len(readCatalog(t).Categories["技能"]) != 0 {
					t.Fatal("tracked skill imported")
				}
				return
			}
			h.submit(verb)
			catalog, err := storedLibrary()
			if err != nil || len(catalog.Skills) != 1 {
				t.Fatal("missing transferred skill", err)
			}
			if (len(catalog.Skills[0].Agents) > 0) != global || (len(catalog.Projects[0].Skills[item]) > 0) == global || len(catalog.Projects[1].Skills) > 0 {
				t.Fatal("wrong assignment scope")
			}
			if _, err = os.Stat(filepath.Join(folder, "SKILL.md")); err != nil {
				t.Fatal(err)
			}
			if h.sheet.Title != filepath.Base(dir) {
				t.Fatal("lost project after save")
			}
		})
	}
}

func TestProjectBatchSelection(t *testing.T) {
	p := &library.Project{Dir: t.TempDir(), Copy: true}
	d, h := editorFixture(t, &library.Library{Projects: []*library.Project{p}, Skills: []*library.Skill{{Name: "one"}, {Name: "two"}}})
	for _, name := range []string{"one", "two"} {
		if err := edit.WritePrivate(filepath.Join(library.SkillPath(name), "SKILL.md"), []byte("# "+name)); err != nil {
			t.Fatal(err)
		}
	}
	d.project(readCatalog(t), p)
	drawMCPPreview(t, h.sheet, "project", 830)
	clickAccount(t, h, "批量分配")
	clickAccount(t, h, "选择 claude")
	clickAccount(t, h, "选择技能 one")
	h.sheet.SubmitLocal()
	h.back(t)
	if !strings.Contains(strings.Join(editorView(h.sheet).Texts(), ""), "已选 1") {
		t.Fatal("lost batch choice")
	}
	clickAccount(t, h, "选择技能 two")
	h.sheet.SubmitLocal()
	h.submit("应用到项目")
	fresh := readCatalog(t)
	for _, name := range []string{"one", "two"} {
		if !slices.Contains(fresh.projects[0].Skills[name], "claude") {
			t.Fatal("missing batch assignment", name)
		}
	}
}

func TestProjectResourceCreation(t *testing.T) {
	for _, kind := range []string{"技能", "子 Agent", "Hooks"} {
		t.Run(kind, func(t *testing.T) {
			p := &library.Project{Dir: t.TempDir(), Copy: true}
			d, h := editorFixture(t, &library.Library{Projects: []*library.Project{p}})
			d.Section = "Library"
			d.OpenResourceKind(kind)
			d.projectFilter = p.Dir
			d.Shelf.Data = readCatalog(t)
			if kind == "技能" {
				d.newSkill(d.Shelf.Data)
			} else {
				d.editResource(kind, "")
			}
			view := editorView(h.sheet)
			if kind == "技能" {
				enterEditorText(t, view, "技能名称", "project-role")
			} else {
				enterEditorText(t, view, "名称", "project-role")
				label := "内容"
				if kind == "Hooks" {
					label = "触发时执行的命令"
				}
				enterEditorText(t, view, label, "example")
			}
			enterEditorText(t, view, "说明", "project assignment")
			if _, err := h.sheet.Apply(t.Context()); err == nil {
				t.Fatal("empty project selection accepted")
			}
			groupTestClick(t, view, "选择 claude")
			h.submit(h.sheet.Submit)
			row := onlyRow(t, readCatalog(t), kind)
			if len(row.Agents) > 0 || !slices.Contains(row.useIn(p.Dir).Agents, "claude") {
				t.Fatal("creation escaped the active project", d.Notice)
			}
		})
	}
}

func TestProjectBatchMCP(t *testing.T) {
	p := &library.Project{Dir: t.TempDir(), ServersOff: map[string][]string{"two": {"claude"}}}
	other := &library.Project{Dir: t.TempDir()}
	d, h := editorFixture(t, &library.Library{
		Projects: []*library.Project{p, other},
		MCP: []*library.Server{
			{Name: "one", Transport: "stdio", Command: "one"},
			{Name: "two", Transport: "stdio", Command: "two"},
		},
	})
	lib := readCatalog(t)
	d.project(lib, p)
	clickAccount(t, h, "批量分配")
	clickAccount(t, h, "选择 claude")
	clickAccount(t, h, "选择MCP 服务 one")
	clickAccount(t, h, "选择MCP 服务 two")
	h.sheet.SubmitLocal()
	if !strings.Contains(h.sheet.Issue, "项目内禁用") {
		t.Fatal("project exception ignored", h.sheet.Issue)
	}
	opts := lib.projectChoices("MCP 服务", p.Dir, []string{"claude"})
	ids := chosenAgents(opts)
	if err := lib.projectServers(t.Context(), p.Dir, map[string][]string{"one": ids, "two": ids}); err == nil {
		t.Fatal("batch accepted project exception")
	}
	if len(readCatalog(t).projects[0].Servers) != 0 {
		t.Fatal("failed validation left a partial project change")
	}
	clickAccount(t, h, "选择MCP 服务 two")
	h.sheet.SubmitLocal()
	h.submit("应用到项目")
	fresh := readCatalog(t)
	if !slices.Contains(fresh.projects[0].Servers["one"], "claude") || len(fresh.projects[1].Servers) != 0 ||
		!slices.Contains(fresh.projects[0].ServersOff["two"], "claude") || len(fresh.Categories["MCP 服务"][0].Agents) != 0 {
		t.Fatal("incorrect project scope after MCP batch")
	}
}
