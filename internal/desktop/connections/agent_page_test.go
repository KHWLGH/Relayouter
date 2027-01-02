package connections

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

type agentPageHost struct {
	Host
	id, kind string
	sheet    *core.Sheet
	query    stats.Query
	err      error
}

func (h *agentPageHost) PluginActions(*ui.Context, string, string, string) {}
func (h *agentPageHost) OpenAgentResources(id, kind string)                { h.id, h.kind = id, kind }
func (h *agentPageHost) Visit(id, kind string)                             { h.id, h.kind = id, kind }
func (h *agentPageHost) Requests(q stats.Query)                            { h.query = q }
func (h *agentPageHost) PromptSheet(s *core.Sheet)                         { h.sheet = s }
func (h *agentPageHost) Change(_ string, change func() error)              { h.err = change() }
func (h *agentPageHost) Prepare(_ string, read func(context.Context) (*core.Sheet, error)) {
	h.sheet, h.err = read(context.Background())
}

func TestAgentRecentFailures(t *testing.T) {
	widgets.LoadDesign()
	recent := make([]int, 60)
	for i := range recent {
		recent[i] = 200
	}
	recent[0], recent[26] = 429, 429
	for _, tc := range []struct {
		codes []int
		want  string
	}{
		{recent, "失败 2 "},
		{[]int{200, -1, -2, -3, 399, 400, 503}, "失败 3 "},
		{[]int{200, -1, -2}, "失败 0 "},
	} {
		host := new(agentPageHost)
		group := stats.Group{ID: "codex", Recent: tc.codes, Metrics: stats.Metrics{Calls: 1673, Errors: 16}}
		d := Manager{Host: host, Runtime: &core.Runtime{Page: &stats.Page{Agents: []stats.Group{group}}}}
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			ui.Column(c).Fill().Children(func() {
				d.showUsage(c, group.ID, true, 438)
			})
		}, 438, 225)
		if !tt.HasText("最近 "+widgets.Number(len(tc.codes))+" 次请求") || !tt.HasText(tc.want) {
			t.Fatalf("recent strip for %d requests should show %q, period errors = %d", len(tc.codes), tc.want, group.Errors)
		}
		if err := tt.Click("查看失败请求"); err != nil || host.query.Agent != group.ID || host.query.Outcome != "failed" {
			t.Fatalf("failed request filter: %+v, %v", host.query, err)
		}
	}
}

func TestAgentModelIcons(t *testing.T) {
	d := Manager{Runtime: &core.Runtime{ProviderIcons: map[string]string{"localtest": "openai"}}}
	for _, tc := range []struct {
		option   agent.Option
		id, icon string
	}{
		{agent.Option{Value: "GPT-5.4", Ref: "openai/gpt-5.4"}, "openai", ""},
		{agent.Option{Value: "magpie/localtest/demo", Ref: "localtest/demo", Icon: "generic"}, "localtest", "openai"},
		{agent.Option{Direct: "Google", Icon: "google-color"}, "google", "google-color"},
		{agent.Option{Ref: "group/demo", Icon: "openai"}, "", ""},
		{agent.Option{Ref: "auto/demo", Group: agent.RoutingGroups, Icon: "openai"}, "", ""},
	} {
		id, icon := d.agentModelIcon(&tc.option)
		if id != tc.id || icon != tc.icon {
			t.Fatalf("model %q: got %q / %q, want %q / %q", tc.option.Ref, id, icon, tc.id, tc.icon)
		}
	}
}

