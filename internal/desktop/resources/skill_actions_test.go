package resources

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/skillscan"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestSkillZip(t *testing.T) {
	isolateResources(t)
	const name = "zip-fixture"
	writeCatalog(t, &library.Library{Skills: []*library.Skill{{Name: name}}})
	dir := library.SkillPath(name)
	for file, body := range map[string]string{"SKILL.md": "# Demo", "assets/image.bin": "\x00\x01", "scripts/run.ps1": "fixture", ".git/config": "omit", ".env": "omit", "credentials.json": "omit", "node_modules/a.js": "omit", "key.pem": "omit"} {
		if err := edit.WritePrivate(filepath.Join(dir, file), []byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	external := t.TempDir()
	if err := edit.WritePrivate(filepath.Join(external, "SKILL.md"), []byte("outside")); err != nil {
		t.Fatal(err)
	}
	if err := appdir.Junction(external, filepath.Join(dir, "linked")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "export.zip")
	if _, err := exportSkillZip(t.Context(), name, path); err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	got := map[string]string{}
	for _, file := range z.File {
		f, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		got[file.Name] = string(b)
	}
	if len(got) != 3 || got[name+"/SKILL.md"] != "# Demo" || got[name+"/assets/image.bin"] != "\x00\x01" || got[name+"/scripts/run.ps1"] != "fixture" {
		t.Fatal("unexpected ZIP entries", got)
	}
	if err := appdir.Junction(external, library.SkillPath("external")); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ name, target string }{
		{name, path}, {name, filepath.Join(dir, "inside.zip")}, {"external", filepath.Join(t.TempDir(), "external.zip")}, {"../unsafe", path},
	} {
		if _, err := exportSkillZip(t.Context(), test.name, test.target); err == nil {
			t.Fatal("unsafe export", test)
		}
	}
	cancelled, stop := context.WithCancel(t.Context())
	stop()
	empty := t.TempDir()
	if _, err := exportSkillZip(cancelled, name, filepath.Join(empty, "cancelled.zip")); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation", err)
	}
	if files, err := os.ReadDir(empty); err != nil || len(files) > 0 {
		t.Fatal("partial archive", files, err)
	}
	h := &resourceDialog{t: t}
	d := &Library{Runtime: &core.Runtime{}, Host: h}
	d.ExportSkill()
	if h.sheet == nil || h.sheet.Submit != "选择保存位置" || !h.sheet.Transient {
		t.Fatal("export command missing")
	}
}

