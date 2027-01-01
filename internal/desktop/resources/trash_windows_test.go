package resources

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func isolateResources(t *testing.T) {
	t.Helper()
	root := testenv.IsolateAccounts(t)
	t.Setenv("PATH", root)
	if appdir.CodexHome() != root || appdir.ClaudeDir() != root {
		t.Fatal("expected temporary agent directories")
	}
}

func writeCatalog(t *testing.T, l *library.Library) {
	t.Helper()
	b, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	if err = edit.WritePrivate(filepath.Join(settings.Dir(), "library.json"), b); err != nil {
		t.Fatal(err)
	}
}

func readCatalog(t *testing.T) *ResourceLibrary {
	t.Helper()
	lib, err := ReadLibrary(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if lib.trashError != "" {
		t.Fatal(lib.trashError)
	}
	return lib
}

func onlyRow(t *testing.T, lib *ResourceLibrary, kind string) Resource {
	t.Helper()
	rows := lib.Categories[kind]
	if len(rows) != 1 {
		t.Fatalf("expected one %s, got %d", kind, len(rows))
	}
	return rows[0]
}

func TestTrashSkillAndProject(t *testing.T) {
	isolateResources(t)
	dir := t.TempDir()
	const name = "example"
	file := filepath.Join(library.SkillPath(name), "SKILL.md")
	if err := edit.WritePrivate(file, []byte("# Test\n")); err != nil {
		t.Fatal(err)
	}
	p := &library.Project{Dir: dir, Copy: true, Skills: map[string][]string{name: {"claude"}}}
	writeCatalog(t, &library.Library{Skills: []*library.Skill{{Name: name, Note: "note", Agents: []string{"offline"}}}, Projects: []*library.Project{p}, SkillGroups: []*library.SkillGroup{{Name: "review", Skills: []string{name}}}})
	lib := readCatalog(t)
	if err := lib.remove("技能", onlyRow(t, lib, "技能")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("skill remained active", err)
	}
	lib = readCatalog(t)
	if len(lib.projects[0].Skills) != 0 {
		t.Fatal("project retained assignment")
	}
	row := onlyRow(t, lib, trashKind)
	if err := edit.WritePrivate(file, []byte("occupied")); err != nil {
		t.Fatal(err)
	}
	if err := lib.restore(row, true); err == nil {
		t.Fatal("overwrote an existing folder")
	}
	if b, _ := os.ReadFile(file); string(b) != "occupied" {
		t.Fatal("changed conflicting file")
	}
	if err := os.Rename(filepath.Dir(file), filepath.Join(dir, "occupied")); err != nil {
		t.Fatal(err)
	}
	if err := lib.restore(row, true); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(file); string(b) != "# Test\n" {
		t.Fatal("lost skill contents")
	}
	saved, err := storedLibrary()
	if err != nil || len(saved.Skills) != 1 || saved.Skills[0].Note != "note" || !slices.Equal(saved.Skills[0].Agents, []string{"offline"}) || len(saved.SkillGroups) != 1 || !slices.Equal(saved.Projects[0].Skills[name], []string{"claude"}) {
		t.Fatal("lost skill or project metadata", err)
	}
	lib = readCatalog(t)
	if len(lib.Categories[trashKind]) != 0 {
		t.Fatal("restored entry still listed")
	}
	if err := lib.remove("项目", onlyRow(t, lib, "项目")); err != nil {
		t.Fatal(err)
	}
	lib = readCatalog(t)
	if len(lib.projects) != 0 || len(lib.Categories[trashKind]) != 0 {
		t.Fatal("project was not just unlisted")
	}
	for _, path := range []string{filepath.Join(dir, "occupied", "SKILL.md"), filepath.Join(dir, library.ProjectSkillsDir("claude"), name, "SKILL.md")} {
		if _, err := os.Stat(path); err != nil {
			t.Fatal("unlisting removed project files", err)
		}
	}
}

func TestTrashExternalJunction(t *testing.T) {
	isolateResources(t)
	source := t.TempDir()
	marker := filepath.Join(source, "SKILL.md")
	if err := edit.WritePrivate(marker, []byte("external")); err != nil {
		t.Fatal(err)
	}
	link := library.SkillPath("linked")
	if err := os.MkdirAll(filepath.Dir(link), 0700); err != nil {
		t.Fatal(err)
	}
	if err := appdir.Junction(source, link); err != nil {
		t.Fatal(err)
	}
	writeCatalog(t, &library.Library{Skills: []*library.Skill{{Name: "linked", Home: &library.SkillHome{}, Source: &library.Source{Kind: "folder", Dir: source}}}})
	for _, restore := range []bool{true, false} {
		lib := readCatalog(t)
		row := onlyRow(t, lib, "技能")
		if !row.external {
			t.Fatal("junction not recognized")
		}
		if err := lib.remove("技能", row); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(link); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("link remains active")
		}
		lib = readCatalog(t)
		removed := onlyRow(t, lib, trashKind)
		if restore {
			away := filepath.Join(t.TempDir(), "offline")
			if err := os.Rename(source, away); err != nil {
				t.Fatal(err)
			}
			if err := lib.restore(removed, true); err == nil {
				t.Fatal("restored a dangling link")
			}
			if _, err := os.Lstat(link); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("failed restore left the link in the library")
			}
			if err := os.Rename(away, source); err != nil {
				t.Fatal(err)
			}
			if err := lib.restore(removed, true); err != nil {
				t.Fatal(err)
			}
			if target, err := os.Readlink(link); err != nil || target != source {
				t.Fatal("link was not restored", target, err)
			}
		} else if err := lib.purge(removed); err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(marker); err != nil || string(b) != "external" {
			t.Fatal("external folder changed", err)
		}
	}
	if len(readCatalog(t).Categories[trashKind]) != 0 {
		t.Fatal("purged entry remains")
	}
}

