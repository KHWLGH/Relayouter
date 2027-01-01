package resources

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func editorFixture(t *testing.T, saved *library.Library) (*Library, *resourceDialog) {
	t.Helper()
	isolateResources(t)
	widgets.LoadDesign()
	writeCatalog(t, saved)
	h := &resourceDialog{t: t}
	return &Library{Runtime: &core.Runtime{}, Host: h}, h
}

// Magpie ignores directories containing only synced resources when detecting
// agents. Keep both CLIs discoverable across writes, even on a clean runner.
func agentEditorFixture(t *testing.T, saved *library.Library) (*Library, *resourceDialog) {
	t.Helper()
	d, h := editorFixture(t, saved)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	bin := t.TempDir()
	t.Setenv("MAGPIE_TEST_SANDBOX", bin)
	t.Setenv("PATH", bin)
	for _, name := range []string{"claude.exe", "codex.exe"} {
		if err := edit.WritePrivate(filepath.Join(bin, name), nil); err != nil {
			t.Fatal(err)
		}
	}
	return d, h
}

func editorView(sheet *core.Sheet) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { sheet.Body(c) })
	}, 460, 1500)
}

func enterEditorText(t *testing.T, view *ui.Tester, label, value string) {
	t.Helper()
	r, ok := view.Find(label)
	if !ok {
		t.Fatal("missing field", label)
	}
	view.ClickAt(r.X+14, r.Y+r.H+26)
	view.Key(ui.Cmd, ui.KeyA)
	view.Type(value)
}

func TestResourceEditorServerFields(t *testing.T) {
	original := &library.Server{Name: "sample", Transport: "stdio", Command: "fixture", Args: []string{"line\nbreak", "", "str"},
		Env: map[string]string{"A": "  original=1 ", "B": "replace", "C": "remove"}, Hidden: true, Paused: []string{"fixture"},
		Note: "persistent", DisabledTools: []string{"not-used"}, CallTimeout: 42}
	e := newServerEditor(original)
	if e.env[0].name != "A" || e.env[0].replacement != "" {
		t.Fatal("saved values entered editable controls")
	}
	e.env[0].name = "B"
	e.env[1].name, e.env[1].replacement = "A", "  new=2  "
	e.env[2].remove = true
	e.env = append(e.env, serverField{name: "D", replacement: "added"})
	e.transport = "http"
	if _, err := e.server(); err == nil {
		t.Fatal("missing address accepted")
	}
	e.address = "https://example.invalid/mcp"
	e.headers = serverFields{{name: "X-First", replacement: "synthetic"}, {name: "x-first", replacement: "test"}}
	if _, err := e.server(); err == nil {
		t.Fatal("duplicate header accepted")
	}
	e.headers[1].name, e.headers[1].replacement = "X-Other", "synthetic\r\nheader"
	if _, err := e.server(); err == nil || strings.Contains(err.Error(), "synthetic") {
		t.Fatal("invalid header not safely rejected")
	}
	e.headers[1].remove = true
	e.transport = "sse"
	remote, err := e.server()
	if err != nil || remote.Command != "" || remote.Args != nil || remote.Env != nil || !maps.Equal(remote.Headers, map[string]string{"X-First": "synthetic"}) {
		t.Fatal("bad remote fields", err)
	}
	e.transport = "stdio"
	local, err := e.server()
	want := *original
	want.Env = map[string]string{"B": "  original=1 ", "A": "  new=2  ", "D": "added"}
	if err != nil || !reflect.DeepEqual(local, want) || original.Env["C"] != "remove" {
		t.Fatal("switching transports lost local draft or unrelated fields", err)
	}
	e.env[1].name = "B"
	if _, err := e.server(); err == nil {
		t.Fatal("duplicate variable accepted")
	}
}