func TestSkillUpdateReview(t *testing.T) {
	isolateResources(t)
	writeCatalog(t, &library.Library{Skills: []*library.Skill{{Name: "fixture"}}})
	// The isolated catalog contains no remote sources. Exercise the review
	// lifecycle with synthetic responses, never a live repository.
	h := &resourceDialog{t: t}
	d := &Library{Runtime: &core.Runtime{}, Host: h}
	d.CheckSkillUpdates()
	h.submit("开始检查")
	if h.sheet == nil || h.sheet.Submit != "重新检查" {
		t.Fatal("check result missing")
	}
	s := &library.Skill{Name: "fixture", Source: &library.Source{Kind: "github", Repo: "example/fixture"}, Commit: "111111111111"}
	c := library.SkillCheck{Name: s.Name, Status: "update", Commit: "222222222222", Message: "Version two", Error: "private", URL: "private"}
	v := checkedSkill(s, c)
	if !v.canUpdate() || v.check.Error != "" || v.check.URL != "" {
		t.Fatal("unsafe check result")
	}
	_, review, err := v.updated(nil, &library.EditedError{Name: s.Name})
	if err != nil || review == nil || !review.replace || v.replace {
		t.Fatal("edited version lacked separate confirmation", err)
	}
	d.showSkillUpdate(*review)
	if h.sheet.Submit != "备份后替换" {
		t.Fatal("missing backup step")
	}
	warning := &library.WarnedError{HeldUpdate: library.HeldUpdate{Name: s.Name, Seen: "review-v1", Report: &skillscan.Report{Findings: []skillscan.Finding{{File: "SKILL.md", Kind: "fixture", Level: skillscan.Warn, Text: "warning"}}}}}
	_, review, err = review.updated(nil, warning)
	if err != nil || review == nil || !review.canUpdate() || review.check.Held.Seen != "review-v1" || !review.replace {
		t.Fatal("lost review state", err)
	}
	d.showSkillUpdate(*review)
	if h.sheet.Submit != "确认警告并更新" {
		t.Fatal("warning skipped")
	}
	warning.Report.More = 1
	if review.canUpdate() {
		t.Fatal("allowed incomplete warnings")
	}
	for _, state := range []string{"unknown", "current", "gone"} {
		c.Status = state
		if checkedSkill(s, c).canUpdate() {
			t.Fatal("offered update", state)
		}
	}
	// The descriptor in the catalog is still local, so this stale report
	// must be rejected before any fetch.
	if _, _, err := v.update(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("ignored source change", err)
	}
	widgets.LoadDesign()
	if err := edit.WritePrivate(filepath.Join(library.SkillPath(s.Name), "SKILL.md"), []byte("# Sample")); err != nil {
		t.Fatal(err)
	}
	writeCatalog(t, &library.Library{Skills: []*library.Skill{s}})
	d.skillChecks = []skillCheck{v}
	d.editSkill(s.Name, "")
	tt := ui.NewTester(h.sheet.Body, 490, 600)
	if err := tt.Click("查看更新"); err != nil {
		t.Fatal(err)
	}
	if h.sheet.Submit != "更新技能" {
		t.Fatal("missing per-skill update")
	}
	tt = ui.NewTester(h.sheet.Body, 490, 420)
	if !tt.HasText("Version two") || !tt.HasText("111111111") || !tt.HasText("222222222") {
		t.Fatal("missing version comparison", tt.Texts())
	}
	if err := tt.Click("导出本地版"); err != nil || h.sheet.Title != "导出技能" {
		t.Fatal("missing export before update", err)
	}
}

func TestSkillConflictBatchReview(t *testing.T) {
	a, b := "conflict-one", "conflict-two"
	d, h := editorFixture(t, &library.Library{Skills: []*library.Skill{
		{Name: a, Agents: []string{"claude"}},
		{Name: b, Agents: []string{"claude"}},
	}})
	root := appdir.ClaudeDir()
	for _, file := range []string{"claude.exe", "settings.json"} {
		if err := edit.WritePrivate(filepath.Join(root, file), []byte("{}")); err != nil {
			t.Fatal(err)
		}
	}
	var agentDir string
	for _, target := range library.Targets() {
		if target.Agent != nil && target.Agent.ID == "claude" {
			agentDir = target.Skills
		}
	}
	if rel, err := filepath.Rel(root, agentDir); err != nil || !filepath.IsLocal(rel) {
		t.Fatal("fixture not isolated")
	}
	for _, name := range []string{a, b} {
		if err := edit.WritePrivate(filepath.Join(agentDir, name, "SKILL.md"), []byte("own")); err != nil {
			t.Fatal(err)
		}
		if err := edit.WritePrivate(filepath.Join(library.SkillPath(name), "SKILL.md"), []byte("managed")); err != nil {
			t.Fatal(err)
		}
	}
	d.Shelf.Data = readCatalog(t)
	d.SyncLibrary()
	h.submit("同步")
	clickAccount(t, h, "批量处理冲突")
	clickAccount(t, h, "全选匹配")
	h.sheet.SubmitLocal()
	path := filepath.Join(agentDir, b, "SKILL.md")
	if err := edit.WritePrivate(path, []byte("updated")); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted changed files", err)
	}
	for _, s := range readCatalog(t).Categories["技能"] {
		if !slices.Contains(s.Agents, "claude") {
			t.Fatal("changed first agent before completing checks")
		}
	}
	h.back(t)
	h.back(t)
	clickAccount(t, h, "批量处理冲突")
	clickAccount(t, h, "全选匹配")
	h.sheet.SubmitLocal()
	h.submit("确认处理")
	for _, s := range readCatalog(t).Categories["技能"] {
		if slices.Contains(s.Agents, "claude") {
			t.Fatal("did not withdraw assignment", s.Name)
		}
	}
}