func isolatedAgentCatalog(t *testing.T) func() *AgentCatalog {
	t.Helper()
	root := testenv.IsolateAccounts(t)
	path := filepath.Join(root, "config.toml")
	if err := os.WriteFile(path, []byte("model = \"initial\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "settings.json"), []byte(`{"attribution":{"commit":"custom"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	agent.Rescan()
	t.Cleanup(agent.Rescan)
	p := provider.Provider{ID: "localtest", Name: "LocalTest", Chat: "http://127.0.0.1:1/v1", Icon: "openai", Key: "sample", NoBalanceProbe: true, Models: []string{"demo", "other"}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	return func() *AgentCatalog {
		t.Helper()
		cat, err := ReadAgents(t.Context())
		if err != nil || cat.Agents["codex"].path != path || cat.Agents["claude"].path != filepath.Join(root, "settings.json") {
			t.Fatal("missing test Agent", err)
		}
		return cat
	}
}

func TestAgentAdvancedSettings(t *testing.T) {
	read := isolatedAgentCatalog(t)
	settingsFor := func(id string) map[string]agentSetting {
		t.Helper()
		rows, err := read().Agents[id].readAdvanced(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		fields := make(map[string]agentSetting)
		for _, row := range *rows {
			fields[row.name] = row
		}
		return fields
	}
	codex, claude := settingsFor("codex"), settingsFor("claude")
	if codex["主会话提示缓存"].name != "" || claude["会话标题模型"].name != "" {
		t.Fatal("Agent-specific settings leaked across clients")
	}
	save := func(field agentSetting, value string) {
		t.Helper()
		if field.write == nil {
			t.Fatal("missing writable setting", field.name)
		}
		if err := field.write(value); err != nil {
			t.Fatal(field.name, err)
		}
	}
	save(codex["会话标题模型"], "localtest/other")
	save(codex["请求脱敏"], access.RedactOn)
	if settings.Ref().CodexTitles != "localtest/other" || access.AgentRedact("codex") != access.RedactOn || access.AgentRedact("claude") != "" {
		t.Fatal("Codex settings were not scoped or saved")
	}
	if err := codex["会话标题模型"].write("off"); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale background model picker overwrote a new selection", err)
	}
	save(claude["主会话提示缓存"], "1h")
	save(claude["子 Agent 提示缓存"], "5m")
	claude = settingsFor("claude")
	if claude["主会话提示缓存"].value != "1h" || claude["子 Agent 提示缓存"].value != "5m" || claude["提交共同署名"].value != "已在本机自定义" || claude["提交共同署名"].write != nil {
		t.Fatal("Claude cache or custom attribution not preserved")
	}
}

func TestAgentFieldScrollsIntoView(t *testing.T) {
	widgets.LoadDesign()
	d := Manager{Runtime: &core.Runtime{ContentWidth: 536}, Host: new(agentPageHost)}
	a := AgentInfo{ID: "sample", Name: "Sample"}
	for i := range 30 {
		name := "field " + widgets.Number(i)
		a.Fields = append(a.Fields, widgets.Item{ID: name, Name: name})
	}
	d.Agents.Data = &AgentCatalog{Items: []widgets.Item{{ID: a.ID, Name: a.Name}}, Agents: map[string]AgentInfo{a.ID: a}}
	d.OpenAgentField(a.ID, "高级设置", "field 28")
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { d.AgentView(c, d.Agents.Data) })
	}, 536, 303)
	tt.Frame()
	if rect, ok := tt.Find("field 28"); !ok || rect.Y < 34 || rect.Y+rect.H > 303 || d.agentTarget.until.IsZero() {
		t.Fatal("target field outside viewport", rect, ok)
	}
}

