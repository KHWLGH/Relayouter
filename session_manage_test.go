package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func isolatedSessions(t *testing.T, agent string) string {
	t.Helper()
	temporaryConfig(t)
	root := t.TempDir()
	for _, name := range []string{"USERPROFILE", "APPDATA", "LOCALAPPDATA"} {
		t.Setenv(name, root)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(root, ".claude"))
	if sessions.ClaudeDir() != filepath.Join(root, ".claude") || sessions.TrashDir() != filepath.Join(settings.Dir(), "trash", "sessions") {
		t.Fatal("session folders are outside the test configuration")
	}
	if agent == "codex" && (sessions.CodexDir() != filepath.Join(root, ".codex") || os.Getenv("CODEX_SQLITE_HOME") != "") {
		t.Skip("a custom Codex folder is in use")
	}
	if err := settings.SetSessionReads(func(*settings.SessionReads) *settings.SessionReads {
		return &settings.SessionReads{Asked: true, Agents: map[string]bool{agent: true}}
	}); err != nil {
		t.Fatal(err)
	}
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	return root
}

func sampleClaude(t *testing.T, dir, id string, age time.Duration) string {
	t.Helper()
	slug := regexp.MustCompile("[^a-zA-Z0-9]").ReplaceAllString(dir, "-")
	folder := filepath.Join(sessions.ClaudeDir(), "projects", slug)
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, id+".jsonl")
	at := time.Now().Add(-age)
	text, err := json.Marshal(map[string]any{
		"type": "user", "cwd": dir, "sessionId": id, "uuid": id, "timestamp": at.UTC(),
		"message": map[string]any{"role": "user", "content": "测试会话 " + id},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(text, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{path, folder} {
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func TestSessionOtherAgents(t *testing.T) {
	loadDesign()
	root := isolatedSessions(t, "claude")
	const id = "00000001-2222-3333-4444-555555555554"
	const phrase = "测试会话"
	sampleClaude(t, filepath.Join(root, "demo"), id, time.Hour)
	if err := sessions.SaidReady(t.Context(), 8*time.Second, nil); err != nil {
		t.Fatal(err)
	}
	other, err := findOtherSessions(t.Context(), phrase, "codex", true)
	key := stats.SessionID("claude", id)
	if err != nil || len(other.ordered) != 1 || other.ordered[0] != key || other.matches[key].Match == "" {
		t.Fatalf("missing indexed Claude user message: %+v, %v", other, err)
	}
	same, err := findOtherSessions(t.Context(), phrase, "claude", false)
	if err != nil || len(same.ordered) != 0 {
		t.Fatalf("same agent returned twice: %+v, %v", same, err)
	}
	d := fixture()
	d.section, d.sessionAgent, d.phrase = "Sessions", "codex", phrase
	book, err := readSessions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	book.byID["own"] = sessions.Session{Agent: "codex", ID: "own", Title: phrase}
	book.items = append(book.items, item{id: "own", name: phrase})
	d.books.data, d.otherHits.data = book, other
	tt := ui.NewTester(d.view, defaultWidth, defaultHeight)
	if !tt.HasText("其他 Agent") || len(d.bookRows(book)) != 1 {
		t.Fatal("extra hit was merged with filtered sessions")
	}
	clickOn(t, tt, "选择 "+key)
	if d.readingID != key || d.locatedID != key || d.sessionAgent != "codex" {
		t.Fatal("clicking an indexed hit did not locate the transcript in place")
	}
	tr, err := readSessionTranscript(t.Context(), key, book.byID[key], 0, phrase, "")
	if err != nil || len(tr.Parts) == 0 || !strings.Contains(tr.Parts[0].Text, phrase) {
		t.Fatalf("failed to read the matching message: %v", err)
	}
	clickOn(t, tt, "多选会话")
	clickOn(t, tt, "全选会话")
	if tt.HasText("其他 Agent") || len(d.bookSelection) != 1 || !d.bookSelection["own"] {
		t.Fatal("bulk actions must only include the filtered agent")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(0, ui.KeyEscape)
	if d.otherHits.data != nil || d.locatedID != "" || d.phrase != "" || tt.HasText("其他 Agent") {
		t.Fatal("clearing the search retained hits")
	}
}

func TestSessionTrashAndRestore(t *testing.T) {
	root := isolatedSessions(t, "claude")
	s := sessions.Session{Agent: "claude", ID: "00000001-2222-3333-4444-555555555551"}
	active := sessions.Session{Agent: "claude", ID: "00000002-2222-3333-4444-555555555552"}
	file := sampleClaude(t, filepath.Join(root, "demo"), s.ID, time.Hour)
	original, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	inUse := sampleClaude(t, filepath.Join(root, "demo"), active.ID, time.Second)
	rows, err := managedSelection(t.Context(), []sessions.Session{s, active})
	if err != nil || len(rows) != 2 || rows[0].ID != s.ID || !rows[0].Deletable || rows[0].Permanent {
		t.Fatalf("unexpected management flags: %v, %v", rows, err)
	}
	d := &desktop{}
	form := d.deleteSheet(rows)
	if form.apply == nil || form.submit != "移入回收站" {
		t.Fatal("missing reversible deletion confirmation")
	}
	result, err := form.apply(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	form.success(result)
	if d.dialog == nil || d.dialog.title != "会话处理结果" {
		t.Fatal("an active row should report partial completion")
	}
	trash := sessions.Trash()
	if len(trash) != 1 || trash[0].ID != s.ID {
		t.Fatalf("unexpected trash entries: %+v", trash)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("old file not moved")
	}
	if _, err := os.Stat(inUse); err != nil {
		t.Fatal("active file touched", err)
	}
	if err := management.Call(t.Context(), "sessions/restore", nil, map[string]string{"key": trash[0].Key}, nil); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(file); err != nil || !bytes.Equal(original, b) {
		t.Fatal("restore did not recover the original content")
	}
	if len(sessions.Trash()) != 0 {
		t.Fatal("trash item not removed after restoration")
	}

	// A new deletion after the confirmation opened must survive Empty Trash.
	old := time.Now().Add(-2 * time.Hour)
	for _, p := range []string{file, inUse} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := sessions.Delete(s.Agent, s.ID); err != nil {
		t.Fatal(err)
	}
	d.askPurge(sessions.Trash())
	if _, err := sessions.Delete(active.Agent, active.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.dialog.apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	left := sessions.Trash()
	if len(left) != 1 || left[0].ID != active.ID {
		t.Fatal("purge exceeded the selection shown in its confirmation")
	}
}

func TestSessionProjectPreview(t *testing.T) {
	loadDesign()
	root := isolatedSessions(t, "claude")
	from, to := filepath.Join(root, "before"), filepath.Join(root, "after")
	if err := os.Mkdir(to, 0700); err != nil {
		t.Fatal(err)
	}
	s := sessions.Session{Agent: "claude", ID: "00000001-2222-3333-4444-555555555553", Cwd: from}
	path := sampleClaude(t, from, s.ID, time.Hour)
	d := fixture()
	d.section = "Sessions"
	d.planClaudeMove(s)
	tt := ui.NewTester(d.view, defaultWidth, defaultHeight)
	clickOn(t, tt, "迁入项目路径")
	tt.Type(to)
	form := d.dialog
	if result, err := form.apply(t.Context()); err != nil {
		t.Fatal(err)
	} else {
		form.success(result)
	}
	if _, err := os.Stat(path); err != nil || form.submit != "迁移整个项目" {
		t.Fatal("preview changed the project or did not show a commit action")
	}
	tt.Frame()
	clickOn(t, tt, "迁入项目路径")
	tt.Type("2")
	if form.submit != "预览迁移" {
		t.Fatal("edited path reused a stale preview")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(to)
	if result, err := form.apply(t.Context()); err != nil {
		t.Fatal(err)
	} else {
		form.success(result)
	}
	if result, err := form.apply(t.Context()); err != nil {
		t.Fatal(err)
	} else {
		form.success(result)
	}
	if d.dialog.title != "项目会话已迁移" {
		t.Fatal("missing backup information")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("old project still held the session")
	}
	if row, ok := sessions.Find("claude", s.ID); !ok || row.Cwd != to {
		t.Fatalf("moved session not indexed under target: %+v", row)
	}
}

func TestSessionCodexMoveAndUndo(t *testing.T) {
	isolatedSessions(t, "codex")
	const id = "01a0bdc9-b5fd-7e63-9658-68bc8dce5023"
	dir := sessions.CodexDir()
	folder := filepath.Join(dir, "sessions", "2026", "12", "11")
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, "rollout-2026-12-11T13-48-28-"+id+".jsonl")
	meta := fmt.Sprintf(`{"timestamp":"2026-12-11T13:48:28Z","type":"session_meta","payload":{"id":"%s","cwd":"C:/demo","model_provider":"custom"}}`, id)
	original := meta + "\n" + `{"timestamp":"2026-12-11T13:48:29Z","type":"event_msg","payload":{"type":"user_message","message":"demo"}}` + "\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("model_provider = \"magpie\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	d := &desktop{}
	form := d.codexMoveSheet([]codexChange{{id, "demo", "custom", "magpie"}}, false)
	result, err := form.apply(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	form.success(result)
	b, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(b), `"model_provider":"magpie"`) || len(d.moveUndo) != 1 {
		t.Fatalf("migration failed: %v, %s", err, b)
	}
	d.undoCodexMove()
	undo := d.dialog
	result, err = undo.apply(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	undo.success(result)
	if b, err := os.ReadFile(path); err != nil || string(b) != original || len(d.moveUndo) > 0 {
		t.Fatal("undo did not restore the original rollout")
	}
}

func TestSessionSelectionAndTrashNavigation(t *testing.T) {
	loadDesign()
	for _, size := range [][2]int{{defaultWidth, defaultHeight}, {minWidth, minHeight}} {
		d := fixture()
		d.section = "Sessions"
		d.options.GroupByFolder = true
		tt := ui.NewTester(d.view, size[0], size[1])
		for i, mods := range []ui.Modifiers{ui.Cmd, ui.Shift} {
			r, ok := tt.Find(fmt.Sprintf("选择 %d", i))
			if !ok {
				t.Fatal("missing session row")
			}
			tt.ClickAtWith(mods, r.X+r.W/2, r.Y+r.H/2)
		}
		if len(d.bookSelection) != 2 || !d.bookSelection["0"] || !d.bookSelection["1"] {
			t.Fatalf("incorrect range: %v", d.bookSelection)
		}
		for _, key := range []string{"批量删除会话", "批量标签", "结束多选"} {
			if r, ok := tt.Find(key); !ok || r.W < 20 {
				t.Fatalf("missing action %s: %+v", key, r)
			}
		}
		tt.Key(0, ui.KeyEscape)
		rows := []sessions.Trashed{{Key: "test/s1", Agent: "codex", Title: "hello"}}
		d.trash.data = &rows
		clickOn(t, tt, "回收站")
		clickOn(t, tt, "清空回收站")
		if d.dialog == nil || d.dialog.submit != "永久删除" {
			t.Fatal("purge bypassed confirmation")
		}
		clickOn(t, tt, "取消")
		tt.Key(0, ui.KeyEscape)
		if d.section != "Sessions" || d.sub != "" || !d.options.GroupByFolder {
			t.Fatal("missing return to grouped session list")
		}
	}
}