func TestSkillOwnConflict(t *testing.T) {
	for _, useLibrary := range []bool{false, true} {
		t.Run(map[bool]string{false: "keep-agent", true: "use-library"}[useLibrary], func(t *testing.T) {
			isolateResources(t)
			widgets.LoadDesign()
			root := appdir.ClaudeDir()
			for _, file := range []string{"claude.exe", "settings.json"} {
				if err := edit.WritePrivate(filepath.Join(root, file), []byte("{}")); err != nil {
					t.Fatal(err)
				}
			}
			const name = "conflict-fixture"
			var agentDir string
			for _, target := range library.Targets() {
				if target.Agent != nil && target.Agent.ID == "claude" {
					agentDir = target.Skills
				}
			}
			if rel, err := filepath.Rel(root, agentDir); err != nil || !filepath.IsLocal(rel) {
				t.Fatal("expected isolated agent directory")
			}
			ownFile := filepath.Join(agentDir, name, "SKILL.md")
			content := "---\nname: " + name + "\ndescription: Sample\n---\n"
			if err := edit.WritePrivate(ownFile, []byte(content+"own")); err != nil {
				t.Fatal(err)
			}
			if err := edit.WritePrivate(filepath.Join(library.SkillPath(name), "SKILL.md"), []byte(content+"library")); err != nil {
				t.Fatal(err)
			}
			writeCatalog(t, &library.Library{Skills: []*library.Skill{{Name: name, Agents: []string{"claude"}}}})
			h := &resourceDialog{t: t}
			d := &Library{Runtime: &core.Runtime{}, Host: h}
			d.Shelf.Data = readCatalog(t)
			d.SyncLibrary()
			h.submit("同步")
			if h.sheet == nil || h.sheet.Title != "同步结果" {
				t.Fatal("sync report missing")
			}
			tt := ui.NewTester(h.sheet.Body, 460, 380)
			if err := tt.Click("claude  " + name); err != nil {
				t.Fatal("no action on own conflict", err)
			}
			if h.sheet.Title != "处理技能冲突" {
				t.Fatal("conflict form missing")
			}
			tt = ui.NewTester(h.sheet.Body, 460, 380)
			if useLibrary {
				if err := tt.Click("冲突处理 使用资源库版"); err != nil {
					t.Fatal(err)
				}
				if err := edit.WritePrivate(ownFile, []byte(content+"newer")); err != nil {
					t.Fatal(err)
				}
				if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
					t.Fatal("accepted changed copy", err)
				}
				if err := edit.WritePrivate(ownFile, []byte(content+"own")); err != nil {
					t.Fatal(err)
				}
			}
			h.submit("确认处理")
			catalog, err := storedLibrary()
			if err != nil || len(catalog.Skills) != 1 || slices.Contains(catalog.Skills[0].Agents, "claude") != useLibrary {
				t.Fatal("wrong assignment", err)
			}
			expected := "own"
			if useLibrary {
				expected = "library"
			}
			if b, err := os.ReadFile(ownFile); err != nil || string(b) != content+expected {
				t.Fatal("wrong Agent version", string(b), err)
			}
			if useLibrary {
				found := false
				err := filepath.WalkDir(library.BackupDir(), func(path string, e fs.DirEntry, err error) error {
					if err != nil {
						return err
					}
					if !e.IsDir() && strings.EqualFold(e.Name(), "SKILL.md") {
						b, err := os.ReadFile(path)
						if err != nil {
							return err
						}
						found = found || string(b) == content+"own"
					}
					return nil
				})
				if err != nil || !found {
					t.Fatal("missing original Agent backup", err)
				}
			}
		})
	}
}
