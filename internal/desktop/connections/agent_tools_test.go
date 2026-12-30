package connections

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

type agentToolHost struct {
	agentPageHost
	preparing string
	reloaded  bool
}

func (h *agentToolHost) Reload() { h.reloaded = true }

// Check the entry point without contacting any registries or package managers.
func (h *agentToolHost) Prepare(title string, _ func(context.Context) (*core.Sheet, error)) {
	h.preparing = title
}

func toolTester(width int, draw func(*ui.Context)) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { draw(c) })
	}, width, 800)
}

func TestAgentToolsQuickFind(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	host := new(agentToolHost)
	a := AgentInfo{ID: "codex", Name: "Codex", listID: "codex"}
	d := Manager{Host: host, Runtime: &core.Runtime{ContentWidth: 536}}
	cat := &AgentCatalog{Items: []widgets.Item{{ID: a.ID, Name: a.Name}}, Agents: map[string]AgentInfo{a.ID: a}}
	d.Agents.Data = cat
	d.OpenAgentField(a.ID, "上下文与压缩", "Context Mode")
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { d.AgentView(c, cat) })
	}, 536, 303)
	if host.id != "Agents" || !d.agentTarget.until.IsZero() {
		t.Fatal("jump consumed before tool discovery")
	}
	cat.tools.rtk.Busy = true
	cat.tools.mode.Data = &library.CtxModeView{NodeOK: true, Agents: []library.CtxModeAgent{{ID: a.ID, On: true, Version: "2.2.0"}}}
	tt.Frame()
	cat.tools.rtk.Busy = false
	cat.tools.rtk.Data = &library.RTKView{Path: "/rtk", Agents: []library.RTKAgent{{ID: a.ID, Blocked: "Please update RTK to use the hook."}}}
	tt.Frame()
	if r, ok := tt.Find("Context Mode · 停用"); !ok || r.Y < 123 || r.Y+r.H > 303 {
		t.Fatal("late RTK probe pushed the targeted control out of view", r)
	}
	for _, name := range []string{"Context Mode", "RTK"} {
		d.OpenAgentField(a.ID, "上下文与压缩", name)
		tt.Frame()
		if r, ok := tt.Find(name); !ok || r.H == 0 || r.Y < 123 || r.Y+r.H > 303 || d.agentTarget.until.IsZero() {
			t.Fatal("target outside detail viewport", name, r, tt.Texts())
		}
	}
	d.SetDisabledPages(core.DisabledPages{Library: true})
	d.OpenAgentField(a.ID, "上下文与压缩", "RTK")
	tt.Frame()
	if tt.HasText("RTK") || tt.HasText("Context Mode") || !strings.Contains(d.Notice, "资源库") {
		t.Fatal("disabled library exposed tool controls")
	}
}

func TestAgentToolConfirmation(t *testing.T) {
	read := isolatedAgentCatalog(t)
	a := read().Agents["codex"]
	host := new(agentToolHost)
	d := Manager{Host: host, Runtime: &core.Runtime{}}
	changes := 0
	apply := func(context.Context) (string, error) {
		changes++
		return toolResult("已启用", "backup-folder", "install-note", []string{a.ID}), nil
	}
	s := d.toolConfirmation(a, "RTK", "启用", "test", apply)
	s.Dismiss()
	if changes != 0 || host.reloaded {
		t.Fatal("opening or cancelling invoked the installer")
	}
	result, err := s.Apply(t.Context())
	if err != nil || changes != 1 {
		t.Fatal("confirmed action", changes, err)
	}
	s.Success(result)
	if host.sheet == nil || host.sheet.Apply != nil || !strings.Contains(result, "backup-folder") ||
		!strings.Contains(result, "install-note") || !strings.Contains(result, "重启 codex") {
		t.Fatal("lost library result", result)
	}
	a.path += ".moved"
	stale := d.toolConfirmation(a, "Context Mode", "停用", "test", apply)
	if _, err := stale.Apply(t.Context()); !errors.Is(err, core.ErrChanged) || changes != 1 {
		t.Fatal("installer ran on another configuration", changes, err)
	}
	stale.Issue = core.ErrChanged.Error()
	stale.Dismiss()
	if !host.reloaded {
		t.Fatal("failed action kept stale tool state")
	}
}

