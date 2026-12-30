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
