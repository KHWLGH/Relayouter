package resources

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/memory"
	"github.com/yetone/magpie/internal/settings"
)

func TestSourceBaselineColdStart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private-location", "private-source.md")
	set := library.InstrSet{ID: "linked", Name: "private-label", File: path}
	saved := &library.Library{Instructions: library.Instructions{Active: set.ID, Sets: []library.InstrSet{set}}}
	d, h := editorFixture(t, saved)
	write := func(body string) {
		t.Helper()
		if err := edit.WritePrivate(path, []byte(body)); err != nil {
			t.Fatal(err)
		}
		at := time.Unix(1700000000, 0)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	write("private-body-a")
	before, err := libraryBytes()
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	wake := func() (*library.Result, error) {
		calls++
		return nil, nil
	}
	if r := d.syncDue(t.Context(), wake); calls != 1 || r.pending != nil || len(r.issues) != 0 {
		t.Fatal("legacy library did not initialize on first tick", r)
	}
	if after, err := libraryBytes(); err != nil || !bytes.Equal(before, after) {
		t.Fatal("initializing review changed library.json", err)
	}
	file := filepath.Join(settings.Dir(), sourceBaselineFile)
	initial, err := os.ReadFile(file)
	if err != nil || len(initial) == 0 || bytes.Contains(initial, []byte("private-")) || bytes.Contains(initial, []byte("linked")) {
		t.Fatal("missing or non-private source baseline", err)
	}
	write("private-body-b")
	saved.AutoUpdateSkills = true
	writeCatalog(t, saved)
	text := "Publish only after review"
	if _, _, err := memory.Save(memory.Input{Text: &text}, memory.FromAgent, nil, nil); err != nil {
		t.Fatal(err)
	}
	restarted := &Library{Runtime: d.Runtime, Host: h}
	checkPending := func() {
		t.Helper()
		r := restarted.syncDue(t.Context(), wake)
		if calls != 1 || r.pending == nil || len(r.pending.files) != 1 || r.pending.files[0].path != path ||
			len(r.updated)+len(r.issues) != 0 {
			t.Fatal("unobserved library bypassed review", r)
		}
	}
	checkPending()
	restarted.Section = "Library"
	restarted.Shelf.Data = readCatalog(t)
	restarted.TrackResourceReview(false)
	restarted.Shelf.Stale = true
	restarted.TrackResourceReview(false)
	checkPending()
	restarted.Shelf.Data = readCatalog(t)
	if changes := restarted.Shelf.Data.changes.Data; changes == nil || len(changes.files) != 1 {
		t.Fatal("reload lost the initial change notice")
	}
	if after, err := os.ReadFile(file); err != nil || !bytes.Equal(initial, after) {
		t.Fatal("reload advanced the baseline", err)
	}
	restarted.SyncLibrary()
	if !editorView(h.sheet).HasText("外部文件变化") {
		t.Fatal("manual review did not show the pending edit")
	}
	h.submit("同步")
	if r := d.syncDue(t.Context(), wake); calls != 2 || r.pending != nil || !slices.Contains(r.updated, "记忆摘要") {
		t.Fatal("confirmed changes did not release background work", r)
	}
}

func TestSourceBaselineEditorSaves(t *testing.T) {
	external := filepath.Join(t.TempDir(), "external.md")
	set := library.InstrSet{ID: "external", File: external}
	d, h := editorFixture(t, &library.Library{
		Instructions: library.Instructions{Sets: []library.InstrSet{set}},
		Skills:       []*library.Skill{{Name: "local"}},
	})
	for _, path := range []string{external, skillSourcePath("local"), instructionPath("default")} {
		if err := edit.WritePrivate(path, []byte("original\r\n")); err != nil {
			t.Fatal(err)
		}
	}
	role := library.Subagent{Name: "reviewer", Description: "review", Prompt: "original"}
	if err := libraryResult(library.SaveSubagent("", role)); err != nil {
		t.Fatal(err)
	}
	d.Shelf.Data = readCatalog(t)
	d.editInstructions("")
	enterEditorText(t, editorView(h.sheet), "指令内容", "shared edit")
	h.submit("")
	d.editResource("子 Agent", role.Name)
	enterEditorText(t, editorView(h.sheet), "内容", "role edit")
	h.submit("")
	wake := func() (*library.Result, error) { return nil, nil }
	if r := d.syncDue(t.Context(), wake); r.pending != nil || len(r.issues) != 0 {
		t.Fatal("editor saves blocked background sync", r)
	}
	if err := edit.WritePrivate(external, []byte("still needs review")); err != nil {
		t.Fatal(err)
	}
	d.editSkill("local", "")
	enterEditorText(t, editorView(h.sheet), "SKILL.md", "edited\nline")
	h.submit("")
	if r := d.syncDue(t.Context(), wake); r.pending == nil || len(r.pending.files) != 1 || r.pending.files[0].path != external {
		t.Fatal("skill save must acknowledge just SKILL.md", r)
	}
}

