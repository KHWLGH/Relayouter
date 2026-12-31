package history

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/labels"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/stats"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestLowTokenSelection(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	d := Browser{Runtime: &core.Runtime{}}
	now := time.Now()
	old := now.Add(-time.Hour)
	book := &Conversations{ByID: map[string]sessions.Session{
		"small":   {Agent: "codex", Last: old, Tokens: sessions.Tokens{Input: 9998, Output: 1, CacheRead: 1}},
		"edge":    {Agent: "codex", Last: old, Tokens: sessions.Tokens{Output: 10000}},
		"parent":  {Agent: "codex", Last: old, Whole: &sessions.Whole{Tokens: sessions.Tokens{Input: 30000}}},
		"live":    {Agent: "codex", App: "cindy", ID: "streaming", Last: old},
		"recent":  {Agent: "codex", Last: now.Add(-59 * time.Second)},
		"unknown": {Agent: "codex"},
		"outside": {Agent: "claude", Last: old},
	}}
	for _, id := range []string{"small", "edge", "parent", "live", "recent", "unknown"} {
		book.Items = append(book.Items, widgets.Item{ID: id})
	}
	d.SessionRates.Update([]gateway.Speed{{Agent: "cindy", Session: "streaming", Live: true}})
	for _, tc := range []struct {
		limit int
		cache bool
		want  []string
	}{
		{10000, false, []string{"small"}},
		{10000, true, nil},
		{20000, true, []string{"small", "edge"}},
		{50000, false, []string{"small", "edge", "parent"}},
		{100000, true, []string{"small", "edge", "parent"}},
	} {
		d.Options.WithCache = tc.cache
		got := d.smallSessions(book, book.Items, now)[slices.Index(smallLimits[:], tc.limit)]
		if !slices.Equal(got, tc.want) {
			t.Fatalf("limit %d, cache %v: %v", tc.limit, tc.cache, got)
		}
	}
	d.Options.WithCache = false
	d.BookSelection = map[string]bool{"parent": true}
	d.selectionAnchor = "parent"
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(178).Children(func() { d.bookBulk(c, book, book.Items) })
	}, 560, 420)
	if err := tt.Click("按 Token 选择会话"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("低于 10k Token  1 个会话"); err != nil {
		t.Fatal(err)
	}
	if len(d.BookSelection) != 1 || !d.BookSelection["small"] || d.selectionAnchor != "" || d.smallPick.limit != 10000 {
		t.Fatal("threshold did not replace selection", d.BookSelection)
	}
	if err := tt.Click("全选会话"); err != nil || d.smallPick.limit != 0 || len(d.BookSelection) != len(book.Items) {
		t.Fatal("manual selection retained token limit", err)
	}
}

