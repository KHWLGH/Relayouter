package history

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func treeReader(t *testing.T) (*Browser, *Conversations) {
	t.Helper()
	isolatedHistory(t)
	widgets.LoadDesign()
	d := &Browser{Runtime: &core.Runtime{Ctx: t.Context(), ContentWidth: 660}, Host: &sessionTestHost{t: t}}
	d.Options.GroupByFolder = true
	book := &Conversations{ByID: map[string]sessions.Session{}}
	for _, row := range []sessions.Session{
		{ID: "parent", Cwd: "C:/code/tools", Title: "主题", Subagents: []sessions.Subagent{{ID: "nested/1", Title: "检查语法", Kind: "Explore"}}},
		{ID: "worker", Cwd: "C:/scratch", ParentSession: "parent", Role: "subagent", Title: "生成用例"},
		{ID: "branch", Cwd: "C:/code/tools", ParentSession: "worker", Role: "branch", Title: "另一个思路"},
		{ID: "second", Cwd: "C:/code", Title: "第二项"},
		{ID: "other", Cwd: "C:/clients", Title: "无关"},
	} {
		row.Agent = "claude"
		book.Items = append(book.Items, widgets.Item{ID: row.ID, Name: row.Title})
		book.ByID[row.ID] = row
	}
	d.Books.Data = book
	return d, book
}

func outlineIDs(rows []widgets.Item) []string {
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	return ids
}

func TestSessionTreeProjectSelection(t *testing.T) {
	d, book := treeReader(t)
	rows := d.BookRows(book)
	initial := d.catalogRows(book, rows)
	if slices.Contains(outlineIDs(initial), "worker") || book.tree.conversations != 4 {
		t.Fatal("expected folded child", initial)
	}
	tree := book.tree
	root := tree.dirs["C:/code"]
	if root == nil || len(root.Children) != 1 {
		t.Fatal("expected hierarchy", initial)
	}
	d.selectProject(tree, root, false)
	if len(d.BookSelection) != 1 || !d.BookSelection["second"] {
		t.Fatal("direct project", d.BookSelection)
	}
	d.selectProject(tree, root, true)
	if got := d.checkedSessions(book, rows); len(got) != 4 || d.BookSelection["other"] || !d.BookSelection["worker"] {
		t.Fatal("subtree includes wrong sessions", d.BookSelection)
	}
	d.BookSelection = nil
	d.revealThread(book, sessionLocation{id: "branch"})
	visible := d.catalogRows(book, rows)
	target := sessionLocation{"parent", "nested/1"}
	if !slices.Contains(outlineIDs(visible), target.key()) || locationOf(target.key()) != target {
		t.Fatal("embedded ID lost", visible)
	}
	d.SessionMenu.Selected = "parent"
	d.selectBookRow(visible, "second", true, true)
	if len(d.BookSelection) != 4 || d.BookSelection[target.key()] {
		t.Fatal("shift range", d.BookSelection)
	}
	d.BookSelection = nil
	d.SessionMenu.Selected = "branch"
	d.stepBook(book, 1)
	if d.SessionSub != target.sub || d.ReadingID != "parent" {
		t.Fatal("arrow keys ignored embedded transcript")
	}
	d.stepBook(book, -1)
	if d.ReadingID != "branch" || d.SessionSub != "" {
		t.Fatal("arrow keys ignored independent child")
	}
	if book.tree != tree {
		t.Fatal("fold or selection rebuilt the project tree")
	}
}