func TestAgentToolsControls(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	host := new(agentToolHost)
	a := AgentInfo{ID: "claude#work", Name: "Work", listID: "claude"}
	d := Manager{Host: host, Runtime: &core.Runtime{}}
	cat := &AgentCatalog{}
	d.Agents.Data = cat
	rtk := &library.RTKView{Path: "/bin/rtk", Version: "1.0", OffPath: true, PathDir: "/bin",
		Agents: []library.RTKAgent{{ID: "claude"}, {ID: a.ID, On: true}}}
	mode := &library.CtxModeView{NodeOK: true, Node: "24.15.0",
		Agents: []library.CtxModeAgent{{ID: "claude"}, {ID: a.ID, On: true, Get: true, Version: "2.2.0"}}}
	cat.tools.rtk.Data, cat.tools.mode.Data = rtk, mode
	for _, w := range []float32{392, 466, 536, 810, 1050} {
		d.ContentWidth = w
		width := int(d.DetailWidth())
		tt := toolTester(width, func(c *ui.Context) { d.agentTools(c, a) })
		for _, label := range []string{"RTK · 停用", "RTK · 修复 PATH", "RTK · 检查更新", "RTK · 查看统计",
			"Context Mode · 停用", "Context Mode · 检查更新", "Context Mode · 查看统计"} {
			if r, ok := tt.Find(label); !ok || r.X < 0 || r.X+r.W > float32(width) || r.W < 38 {
				t.Fatalf("%d: %q outside pane: %+v %v", width, label, r, tt.Texts())
			}
			host.sheet, host.preparing = nil, ""
			if err := tt.Click(label); err != nil {
				t.Fatal(width, label, err)
			}
			switch {
			case strings.Contains(label, "检查更新"):
				if host.preparing == "" || host.sheet != nil {
					t.Fatal("version check should use Prepare", label)
				}
			case strings.Contains(label, "查看统计"):
				if host.sheet == nil || host.sheet.Apply != nil {
					t.Fatal("expected read-only statistics", label)
				}
			default:
				s := host.sheet
				if s == nil || s.Apply == nil || !s.Back {
					t.Fatal("missing confirmation", label)
				}
				ctx, cancel := context.WithCancel(t.Context())
				cancel()
				if _, err := s.Apply(ctx); !errors.Is(err, context.Canceled) {
					t.Fatal("cancelled action touched the Agent", err)
				}
				body := toolTester(320, s.Body)
				if !body.HasText(a.ID) || strings.Contains(label, "Context Mode") && !body.HasText("Anthropic") ||
					strings.Contains(label, "PATH") && !body.HasText("/bin") {
					t.Fatal("confirmation lacks target or system impact", body.Texts())
				}
			}
		}
	}
}

func TestAgentRTKAvailability(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	host := new(agentToolHost)
	d := Manager{Host: host, Runtime: &core.Runtime{ContentWidth: 466}}
	d.Agents.Data = &AgentCatalog{}
	v := &library.RTKView{Path: "host-rtk", Version: "1.0.0", Upgrade: "host upgrade", Gain: &library.RTKGain{Commands: 10}}
	d.Agents.Data.tools.rtk.Data = v
	a := AgentInfo{ID: "codex@wsl:Test", Name: "Codex", listID: "codex"}
	v.Agents = []library.RTKAgent{{ID: "codex", On: true}}
	tt := toolTester(296, func(c *ui.Context) { d.agentTools(c, a) })
	if tt.HasText("RTK") {
		t.Fatal("host state leaked to WSL")
	}
	v.Agents = append(v.Agents, library.RTKAgent{ID: a.ID, WSL: "Test", On: true})
	v.WSL = []library.RTKDistro{{Name: "Other", Path: "wrong"}, {Name: "Test", Install: "distro installer"}}
	tt.Frame()
	if !tt.HasText("停用") || tt.HasText("检查更新") || tt.HasText("统计") || tt.Click("RTK · 安装") != nil {
		t.Fatal("missing binary must allow removing the hook or installing inside WSL", tt.Texts())
	}
	body := toolTester(320, host.sheet.Body)
	if !body.HasText("distro installer") || !body.HasText("WSL Test") || body.HasText("host upgrade") {
		t.Fatal("installation scope", body.Texts())
	}
	v.WSL[1].Asleep = true
	tt.Frame()
	if !tt.HasText("请先启动") || tt.HasText("停用") || tt.HasText("安装") {
		t.Fatal("sleeping WSL", tt.Texts())
	}
	a.ID = "codex"
	v.Agents[0].Blocked = "requires another version"
	tt.Frame()
	if !tt.HasText("停用") || !tt.HasText(v.Agents[0].Blocked) {
		t.Fatal("blocked hook could not be removed", tt.Texts())
	}
	v.Agents[0].On = false
	tt.Frame()
	if _, ok := tt.Find("RTK · 启用"); ok {
		t.Fatal("blocked hook could be enabled")
	}
	v.Agents[0].NoHook = true
	tt.Frame()
	if tt.HasText("检查更新") || tt.HasText("查看统计") || !tt.HasText("暂无可用钩子") {
		t.Fatal("unexpected actions for unsupported Agent", tt.Texts())
	}
	v.Agents[0] = library.RTKAgent{ID: a.ID}
	v.Path, v.Version, v.Install = "", "", "winget install rtk"
	tt.Frame()
	if err := tt.Click("RTK · 安装"); err != nil {
		t.Fatal(err)
	}
	body = toolTester(320, host.sheet.Body)
	if !body.HasText(v.Install) || !body.HasText("软件包和源协议") || body.HasText("distro installer") {
		t.Fatal("missing package manager consent", body.Texts())
	}
}