func TestResourceEditorServerSheet(t *testing.T) {
	const private = "synthetic-private-field"
	s := &library.Server{Name: "example", Transport: "http", URL: "https://example.invalid/mcp?value=" + private,
		Headers: map[string]string{"X-First": private, "X-Second": "old"}, OAuth: &library.OAuthApp{ClientID: "fixture", ClientSecret: private},
		Hidden: true, Paused: []string{"fixture"}}
	catalog := &library.Library{MCP: []*library.Server{s}}
	d, h := editorFixture(t, catalog)
	d.editServer(s.Name)
	view := editorView(h.sheet)
	if view.HasText("X-First") || strings.Contains(strings.Join(view.Texts(), ""), private) {
		t.Fatal("private fields visible on open")
	}
	if err := view.Click("显示并编辑连接详情"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(view.Texts(), ""), private) {
		t.Fatal("private fields visible after expanding")
	}
	if h.sheet.Dirty() {
		t.Fatal("revealing fields marked a server as modified")
	}
	enterEditorText(t, view, "请求头 1", "X-Renamed")
	if !h.sheet.Dirty() {
		t.Fatal("header rename did not mark a server as modified")
	}
	if err := view.Click("移除请求头 2"); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("移除请求头 1"); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("撤销移除请求头 1"); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("添加请求头"); err != nil {
		t.Fatal(err)
	}
	enterEditorText(t, view, "请求头 3", "X-New")
	r, _ := view.Find("请求头 3")
	view.ClickAt(280, r.Y+r.H+26)
	view.Type("added")
	h.submit("")
	got, err := storedServer(s.Name)
	if err != nil || !maps.Equal(got.Headers, map[string]string{"X-Renamed": private, "X-New": "added"}) ||
		got.URL != s.URL || !reflect.DeepEqual(got.OAuth, s.OAuth) || !got.Hidden || !slices.Equal(got.Paused, s.Paused) {
		t.Fatal("server edit lost saved values or pause state", err)
	}
	d.editServer(s.Name)
	view = editorView(h.sheet)
	if err := view.Click("stdio"); err != nil || !view.HasText("命令") || !view.HasText("添加环境变量") {
		t.Fatal("switching connection did not reveal required fields", err)
	}
	enterEditorText(t, view, "命令", "fixture")
	writeCatalog(t, catalog)
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("saved over a concurrent change", err)
	}
}

func TestResourceEditorNewServer(t *testing.T) {
	d, h := editorFixture(t, &library.Library{})
	d.editServer("")
	view := editorView(h.sheet)
	enterEditorText(t, view, "名称", "sample")
	enterEditorText(t, view, "命令", "fixture")
	enterEditorText(t, view, "启动参数   /   每行一个", "--flag\narg with spaces\n\nlast")
	if err := view.Click("添加环境变量"); err != nil {
		t.Fatal(err)
	}
	enterEditorText(t, view, "环境变量 1", "SAMPLE")
	enterEditorText(t, view, "值", "first=second")
	if err := view.Click("http"); err != nil || !view.HasText("添加请求头") {
		t.Fatal("missing remote connection fields", err)
	}
	if err := view.Click("stdio"); err != nil {
		t.Fatal(err)
	}
	h.submit("")
	got, err := storedServer("sample")
	if err != nil || got.Transport != "stdio" || got.Command != "fixture" || got.Env["SAMPLE"] != "first=second" ||
		!slices.Equal(got.Args, []string{"--flag", "arg with spaces", "", "last"}) {
		t.Fatal("local server settings changed after switching back", err)
	}
}

func TestResourceEditorServerFeedback(t *testing.T) {
	if msg, err := serverFeedback(library.ServerHealth{State: "ok", Tools: 12}); err != nil || !strings.Contains(msg, "12 个工具") {
		t.Fatal(msg, err)
	}
	for _, tc := range []struct {
		health library.ServerHealth
		want   string
	}{
		{library.ServerHealth{State: "auth", Code: 401}, "认证"},
		{library.ServerHealth{State: "auth", Code: 401, Why: "own"}, "直连"},
		{library.ServerHealth{State: "auth", Code: 401, AgentSignIn: []string{"claude", "codex"}}, "claude、codex 已自行登录"},
		{library.ServerHealth{State: "error", Why: "http", Code: 503}, "HTTP 503"},
		{library.ServerHealth{State: "error", Why: "exited", Code: 2}, "退出码 2"},
		{library.ServerHealth{State: "error", Why: "timeout", Step: "tools/list", Waited: 2500}, "读取工具列表超时（2.5s）"},
		{library.ServerHealth{State: "error", Why: "novar"}, "环境变量"},
		{library.ServerHealth{State: "error", Why: "synthetic-private"}, "检查失败"},
	} {
		tc.health.Detail = "synthetic-private"
		if _, err := serverFeedback(tc.health); err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "synthetic-private") {
			t.Fatal("unexpected service check feedback", err)
		}
	}
}