func TestTrashInstructionSet(t *testing.T) {
	isolateResources(t)
	const id = "mixed rules"
	set := library.InstrSet{ID: id, Name: "Example", On: true, Subs: []string{"a/rule.md", "b/rule.md"}, SubLocked: []string{"b/rule.md"}}
	root := filepath.Join(library.Dir(), "instruction-sets")
	files := map[string]string{filepath.Join(root, id+".md"): "primary", filepath.Join(root, id, "a", "rule.md"): "alpha", filepath.Join(root, id, "b", "rule.md"): "beta"}
	for path, value := range files {
		if err := edit.WritePrivate(path, []byte(value)); err != nil {
			t.Fatal(err)
		}
	}
	writeCatalog(t, &library.Library{Instructions: library.Instructions{Active: id, Agents: []string{"test-agent"}, Sets: []library.InstrSet{set, {ID: "another", Name: "Other"}}}})
	lib := readCatalog(t)
	rows := lib.Categories["指令集"]
	if len(rows) != 3 || rows[1].disabled || !slices.Contains(rows[1].Agents, "test-agent") {
		t.Fatal("legacy active set and inherited agents were not normalized")
	}
	if err := lib.remove("指令集", rows[0]); err == nil {
		t.Fatal("removed default set")
	}
	if err := lib.remove("指令集", rows[1]); err != nil {
		t.Fatal(err)
	}
	for path := range files {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("instruction file left behind")
		}
	}
	lib = readCatalog(t)
	if err := lib.restore(onlyRow(t, lib, trashKind), true); err != nil {
		t.Fatal(err)
	}
	saved, err := storedLibrary()
	if err != nil || len(saved.Instructions.Sets) != 3 || !reflect.DeepEqual(saved.Instructions.Sets[1], set) {
		t.Fatal("set order, activation or locks lost", err)
	}
	for path, value := range files {
		if b, err := os.ReadFile(path); err != nil || string(b) != value {
			t.Fatal("set file was not restored", path, err)
		}
	}
	lib = readCatalog(t)
	if err := lib.assignSet(id, nil); err != nil {
		t.Fatal(err)
	}
	if len(readCatalog(t).Categories["指令集"][1].Agents) != 0 {
		t.Fatal("unassignment granted the set to everyone")
	}
}