func TestAgentQuickSwitchAndResources(t *testing.T) {
	read := isolatedAgentCatalog(t)
	cat := read()
	a := cat.Agents["codex"]
	if err := a.SaveChoice(a.Primary(), "localtest/demo"); err != nil {
		t.Fatal(err)
	}
	widgets.LoadDesign()
	host := new(agentPageHost)
	d := Manager{Runtime: &core.Runtime{ContentWidth: 536}, Host: host}
	d.agentMenu.Selected = "codex"
	d.Agents.Data = read()
	d.Page = &stats.Page{Rows: []stats.Request{{Agent: "codex", Source: usage.SourceGateway, At: time.Now(), Provider: "another", Model: "earlier", Route: 83}}}
	view := func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { d.AgentView(c, d.Agents.Data) })
	}
	// The content left after the title and navigation at 560 × 420.
	tt := ui.NewTester(view, 536, 303)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err)
		}
		tt.Frame()
	}
	for _, label := range []string{"断开接入", "模型列表", "查看会话", "主模型", "推理强度", "子 Agent 路由模型", "子 Agent 推理强度", "查看最近请求"} {
		if rect, ok := tt.Find(label); !ok || rect.Y+rect.H > 303 || rect.X+rect.W > 536 {
			t.Fatalf("control %s outside minimum window: %+v", label, rect)
		}
	}
	for _, kind := range []string{"技能", "MCP 服务", "指令集"} {
		click(kind)
		if host.id != "codex" || host.kind != kind {
			t.Fatalf("lost resource filter: %s %s", host.id, host.kind)
		}
	}
	click("请求路由")
	if host.id != "02-Requests" || host.kind != "请求路由" {
		t.Fatal("lost route destination")
	}
	click("查看最近请求")
	if host.query.Agent != "codex" || host.query.Route != 83 || host.query.Computer != usage.ThisComputer {
		t.Fatalf("request not scoped to the selected Agent: %+v", host.query)
	}
	for _, value := range []string{"localtest/other", provider.CodexSubagentLead, ""} {
		agent := d.Agents.Data.Agents["codex"]
		field, _ := agent.QuickField("subagent_model")
		click(widgets.NameOf(agent.Choices[field.ID], field.Note))
		anchor, found := tt.AccessByRole(ui.RoleButton, "子 Agent 路由模型")
		popup, open := tt.AccessByRole(ui.RolePopup, "")
		a, b := anchor.Bounds, popup.Bounds
		if !found || !open || b.Y < a.Y+a.H && b.Y+b.H > a.Y {
			t.Fatalf("subagent model field %v covered by popup %v", a, b)
		}
		// The narrow content area may fit only the current choice.
		tt.Type(widgets.NameOf(agent.Choices[field.ID], value))
		tt.Frame()
		click("选择子 Agent 路由模型 " + value)
		if host.err != nil || settings.Ref().CodexSubagentModel != value {
			t.Fatalf("subagent route %q: %v", value, host.err)
		}
		d.Agents.Data = read()
		tt.Frame()
	}
	click("上下文与压缩")
	for _, label := range []string{"上下文窗口", "长对话压缩", "压缩触发比例", "后台压缩"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatal("missing Codex setting", label)
		}
	}
	click("配置预览")
	if !tt.HasText(a.path) || !tt.HasText("重新应用") || tt.HasText("预览断开与恢复") {
		t.Fatal("configuration preview lost its source, reapply action or duplicated disconnect")
	}
	if !tt.HasText("localtest/demo") || tt.HasText("配置路由") || tt.HasText("接入状态") {
		t.Fatal("configuration preview lost the route or repeated the header and model", tt.Texts())
	}
	click("断开接入")
	if host.err != nil || host.sheet == nil || !strings.HasPrefix(host.sheet.Title, "断开接入") {
		t.Fatal("the header did not open the restoration preview", host.err)
	}
	click("高级设置")
	if !tt.HasText("子 Agent 默认模型") || !tt.HasText("登录方式") {
		t.Fatal("missing Codex advanced fields")
	}
	click("快捷切换")
	d.ContentWidth = 626
	tt.SetSize(626, 480)
	tt.Frame()
	click("搜索本机 Agent")
	tt.Type("claude code")
	tt.Frame()
	if _, ok := tt.Find("选择 claude"); !ok {
		t.Fatal("multi-word Agent search lost Claude Code")
	}
	tt.Type(" missing")
	tt.Frame()
	if !tt.HasText("暂无匹配的本机 Agent") {
		t.Fatal("empty search retained a stale detail panel")
	}
	click("清除 Agent 搜索")
	if !tt.Focused("搜索本机 Agent") || !tt.HasText("子 Agent 路由模型") || d.agentMenu.Selected != "codex" {
		t.Fatal("clearing the search lost the selected Agent or search focus")
	}
	a.ID = "codex@wsl:Test"
	d.Agents.Data.Agents[a.ID] = a
	d.Agents.Data.Items = append(d.Agents.Data.Items, widgets.Item{ID: a.ID, Name: a.Name})
	d.OpenAgent(a.ID)
	tt.Frame()
	click("技能")
	if host.id != a.ID {
		t.Fatal("resource navigation lost the WSL installation", host.id)
	}
}