func TestEmptySessionSafety(t *testing.T) {
	isolatedHistory(t)
	path := filepath.Join(sessions.ClaudeDir(), "projects", "-fixture", "11111111-1111-1111-1111-111111111111.jsonl")
	historyFile(t, path, "")
	now := time.Now()
	base := sessions.Managed{Session: sessions.Session{
		Agent: "claude", ID: "empty", Path: path, Transcript: true, Last: now.Add(-time.Hour),
	}, Files: 1, Deletable: true}
	for name, mutate := range map[string]func(*sessions.Managed){
		"pending":        func(m *sessions.Managed) { m.Pending = true },
		"read only":      func(m *sessions.Managed) { m.ReadOnly = true },
		"gateway":        func(m *sessions.Managed) { m.Gateway = true },
		"permanent":      func(m *sessions.Managed) { m.Permanent = true },
		"forget":         func(m *sessions.Managed) { m.Forget = true },
		"unsupported":    func(m *sessions.Managed) { m.Transcript = false },
		"undeletable":    func(m *sessions.Managed) { m.Deletable = false },
		"recent":         func(m *sessions.Managed) { m.Last = now },
		"missing time":   func(m *sessions.Managed) { m.Last = time.Time{} },
		"messages":       func(m *sessions.Managed) { m.Messages = 1 },
		"title":          func(m *sessions.Managed) { m.Title = "kept" },
		"cache":          func(m *sessions.Managed) { m.CacheRead = 1 },
		"branch":         func(m *sessions.Managed) { m.BranchOf = "parent" },
		"subagent":       func(m *sessions.Managed) { m.Role = "subagent" },
		"multiple files": func(m *sessions.Managed) { m.Files++ },
		"copies":         func(m *sessions.Managed) { m.Copies = []string{"copy"} },
		"threads":        func(m *sessions.Managed) { m.Whole = &sessions.Whole{Subagents: 1} },
	} {
		row := base
		mutate(&row)
		if emptyCandidate(row, now) {
			t.Errorf("unsafe candidate: %s", name)
		}
	}
	for _, data := range []string{"invalid", `{"type":"unknown"}`, `{"type":"user","message":{"role":"user","content":"keep"}}`} {
		historyFile(t, path, data)
		base.Size = int64(len(data))
		checked, err := new(emptyReview).check(t.Context(), []sessions.Managed{base})
		if err != nil || len(checked) != 0 {
			t.Fatalf("accepted unrecognized or nonempty record %q: %v", data, err)
		}
	}
	historyFile(t, path, "")
	base.Size = 0
	base.App = "claude-desktop"
	if _, err := labels.Set([][]labels.Ref{{{Agent: base.App, ID: base.ID}}}, "保留", true); err != nil {
		t.Fatal(err)
	}
	checked, err := new(emptyReview).check(t.Context(), []sessions.Managed{base})
	if err != nil || len(checked) != 0 {
		t.Fatal("ignored a label under the app identity", err)
	}
}

func TestEmptySessionReviewAndTrash(t *testing.T) {
	root := isolatedHistory(t)
	const empty = "02222222-2222-3333-4444-555555555551"
	const kept = "02222222-2222-3333-4444-555555555552"
	claudeHistory(t, root, kept, "cli")
	path := filepath.Join(sessions.ClaudeDir(), "projects", "-fixture", empty+".jsonl")
	historyFile(t, path, "")
	book, err := ReadSessions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	host := &sessionTestHost{t: t}
	d := Browser{Host: host, Runtime: &core.Runtime{}}
	d.Books.Data = book
	filtered := book.Rows(ConversationFilter{Agent: "codex"})
	if len(book.maintenanceFor(filtered).empty) != 0 {
		t.Fatal("cleanup escaped agent filter")
	}
	d.ResetBookNavigation()
	candidates := book.maintenanceFor(d.BookRows(book)).empty
	if len(candidates) != 1 || candidates[0].ID != empty {
		t.Fatalf("missing blank file or selected a zero-token prompt: %v", candidates)
	}
	d.planEmptyCleanup(candidates)
	if host.sheet.Apply == nil || host.sheet.Submit != "移入回收站" {
		t.Fatal("missing reversible confirmation")
	}
	claudeHistory(t, root, empty, "cli")
	if _, err := host.sheet.Apply(t.Context()); err == nil || len(sessions.Trash()) != 0 {
		t.Fatal("a session that gained a message was deleted")
	}
	historyFile(t, path, "")
	d.planEmptyCleanup(candidates)
	if _, err := host.sheet.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	trash := sessions.Trash()
	if len(trash) != 1 || trash[0].ID != empty || trash[0].Gateway || trash[0].Forgot {
		t.Fatal("unexpected trash entries", trash)
	}
	if err := magpieapi.Local.Call(t.Context(), "sessions/restore", nil, map[string]string{"key": trash[0].Key}, nil); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Size() != 0 {
		t.Fatal("blank file was not restored", err)
	}
}