func TestTrashCredentialsConflictAndStaleRevision(t *testing.T) {
	isolateResources(t)
	const secret = "synthetic-private-test-value"
	server := &library.Server{Name: "example", Transport: "http", URL: "https://example.invalid/" + secret, Headers: map[string]string{"Authorization": secret}, OAuth: &library.OAuthApp{ClientID: "fixture", ClientSecret: secret}, Hidden: true, Paused: []string{"test-agent"}}
	l := &library.Library{MCP: []*library.Server{server}, Env: []*library.EnvVar{{Name: "TEST_NAME", Value: secret}}}
	writeCatalog(t, l)
	lib := readCatalog(t)
	if err := lib.remove("MCP 服务", onlyRow(t, lib, "MCP 服务")); err != nil {
		t.Fatal(err)
	}
	lib = readCatalog(t)
	row := onlyRow(t, lib, trashKind)
	if !row.disabled || !row.inScope(trashKind, "test-agent", "") || lib.matches(row, secret) {
		t.Fatal("unexpected display metadata")
	}
	path := filepath.Join(trashDir(), row.trash.ID, recordFile)
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte(secret)) {
		t.Fatal("unprotected record", err)
	}
	l.MCP = []*library.Server{{Name: "EXAMPLE", Transport: "stdio", Command: "fixture"}}
	writeCatalog(t, l)
	if err := lib.restore(row, true); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted stale revision", err)
	}
	lib = readCatalog(t)
	if err := lib.restore(row, true); err == nil {
		t.Fatal("overwrote case-insensitive conflict")
	}
	l.MCP = nil
	l.Env[0].Value = "new synthetic value"
	writeCatalog(t, l)
	lib = readCatalog(t)
	if err := lib.restore(row, true); err != nil {
		t.Fatal(err)
	}
	got, err := storedLibrary()
	if err != nil || len(got.MCP) != 1 || got.MCP[0].Headers["Authorization"] != secret || got.MCP[0].OAuth.ClientSecret != secret || !got.MCP[0].Hidden || !slices.Equal(got.MCP[0].Paused, server.Paused) || got.Env[0].Value != l.Env[0].Value {
		t.Fatal("restore lost sensitive state or reverted an unrelated change", err)
	}
	lib = readCatalog(t)
	if err := lib.remove("环境变量", onlyRow(t, lib, "环境变量")); err != nil {
		t.Fatal(err)
	}
	lib = readCatalog(t)
	row = onlyRow(t, lib, trashKind)
	path = filepath.Join(trashDir(), row.trash.ID, recordFile)
	data, err = os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte(l.Env[0].Value)) {
		t.Fatal("unprotected environment variable", err)
	}
	data[len(data)-1] ^= 1
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if lib.restore(row, true) == nil || lib.purge(row) == nil {
		t.Fatal("accepted modified record")
	}
}

func TestTrashRollback(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	if err := os.WriteFile(a, []byte("source"), 0600); err != nil {
		t.Fatal(err)
	}
	err := moveAndSave([]fileMove{{a, b}}, func() error { return core.ErrChanged })
	if !errors.Is(err, core.ErrChanged) {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(a); err != nil || string(data) != "source" {
		t.Fatal("failed to undo move", err)
	}
	if _, err := os.Stat(b); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("rollback left a second file")
	}
}

type recycleDialog struct {
	Host
	sheet *core.Sheet
	stack []*core.Sheet
}

func (h *recycleDialog) PromptSheet(s *core.Sheet) {
	if s == nil || !s.Back || h.sheet == nil {
		h.stack = nil
	} else if i := len(h.stack) - 1; i >= 0 && h.stack[i] == s {
		h.stack = h.stack[:i]
	} else {
		h.stack = append(h.stack, h.sheet)
	}
	h.sheet = s
}

func (h *recycleDialog) back(t *testing.T) {
	t.Helper()
	if len(h.stack) == 0 || !h.sheet.Back {
		t.Fatal("missing parent for", h.sheet.Title)
	}
	i := len(h.stack) - 1
	h.sheet, h.stack = h.stack[i], h.stack[:i]
}
func (h *recycleDialog) Confirm(title, note, verb string, apply func() error) {
	h.sheet = core.Confirmation(title, note, verb, apply)
}