func TestAgentDisabledPages(t *testing.T) {
	widgets.LoadDesign()
	d := Manager{Runtime: &core.Runtime{}, Host: new(agentPageHost)}
	a := AgentInfo{ID: "fixture", Name: "Fixture", Connected: true}
	for _, width := range []float32{466, 626} {
		d.ContentWidth = width
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			ui.Column(c).Fill().Children(func() { d.agentHeader(c, &AgentCatalog{}, a) })
		}, int(d.DetailWidth()), 130)
		for _, off := range []core.DisabledPages{{Sessions: true}, {Library: true}, {Sessions: true, Library: true}, {}} {
			d.SetDisabledPages(off)
			tt.Frame()
			check := func(label string, visible bool) {
				t.Helper()
				if _, ok := tt.Find(label); ok != visible {
					t.Fatalf("%q visibility at width %v with %+v: got %v", label, width, off, ok)
				}
			}
			check("查看会话", !off.Sessions)
			for _, label := range []string{"技能", "MCP 服务", "指令集"} {
				check(label, !off.Library)
			}
			check("网关", true)
			check("请求路由", true)
		}
	}
}

func TestAgentRouteEvidence(t *testing.T) {
	f := widgets.Item{ID: "model", Note: "magpie/group/fast"}
	a := AgentInfo{ID: "codex", Fields: []widgets.Item{f}, Options: map[string][]agent.Option{"model": {{Value: f.Note, Ref: "group/fast", Label: "快速组"}}}}
	if label := a.configuredRoute(); !strings.Contains(label, "路由组") || !strings.Contains(label, "group/fast") {
		t.Fatal(label)
	}
	now := time.Now()
	p := &stats.Page{Rows: []stats.Request{
		{Agent: "codex", Source: usage.SourceSession, At: now},
		{Agent: "codex", Source: usage.SourceGateway, At: now, Remote: true},
		{Agent: "codex@wsl:Ubuntu", Source: usage.SourceGateway, At: now},
		{Agent: "codex", Source: usage.SourceProbe, At: now},
	}}
	if r := recentAgentRequest(p, a.ID); r != nil {
		t.Fatal("presented another source as a local gateway request")
	}
	p.Through = &stats.Page{Rows: []stats.Request{
		{Agent: "codex", At: now.Add(-time.Hour), Source: usage.SourceGateway, Model: "old"},
		{Agent: "codex", At: now, Source: usage.SourceGateway, FailedTry: true},
		{Agent: "codex", At: now, Source: usage.SourceGateway, Requested: "group/fast", Provider: "relay", Model: "route", Served: "reply", Route: 14},
	}}
	r := recentAgentRequest(p, a.ID)
	if r == nil || r.Served != "reply" {
		t.Fatal("did not select latest terminal attempt")
	}
	title, tip := agentRequestText(r)
	if !strings.Contains(title, "group/fast → relay/reply") || !strings.Contains(tip, "路由 #14") || !strings.Contains(tip, "route") {
		t.Fatal(title, tip)
	}
	if title, _ := agentRequestText(&stats.Request{Provider: "relay", Requested: "group/fast"}); title != "group/fast" {
		t.Fatal("inferred a served model from the requested group", title)
	}
	if title, _ := agentRequestText(&stats.Request{Provider: "relay", Model: "alias", Wire: "vendor/variant"}); title != "vendor/variant（relay）" {
		t.Fatal("lost the upstream model ID", title)
	}
	a.Fields = []widgets.Item{{ID: "effort", Note: "high"}}
	a.Options = map[string][]agent.Option{"effort": {{Value: "high"}}}
	if strings.Contains(a.modelLabel(), "high") {
		t.Fatal("reasoning effort was shown as a configured model")
	}
}