func TestCodexDiscoveryAndPreselection(t *testing.T) {
	isolatedHistory(t)
	widgets.LoadDesign()
	dir := sessions.CodexDir()
	historyFile(t, filepath.Join(dir, "config.toml"), "model_provider = \"magpie\"\n")
	folder := filepath.Join(dir, "sessions", "2026", "11", "10")
	write := func(id, provider, cwd string, prompt bool) string {
		meta := fmt.Sprintf(`{"timestamp":"2026-11-10T13:48:28Z","type":"session_meta","payload":{"id":"%s","cwd":"%s","source":"cli","model_provider":"%s"}}`, id, cwd, provider)
		body := meta + "\n"
		if prompt {
			body += `{"timestamp":"2026-11-10T13:48:29Z","type":"event_msg","payload":{"type":"user_message","message":"demo"}}` + "\n"
		}
		path := filepath.Join(folder, "rollout-2026-11-10T13-48-28-"+id+".jsonl")
		historyFile(t, path, body)
		return path
	}
	const first = "01a0bdc9-b5fd-7e63-9658-68bc8dce5001"
	const blank = "01a0bdc9-b5fd-7e63-9658-68bc8dce5004"
	path := write(first, "custom", "C:/demo", true)
	write("01a0bdc9-b5fd-7e63-9658-68bc8dce5002", "magpie", "C:/demo", true)
	write("01a0bdc9-b5fd-7e63-9658-68bc8dce5003", "custom", "C:/other", true)
	write(blank, "magpie", "C:/demo", false)
	book, err := ReadSessions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	host := &sessionTestHost{t: t}
	d := Browser{Host: host, Runtime: &core.Runtime{}}
	d.SessionAgent = "codex"
	if got := len(book.maintenanceFor(d.BookRows(book)).moves); got != 2 {
		t.Fatal("expected both hidden Codex sessions", got)
	}
	d.sessionFolder = "C:/demo"
	picks := book.maintenanceFor(d.BookRows(book))
	if len(picks.moves) != 1 || picks.moves[0].ID != first || picks.moves[0].From != "custom" || picks.moves[0].To != "magpie" {
		t.Fatal("wrong migration scope", picks.moves)
	}
	if len(picks.empty) != 1 || picks.empty[0].ID != blank {
		t.Fatal("Codex metadata-only file missing", picks.empty)
	}
	d.planEmptyCleanup(picks.empty)
	if host.sheet.Apply == nil || host.sheet.Title != "清理空会话" {
		t.Fatal("metadata-only rollout was not recognized")
	}
	host.sheet = nil
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(178).Children(func() { d.maintenanceActions(c, picks) })
	}, 560, 420)
	if err := tt.Click("迁移隐藏的 Codex 会话"); err != nil || host.sheet == nil {
		t.Fatal("missing discovery action", err)
	}
	form := host.sheet
	tt = ui.NewTester(form.Body, 560, 420)
	if !tt.HasText("已选 1 / 1") || !tt.HasText("custom → magpie") {
		t.Fatal("migration did not preselect the displayed scope")
	}
	if err := tt.Click("选择迁移 " + first); err != nil {
		t.Fatal(err)
	}
	if _, err := form.Apply(t.Context()); err == nil {
		t.Fatal("submitted without checked rows")
	}
	if err := tt.Click("选择迁移 " + first); err != nil {
		t.Fatal(err)
	}
	result, err := form.Apply(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	form.Success(result)
	if len(d.MoveUndo) != 1 || d.MoveUndo[0].ID != first {
		t.Fatal("migration lost undo information")
	}
	d.UndoCodexMove()
	result, err = host.sheet.Apply(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	host.sheet.Success(result)
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), `"model_provider":"custom"`) || len(d.MoveUndo) != 0 {
		t.Fatal("undo did not restore selected rollout", err)
	}
}

