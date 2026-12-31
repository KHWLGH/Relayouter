package resources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

func TestSubagentRoleCodexHeader(t *testing.T) {
	isolateResources(t)
	s := sessions.Session{Agent: "codex", ID: "child", RootSession: "root", ParentSession: "parent",
		Role: "subagent", Nickname: "reviewer", Path: filepath.Join(t.TempDir(), "rollout.jsonl")}
	const meta = `{"type":"session_meta","payload":{"id":"child","agent_role":"reviewer","source":{"subagent":{"thread_spawn":{"parent_thread_id":"parent","agent_role":"reviewer"}}}}}`
	for _, tc := range []struct{ name, line, want string }{
		{"both", meta, "reviewer"},
		{"legacy", strings.ReplaceAll(meta, "agent_role", "agent_type"), "reviewer"},
		{"payload", `{"type":"session_meta","payload":{"id":"child","agent_role":"worker","parent_thread_id":"parent"}}`, "worker"},
		{"nested", strings.Replace(meta, `"agent_role":"reviewer",`, "", 1), "reviewer"},
		{"nickname", strings.ReplaceAll(meta, "agent_role", "agent_nickname"), ""},
		{"generic role", strings.ReplaceAll(meta, "agent_role", "role"), ""},
		{"wrong thread", strings.Replace(meta, "child", "other", 1), ""},
		{"wrong parent", strings.Replace(meta, `"parent"`, `"other"`, 1), ""},
		{"conflicting roles", strings.Replace(meta, "reviewer", "other", 1), ""},
		{"conflicting aliases", strings.Replace(meta, `"agent_role"`, `"agent_type":"other","agent_role"`, 1), ""},
		{"later line", `{"type":"response_item"}`, ""},
		{"incomplete", meta[:len(meta)-1], ""},
		{"oversized", strings.Repeat(" ", 1<<20) + meta, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(s.Path, []byte(tc.line+"\n"+meta+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if got := codexThreadRole(&s); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
	if err := os.WriteFile(s.Path, []byte(meta), 0600); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*sessions.Session){
		func(s *sessions.Session) { s.Role = "main" },
		func(s *sessions.Session) { s.RootSession = "" },
		func(s *sessions.Session) { s.ParentSession = "" },
		func(s *sessions.Session) { s.Gateway = true },
		func(s *sessions.Session) { s.WSL = "test" },
		func(s *sessions.Session) { s.Path = filepath.Dir(s.Path) },
		func(s *sessions.Session) { s.Path += ".absent" },
	} {
		other := s
		change(&other)
		if codexThreadRole(&other) != "" {
			t.Fatal("read a role outside a local child rollout")
		}
	}
	actors, err := indexSubagentRoles(t.Context(), []sessions.Session{s})
	if err != nil {
		t.Fatal(err)
	}
	row := usage.Row{SessionRole: "subagent", Record: usage.Record{
		Time: time.Now(), Agent: "alias", ClientIP: "::1", Session: "root", Subagent: "child",
		ParentAgent: "parent", Status: 200, Kind: "thread_spawn", ResponseID: "resp",
	}, Client: "codex"}
	if !actors.matches(&row, "reviewer") {
		t.Fatal("lost a paired Codex response")
	}
	for _, role := range []string{"", "main", "unknown"} {
		row.SessionRole = role
		if actors.matches(&row, "reviewer") {
			t.Fatal("used purpose or shared session as a thread identity", role)
		}
	}
	off := func() bool { return true }
	old := sessions.OwnOff.Swap(&off)
	defer sessions.OwnOff.Store(old)
	if codexThreadRole(&s) != "" {
		t.Fatal("read a rollout while session access was off")
	}
}

func TestSubagentRoleExactIdentity(t *testing.T) {
	list := []sessions.Session{
		{Agent: "claude", App: "claude-desktop", ID: "one", Subagents: []sessions.Subagent{
			{ID: "child", Kind: "reviewer", Parent: "parent"}, {ID: "missing", Title: "reviewer"},
			{ID: "duplicate", Kind: "reviewer"}, {ID: "duplicate", Kind: "other"}, {ID: "duplicate", Kind: "reviewer"},
		}},
		{Agent: "claude", ID: "two", Subagents: []sessions.Subagent{{ID: "child", Kind: "worker"}}},
		{Agent: "opencode", ID: "oc", Subagents: []sessions.Subagent{
			{ID: "specific", Kind: "reviewer"}, {ID: "duplicate", Kind: "reviewer"}, {ID: "collision", Kind: "reviewer"},
		}},
		{Agent: "opencode", ID: "collision", Subagents: []sessions.Subagent{{ID: "duplicate", Kind: "reviewer"}}},
		{Agent: "claude", ID: "remote", WSL: "test", Subagents: []sessions.Subagent{{ID: "child", Kind: "reviewer"}}},
		{Agent: "claude", ID: "gateway", Gateway: true, Subagents: []sessions.Subagent{{ID: "child", Kind: "reviewer"}}},
	}
	actors, err := indexSubagentRoles(t.Context(), list)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		client, session, native, child, parent string
		want                                   bool
	}{
		{"claude", "one", "", "child", "parent", true},
		{"claude-desktop", "one", "", "child", "", true},
		{"claude", "override", "one", "child", "", true},
		{"claude", "one", "two", "child", "", false},
		{"claude", "one", "", "child", "wrong", false},
		{"claude", "two", "", "child", "", false},
		{"claude", "one", "", "", "child", false},
		{"claude", "one", "", "missing", "", false},
		{"claude", "one", "", "duplicate", "", false},
		{"claude", "remote", "", "child", "", false},
		{"claude", "gateway", "", "child", "", false},
		{"codex", "one", "", "child", "", false},
		{"opencode", "specific", "", "", "", true},
		{"opencode", "oc", "", "", "", false},
		{"opencode", "duplicate", "", "", "", false},
		{"opencode", "collision", "", "", "", false},
	} {
		row := usage.Row{Client: tc.client, Record: usage.Record{Time: time.Now(), Status: 200,
			Agent: "claude", Session: tc.session, NativeSession: tc.native, Subagent: tc.child, ParentAgent: tc.parent}}
		if actors.matches(&row, "reviewer") != tc.want || actors.matches(&row, "Reviewer") || actors.matches(&row, "") {
			t.Errorf("incorrect role match for %+v", tc)
		}
	}
}

func TestSubagentRoleOnlyCompletedRequests(t *testing.T) {
	actors := subagentActors{{"claude", "root", "child"}: {role: "reviewer"}}
	base := usage.Row{Record: usage.Record{Agent: "claude", Session: "root", Subagent: "child", Time: time.Now(),
		Status: 200, ClientIP: "127.0.0.1", Requested: "asked", Served: "answer"}}
	if !actors.matches(&base, "reviewer") {
		t.Fatal("valid gateway call was skipped")
	}
	for name, change := range map[string]func(*usage.Row){
		"remote":          func(r *usage.Row) { r.Computer = "other" },
		"forwarded":       func(r *usage.Row) { r.Via = "remote" },
		"proxy":           func(r *usage.Row) { r.ClientFwd = "192.0.2.1" },
		"lan":             func(r *usage.Row) { r.ClientIP = "192.0.2.1" },
		"failed":          func(r *usage.Row) { r.Status = 500 },
		"unanswered":      func(r *usage.Row) { r.Status = 0 },
		"canceled":        func(r *usage.Row) { r.Status = usage.StatusCanceled; r.Error = usage.AgentCanceled },
		"redirect":        func(r *usage.Row) { r.Status = 302 },
		"rejected":        func(r *usage.Row) { r.Rejected = true },
		"retry":           func(r *usage.Row) { r.HandedOn = true },
		"probe":           func(r *usage.Row) { r.Source = usage.SourceProbe },
		"reported":        func(r *usage.Row) { r.Record.Source = usage.SourceReported },
		"helper":          func(r *usage.Row) { r.Kind = "thread_title" },
		"compaction":      func(r *usage.Row) { v := true; r.Compaction = &v },
		"native error":    func(r *usage.Row) { r.Status = 0; r.Source = "log"; r.ErrType = "error" },
		"native redirect": func(r *usage.Row) { r.Status = 302; r.Source = "log" },
	} {
		row := base
		change(&row)
		if actors.matches(&row, "reviewer") {
			t.Error("matched", name)
		}
	}
}

func TestSubagentRoleRouteEvidence(t *testing.T) {
	row := usage.Row{Client: "claude-desktop", Record: usage.Record{
		Time: time.Now(), Agent: "alias", Session: "root", Subagent: "child", RouteID: 17, Status: 200,
		ResponseID: "resp", Requested: "asked", Model: "routed", Provider: "p",
	}}
	route := gateway.Route{ID: 17, Time: row.Time, Agent: row.Client, Session: "root", Sub: "child", SubagentID: "child",
		Done: true, Status: 200, ResponseID: "resp", Group: &gateway.GroupRef{Name: "review-group"},
		Moved: &gateway.ModelMove{To: "stand-in"}, Subagent: &gateway.SubagentPick{To: "ignored", Kept: "skipped"},
		Tries: []gateway.Try{{Done: true, Status: 500, Served: "old"}, {Done: true, Status: 200, Wire: "wire", Served: "answer", Upstream: "up"}},
	}
	for name, change := range map[string]func(*gateway.Route){
		"other route": func(r *gateway.Route) { r.ID++ },
		"reused ID":   func(r *gateway.Route) { r.Time = r.Time.Add(time.Nanosecond) },
		"agent":       func(r *gateway.Route) { r.Agent = "alias" },
		"session":     func(r *gateway.Route) { r.Session = "other" },
		"child":       func(r *gateway.Route) { r.Sub = "other" },
		"turn":        func(r *gateway.Route) { r.SubagentID = "other" },
		"response":    func(r *gateway.Route) { r.ResponseID = "other" },
		"request":     func(r *gateway.Route) { r.Model = "other" },
		"unfinished":  func(r *gateway.Route) { r.Done = false },
		"canceled":    func(r *gateway.Route) { r.Canceled = true },
		"failed":      func(r *gateway.Route) { r.Error = "private" },
	} {
		bad := route
		change(&bad)
		r := subagentRequestOf(&row)
		r.addRoute(&row, &bad)
		if r != subagentRequestOf(&row) {
			t.Error("added conflicting evidence", name)
		}
	}
	r := subagentRequestOf(&row)
	r.addRoute(&row, &route)
	if r.requested != "asked" || r.served != "answer" || r.model != "routed" || r.wire != "wire" || r.upstream != "up" ||
		r.group != "review-group" || r.decision != "改用 stand-in  跳过子 Agent 策略 ignored" {
		t.Fatal(r)
	}
	route.Tries[1].Earlier = true
	route.Subagent = &gateway.SubagentPick{To: "lead", Lead: true}
	r = subagentRequestOf(&row)
	r.addRoute(&row, &route)
	if r.served != "" || r.wire != "" || r.decision != "跟随主模型 lead" {
		t.Fatal(r)
	}
}

// Install fail-closed readers so even an unexpected lookup stays isolated.
func isolateSubagentTrace(t *testing.T) {
	t.Helper()
	list, page, history := subagentSessionList, subagentUsagePage, subagentHistoryRoute
	sources, calls := subagentCallSources, subagentReadCalls
	t.Cleanup(func() {
		subagentSessionList, subagentUsagePage, subagentHistoryRoute = list, page, history
		subagentCallSources, subagentReadCalls = sources, calls
	})
	subagentSessionList = func() []sessions.Session {
		t.Fatal("unexpected session lookup")
		return nil
	}
	subagentUsagePage = func(context.Context, usage.Period, usage.Filter, int, int, usage.In) (usage.RequestPage, error) {
		t.Fatal("unexpected usage query")
		return usage.RequestPage{}, nil
	}
	subagentHistoryRoute = func(int64, time.Time) (gateway.Route, bool) {
		t.Fatal("unexpected history lookup")
		return gateway.Route{}, false
	}
	subagentCallSources = func() []sessions.CallSource {
		t.Fatal("unexpected native source lookup")
		return nil
	}
	subagentReadCalls = func(sessions.CallSource) []sessions.Call {
		t.Fatal("unexpected native calls lookup")
		return nil
	}
}

func TestSubagentRoleNativeModelsAndLatest(t *testing.T) {
	isolateResources(t)
	isolateSubagentTrace(t)
	now := time.Now()
	root := t.TempDir()
	file := filepath.Join(root, "session", "project", "child.json")
	if err := edit.WritePrivate(file, []byte(`{"id":"child","parentID":"root"}`)); err != nil {
		t.Fatal(err)
	}
	message := fmt.Sprintf(`{"id":"msg","role":"assistant","modelID":"local-oc","providerID":"private","variant":"high","time":{"completed":%d},"tokens":{"output":1}}`, now.Add(-time.Second).UnixMilli())
	if err := edit.WritePrivate(filepath.Join(root, "message", "child", "msg.json"), []byte(message)); err != nil {
		t.Fatal(err)
	}
	subagentSessionList = func() []sessions.Session {
		return []sessions.Session{
			{Agent: "opencode", ID: "root", Subagents: []sessions.Subagent{
				{ID: "child", Kind: "reviewer", Path: file},
				{ID: "other", Kind: "worker", Path: "opencode.db#other"},
			}},
			{Agent: "claude", ID: "session", Subagents: []sessions.Subagent{{ID: "id", Kind: "reviewer"}}},
		}
	}
	subagentCallSources = func() []sessions.CallSource {
		return []sessions.CallSource{
			{Agent: "opencode", Key: "opencode:root", Path: "opencode.db#other"},
			{Agent: "opencode", Key: "opencode:root", Path: file, WSL: "remote"},
			{Agent: "opencode", Key: "opencode:wrong", Path: file},
			{Agent: "opencode", Key: "opencode:root", Path: file, Size: int64(len(message)), Modified: now},
		}
	}
	subagentReadCalls = func(s sessions.CallSource) []sessions.Call {
		if s.Path != file || s.WSL != "" || s.Key != "opencode:root" {
			t.Fatal("read an unrelated file")
		}
		return append([]sessions.Call{
			{Agent: "opencode", Session: "root", File: "opencode.db#other", Time: now, Model: "worker"},
			{Agent: "opencode", Session: "wrong", File: file, Time: now, Model: "other"},
			{Agent: "opencode", Session: "root", File: file, Time: now, Model: "failed", Error: "error"},
		}, sessions.ReadCallSource(s)...)
	}
	subagentUsagePage = func(_ context.Context, p usage.Period, f usage.Filter, offset, limit int, in usage.In) (usage.RequestPage, error) {
		if p != usage.Week || f.Computer != usage.ThisComputer || offset != 0 || limit != 500 ||
			!in("alias", "session") || !in("opencode", "child") || in("opencode", "other") || in("opencode", "root") {
			t.Fatal("wrong session or period filter")
		}
		claude := usage.Record{Agent: "claude", Session: "session", Subagent: "id", Time: now.Add(-2 * time.Minute), Status: 200, Served: "gateway-cc"}
		older := claude
		older.Time = now.Add(-3 * time.Minute)
		older.Served = "old"
		local := claude
		local.Time, local.Status, local.Served, local.SessionProvider = now, 0, "session-cc", "private"
		unconfirmed := claude
		unconfirmed.Time, unconfirmed.Served, unconfirmed.Requested = now.Add(-time.Minute), "", "new"
		return usage.RequestPage{Total: 5, Rows: []usage.Row{
			{Record: claude}, {Record: older}, {Record: local, Source: "log"}, {Record: unconfirmed},
			{Record: usage.Record{Time: now.Add(-time.Hour), Agent: "opencode", Session: "child", Served: "gateway-oc", Status: 200}},
		}}, nil
	}
	report, err := readSubagentReport(t.Context(), "reviewer", nil)
	if err != nil || len(report.requests) != 4 || report.truncated {
		t.Fatal(report, err)
	}
	got := report.requests
	if got[0].served != "session-cc" || got[0].provider != "" || got[1].requested != "local-oc" || got[1].served != "" ||
		got[1].effort != "high" || got[1].upstream != "" || got[2].requested != "new" || got[2].served != "" || got[3].served != "gateway-oc" {
		t.Fatal("mixed local models and gateway routes", got)
	}
	for _, agent := range []string{"codex", "opencode"} {
		local := subagentRequestOf(&usage.Row{Source: "log", Record: usage.Record{Agent: agent, Model: "asked", Served: "unconfirmed", SessionProvider: "private"}})
		if local.requested != "asked" || local.served != "" || local.provider != "" {
			t.Fatal(local)
		}
	}
}

func TestSubagentRoleCodexReport(t *testing.T) {
	isolateResources(t)
	isolateSubagentTrace(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := readSubagentReport(ctx, "reviewer", nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "child.jsonl")
	const meta = `{"type":"session_meta","payload":{"id":"child","agent_role":"reviewer","parent_thread_id":"root"}}`
	if err := os.WriteFile(file, []byte(meta), 0600); err != nil {
		t.Fatal(err)
	}
	subagentSessionList = func() []sessions.Session {
		return []sessions.Session{
			{ID: "root", Agent: "codex", Cwd: "C:/main"},
			{ID: "child", RootSession: "root", ParentSession: "root", Role: "subagent", Path: file, Agent: "codex", Cwd: "D:/worktree"},
		}
	}
	if report, err := readSubagentReport(t.Context(), "worker", nil); err != nil || len(report.requests) != 0 {
		t.Fatal(report, err)
	}
	now := time.Now()
	subagentUsagePage = func(_ context.Context, _ usage.Period, _ usage.Filter, _, _ int, in usage.In) (usage.RequestPage, error) {
		if !in("codex", "root") || in("codex", "child") {
			t.Fatal("Codex identity was not resolved to root")
		}
		call := usage.Row{SessionRole: "subagent", Record: usage.Record{Time: now, Agent: "codex", Session: "root", Subagent: "child", Requested: "asked", Kind: "collab_spawn", Status: 200, RouteID: 7, ResponseID: "r7"}}
		prior := call
		prior.Time, prior.Served, prior.RouteID, prior.ResponseID = now.Add(-time.Minute), "confirmed", 6, "r6"
		other := call
		other.Time, other.Subagent, other.Served = now.Add(time.Second), "sibling", "wrong"
		return usage.RequestPage{Total: 3, Rows: []usage.Row{prior, call, other}}, nil
	}
	subagentHistoryRoute = func(id int64, at time.Time) (gateway.Route, bool) {
		if id != 7 {
			return gateway.Route{}, false
		}
		if !now.Equal(at) {
			t.Fatal("wrong time for route")
		}
		return gateway.Route{ID: id, Time: at, Agent: "codex", Session: "shared-header", Done: true, Status: 200, ResponseID: "r7",
			Subagent: &gateway.SubagentPick{To: "policy-model"}}, true
	}
	report, err := readSubagentReport(t.Context(), "reviewer", nil)
	if err != nil || len(report.requests) != 2 {
		t.Fatal(report, err)
	}
	first, second := report.requests[0], report.requests[1]
	if first.project.name != "worktree" || first.project != second.project {
		t.Fatal("lost the paired Codex child's directory", report)
	}
	if first.served != "" || first.decision != "子 Agent 策略 policy-model" || first.route != 7 || second.served != "confirmed" || second.route != 6 {
		t.Fatal("a newer policy hid or inherited a previous reply", report)
	}
}

func TestSubagentRoleEditorTrace(t *testing.T) {
	d, h := editorFixture(t, &library.Library{})
	isolateSubagentTrace(t)
	d.editResource("子 Agent", "")
	if editorView(h.sheet).HasText("角色模型追踪") {
		t.Fatal("showed a trace for an unsaved role")
	}
	s := library.Subagent{Name: "reviewer", Description: "review", Prompt: "original"}
	if err := libraryResult(library.SaveSubagent("", s)); err != nil {
		t.Fatal(err)
	}
	d.editResource("子 Agent", s.Name)
	form := h.sheet
	v := editorView(form)
	enterEditorText(t, v, "内容", "draft")
	subagentSessionList = func() []sessions.Session {
		return []sessions.Session{{Agent: "claude", ID: "private-session", Subagents: []sessions.Subagent{
			{ID: "private-child", Kind: "reviewer", Title: "private-task"},
		}}}
	}
	subagentUsagePage = func(context.Context, usage.Period, usage.Filter, int, int, usage.In) (usage.RequestPage, error) {
		return usage.RequestPage{Total: 501, Rows: []usage.Row{{Record: usage.Record{
			Agent: "claude", Time: time.Now(), Status: 200, Session: "private-session", Subagent: "private-child", RouteID: 17,
			Requested: "asked", Model: "routed", Provider: "provider", Wire: "wire", Upstream: "https://private-host/",
			ProviderAccount: "private-account", CallerKeyName: "private-key", RequestID: "private-request",
		}}}}, nil
	}
	subagentHistoryRoute = func(id int64, at time.Time) (gateway.Route, bool) {
		return gateway.Route{ID: id, Time: at, Agent: "claude", Done: true, Status: 200, Served: "actual", Group: &gateway.GroupRef{Name: "group"}}, true
	}
	groupTestClick(t, v, "角色模型追踪")
	if h.sheet.Title != "角色模型追踪" || !h.sheet.Back {
		t.Fatal("missing trace sheet")
	}
	trace := editorView(h.sheet)
	body := strings.Join(trace.Texts(), " ")
	for _, want := range []string{"reviewer", "工作目录", "角色配置和版本", "最近 500 条", "请求模型", "asked", "实际回复模型", "actual", "路由目标模型", "routed", "上游请求模型", "wire", "provider", "group", "路由编号", "17", "路由已核对"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in %s", want, body)
		}
	}
	if strings.Contains(body, "private-") {
		t.Fatal("exposed private metadata", body)
	}
	groupTestClick(t, trace, "按项目筛选")
	groupTestClick(t, trace, "选择按项目筛选 unknown")
	if !trace.HasText("未知项目") || !trace.HasText("actual") {
		t.Fatal("lost a confirmed reply without a directory", trace.Texts())
	}
	h.back(t)
	if h.sheet != form {
		t.Fatal("did not return to the same editor")
	}
	subagentSessionList = func() []sessions.Session { return nil }
	groupTestClick(t, editorView(form), "角色模型追踪")
	empty := strings.Join(editorView(h.sheet).Texts(), " ")
	if !strings.Contains(empty, "暂无可确认") || strings.Contains(empty, "actual") {
		t.Fatal("showed a stale result", empty)
	}
	h.back(t)
	h.submit("")
	saved, err := storedLibrary()
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Subagents) != 1 || strings.TrimSpace(saved.Subagents[0].Prompt) != "draft" {
		t.Fatal("lost the edited prompt when returning from trace")
	}
}

func TestSubagentRoleUsageAndHistory(t *testing.T) {
	isolateResources(t)
	if filepath.Dir(usage.Path()) != settings.Dir() || filepath.Dir(gateway.HistoryDir()) != settings.Dir() {
		t.Fatal("expected temporary usage and routing directories")
	}
	// Supply the session listing and keep the ledger's independent Codex
	// identity scan off. Only the temporary gateway files below are needed.
	off := func() bool { return true }
	previousGate := sessions.OwnOff.Swap(&off)
	defer sessions.OwnOff.Store(previousGate)
	previousCalls := usage.LogCalls
	usage.LogCalls = func(time.Time) []sessions.Call { return nil }
	defer func() { usage.LogCalls = previousCalls }()
	previousList := subagentSessionList
	defer func() { subagentSessionList = previousList }()
	subagentSessionList = func() []sessions.Session {
		return []sessions.Session{{Agent: "claude", ID: "root", Subagents: []sessions.Subagent{
			{ID: "review", Kind: "reviewer"}, {ID: "write", Kind: "writer"},
		}}}
	}
	now := time.Now().Add(-time.Minute)
	writeLines := func(path string, rows ...any) {
		t.Helper()
		var data strings.Builder
		for _, row := range rows {
			if err := json.NewEncoder(&data).Encode(row); err != nil {
				t.Fatal(err)
			}
		}
		if err := edit.WritePrivate(path, []byte(data.String())); err != nil {
			t.Fatal(err)
		}
	}
	call := usage.Record{Time: now, Agent: "claude", Session: "root", Subagent: "review", Status: 200,
		RouteID: 27, Provider: "fixture", Model: "target", Requested: "requested", ResponseID: "response", Output: 4}
	sibling := call
	sibling.Time, sibling.Subagent, sibling.Served, sibling.RouteID, sibling.ResponseID = now.Add(time.Second), "write", "unrelated", 28, "other"
	writeLines(usage.Path(), call, sibling)
	history := filepath.Join(gateway.HistoryDir(), now.In(gateway.HistoryZone()).Format(time.DateOnly)+".jsonl")
	writeLines(history, gateway.Route{ID: 27, Time: now, Agent: "claude", Session: "root", Sub: "review", SubagentID: "review",
		Done: true, Status: 200, Model: "requested", Served: "reply", ResponseID: "response", Group: &gateway.GroupRef{Name: "group"}})
	report, err := readSubagentReport(t.Context(), "reviewer", nil)
	if err != nil || len(report.requests) != 1 {
		t.Fatal(report, err)
	}
	r := report.requests[0]
	if !r.routeMatched || r.route != 27 || r.group != "group" || r.served != "reply" || r.model != "target" || r.requested != "requested" {
		t.Fatal("failed to correlate the exact role and route", r)
	}
}