func TestAgentContextModeAvailability(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	for _, tc := range []struct {
		agent        library.CtxModeAgent
		nodeOK       bool
		want, absent string
	}{
		{library.CtxModeAgent{WSL: "Test"}, true, "WSL Test", "启用"},
		{library.CtxModeAgent{NoCLI: true}, true, "未找到命令行", "启用"},
		{library.CtxModeAgent{Err: "invalid config", On: true}, true, "invalid config", "停用"},
		{library.CtxModeAgent{OldNode: "18.0"}, true, "18.0", "启用"},
		{library.CtxModeAgent{}, false, library.CtxModeNode, "启用"},
		{library.CtxModeAgent{On: true}, false, "停用", "更新"},
		{library.CtxModeAgent{On: true}, true, "更新", "检查更新"},
		{library.CtxModeAgent{}, true, "启用", "更新"},
	} {
		d := Manager{Runtime: &core.Runtime{ContentWidth: 466}}
		d.Agents.Data = &AgentCatalog{}
		tc.agent.ID = "pi#work"
		d.Agents.Data.tools.mode.Data = &library.CtxModeView{NodeOK: tc.nodeOK, Agents: []library.CtxModeAgent{{ID: "pi", On: true}, tc.agent}}
		tt := toolTester(296, func(c *ui.Context) { d.agentTools(c, AgentInfo{ID: tc.agent.ID, Name: "Work"}) })
		_, absent := tt.Find("Context Mode · " + tc.absent)
		found := tt.HasText(tc.want)
		if tc.want == "启用" || tc.want == "停用" || tc.want == "更新" {
			_, found = tt.Find("Context Mode · " + tc.want)
		}
		if absent || !found {
			t.Fatalf("%+v: %v", tc, tt.Texts())
		}
	}
}

func TestAgentToolUpdatesAndStats(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	d := Manager{Runtime: &core.Runtime{}}
	a := AgentInfo{ID: "codex", Name: "Codex"}
	r := rtkTarget{path: "/bin/rtk", version: "1.9", upgrade: "winget upgrade rtk", admin: "system folder"}
	v := &library.RTKView{Latest: "1.10", Waiting: "winget"}
	if s := d.rtkUpdate(a, r, v); s.Apply != nil || !toolTester(320, s.Body).HasText("winget") {
		t.Fatal("offered upgrade before channel has it")
	}
	v.Waiting = ""
	s := d.rtkUpdate(a, r, v)
	body := toolTester(320, s.Body)
	if s.Apply == nil || !body.HasText(r.upgrade) || !body.HasText(r.admin) || !body.HasText("管理员") {
		t.Fatal("missing upgrade details", body.Texts())
	}
	cm := ctxModeTarget{CtxModeAgent: library.CtxModeAgent{ID: a.ID, On: true, Version: "2.2.9"}}
	if d.ctxModeUpdate(a, cm, "2.2.9").Apply != nil || d.ctxModeUpdate(a, cm, "2.2.10").Apply == nil {
		t.Fatal("incorrect context-mode update availability")
	}
	v.Gain = &library.RTKGain{Commands: 22, Saved: 1200, Pct: 40.5}
	v.CodexSandbox = "elevated"
	body = toolTester(320, rtkStats(v).Body)
	if !body.HasText("所有 Agent 和终端") || !body.HasText("1,200") || !body.HasText("40.5%") || !body.HasText("elevated") {
		t.Fatal("RTK statistics", body.Texts())
	}
	stats := &library.CtxModeStats{Projects: 2, Calls: 22, Saved: 4096, Agents: map[string]library.CtxModeUse{"claude": {Calls: 8, Saved: 502}}}
	view := &library.CtxModeView{Stats: stats}
	body = toolTester(320, ctxModeStats("claude#work", view).Body)
	if !body.HasText("同类 Agent 合计") || !body.HasText("126") || !body.HasText("1,024") {
		t.Fatal("incorrect scope or unit", body.Texts())
	}
	view.StatsErr = "unavailable"
	body = toolTester(320, ctxModeStats("claude", view).Body)
	if !body.HasText("unavailable") || body.HasText("1,024") {
		t.Fatal("partial totals shown on a read error")
	}
}
