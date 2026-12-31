package resources

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

func TestExternalSetPreviewAndSyncGuard(t *testing.T) {
	path := filepath.Join(t.TempDir(), "linked.md")
	set := library.InstrSet{ID: "linked", Name: "linked", File: path, On: true}
	saved := &library.Library{Instructions: library.Instructions{Each: true, Sets: []library.InstrSet{set}}}
	d, h := editorFixture(t, saved)
	if err := edit.WritePrivate(path, []byte("first")); err != nil {
		t.Fatal(err)
	}
	lib := readCatalog(t)
	d.Shelf.Data = lib
	d.editInstructions(set.ID)
	if editorView(h.sheet).HasText("first") {
		t.Fatal("unexpected body in assignment form")
	}
	groupTestClick(t, editorView(h.sheet), "查看外部指令")
	if !editorView(h.sheet).HasText("first") || h.sheet.Apply != nil {
		t.Fatal("missing read-only external preview", editorView(h.sheet).Texts())
	}
	if err := edit.WritePrivate(path, []byte("second")); err != nil {
		t.Fatal(err)
	}
	diff, err := lib.sourceChanges(t.Context())
	if err != nil || len(diff.files) != 1 || diff.files[0].path != path || diff.catalog {
		t.Fatal("wrong changes", diff, err)
	}
	d.SyncLibrary()
	if !strings.Contains(strings.Join(editorView(h.sheet).Texts(), " "), path) {
		t.Fatal("missing sync preview")
	}
	if err := edit.WritePrivate(path, []byte("new edit")); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("confirmed stale source")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "new edit" {
		t.Fatal("edited source overwritten")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	d.SyncLibrary()
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("accepted missing file")
	}
	if err := readCatalog(t).checkSyncSources(t.Context(), diff); err == nil {
		t.Fatal("reloading bypassed missing external file check")
	}
	saved.AutoUpdateSkills = true
	writeCatalog(t, saved)
	if err := lib.checkSyncSources(t.Context(), diff); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted stale catalog", err)
	}
	d.SyncLibrary()
	if h.sheet.Submit != "重新加载资源库" || h.sheet.Apply != nil {
		t.Fatal("retry would keep using the outdated catalog")
	}
}

func TestExternalChangeDefersBackgroundAndInvalidatesPreview(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source.md")
	set := library.InstrSet{ID: "local", File: path, On: true}
	d, h := editorFixture(t, &library.Library{Instructions: library.Instructions{Each: true, Sets: []library.InstrSet{set}}})
	stamp := time.Unix(1700000000, 0)
	write := func(body string) {
		t.Helper()
		if err := edit.WritePrivate(path, []byte(body)); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	write("first")
	d.Section = "Library"
	d.Shelf.Data = readCatalog(t)
	d.TrackResourceReview(false)
	calls := 0
	woken := func() (*library.Result, error) {
		calls++
		return nil, nil
	}
	write("other")
	r := d.syncDue(t.Context(), woken)
	if calls != 0 || r.pending == nil || len(r.pending.files) != 1 || r.review != d.Shelf.Data {
		t.Fatal("background sync ignored a same-size file edit with a restored timestamp")
	}
	d.SyncLibrary()
	write("again")
	if _, err := h.sheet.Apply(t.Context()); err == nil || !strings.Contains(err.Error(), "重新检查") {
		t.Fatal("accepted a second same-size edit", err)
	}
	groupTestClick(t, editorView(h.sheet), "重新检查")
	if !editorView(h.sheet).HasText("外部文件变化") {
		t.Fatal("new preview missing changes")
	}
	d.Shelf.Data = readCatalog(t)
	d.TrackResourceReview(true)
	d.syncDue(t.Context(), woken)
	d.selection = &resourceSelection{}
	d.TrackResourceReview(false)
	d.syncDue(t.Context(), woken)
	if calls != 0 {
		t.Fatal("synced during review or selection")
	}
	d.selection = nil
	d.TrackResourceReview(false)
	r = d.syncDue(t.Context(), woken)
	if calls != 0 || r.pending == nil || len(r.pending.files) != 1 {
		t.Fatal("reloading acknowledged the unconfirmed preview")
	}
	d.SyncLibrary()
	h.submit("同步")
	d.Shelf.Data = readCatalog(t)
	d.TrackResourceReview(false)
	d.syncDue(t.Context(), woken)
	if calls != 1 {
		t.Fatal("automatic sync did not resume")
	}
}

func TestReturnManagedSkill(t *testing.T) {
	name := "first"
	dir := filepath.Join(t.TempDir(), name)
	d, h := editorFixture(t, &library.Library{Skills: []*library.Skill{{Name: name, Home: &library.SkillHome{Dir: dir, Entries: []library.HomeEntry{{Agent: "claude", Path: dir}}}}}})
	source := filepath.Join(library.SkillPath(name), "SKILL.md")
	if err := edit.WritePrivate(source, []byte("original")); err != nil {
		t.Fatal(err)
	}
	lib := readCatalog(t)
	row := onlyRow(t, lib, "技能")
	if !row.returnable {
		t.Fatal("missing return action")
	}
	d.returnSkill(lib, row)
	if err := edit.WritePrivate(filepath.Join(dir, "other"), []byte("occupied")); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("accepted occupied destination")
	}
	if err := os.Remove(filepath.Join(dir, "other")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := edit.WritePrivate(source, []byte("edited")); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted changed files", err)
	}
	d.returnSkill(lib, row)
	h.submit("归还原位置")
	if data, err := os.ReadFile(filepath.Join(dir, "SKILL.md")); err != nil || string(data) != "edited" {
		t.Fatal("missing original", err)
	}
	fresh := readCatalog(t)
	if len(fresh.Categories["技能"])+len(fresh.Categories[trashKind]) != 0 {
		t.Fatal("skill still managed or in trash")
	}
}

func TestRemoteClientScope(t *testing.T) {
	server := &library.Server{Name: "probe", Command: "mock", Transport: "stdio", Agents: []string{"claude", "codex"}}
	d, h := editorFixture(t, &library.Library{RemoteAgents: []string{"codex"}, MCP: []*library.Server{server}})
	local := slices.ContainsFunc(library.Targets(), func(t *library.Target) bool { return t.Agent != nil && t.Agent.ID == "codex" })
	lib := readCatalog(t)
	d.hubSettings(lib)
	groupTestClick(t, editorView(h.sheet), "codex")
	if !strings.Contains(strings.Join(editorView(h.sheet).Texts(), ""), "probe") {
		t.Fatal("missing affected assignment")
	}
	h.submit("应用")
	fresh := readCatalog(t)
	agents := onlyRow(t, fresh, "MCP 服务").Agents
	if len(fresh.remote) != 0 || !slices.Contains(agents, "claude") || slices.Contains(agents, "codex") != local {
		t.Fatal("wrong remote removal scope", fresh.remote, agents)
	}
}
