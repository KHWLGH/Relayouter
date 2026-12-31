package resources

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

func TestSubagentRoleLatestByProject(t *testing.T) {
	isolateResources(t)
	isolateSubagentTrace(t)
	subagentSessionList = func() []sessions.Session {
		session := func(id, cwd string) sessions.Session {
			return sessions.Session{Agent: "claude", ID: id, Cwd: cwd, Path: "D:/logs/wrong",
				Subagents: []sessions.Subagent{{ID: "child", Kind: "reviewer"}}}
		}
		return []sessions.Session{
			session("one", "C:/private-one/Tools"), session("alias", "c:\\PRIVATE-ONE\\tools\\.\\"),
			session("two", "D:/private-two/Tools"), session("missing", ""),
			session("conflict", "C:/first"), session("conflict", "D:/second"), session("conflict", "C:/first"),
		}
	}
	now := time.Now()
	subagentUsagePage = func(context.Context, usage.Period, usage.Filter, int, int, usage.In) (usage.RequestPage, error) {
		row := func(id, model string, age int) usage.Row {
			return usage.Row{Record: usage.Record{Agent: "claude", Time: now.Add(-time.Duration(age) * time.Minute),
				Status: 200, Session: id, Subagent: "child", Requested: model, Served: model}}
		}
		local := row("one", "local", 1)
		local.Source, local.Status, local.Served = "log", 0, ""
		route := row("alias", "route", 2)
		route.Session, route.NativeSession, route.Served = "two", "alias", ""
		rows := []usage.Row{row("one", "old", 7), row("alias", "reply", 3), row("two", "other-project", 4),
			row("missing", "missing", 5), row("conflict", "conflict", 6), route, local}
		return usage.RequestPage{Total: len(rows), Rows: rows}, nil
	}
	report, err := readSubagentReport(t.Context(), "reviewer", nil)
	if err != nil {
		t.Fatal(err)
	}
	var models []string
	for _, r := range report.requests {
		models = append(models, r.requested)
	}
	if !slices.Equal(models, []string{"local", "route", "reply", "other-project", "missing", "conflict"}) {
		t.Fatalf("lost independent project or request evidence: %v", models)
	}
	projects, _ := report.projectOptions("")
	if len(projects) != 4 || projects[1].Name == projects[2].Name || projects[3].Name != "未知项目" {
		t.Fatal("expected two distinct Tools folders and an unknown filter", projects)
	}
	for i, want := range []int{1, 1, 1, 2, 3, 3} {
		if report.requests[i].project.filterID() != projects[want].Value {
			t.Fatal("matched a shared session header, log path or conflicting folder", models[i])
		}
	}
}

func TestSubagentRoleOpenCodeProjects(t *testing.T) {
	isolateResources(t)
	isolateSubagentTrace(t)
	subagentSessionList = func() []sessions.Session {
		return []sessions.Session{{Agent: "opencode", ID: "root", Cwd: "C:/suite",
			Subagents: []sessions.Subagent{{ID: "child", Kind: "reviewer", Path: "db#child"}}}}
	}
	now := time.Now()
	subagentCallSources = func() []sessions.CallSource {
		return []sessions.CallSource{{Agent: "opencode", Key: "opencode:root", Path: "db#child"}}
	}
	subagentReadCalls = func(s sessions.CallSource) []sessions.Call {
		call := func(cwd, model string, age int) sessions.Call {
			return sessions.Call{Agent: "opencode", Session: "root", File: s.Path, Cwd: cwd,
				Time: now.Add(-time.Duration(age) * time.Minute), Model: model}
		}
		return []sessions.Call{call("", "same-project", 1), call("D:/suite", "other-drive", 2),
			call("D:/another", "another", 3), call("d:/SUITE/", "older", 4)}
	}
	subagentUsagePage = func(context.Context, usage.Period, usage.Filter, int, int, usage.In) (usage.RequestPage, error) {
		return usage.RequestPage{Total: 1, Rows: []usage.Row{{Record: usage.Record{
			Time: now, Agent: "opencode", Session: "child", Requested: "gateway", Status: 200,
		}}}}, nil
	}
	report, err := readSubagentReport(t.Context(), "reviewer", nil)
	if err != nil {
		t.Fatal(err)
	}
	var models []string
	for _, r := range report.requests {
		models = append(models, r.requested)
	}
	if !slices.Equal(models, []string{"gateway", "other-drive", "another"}) {
		t.Fatalf("gateway hid native calls from other projects: %v", models)
	}
	for i, cwd := range []string{"C:/suite", "D:/suite", "D:/another"} {
		r := report.requests[i]
		if r.project != subagentProjectAt(cwd) || r.callDirectory != (i > 0) {
			t.Fatal("mixed session and call directories", r)
		}
	}
}