func TestResourceEditorEnvironment(t *testing.T) {
	const private = "  synthetic=value  "
	d, h := editorFixture(t, &library.Library{Env: []*library.EnvVar{{Name: "OLD", Value: private}}})
	d.editResource("环境变量", "OLD")
	view := editorView(h.sheet)
	if strings.Contains(strings.Join(view.Texts(), ""), "synthetic") {
		t.Fatal("existing value exposed")
	}
	enterEditorText(t, view, "名称", "NEW")
	h.submit("")
	got, err := storedLibrary()
	if err != nil || len(got.Env) != 1 || got.Env[0].Name != "NEW" || got.Env[0].Value != private {
		t.Fatal("renaming changed the value", err)
	}
	d.editResource("环境变量", "NEW")
	view = editorView(h.sheet)
	if err := view.Click("设为空值"); err != nil {
		t.Fatal(err)
	}
	h.submit("")
	got, err = storedLibrary()
	if err != nil || got.Env[0].Value != "" {
		t.Fatal("explicit clear failed", err)
	}
}

func TestResourceEditorTextResources(t *testing.T) {
	paths := []string{"src/**/*.{ts,tsx}", "test/a,b.go"}
	d, h := editorFixture(t, &library.Library{
		Rules:     []*library.Rule{{Name: "review", Body: "old", Paths: paths}},
		Commands:  []*library.Command{{Name: "test", Description: "fixture", Prompt: "before $ARGUMENTS"}},
		Hooks:     []*library.Hook{{Name: "on-edit", Event: "before-tool", Matcher: "edit", Timeout: 12, Command: "synthetic-do-not-run"}},
		Subagents: []*library.Subagent{{Name: "reviewer", Description: "code", Prompt: "review", Model: "prior", Effort: "high", Skills: []string{"sample"}, MCP: []string{"example"}}},
		Skills:    []*library.Skill{{Name: "updated-skill"}},
	})
	d.editResource("规则", "review")
	enterEditorText(t, editorView(h.sheet), "内容", "updated")
	h.submit("")
	d.editResource("命令", "test")
	enterEditorText(t, editorView(h.sheet), "说明", "new description")
	h.submit("")
	d.editResource("Hooks", "on-edit")
	view := editorView(h.sheet)
	if view.HasText("synthetic-do-not-run") {
		t.Fatal("command visible without opting in")
	}
	enterEditorText(t, view, "超时秒数", "86401")
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("accepted invalid timeout")
	}
	enterEditorText(t, view, "超时秒数", "24")
	h.submit("")
	d.editResource("子 Agent", "reviewer")
	view = editorView(h.sheet)
	if h.sheet.Dirty() {
		t.Fatal("opening a saved role marked it as modified")
	}
	enterEditorText(t, view, "模型", "other")
	if !h.sheet.Dirty() {
		t.Fatal("model edit is missing from draft")
	}
	enterEditorText(t, view, "技能名称   /   每行一个", "missing")
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("unknown skill accepted")
	}
	enterEditorText(t, view, "技能名称   /   每行一个", "updated-skill")
	h.submit("")
	got, err := storedLibrary()
	if err != nil {
		t.Fatal(err)
	}
	if r := got.Rules[0]; r.Body != "updated" || !slices.Equal(r.Paths, paths) {
		t.Fatal("rule globs changed")
	}
	if c := got.Commands[0]; c.Description != "new description" || c.Prompt != "before $ARGUMENTS" {
		t.Fatal("command did not round trip")
	}
	if h := got.Hooks[0]; h.Event != "before-tool" || h.Matcher != "edit" || h.Timeout != 24 || h.Command != "synthetic-do-not-run" {
		t.Fatal("hook lost matcher, timeout or hidden command")
	}
	if s := got.Subagents[0]; s.Model != "other" || s.Effort != "high" || !slices.Equal(s.Skills, []string{"updated-skill"}) || !slices.Equal(s.MCP, []string{"example"}) {
		t.Fatal("subagent fields changed unexpectedly")
	}
}