func TestAgentWindows(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	if err := provider.SetAgentContexts("codex", map[string]int{"*": 128000, "offline/kept": 70000}); err != nil {
		t.Fatal(err)
	}
	a := AgentInfo{ID: "codex@wsl:Test", listID: "codex", preferences: readAgentPreferences(settings.Ref(), "codex")}
	e, stale := newAgentWindows(a, []provider.Entry{{ID: "relay/m"}}), newAgentWindows(a, nil)
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { e.view(c) })
	}, 458, 420)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err)
		}
		tt.Frame()
	}
	click("窗口大小 *")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("1.5m")
	click("单独设置模型")
	click("选择单独设置模型 relay/m")
	if e.values["relay/m"] != "1.5m" {
		t.Fatal("model did not inherit the edited window", e.values)
	}
	e.values["relay/m"] = "invalid"
	if _, err := e.save(t.Context()); err == nil || !maps.Equal(provider.AgentContexts("codex"), a.preferences.windows) {
		t.Fatal("invalid window partly applied")
	}
	click("常用窗口 relay/m")
	click("选择常用窗口 relay/m 256K")
	if _, err := e.save(t.Context()); err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"*": 1500000, "offline/kept": 70000, "relay/m": 256000}
	if !maps.Equal(provider.AgentContexts("codex"), want) || len(provider.AgentContexts("claude")) != 0 {
		t.Fatal("per-model windows not preserved")
	}
	if _, err := stale.save(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale window editor overwrote a newer setting", err)
	}
	for _, v := range []string{"0", "-1", "101%", "1.5", "%"} {
		if _, err := agentPercent(v); err == nil {
			t.Fatal("invalid percent", v)
		}
	}
	if n, err := agentPercent("90%"); err != nil || n != 90 {
		t.Fatal(n, err)
	}
}

func TestAgentRestorePreview(t *testing.T) {
	testenv.IsolateAccounts(t)
	before := []byte("{\n  \"api_key\": \"example-secret\",\n  \"model\": \"current\"\n}")
	after := []byte("{\n  \"model\": \"original\"\n}")
	path := filepath.Join(t.TempDir(), "test.json")
	if err := os.WriteFile(path, before, 0600); err != nil {
		t.Fatal(err)
	}
	plans, executions, left := 0, 0, 0
	live := &agent.Agent{ID: "example", Name: "Example", Native: &agent.NativeConnection{
		Disconnect: func() (*agent.DisconnectPlan, error) {
			plans++
			return &agent.DisconnectPlan{Files: []agent.PlannedFile{{Path: path, Before: before, After: after}}}, nil
		},
		Execute: func(*agent.DisconnectPlan) error { executions++; return nil },
	}, Left: func() error { left++; return nil }}
	preview, err := readAgentRestore(live)
	if err != nil || len(preview.files) != 1 || executions != 0 {
		t.Fatal("preview was not read-only", err)
	}
	if text := preview.files[0].Note; strings.Contains(text, "example-secret") || !strings.Contains(text, "model") {
		t.Fatal("incorrect preview", text)
	}
	after = []byte("{}")
	if !errors.Is(preview.disconnect(live), core.ErrChanged) || executions != 0 {
		t.Fatal("changed restore plan accepted")
	}
	after = []byte("{\n  \"model\": \"original\"\n}")
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := preview.disconnect(live); err == nil || executions != 0 || left != 0 {
		t.Fatal("external edit to a file in the plan was ignored")
	}
	if err := os.WriteFile(path, before, 0600); err != nil {
		t.Fatal(err)
	}
	if err := preview.disconnect(live); err != nil || plans != 4 || executions != 1 || left != 1 {
		t.Fatal("confirmed preview was not applied exactly once", err)
	}
}

func TestAgentCompactChoices(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	h := new(agentPageHost)
	d := Manager{Runtime: &core.Runtime{}, Host: h}
	a := AgentInfo{ID: "codex", Name: "Codex", listID: "codex", preferences: readAgentPreferences(settings.Ref(), "codex")}
	d.editAgentCompact(a)
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { h.sheet.Body(c) })
	}, 458, 266)
	for _, label := range []string{"跟随全局", "选择压缩方式 full"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err)
		}
	}
	if _, err := h.sheet.Apply(t.Context()); err != nil || !settings.Ref().ForAgent("codex").FullContext {
		t.Fatal("did not persist compact choice", err)
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale compact editor accepted")
	}
}
