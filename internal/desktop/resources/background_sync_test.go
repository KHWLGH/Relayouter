package resources

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/gitrepo/repotest"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/memory"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

func TestBackgroundResourceWorktrees(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("requires Git")
	}
	// Git prints the long path even when TEMP contains an 8.3 alias.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	main, linked := filepath.Join(root, "main"), filepath.Join(root, "work tree")
	project := &library.Project{Dir: filepath.Join(main, "src"), Instr: "Write project tests", InstrAgents: []string{"codex"}}
	d, host := editorFixture(t, &library.Library{Projects: []*library.Project{project}})
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	run := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), git, args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	run("init", "--quiet", main)
	repotest.Put(t, filepath.Join(project.Dir, "keep.txt"), "worktree fixture")
	run("-C", main, "add", "src")
	run("-C", main, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-qm", "initial")
	run("-C", main, "worktree", "add", "--detach", linked, "HEAD")
	target := filepath.Join(linked, "src")
	back := &library.Project{Dir: target, InstrAgents: project.InstrAgents}
	delta, err := worktreeChanges(t.Context(), []*library.Project{back})
	if err != nil || !slices.Equal(delta, []worktreeChange{{path: project.Dir, add: true}}) {
		t.Fatal("missed main checkout from linked project", delta, err)
	}
	alias := filepath.Join(root, "alias")
	if err := appdir.Junction(linked, alias); err != nil {
		t.Fatal(err)
	}
	back.Dir = filepath.Join(alias, "src")
	if viaAlias, err := worktreeChanges(t.Context(), []*library.Project{back}); err != nil || !slices.Equal(viaAlias, delta) {
		t.Fatal("junction counted as another checkout", viaAlias, err)
	}
	project.MainOnly = true
	if changes, err := worktreeChanges(t.Context(), []*library.Project{project}); err != nil || len(changes) != 0 {
		t.Fatal("local-only project followed checkout", changes, err)
	}
	project.MainOnly = false
	d.Shelf.Data = readCatalog(t)
	d.SyncLibrary()
	if !editorView(host.sheet).HasText("关联工作树变化") {
		t.Fatal("manual preview omitted worktree")
	}
	preview := host.sheet
	run("-C", main, "worktree", "remove", linked)
	if _, err := preview.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale worktree preview accepted", err)
	}
	run("-C", main, "worktree", "add", "--detach", linked, "HEAD")
	check := func() {
		t.Helper()
		r := d.syncDue(t.Context(), library.Woken)
		if len(r.issues) > 0 || !slices.Contains(r.updated, "Git 工作树") {
			t.Fatal("failed to update worktrees", r)
		}
		if r := d.syncDue(t.Context(), library.Woken); len(r.issues)+len(r.updated) != 0 {
			t.Fatal("repeated sync on unchanged tree", r)
		}
	}
	check()
	if data, err := os.ReadFile(filepath.Join(target, "AGENTS.md")); err != nil || !strings.Contains(string(data), project.Instr) {
		t.Fatal("missing linked project instructions", err)
	}
	run("-C", main, "worktree", "remove", linked)
	check()
	if saved, err := storedLibrary(); err != nil || len(saved.Projects[0].Trees) > 0 {
		t.Fatal("removed tree still registered", err)
	}
}

func TestBackgroundResourceWakeAndPause(t *testing.T) {
	d, _ := editorFixture(t, &library.Library{})
	calls := 0
	wake := func() (*library.Result, error) {
		calls++
		return &library.Result{Problems: []library.Problem{{Unfit: true}, {Own: true}}}, nil
	}
	d.PauseResourceSync.Store(true)
	d.syncDue(t.Context(), wake)
	d.PauseResourceSync.Store(false)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	d.syncDue(ctx, wake)
	trashMu.Lock()
	d.syncDue(t.Context(), wake)
	trashMu.Unlock()
	if calls != 0 {
		t.Fatal("ran while paused, cancelled, or recycling")
	}
	r := d.syncDue(t.Context(), wake)
	if calls != 1 || !slices.Contains(r.updated, "WSL 补同步") || len(r.issues) != 1 || !strings.Contains(r.issues[0], "1 项") {
		t.Fatal("wrong wake report", calls, r)
	}
}

func TestBackgroundResourcePublishDue(t *testing.T) {
	d, _ := editorFixture(t, &library.Library{})
	text := "Always build the local fixture"
	if _, _, err := memory.Save(memory.Input{Text: &text}, memory.FromAgent, nil, nil); err != nil {
		t.Fatal(err)
	}
	if r := d.syncDue(t.Context(), library.Woken); !slices.Contains(r.updated, "记忆摘要") || len(r.issues) > 0 {
		t.Fatal("due memory not published", r)
	}
	more := "Open the second report"
	if _, _, err := memory.Save(memory.Input{Text: &more}, memory.FromAgent, nil, nil); err != nil {
		t.Fatal(err)
	}
	if r := d.syncDue(t.Context(), library.Woken); len(r.updated)+len(r.issues) != 0 {
		t.Fatal("republished before due", r)
	}
	if digest, err := memory.Digest("codex"); err != nil || !strings.Contains(digest, text) || strings.Contains(digest, more) {
		t.Fatal("wrong digest", err)
	}
}