func TestResourceEditorSubagentConflict(t *testing.T) {
	d, h := editorFixture(t, &library.Library{})
	s := library.Subagent{Name: "reviewer", Description: "code", Prompt: "original"}
	if err := libraryResult(library.SaveSubagent("", s)); err != nil {
		t.Fatal(err)
	}
	d.editResource("子 Agent", s.Name)
	enterEditorText(t, editorView(h.sheet), "内容", "draft")
	path := filepath.Join(library.Dir(), "subagents", s.Name+".md")
	const external = "---\nname: reviewer\ndescription: code\n---\n\nexternal\n"
	if err := edit.WritePrivate(path, []byte(external)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("the backing file changed while editing")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != external {
		t.Fatal("external edit overwritten", err)
	}
}

func TestResourceEditorHookEvents(t *testing.T) {
	hook := library.Hook{Event: "claude:PreToolUse", Matcher: "Read|Edit", Timeout: 120}
	e := newHookSettings(hook)
	var got library.Hook
	e.event = "prompt"
	if err := e.apply(&got); err != nil || got.Matcher != "" || got.Event != "prompt" {
		t.Fatal("incompatible matcher retained", err)
	}
	e.event, e.starts = "session-start", "startup|resume"
	if err := e.apply(&got); err != nil || got.Matcher != e.starts {
		t.Fatal("session matcher lost", err)
	}
	e.event = ""
	if err := e.apply(&got); err != nil || !reflect.DeepEqual(got, hook) {
		t.Fatal("custom event did not round trip", err)
	}
}

func TestResourceEditorSkillNavigation(t *testing.T) {
	const name = "sample"
	d, h := editorFixture(t, &library.Library{Skills: []*library.Skill{{Name: name}}})
	path := filepath.Join(library.SkillPath(name), "SKILL.md")
	if err := edit.WritePrivate(path, []byte("# Original\r\n")); err != nil {
		t.Fatal(err)
	}
	if err := edit.WritePrivate(filepath.Join(library.SkillPath(name), "extra.md"), []byte("extra")); err != nil {
		t.Fatal(err)
	}
	d.editSkill(name, "")
	view := editorView(h.sheet)
	if !view.HasText("extra.md") {
		t.Fatal("missing other files on initial CRLF load")
	}
	enterEditorText(t, view, "SKILL.md", "# Updated\nnext")
	if view.HasText("extra.md") {
		t.Fatal("unsaved edits can be lost switching files")
	}
	h.submit("")
	if b, err := os.ReadFile(path); err != nil || string(b) != "# Updated\r\nnext" {
		t.Fatal("skill content or line endings changed", err)
	}
	d.editSkill(name, "")
	enterEditorText(t, editorView(h.sheet), "SKILL.md", "draft")
	if err := edit.WritePrivate(path, []byte("external edit")); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("concurrent skill edit accepted")
	}
}

func TestResourceEditorInstructionSet(t *testing.T) {
	set := library.InstrSet{ID: "example", Name: "Original", Picked: true}
	d, h := editorFixture(t, &library.Library{Instructions: library.Instructions{Each: true, Sets: []library.InstrSet{set}}})
	d.editInstructions(set.ID)
	view := editorView(h.sheet)
	enterEditorText(t, view, "指令集名称", "Changed")
	enterEditorText(t, view, "指令内容", "Body")
	h.submit("")
	d.editInstructions(set.ID)
	if err := editorView(h.sheet).Click("添加子规则"); err != nil {
		t.Fatal(err)
	}
	view = editorView(h.sheet)
	enterEditorText(t, view, "相对路径", "guide.md")
	enterEditorText(t, view, "子规则内容", "detail")
	h.submit("添加")
	view = editorView(h.sheet)
	if err := view.Click("锁定子规则"); err != nil {
		t.Fatal(err)
	}
	h.submit("")
	v, err := library.ReadInstructionsAPI()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(v.Sets, func(s library.SetView) bool { return s.ID == set.ID })
	if i < 0 || v.Sets[i].Name != "Changed" || v.Sets[i].Text != "Body" || v.Sets[i].On || !v.Sets[i].Picked ||
		!slices.Equal(v.Sets[i].Subs, []library.SubView{{Name: "guide.md", Text: "detail", Locked: true}}) {
		t.Fatal("instruction edit changed assignment, switch or sub-rule")
	}
}