func TestTrashSelectionOnlyProcessesReviewedIDs(t *testing.T) {
	isolateResources(t)
	widgets.LoadDesign()
	writeCatalog(t, &library.Library{Rules: []*library.Rule{{Name: "one", Body: "1"}, {Name: "two", Body: "2"}, {Name: "three", Body: "3"}}})
	lib := readCatalog(t)
	for range 3 {
		if err := lib.remove("规则", lib.Categories["规则"][0]); err != nil {
			t.Fatal(err)
		}
		lib = readCatalog(t)
	}
	host := &recycleDialog{}
	d := &Library{Runtime: &core.Runtime{ContentWidth: 536}, Host: host}
	d.Shelf.Data = lib
	d.Sub = trashKind
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		d.ResourceTrashKeys(c)
		ui.Column(c).Fill().PaddingX(12).Children(func() { d.LibraryView(c, lib) })
	}, 560, 420)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
	}
	rows := lib.Categories[trashKind]
	click("选择回收记录 " + rows[0].trash.ID)
	last, ok := tt.Find("选择回收记录 " + rows[2].trash.ID)
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.ClickAtWith(ui.Shift, last.X+last.W/2, last.Y+last.H/2)
	tt.Frame()
	if d.trashSelection.Count() != 3 {
		t.Fatal("range", d.trashSelection.Count())
	}
	d.trashOrder = "name"
	tt.Frame()
	if d.trashSelection.Count() != 3 {
		t.Fatal("lost selection on sort")
	}
	tt.Key(0, ui.KeyEscape)
	if d.trashSelection.Count() != 0 {
		t.Fatal("escape failed")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	if d.trashSelection.Count() != 3 {
		t.Fatal("select all failed")
	}
	d.ResourceQuery = "three"
	tt.Frame()
	if d.trashSelection.Count() != 0 {
		t.Fatal("filter kept hidden items")
	}
	click("全选回收记录")
	for _, label := range []string{"恢复所选", "永久删除所选", "取消选择"} {
		if r, ok := tt.Find(label); !ok || r.X < 0 || r.X+r.W > 560 || r.W < 20 {
			t.Fatal("button clipped", label, r)
		}
	}
	click("永久删除所选")
	if host.sheet == nil || host.sheet.Submit != "永久删除" {
		t.Fatal("no confirmation")
	}
	d.ResourceQuery = ""
	tt.Frame()
	if _, err := host.sheet.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	lib = readCatalog(t)
	if len(lib.Categories[trashKind]) != 2 {
		t.Fatal("hidden records deleted")
	}
	writeCatalog(t, &library.Library{Rules: []*library.Rule{{Name: "one", Body: "replacement"}}})
	if _, err := lib.processTrash(t.Context(), lib.Categories[trashKind], true, true, nil); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale restore", err)
	}
	lib = readCatalog(t)
	out, err := lib.processTrash(t.Context(), lib.Categories[trashKind], true, true, nil)
	if err != nil || out.done != 1 || len(out.issues) != 1 {
		t.Fatal("partial restore", out, err)
	}
	lib = readCatalog(t)
	if len(lib.Categories["规则"]) != 2 || onlyRow(t, lib, trashKind).Name != "one" {
		t.Fatal("collision overwritten")
	}
}

func TestTrashMinimumSize(t *testing.T) {
	isolateResources(t)
	widgets.LoadDesign()
	lib := readCatalog(t)
	lib.Categories[trashKind] = []Resource{{Name: "example", trash: &trashInfo{ID: "example", Kind: "技能", Removed: time.Now()}}}
	host := &recycleDialog{}
	d := &Library{Host: host, Runtime: &core.Runtime{ContentWidth: 536}}
	d.Sub = trashKind
	view := func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().PaddingX(12).PaddingTop(117).Children(func() { d.LibraryView(c, lib) })
	}
	tt := ui.NewTester(view, 560, 420)
	for _, label := range []string{"恢复", "彻底删除 example"} {
		rect, ok := tt.Find(label)
		if !ok || rect.X < 0 || rect.Y < 117 || rect.X+rect.W > 560 || rect.Y+rect.H > 420 {
			t.Fatalf("%s outside viewport: %v %v", label, ok, rect)
		}
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		if host.sheet == nil || host.sheet.Apply == nil || host.sheet.Submit != map[string]string{"恢复": "恢复", "彻底删除 example": "彻底删除"}[label] {
			t.Fatal("missing confirmation", label)
		}
	}
}