func TestSourceBaselineSkillHeaderAndBody(t *testing.T) {
	editorFixture(t, &library.Library{Skills: []*library.Skill{{Name: "large"}, {Name: "custom", Note: "personal"}}})
	body := "---\r\ndescription: From header\r\n---\r\n" + strings.Repeat("x", 70<<10)
	for _, name := range []string{"large", "custom"} {
		if err := edit.WritePrivate(skillSourcePath(name), []byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	rows := readCatalog(t).Categories["技能"]
	if rows[0].Note != "From header" || rows[1].Note != "personal" {
		t.Fatal("wrong description or personal note")
	}
	path := skillSourcePath("large")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := edit.WritePrivate(path, []byte(body[:len(body)-1]+"y")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if changes := readCatalog(t).changes.Data; len(changes.files) != 1 || changes.files[0].path != path {
		t.Fatal("a change beyond the header limit was missed")
	}
}

func TestSourceBaselineLegacySubagent(t *testing.T) {
	d, _ := editorFixture(t, &library.Library{})
	role := library.Subagent{Name: "reviewer", Description: "review", Prompt: "original"}
	if err := libraryResult(library.SaveSubagent("", role)); err != nil {
		t.Fatal(err)
	}
	path := subagentPath(&role)
	if err := edit.WritePrivate(path, []byte("---\nname: reviewer\ndescription: review\n---\nchanged")); err != nil {
		t.Fatal(err)
	}
	r := d.syncDue(t.Context(), func() (*library.Result, error) {
		t.Fatal("ignored the file hash from the old catalog")
		return nil, nil
	})
	if r.pending == nil || len(r.pending.files) != 1 || r.pending.files[0].path != path {
		t.Fatal("legacy file edit missing", r)
	}
}

func TestSourceBaselineEmptyLibrary(t *testing.T) {
	d, _ := editorFixture(t, &library.Library{Skills: []*library.Skill{{Name: "last"}}})
	dir := settings.Dir()
	for _, empty := range []sourceBaseline{nil, {}} {
		if err := empty.write(dir); err != nil {
			t.Fatal(err)
		}
		if got, err := readSourceBaseline(dir); err != nil || got == nil || len(got) != 0 {
			t.Fatal("empty baseline did not round trip", got, err)
		}
	}
	if err := edit.WritePrivate(skillSourcePath("last"), []byte("# Last skill")); err != nil {
		t.Fatal(err)
	}
	lib := readCatalog(t)
	if err := lib.remove("技能", onlyRow(t, lib, "技能")); err != nil {
		t.Fatal(err)
	}
	// The implicit default set may still be watched in an empty library.
	fresh := readCatalog(t)
	if fresh.sourceIssue != "" || len(fresh.changes.Data.files) != 0 {
		t.Fatal("removing the last skill left a pending review", fresh.sourceIssue)
	}
	saved, err := readSourceBaseline(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := saved[sourceKey(skillSourcePath("last"))]; exists {
		t.Fatal("removed source retained its stamp")
	}
	calls := 0
	r := d.syncDue(t.Context(), func() (*library.Result, error) {
		calls++
		return nil, nil
	})
	if calls != 1 || r.pending != nil || len(r.issues) != 0 {
		t.Fatal("empty library blocked background work", r)
	}
	if err := edit.WritePrivate(filepath.Join(dir, sourceBaselineFile), []byte("null")); err != nil {
		t.Fatal(err)
	}
	if _, err := readSourceBaseline(dir); err == nil {
		t.Fatal("accepted null as an empty object")
	}
}

func TestSourceBaselineCorruptRecord(t *testing.T) {
	d, h := editorFixture(t, &library.Library{})
	path := instructionPath("default")
	if err := edit.WritePrivate(path, []byte("check before syncing")); err != nil {
		t.Fatal(err)
	}
	if err := edit.WritePrivate(filepath.Join(settings.Dir(), sourceBaselineFile), []byte("{")); err != nil {
		t.Fatal(err)
	}
	calls := 0
	wake := func() (*library.Result, error) {
		calls++
		return nil, nil
	}
	d.Shelf.Data = readCatalog(t)
	if r := d.syncDue(t.Context(), wake); calls != 0 || len(r.issues) == 0 {
		t.Fatal("corrupt record was silently reset", r)
	}
	d.SyncLibrary()
	if !editorView(h.sheet).HasText("外部文件变化") {
		t.Fatal("record repair skipped source review")
	}
	h.submit("同步")
	if r := d.syncDue(t.Context(), wake); calls != 1 || r.pending != nil || len(r.issues) != 0 {
		t.Fatal("manual review did not repair the record", r)
	}
}

func TestSourceBaselineNoPartialBackgroundScan(t *testing.T) {
	set := library.InstrSet{ID: "remote", File: `\\wsl.localhost\offline\rules.md`}
	d, _ := editorFixture(t, &library.Library{Instructions: library.Instructions{Sets: []library.InstrSet{set}}})
	r := d.syncDue(t.Context(), func() (*library.Result, error) {
		t.Fatal("a skipped network source authorized a full sync")
		return nil, nil
	})
	if len(r.issues) == 0 {
		t.Fatal("missing reason for deferred network source")
	}
}