func TestInstructionFiles(t *testing.T) {
	d, h := agentEditorFixture(t, &library.Library{})
	v, err := library.ReadInstructionsAPI()
	if err != nil {
		t.Fatal(err)
	}
	var a library.AgentInstructions
	for _, item := range v.Agents {
		if item.Agent == "claude" {
			a = item
		}
	}
	if a.Path == "" {
		t.Fatal("no Claude fixture")
	}
	if err := edit.WritePrivate(a.Path, []byte("body-original")); err != nil {
		t.Fatal(err)
	}
	v, err = library.ReadInstructionsAPI()
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range v.Agents {
		if item.Agent == a.Agent {
			a = item
		}
	}
	d.importInstructions(v, nil, a)
	if err := edit.WritePrivate(a.Path, []byte("body-external")); err != nil {
		t.Fatal(err)
	}
	if _, err = h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("lost external edit", err)
	}
	d.importInstructions(v, nil, a)
	h.submit("确认导入")
	v, err = library.ReadInstructionsAPI()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(v.Sets, func(s library.SetView) bool { return strings.Contains(s.Text, "body-external") })
	if i < 0 {
		t.Fatal("new set missing own text")
	}
	id := v.Sets[i].ID
	d.editInstructions(id)
	form := editorView(h.sheet)
	enterEditorText(t, form, "指令内容", "draft-preview")
	if err := form.Click("预览写入内容"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(editorView(h.sheet).Texts(), ""), "draft-preview") {
		t.Fatal("preview missing draft")
	}
	if b, err := os.ReadFile(a.Path); err != nil || strings.Contains(string(b), "draft-preview") {
		t.Fatal("preview wrote to disk", err)
	}
	h.back(t)
	for _, name := range []string{"first.md", "second.md"} {
		d.editInstructions(id)
		clickAccount(t, h, "添加子规则")
		form = editorView(h.sheet)
		enterEditorText(t, form, "相对路径", name)
		enterEditorText(t, form, "子规则内容", "content")
		h.submit("添加")
	}
	clickAccount(t, h, "下移")
	h.submit("调整顺序")
	clickAccount(t, h, "移动或改名")
	enterEditorText(t, editorView(h.sheet), "新的相对路径", "new.md")
	h.submit("移动或改名")
	clickAccount(t, h, "删除")
	h.submit("删除")
	v, err = library.ReadInstructionsAPI()
	if err != nil || len(v.Sets[i].Subs) != 1 || v.Sets[i].Subs[0].Name != "first.md" {
		t.Fatal("wrong rule after edit", err)
	}
}

func TestResourceEditorManagedInstructions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "linked.md")
	if err := edit.WritePrivate(path, []byte("external source")); err != nil {
		t.Fatal(err)
	}
	set := library.InstrSet{ID: "linked", Name: "Linked", File: path, On: true}
	d, h := editorFixture(t, &library.Library{Instructions: library.Instructions{Each: true, Sets: []library.InstrSet{set}}})
	for _, id := range []string{"", set.ID} {
		d.editInstructions(id)
		view := editorView(h.sheet)
		if view.HasText("指令内容") || view.HasText("external source") || view.HasText("添加子规则") {
			t.Fatal("linked instruction file entered the editor")
		}
		h.submit("")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "external source" {
		t.Fatal("linked instruction file changed", err)
	}
}

func TestResourceEditorSharedAgentSelection(t *testing.T) {
	agents := []library.AgentInstructions{{Agent: "one", Same: []string{"twin"}, On: true}, {Agent: "new"}}
	options := []assignment{{on: false}, {on: true}}
	if got := sharedAgents([]string{"one", "twin", "offline"}, agents, options); !slices.Equal(got, []string{"offline", "new"}) {
		t.Fatal("unrelated recipients were lost", got)
	}
	if got := sharedAgents([]string{"one"}, agents[:1], options[:1]); got == nil || len(got) != 0 {
		t.Fatal("explicit empty assignment lost")
	}
}