func TestSubagentRoleProjectPrivacy(t *testing.T) {
	for _, cwd := range []string{"", ".", "relative/dir", "C:here", "C:/", "/", "https://private-host/project",
		"C:/private\n/data", "//server/share/private", "file:///private/path"} {
		if got := subagentProjectAt(cwd); got != (subagentProject{}) {
			t.Errorf("unreliable directory %q became %+v", cwd, got)
		}
	}
	for _, cwd := range []string{"C:/Users/private-login", "/home/private-login", "/Users/private-login",
		"C:/work/private@example.org", "/tmp/token=private", "D:/work/private-secret", "/tmp/未知项目"} {
		if got := subagentProjectAt(cwd); got.id == "" || got.name != "名称已隐藏" {
			t.Errorf("sensitive directory %q was exposed or treated as unknown: %+v", cwd, got)
		}
	}
	win := subagentProjectAt("C:/private/工作区")
	if win.name != "工作区" || win.id != subagentProjectAt("\\\\?\\c:\\Private\\old\\..\\工作区\\").id {
		t.Fatal("failed to normalize a Windows project", win)
	}
	if subagentProjectAt("/work/Repo").id == subagentProjectAt("/work/repo").id {
		t.Fatal("merged distinct case-sensitive folders")
	}
}

func TestSubagentRoleProjectPicker(t *testing.T) {
	d, h := editorFixture(t, &library.Library{})
	isolateSubagentTrace(t)
	const active = "C:/Users/private-login/work/同名目录用于验证较窄窗口中的前缀区分"
	const other = "D:/private-parent/同名目录用于验证较窄窗口中的前缀区分"
	d.projectFilter = active
	now := time.Now()
	var list []sessions.Session
	var rows []usage.Row
	models := []string{"model-a", "model-b", "model-c", "model-d"}
	for i, cwd := range []string{active, other, "relative/private-task", "/home/private-login"} {
		model := models[i]
		session := "private-" + model
		list = append(list, sessions.Session{Agent: "claude", App: "claude-desktop", ID: session, Cwd: cwd,
			Subagents: []sessions.Subagent{{ID: "private-child", Kind: "reviewer"}}})
		rows = append(rows, usage.Row{Client: "claude-desktop", Record: usage.Record{
			Agent: "alias", Session: session, Subagent: "private-child", Time: now.Add(-time.Duration(i) * time.Minute),
			Status: 200, Requested: model,
		}})
	}
	subagentSessionList = func() []sessions.Session { return list }
	subagentUsagePage = func(context.Context, usage.Period, usage.Filter, int, int, usage.In) (usage.RequestPage, error) {
		return usage.RequestPage{Total: len(rows), Rows: rows}, nil
	}
	d.traceSubagentRole("reviewer")
	isolateSubagentTrace(t) // any reread on selection fails
	v := editorView(h.sheet)
	v.SetSize(320, 1600)
	check := func(want ...string) {
		t.Helper()
		for _, model := range models {
			if v.HasText(model) != slices.Contains(want, model) {
				t.Fatal("incorrect models for selected project", v.Texts())
			}
		}
		if d.projectFilter != active || v.HasText("private-") {
			t.Fatal("lost library scope or leaked a directory", v.Texts())
		}
	}
	check(models...)
	if !v.HasText("全部项目") || !v.HasText("当前项目 ") || !v.HasText("名称已隐藏") || !v.HasText("未知项目") {
		t.Fatal("missing project labels", v.Texts())
	}
	client, found := v.Find("claude-desktop")
	stamp, ok := v.Find(now.Local().Format("01-02 15:04:05"))
	if !found || !ok || client.W < 100 || client.X+client.W > stamp.X || stamp.X+stamp.W > 320 {
		t.Fatal("narrow trace header clipped client or timestamp", client, stamp)
	}
	groupTestClick(t, v, "按项目筛选")
	if v.HasText("private-") {
		t.Fatal("private directory in picker", v.Texts())
	}
	for _, item := range v.AccessAll() {
		if strings.Contains(item.Name+item.Value+item.Description, "private-") {
			t.Fatal("private metadata in picker or tooltip", item)
		}
	}
	groupTestClick(t, v, "选择按项目筛选 "+subagentProjectAt(other).id)
	check("model-b")
	picker, ok := v.Find("按项目筛选")
	clear, found := v.Find("清除项目筛选")
	if !ok || !found || picker.W < 120 || picker.X+picker.W > clear.X || clear.X+clear.W > 320 {
		t.Fatal("narrow picker and clear control overlapped", picker, clear)
	}
	groupTestClick(t, v, "按项目筛选")
	groupTestClick(t, v, "选择按项目筛选 unknown")
	check("model-c")
	if !v.HasText("目录缺失") || v.HasText("会话目录") {
		t.Fatal("missing explanation for unknown project", v.Texts())
	}
	groupTestClick(t, v, "清除项目筛选")
	check(models...)
	groupTestClick(t, v, "按项目筛选")
	groupTestClick(t, v, "选择按项目筛选 "+subagentProjectAt(active).id)
	check("model-a")
	groupTestClick(t, v, "按项目筛选")
	groupTestClick(t, v, "选择按项目筛选 ")
	check(models...)
}