func TestSessionTreeFilterAndReturn(t *testing.T) {
	d, book := treeReader(t)
	d.ClosedProjects = map[string]bool{"C:/code": true}
	d.Phrase = "另一个"
	d.SessionMenu.Selected = "branch"
	d.ReadingID = "branch"
	rows := d.catalogRows(book, d.BookRows(book))
	if !slices.Contains(outlineIDs(rows), "branch") || slices.Contains(outlineIDs(rows), "worker") {
		t.Fatal(rows)
	}
	d.followThread(book, sessionLocation{id: "worker"})
	if d.relationOrigin.id != "branch" || d.Phrase != "另一个" || d.ReadingID != "worker" {
		t.Fatal("lost search origin")
	}
	tt := ui.NewTester(func(c *ui.Context) { c.SetTheme(widgets.WindowTheme); d.SessionView(c, book) }, 660, 600)
	if d.SessionMenu.Selected != "worker" {
		t.Fatal("reader replaced by first match")
	}
	if err := tt.Click("返回筛选结果"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	if d.ReadingID != "branch" || d.relationOrigin.id != "" || d.Phrase != "另一个" {
		t.Fatal("return to filtered selection failed")
	}
	d.relationOrigin = sessionLocation{"parent", "removed"}
	tt.Frame()
	if d.relationOrigin != (sessionLocation{id: "parent"}) {
		t.Fatal("stale subagent should fall back to its owner")
	}
	d.relationOrigin = sessionLocation{id: "removed"}
	tt.Frame()
	if d.relationOrigin.id != "" || tt.HasText("返回筛选结果") {
		t.Fatal("stale return link survived a catalog refresh")
	}
	d.Phrase = "Explore"
	hits := outlineIDs(d.catalogRows(book, d.BookRows(book)))
	if !slices.Contains(hits, "embedded/parent/nested/1") {
		t.Fatal("embedded kind missing", hits)
	}
	d.Phrase = ""
	if !d.ClosedProjects["C:/code"] || slices.Contains(outlineIDs(d.catalogRows(book, d.BookRows(book))), "parent") {
		t.Fatal("search changed the user's folds")
	}
	d.followThread(book, sessionLocation{id: "branch"})
	if d.ClosedProjects["C:/code"] || !slices.Contains(outlineIDs(d.catalogRows(book, d.BookRows(book))), "branch") {
		t.Fatal("linked thread remained hidden")
	}
}

func TestSessionTreeEarlierPage(t *testing.T) {
	isolatedHistory(t)
	now := time.Now()
	list := []sessions.Session{
		{Agent: "codex", ID: "child", ParentSession: "original", Role: "subagent", Cwd: "C:/work", Title: "审查变更", Last: now},
		{Agent: "codex", ID: "original", Title: "主任务", Cwd: "C:/work", Last: now.Add(-time.Hour)},
	}
	child, original := stats.SessionID("codex", "child"), stats.SessionID("codex", "original")
	first, err := catalogPage(t.Context(), slices.Clone(list), 1)
	if err != nil || !first.more || len(first.Items) != 1 || first.family().Parent[child] != "" {
		t.Fatal("first page", err)
	}
	next, err := catalogPage(t.Context(), slices.Clone(list), 2)
	if err != nil || next.more || next.family().Parent[child] != original {
		t.Fatal("expanded page", err)
	}
	d := &Browser{Runtime: &core.Runtime{Ctx: t.Context(), ContentWidth: 660}, Host: &sessionTestHost{t: t}}
	d.Options.GroupByFolder = true
	d.Books.Data = next
	d.SessionMenu.Selected = child
	d.ReadingID = child
	next.reveal = true
	widgets.LoadDesign()
	tt := ui.NewTester(func(c *ui.Context) { c.SetTheme(widgets.WindowTheme); d.SessionView(c, next) }, 660, 600)
	tt.Frame()
	if !d.expandedThreads[original] || d.SessionMenu.Selected != child || !tt.HasText("主任务") {
		t.Fatal("loaded parent did not keep child in view", tt.Texts())
	}
}

func TestSessionTreeNativeSubagent(t *testing.T) {
	root := isolatedHistory(t)
	const id = "d087e6a4-ac43-4f7c-a2d8-13f80bf10b97"
	claudeHistory(t, root, id, "cli")
	dir := filepath.Join(sessions.ClaudeDir(), "projects", "-fixture", id, "subagents")
	for _, spec := range []struct{ id, parent, task string }{{"bbb2", "aaa1", "核对测试结果"}, {"aaa1", "", "列出测试文件"}} {
		meta, _ := json.Marshal(map[string]string{"description": spec.task, "parentAgentId": spec.parent, "agentType": "Explore"})
		historyFile(t, filepath.Join(dir, "agent-"+spec.id+".meta.json"), string(meta))
		msg, _ := json.Marshal(map[string]any{"type": "user", "isSidechain": true, "agentId": spec.id, "sessionId": id, "uuid": "task-" + spec.id, "cwd": root, "timestamp": time.Now().UTC().Add(-time.Hour), "message": map[string]string{"role": "user", "content": spec.task}})
		historyFile(t, filepath.Join(dir, "agent-"+spec.id+".jsonl"), string(msg)+"\n")
	}
	book, err := ReadSessions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	key := stats.SessionID("claude", id)
	children := book.inner(key)
	if len(children) != 2 || children[1].Parent != "aaa1" {
		t.Fatal("Magpie missing nested subagent", len(children))
	}
	for _, spec := range []struct{ sub, want, avoid string }{{"bbb2", "核对测试结果", "共享正文"}, {"aaa1", "列出测试文件", "核对测试结果"}, {"", "共享正文", "核对测试结果"}} {
		tr, err := ReadSessionTranscript(t.Context(), key, book.ByID[key], 0, "", spec.sub)
		if err != nil {
			t.Fatal(err)
		}
		text := fmt.Sprint(tr.Parts)
		if !strings.Contains(text, spec.want) || strings.Contains(text, spec.avoid) {
			t.Fatalf("transcript mismatch for %s: %s", spec.sub, text)
		}
	}
}