func TestAgentScopeAndHistory(t *testing.T) {
	d := &Library{Runtime: &core.Runtime{}}
	r := Resource{Name: "example", Agents: []string{"codex#profile"}, projects: []projectUse{{Dir: "A", Agents: []string{"claude"}}, {Dir: "B", Off: []string{"codex"}}}}
	lib := &ResourceLibrary{Categories: map[string][]Resource{"技能": {r}}}
	d.OpenResourceKind("技能")
	d.SetAgentFilter("codex")
	d.SetResourceFilters("A", "assigned")
	if len(d.filtered("技能", lib, lib.Categories["技能"])) != 0 {
		t.Fatal("matched profile or unrelated project")
	}
	d.SetResourceFilters("A", "free")
	if len(d.filtered("技能", lib, lib.Categories["技能"])) != 1 {
		t.Fatal("assignment outside selected scope hid available skill")
	}
	d.SetResourceFilters("B", "free")
	if len(d.filtered("技能", lib, lib.Categories["技能"])) != 0 {
		t.Fatal("existing project exception offered as a new assignment")
	}
	d.SetResourceFilters("B", "assigned")
	if len(d.filtered("技能", lib, lib.Categories["技能"])) != 1 {
		t.Fatal("project exception missing")
	}
	if p, a := d.ResourceFilters(); p != "B" || a != "assigned" {
		t.Fatal("history lost scope")
	}
	d.SetResourceFilters("B", "off")
	if len(d.filtered("技能", lib, lib.Categories["技能"])) != 1 {
		t.Fatal("missing matching project exception")
	}
	d.SetResourceFilters("A", "off")
	if len(d.filtered("技能", lib, lib.Categories["技能"])) != 0 {
		t.Fatal("exception leaked between projects")
	}
	d.OpenResourceKind("MCP 服务")
	if d.AgentFilter != "codex" {
		t.Fatal("lost Agent")
	}
	d.OpenResourceKind("环境变量")
	d.SetResourceFilters("B", "free")
	if d.projectFilter != "" || len(d.filtered("环境变量", lib, []Resource{{Name: "key"}})) != 1 {
		t.Fatal("project filter leaked to a global-only category")
	}
	d.SetAgentFilter("")
	if d.filteredView() {
		t.Fatal("filter remained")
	}
}