func TestCarryCopyAndClaudeCommands(t *testing.T) {
	root := isolatedHistory(t)
	widgets.LoadDesign()
	// Magpie checks for the target CLI or its home both when listing and converting.
	if err := os.MkdirAll(sessions.CodexDir(), 0700); err != nil {
		t.Fatal(err)
	}
	const id = "03333333-2222-3333-4444-555555555553"
	claudeHistory(t, root, id, "cli")
	s, ok := sessions.Find("claude", id)
	if !ok {
		t.Fatal("missing conversion source")
	}
	host := &sessionTestHost{t: t}
	d := Browser{Host: host, Runtime: &core.Runtime{}}
	// Magpie skips Claude launcher discovery in tests. Keep its detected conversion targets.
	s.Resume = "claude --resume " + id
	s.Carry = append([]sessions.Carry{{Agent: sessions.ClaudeMagpie, Command: "claude-magpie --resume " + id}}, s.Carry...)
	if rel, err := filepath.Rel(filepath.Dir(settings.Dir()), usage.Path()); err != nil || !filepath.IsLocal(rel) {
		t.Fatal("usage log is outside the isolated profile")
	}
	line, err := json.Marshal(usage.Record{
		Time: s.Last, Agent: "claude", Session: id, Provider: "example", Model: "local-test", Input: 10, Status: 200,
	})
	if err != nil {
		t.Fatal(err)
	}
	historyFile(t, usage.Path(), string(line)+"\n")
	book, err := catalogSessions(t.Context(), []sessions.Session{s})
	if err != nil {
		t.Fatal(err)
	}
	s = book.ByID[stats.SessionID("claude", id)]
	if s.Resume != "claude-magpie --resume "+id || s.Carry[0].Command != "claude --resume "+id {
		t.Fatal("plain and gateway commands diverged")
	}
	tt := ui.NewTester(func(c *ui.Context) {
		widgets.MoreMenu(c, "命令", func(m *ui.Menu) { d.sessionMenuItems(m, s) })
	}, 560, 420)
	if err := tt.Click("命令"); err != nil || !tt.HasText("在 claude 中继续") {
		t.Fatal("direct cross-agent terminal action missing", err)
	}
	if err := tt.Click("复制其他 Agent 续聊命令"); err != nil || !tt.HasText("复制 claude 续聊命令") {
		t.Fatal("direct cross-agent copy missing", err)
	}
	if err := tt.Click("转换后复制 Codex 续聊命令…"); err != nil || host.sheet == nil || host.sheet.Submit != "创建并复制命令" {
		t.Fatal("conversion copy confirmation missing", err)
	}
	if len(sessions.ListAgent("codex")) != 0 {
		t.Fatal("converted before confirmation")
	}
	before := magpieapi.Local
	t.Cleanup(func() { magpieapi.Local = before })
	magpieapi.Local.Handler = http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Fatal("copy attempted a terminal or external operation", r.URL)
	})
	command, err := host.sheet.Apply(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	rows := sessions.ListAgent("codex")
	if len(rows) != 1 || command == "" || !strings.Contains(command, rows[0].ID) || rows[0].ID == id {
		t.Fatal("conversion did not return a new resume command", command)
	}
	if _, ok := sessions.Find("claude", id); !ok {
		t.Fatal("lost original session")
	}
	var opened []string
	magpieapi.Local.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct{ Agent, ID, In string }
		if r.URL.Path != "/api/sessions/terminal" || r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&input) != nil {
			t.Fatal("unexpected command dispatch")
		}
		opened = append(opened, input.Agent+"/"+input.ID+"/"+input.In)
		w.WriteHeader(http.StatusNoContent)
	})
	if err := LaunchSession(t.Context(), s.Agent, s.ID, s.Carry[0].Agent); err != nil {
		t.Fatal(err)
	}
	d.convertSession(s, "codex", true)
	if _, err := host.sheet.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(opened, []string{"claude/" + s.ID + "/claude", "codex/" + rows[0].ID + "/"}) {
		t.Fatal("wrong source or target in terminal call", opened)
	}
}
