package resources

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

func skillCopiesFixture(t *testing.T) (*Library, *resourceDialog, map[string]string) {
	t.Helper()
	d, h, _ := skillManagerFixture(t)
	root, err := os.UserHomeDir()
	if err != nil || root != appdir.CodexHome() || root != appdir.ClaudeDir() {
		t.Fatal("expected isolated profile", err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(root, ".claude"))
	t.Setenv("CODEX_HOME", filepath.Join(root, ".codex"))
	for _, file := range []string{".claude/claude.exe", ".claude/settings.json", ".codex/codex.exe", ".codex/config.toml"} {
		if err := edit.WritePrivate(filepath.Join(root, file), nil); err != nil {
			t.Fatal(err)
		}
	}
	paths := map[string]string{
		"library": library.SkillPath("delta"),
		"claude":  filepath.Join(root, ".claude", "skills", "delta"),
		"codex":   filepath.Join(root, ".codex", "skills", "delta"),
	}
	for agent, dir := range paths {
		writeFixtureSkill(t, dir, "delta", "body-"+agent)
	}
	if err := edit.WritePrivate(filepath.Join(paths["codex"], "data.bin"), []byte{0, 1}); err != nil {
		t.Fatal(err)
	}
	d.skillManagement(readCatalog(t))
	groupTestClick(t, groupTestView(h.sheet), "发现本机资源")
	h.submit("开始扫描")
	groupTestClick(t, groupTestView(h.sheet), "同名技能副本")
	groupTestClick(t, groupTestView(h.sheet), "delta")
	return d, h, paths
}

func TestSkillCopiesMerge(t *testing.T) {
	for _, keep := range []string{"claude", "library"} {
		t.Run(keep, func(t *testing.T) {
			d, h, paths := skillCopiesFixture(t)
			v := groupTestView(h.sheet)
			for _, path := range paths {
				if !v.HasText(path) {
					t.Fatal("missing unassigned copy", v.Texts())
				}
			}
			groupTestClick(t, v, "查看差异 claude")
			diff := strings.Join(groupTestView(h.sheet).Texts(), " ")
			if !strings.Contains(diff, "SKILL.md") || !strings.Contains(diff, "- body-library") || !strings.Contains(diff, "+ body-claude") {
				t.Fatal("missing lines", diff)
			}
			h.back(t)
			groupTestClick(t, groupTestView(h.sheet), "查看差异 codex")
			diff = strings.Join(groupTestView(h.sheet).Texts(), " ")
			if !strings.Contains(diff, "data.bin") || !strings.Contains(diff, "二进制") {
				t.Fatal("missing binary diff", diff)
			}
			h.back(t)
			button := "使用资源库版"
			if keep == "claude" {
				button = "使用副本 claude"
			}
			groupTestClick(t, groupTestView(h.sheet), button)
			text := strings.Join(groupTestView(h.sheet).Texts(), " ")
			if !strings.Contains(text, "claude") || !strings.Contains(text, "codex") || !strings.Contains(text, "备份") {
				t.Fatal("missing merge impact", text)
			}
			d.skillChecks = []skillCheck{{}}
			h.submit("确认合并")
			if h.sheet.Title != "同步结果" || d.skillChecks != nil {
				t.Fatal("missing refresh or sync report")
			}
			for id, dir := range paths {
				content, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
				if err != nil || !strings.Contains(string(content), "body-"+keep) {
					t.Fatal("wrong merged copy", id, string(content), err, groupTestView(h.sheet).Texts())
				}
				if id == "library" && keep == "library" {
					continue
				}
				backups, err := filepath.Glob(filepath.Join(library.BackupDir(), "*", id, "skills", "delta", "SKILL.md"))
				if err != nil || !slices.ContainsFunc(backups, func(path string) bool {
					b, err := os.ReadFile(path)
					return err == nil && strings.Contains(string(b), "body-"+id)
				}) {
					t.Fatal("missing backup", id, err)
				}
			}
		})
	}
}

func TestSkillCopiesRevalidateAllDirectories(t *testing.T) {
	d, h, paths := skillCopiesFixture(t)
	lib := readCatalog(t)
	plan, err := lib.skillCopies(t.Context(), "delta")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lib.mergeSkillCopies(t.Context(), plan, t.TempDir()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted unlisted path", err)
	}
	groupTestClick(t, groupTestView(h.sheet), "使用副本 claude")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := h.sheet.Apply(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("ignored cancellation", err)
	}
	// The third copy's binary differs in bytes alone. Neither a text
	// diff nor the latest modification time can detect this change.
	path := filepath.Join(paths["codex"], "data.bin")
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte{0, 2}, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, fi.ModTime(), fi.ModTime()); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("ignored changed binary", err)
	}
	if _, err := lib.current(); err != nil {
		t.Fatal("stale merge changed catalog", err)
	}
	d.skillSettings(lib, "delta")
	groupTestClick(t, groupTestView(h.sheet), "同名技能副本")
	groupTestClick(t, groupTestView(h.sheet), "使用资源库版")
	saved, err := storedLibrary()
	if err != nil {
		t.Fatal(err)
	}
	saved.Skills[0].Note = "changed"
	writeCatalog(t, saved)
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("ignored changed catalog", err)
	}
	for id, dir := range paths {
		b, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
		if err != nil || !strings.Contains(string(b), "body-"+id) {
			t.Fatal("stale merge overwrote", id, err)
		}
	}
}

func TestSkillCopyDiffPrivateAndTruncated(t *testing.T) {
	sheet := skillDiffSheet("delta", "claude", []library.FileDiff{
		{Path: ".env", Lines: []library.DiffLine{{Op: "+", Text: "private-fixture"}}},
		{Path: "readme.md", Lines: []library.DiffLine{{Op: "-", Text: "https://user:private-fixture@example.invalid"}, {Op: "…"}, {Op: "+", Text: "new line"}}, Cut: true},
	})
	text := strings.Join(groupTestView(sheet).Texts(), " ")
	if strings.Contains(text, "private-fixture") || !strings.Contains(text, "+ new line") || !strings.Contains(text, "差异过长") || !sheet.Back {
		t.Fatal("unsafe or incomplete diff", text)
	}
}