func TestTrashStorageAndPurge(t *testing.T) {
	isolateResources(t)
	const name = "local"
	file := filepath.Join(library.SkillPath(name), "SKILL.md")
	data := []byte("---\r\nname: local\r\ndescription: >-\r\n  user friendly\r\n  summary\r\n---\r\nprivate prompt")
	if err := edit.WritePrivate(file, data); err != nil {
		t.Fatal(err)
	}
	writeCatalog(t, &library.Library{Skills: []*library.Skill{{Name: name, Agents: []string{"offline"}}}})
	lib := readCatalog(t)
	row := onlyRow(t, lib, "技能")
	d := &Library{}
	note := d.rowNote("技能", row, nil)
	if note != "user friendly summary" || !strings.Contains(row.rowHint("技能", note), "写入记录") || lib.matches(row, "private prompt") {
		t.Fatal("skill summary is missing or includes unrelated content")
	}
	if !slices.ContainsFunc(lib.scopeAgents, func(a widgets.NamedValue) bool { return a.Value == "offline" }) {
		t.Fatal("saved Agent missing from filter")
	}
	if err := os.WriteFile(trashDir(), []byte("occupied"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := lib.remove("技能", row); err == nil {
		t.Fatal("removal succeeded despite unavailable storage")
	}
	if b, err := os.ReadFile(file); err != nil || !bytes.Equal(b, data) {
		t.Fatal("unavailable trash changed skill files", err)
	}
	if err := os.Remove(trashDir()); err != nil {
		t.Fatal(err)
	}
	if err := lib.remove("技能", row); err != nil {
		t.Fatal(err)
	}
	lib = readCatalog(t)
	item := onlyRow(t, lib, trashKind)
	dir := filepath.Join(trashDir(), item.trash.ID)
	unknown := filepath.Join(dir, "unknown")
	if err := os.WriteFile(unknown, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	if lib.purge(item) == nil {
		t.Fatal("purged with untracked files in the directory")
	}
	if err := os.Remove(unknown); err != nil {
		t.Fatal(err)
	}
	if err := moveExclusive(filepath.Join(dir, recordFile), filepath.Join(dir, purgingFile)); err != nil {
		t.Fatal(err)
	}
	if err := lib.restore(item, true); err == nil {
		t.Fatal("restored a partially purged resource")
	}
	lib = readCatalog(t)
	item = onlyRow(t, lib, trashKind)
	if !item.trash.Purging {
		t.Fatal("missing interrupted purge state")
	}
	if err := lib.purge(item); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("retry left files behind")
	}
}

func TestTrashMissingProject(t *testing.T) {
	isolateResources(t)
	p := &library.Project{Dir: t.TempDir(), Servers: map[string][]string{"example": {"claude"}}, ServersOff: map[string][]string{"example": {"codex"}}}
	server := &library.Server{Name: "example", Command: "fixture", Transport: "stdio", Paused: []string{"codex"}, Hidden: true}
	writeCatalog(t, &library.Library{Projects: []*library.Project{p}, MCP: []*library.Server{server}})
	lib := readCatalog(t)
	if err := lib.remove("MCP 服务", onlyRow(t, lib, "MCP 服务")); err != nil {
		t.Fatal(err)
	}
	lib = readCatalog(t)
	if len(lib.projects[0].Servers)+len(lib.projects[0].ServersOff) != 0 {
		t.Fatal("project retained a grant or exception")
	}
	if err := lib.remove("项目", onlyRow(t, lib, "项目")); err != nil {
		t.Fatal(err)
	}
	lib = readCatalog(t)
	r := onlyRow(t, lib, trashKind)
	if !r.inScope(trashKind, "claude", p.Dir) || !r.inScope(trashKind, "codex", p.Dir) {
		t.Fatal("lost project information")
	}
	if err := lib.restore(r, true); err == nil {
		t.Fatal("restored to missing project")
	}
	if err := lib.restore(r, false); err != nil {
		t.Fatal(err)
	}
	lib = readCatalog(t)
	if len(lib.projects) != 0 || !onlyRow(t, lib, "MCP 服务").disabled {
		t.Fatal("restored a missing project or re-enabled the server")
	}
}

func TestTrashExternalInstructions(t *testing.T) {
	isolateResources(t)
	path := filepath.Join(t.TempDir(), "instructions.md")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	set := library.InstrSet{ID: "linked", File: path, Name: "Linked", On: true}
	l := &library.Library{Instructions: library.Instructions{Each: true, Agents: []string{"a"}, Sets: []library.InstrSet{set}}}
	writeCatalog(t, l)
	lib := readCatalog(t)
	if err := lib.remove("指令集", lib.Categories["指令集"][1]); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "original" {
		t.Fatal("modified external instructions")
	}
	l.Instructions.Sets = nil
	l.Instructions.Agents = []string{"a", "b"}
	writeCatalog(t, l)
	lib = readCatalog(t)
	if err := lib.restore(onlyRow(t, lib, trashKind), true); err != nil {
		t.Fatal(err)
	}
	if got := readCatalog(t).Categories["指令集"][1]; !got.external || !slices.Equal(got.Agents, []string{"a"}) {
		t.Fatal("restored text was granted to an additional Agent")
	}
}

func TestTrashPluginReusedNames(t *testing.T) {
	isolateResources(t)
	const name = "review"
	// A component removed separately still appears in the plugin's manifest.
	writeCatalog(t, &library.Library{Plugins: []*library.Plugin{{Name: name, Hooks: []string{"retired"}}}})
	lib := readCatalog(t)
	if err := lib.remove("插件", onlyRow(t, lib, otherBundleKind)); err != nil {
		t.Fatal(err)
	}
	current := &library.Library{
		Plugins: []*library.Plugin{{Name: name, Description: "new description", Hooks: []string{"new-component"}}},
		Hooks:   []*library.Hook{{Name: "retired", Event: "before-tool", Command: "fixture", Agents: []string{"offline"}}},
	}
	writeCatalog(t, current)
	lib = readCatalog(t)
	removed := onlyRow(t, lib, trashKind)
	live := onlyRow(t, lib, otherBundleKind)
	for _, term := range []string{"new description", "new-component"} {
		if !lib.matches(live, term) || lib.matches(removed, term) || strings.Contains(lib.SearchTerms(removed), term) {
			t.Error("trash search mixed a live plugin with the recycled one", term)
		}
	}
	if !lib.matches(removed, otherBundleKind) {
		t.Fatal("missing original category")
	}
	current.Plugins = nil
	writeCatalog(t, current)
	lib = readCatalog(t)
	if err := lib.restore(removed, true); err == nil || !strings.Contains(err.Error(), "retired") {
		t.Fatal("expected a conflict with the reused hook name", err)
	}
	lib = readCatalog(t)
	if len(lib.Categories[otherBundleKind]) != 0 || onlyRow(t, lib, trashKind).trash.ID != removed.trash.ID ||
		!slices.Equal(onlyRow(t, lib, "Hooks").Agents, []string{"offline"}) {
		t.Fatal("failed restore changed the library or trash")
	}
	current.Hooks[0].Name = "independent"
	writeCatalog(t, current)
	lib = readCatalog(t)
	if err := lib.restore(removed, true); err != nil {
		t.Fatal(err)
	}
}

func TestTrashPluginAndRelatedResources(t *testing.T) {
	isolateResources(t)
	const bundle = "fixture"
	p := &library.Project{Dir: t.TempDir(), Plugins: map[string][]string{bundle: {"claude"}}}
	l := &library.Library{
		Projects:  []*library.Project{p},
		Plugins:   []*library.Plugin{{Name: bundle, Skills: []string{"skill"}, MCP: []string{"server"}, Hooks: []string{"hook"}, Subagents: []string{"agent"}}},
		Skills:    []*library.Skill{{Name: "skill", Bundle: bundle}},
		MCP:       []*library.Server{{Name: "server", Bundle: bundle, Transport: "stdio", Command: "fixture"}},
		Hooks:     []*library.Hook{{Name: "hook", Bundle: bundle, Event: "PreToolUse", Command: "fixture"}},
		Subagents: []*library.Subagent{{Name: "agent", Bundle: bundle, Prompt: "fixture"}},
		Commands:  []*library.Command{{Name: "command", Prompt: "fixture"}},
		Rules:     []*library.Rule{{Name: "rule", Body: "fixture"}},
	}
	for _, file := range []string{filepath.Join(library.SkillPath("skill"), "SKILL.md"), filepath.Join(library.Dir(), "plugins", bundle, "data")} {
		if err := edit.WritePrivate(file, []byte("fixture")); err != nil {
			t.Fatal(err)
		}
	}
	writeCatalog(t, l)
	lib := readCatalog(t)
	if !onlyRow(t, lib, "技能").inScope("技能", "claude", p.Dir) {
		t.Fatal("project does not show its plugin's skills")
	}
	if err := lib.remove("插件", onlyRow(t, lib, otherBundleKind)); err != nil {
		t.Fatal(err)
	}
	lib = readCatalog(t)
	if len(lib.projects[0].Plugins) != 0 || onlyRow(t, lib, trashKind).trash.Parts != 5 {
		t.Fatal("incomplete bundle removal")
	}
	for _, k := range []string{otherBundleKind, "技能", "MCP 服务", "Hooks", "子 Agent"} {
		if len(lib.Categories[k]) != 0 {
			t.Fatal("left active bundle part", k)
		}
	}
	if err := lib.restore(onlyRow(t, lib, trashKind), false); err != nil {
		t.Fatal(err)
	}
	lib = readCatalog(t)
	for _, k := range []string{"技能", "MCP 服务", "Hooks", "子 Agent"} {
		if onlyRow(t, lib, k).bundle != bundle {
			t.Fatal("lost bundle ownership", k)
		}
	}
	for _, k := range []string{"命令", "规则"} {
		lib = readCatalog(t)
		if err := lib.remove(k, onlyRow(t, lib, k)); err != nil {
			t.Fatal(err)
		}
		lib = readCatalog(t)
		if err := lib.restore(onlyRow(t, lib, trashKind), true); err != nil {
			t.Fatal(err)
		}
		onlyRow(t, readCatalog(t), k)
	}
}

func TestTrashInterruptedMove(t *testing.T) {
	isolateResources(t)
	set := library.InstrSet{ID: "set", Name: "rules", Subs: []string{"sub.md"}}
	writeCatalog(t, &library.Library{Instructions: library.Instructions{Each: true, Sets: []library.InstrSet{set}}})
	root := filepath.Join(library.Dir(), "instruction-sets")
	files := []string{filepath.Join(root, "set.md"), filepath.Join(root, "set", "sub.md")}
	for _, f := range files {
		if err := edit.WritePrivate(f, []byte("fixture")); err != nil {
			t.Fatal(err)
		}
	}
	lib := readCatalog(t)
	raw, err := lib.current()
	if err != nil {
		t.Fatal(err)
	}
	saved, err := decodeLibrary(raw)
	if err != nil {
		t.Fatal(err)
	}
	e := &trashRecord{ID: rand.Text(), Removed: time.Now(), Before: lib.revision, Parts: []trashPart{{Kind: "指令集", Key: set.ID}}}
	if _, err := e.apply(saved, raw, false, true); err != nil {
		t.Fatal(err)
	}
	if err := e.inspectFiles(); err != nil {
		t.Fatal(err)
	}
	dir, err := e.store()
	if err != nil {
		t.Fatal(err)
	}
	if err := moveExclusive(files[0], filepath.Join(dir, "file-0")); err != nil {
		t.Fatal(err)
	}
	lib = readCatalog(t)
	item := onlyRow(t, lib, trashKind)
	if !item.trash.Pending || lib.purge(item) == nil {
		t.Fatal("offered to purge the only copy")
	}
	if err := lib.restore(item, true); err != nil {
		t.Fatal(err)
	}
	for _, path := range files {
		if b, err := os.ReadFile(path); err != nil || string(b) != "fixture" {
			t.Fatal("failed to complete interrupted recovery", err)
		}
	}
	lib = readCatalog(t)
	if len(lib.Categories[trashKind]) != 0 || len(lib.Categories["指令集"]) != 2 {
		t.Fatal("duplicated recovered definition")
	}
}

func TestTrashClearConfirmedEntries(t *testing.T) {
	isolateResources(t)
	widgets.LoadDesign()
	writeCatalog(t, &library.Library{Rules: []*library.Rule{{Name: "one", Body: "first"}, {Name: "two", Body: "second"}}})
	lib := readCatalog(t)
	if err := lib.remove("规则", lib.Categories["规则"][0]); err != nil {
		t.Fatal(err)
	}
	lib = readCatalog(t)
	host := &recycleDialog{}
	d := &Library{Runtime: &core.Runtime{}, Host: host}
	d.Sub = trashKind
	d.Shelf.Data = lib
	tt := ui.NewTester(d.ResourceTrashActions, 536, 46)
	if err := tt.Click("清空回收站"); err != nil {
		t.Fatal(err)
	}
	if host.sheet == nil || host.sheet.Submit != "永久删除" {
		t.Fatal("missing empty trash confirmation")
	}
	if err := lib.remove("规则", onlyRow(t, lib, "规则")); err != nil {
		t.Fatal(err)
	}
	if _, err := host.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted stale confirmation", err)
	}
	lib = readCatalog(t)
	if len(lib.Categories[trashKind]) != 2 {
		t.Fatal("unexpected deletion")
	}
	d.Shelf.Data = lib
	d.ResourceQuery = "one"
	tt.Frame()
	if _, ok := tt.Find("清空回收站"); ok {
		t.Fatal("offered to clear hidden records")
	}
	d.ResourceQuery = ""
	tt.Frame()
	if err := tt.Click("清空回收站"); err != nil {
		t.Fatal(err)
	}
	if _, err := host.sheet.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(readCatalog(t).Categories[trashKind]) != 0 {
		t.Fatal("trash not emptied")
	}
}

func TestTrashServerPauseAndUnassign(t *testing.T) {
	isolateResources(t)
	widgets.LoadDesign()
	server := &library.Server{Name: "local", Transport: "stdio", Command: "fixture", Agents: []string{"offline"}}
	writeCatalog(t, &library.Library{MCP: []*library.Server{server}})
	host := &recycleDialog{}
	d := &Library{Runtime: &core.Runtime{}, Host: host}
	lib := readCatalog(t)
	d.confirmEnabled(lib, "MCP 服务", onlyRow(t, lib, "MCP 服务"))
	if _, err := host.sheet.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	lib = readCatalog(t)
	row := onlyRow(t, lib, "MCP 服务")
	if !row.disabled || !slices.Equal(row.Agents, server.Agents) || setAssignment("MCP 服务", row.Name, "offline", true) == nil {
		t.Fatal("disabled service lost its assignments or accepted a stale click")
	}
	d.manageResource(lib, "MCP 服务", row)
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { host.sheet.Body(c) })
	}, 510, 420)
	if err := tt.Click("选择 offline"); err != nil {
		t.Fatal(err)
	}
	if _, err := host.sheet.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	lib = readCatalog(t)
	row = onlyRow(t, lib, "MCP 服务")
	if !row.disabled || len(row.Agents) != 0 || len(lib.Categories[trashKind]) != 0 {
		t.Fatal("unassigning a paused service changed its lifecycle")
	}
	d.confirmEnabled(lib, "MCP 服务", row)
	if _, err := host.sheet.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	if r := onlyRow(t, readCatalog(t), "MCP 服务"); r.disabled || len(r.Agents) != 0 {
		t.Fatal("resumed stale assignments")
	}
}

func TestTrashPrivateSubagent(t *testing.T) {
	isolateResources(t)
	s := library.Subagent{Name: "helper", Description: "local", Prompt: "fixture"}
	if err := libraryResult(library.SaveSubagent("", s)); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(library.Dir(), "subagents", s.Name+".md")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lib := readCatalog(t)
	if err := lib.remove("子 Agent", onlyRow(t, lib, "子 Agent")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("subagent file stayed in the library")
	}
	lib = readCatalog(t)
	if err := lib.restore(onlyRow(t, lib, trashKind), true); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, b) {
		t.Fatal("changed restored subagent file", err)
	}
}
