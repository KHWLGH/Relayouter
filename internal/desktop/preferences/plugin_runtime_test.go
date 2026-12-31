package preferences

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

func writePluginJSON(t *testing.T, path string, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	writePluginFixture(t, path, string(data))
	return data
}

func TestPluginMovedSubscriptions(t *testing.T) {
	d, host := isolatedPluginEditor(t)
	dir := t.TempDir()
	pkg := provider.MovePackage("cursor")
	if pkg == "" {
		t.Fatal("missing Cursor migration")
	}
	writePluginFixture(t, filepath.Join(dir, "index.html"), "<p>local</p>")
	writePluginFixture(t, filepath.Join(dir, "package.json"), fmt.Sprintf(`{"name":%q,"magpie":{
		"page":{"file":"index.html","title":"Metrics","titles":{"zh":"指标","ja":"計測"}},
		"panels":[{"file":"index.html","title":"Project notes","titles":{"zh":"项目便签"},"slot":"provider"}]
	}}`, pkg))
	entry := plugin.Entry{Spec: dir, Options: map[string]any{"keep": true}}
	writePluginJSON(t, plugin.ListPath(), plugin.List{Plugins: []plugin.Entry{entry}})
	before := installedExtension(entry)
	path := filepath.Join(filepath.Dir(provider.Path()), "migrations.json")
	// Older migrations have no package and inherit the provider's mover.
	moves := map[string]provider.Migration{
		"cursor": {State: provider.MovePlugin},
		"kiro":   {State: provider.MovePlugin, Package: pkg},
		"zed":    {State: provider.MoveRemoved, Package: pkg},
	}
	writePluginJSON(t, path, moves)
	if err := before.toggle(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("a newly moved subscription bypassed confirmation", err)
	}
	p := installedExtension(entry)
	if !slices.Equal(p.moved, []string{"cursor", "kiro"}) {
		t.Fatalf("wrong migration list %v", p.moved)
	}
	d.pluginInfo(p)
	detail := ui.NewTester(host.sheet.Body, 458, 320)
	if detail.HasText("检查运行状态") || !detail.HasText("cursor、kiro") {
		t.Fatal("page-only plugin detail", detail.Texts())
	}
	host.PromptSheet(nil)
	d.Settings.Busy = true
	d.pluginScope = "已安装"
	tt := ui.NewTester(func(c *ui.Context) {
		if host.sheet != nil {
			host.sheet.Body(c)
			return
		}
		d.SettingView(c, &Configuration{plugins: []extension{p}})
	}, 536, 290)
	confirm := func(action, verb string) {
		t.Helper()
		if err := tt.Click(action + " 指标"); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
		if host.sheet == nil || host.sheet.Submit != verb || !tt.HasText("cursor、kiro") {
			t.Fatalf("%s omitted affected subscriptions: %v", verb, tt.Texts())
		}
		if _, err := p.entry(); err != nil {
			t.Fatal("changed before confirmation", err)
		}
	}
	confirm("启用", "停用")
	host.PromptSheet(nil)
	tt.Frame()
	confirm("启用", "停用")
	delete(moves, "kiro")
	writePluginJSON(t, path, moves)
	if _, err := host.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted an outdated confirmation", err)
	}
	moves["kiro"] = provider.Migration{State: provider.MovePlugin, Package: pkg}
	writePluginJSON(t, path, moves)
	result, err := host.sheet.Apply(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	host.sheet.Success(result)
	host.PromptSheet(nil)
	list, err := plugin.LoadChecked()
	if err != nil || len(list.Plugins) != 1 || !list.Plugins[0].Off || list.Plugins[0].Options["keep"] != true {
		t.Fatal("did not preserve the disabled plugin and options", err)
	}

	// Even a stale route catalog must not let a disabled match open.
	d.PluginPages.Data = &[]magpieapi.PluginPage{
		{Spec: dir, Key: "metrics", Title: "指标"},
		{Spec: dir, Key: "notes", Slot: "provider", Title: "项目便签"},
	}
	p = installedExtension(list.Plugins[0])
	d.pluginScope = "已停用"
	for _, query := range []string{"METRICS", "計測", "项目便签", "project notes", "供应商面板"} {
		d.pluginFilter = query
		tt.Frame()
		if _, ok := tt.Find("启用 指标"); !ok || tt.HasText("打开") || tt.HasText("选择供应商") {
			t.Fatal("disabled search exposed routes or omitted result", query, tt.Texts())
		}
	}
	confirm("卸载", "卸载")
	result, err = host.sheet.Apply(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	host.sheet.Success(result)
	if len(*d.PluginPages.Data) != 0 || len(plugin.Load().Plugins) != 0 {
		t.Fatal("uninstall left routes or list entries")
	}
	for _, id := range p.moved {
		if move, ok := provider.MigrationOf(id); !ok || move.State != provider.MoveRemoved {
			t.Fatal("missing migration update", id)
		}
	}
}

func TestPluginStopPartialFailure(t *testing.T) {
	d, host := isolatedPluginEditor(t)
	entry := plugin.Entry{Spec: t.TempDir()}
	writePluginFixture(t, filepath.Join(entry.Spec, "package.json"), `{"name":"local-probe"}`)
	list := plugin.List{Plugins: []plugin.Entry{entry}}
	writePluginJSON(t, plugin.ListPath(), list)
	p := installedExtension(entry)
	d.PluginPages.Data = &[]magpieapi.PluginPage{{Spec: p.id}, {Spec: "other"}}
	problem := errors.New("migration write failed")
	calls := 0
	d.confirmPluginStop(p, "卸载", "确认卸载", func(ctx context.Context, spec string) error {
		calls++
		if calls == 1 {
			return problem
		}
		if err := plugin.Remove(ctx, spec); err != nil {
			return err
		}
		return problem
	})
	s := host.sheet
	writePluginFixture(t, plugin.ListPath(), `{"plugins":[{"spec":"other","off":"invalid"}]}`)
	if _, err := s.Apply(t.Context()); !errors.Is(err, plugin.ErrListUnreadable) || calls != 0 {
		t.Fatal("unreadable configuration was treated as a completed uninstall", err)
	}
	writePluginJSON(t, plugin.ListPath(), list)
	if _, err := s.Apply(t.Context()); !errors.Is(err, problem) || len(*d.PluginPages.Data) != 2 {
		t.Fatal("a failed uninstall revoked a live page", err)
	}
	warning, err := s.Apply(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	s.Success(warning)
	if pages := *d.PluginPages.Data; len(pages) != 1 || pages[0].Spec != "other" || !strings.Contains(d.Notice, problem.Error()) {
		t.Fatal("committed uninstall kept its route or lost its error", pages, d.Notice)
	}
	if _, err := s.Apply(t.Context()); !errors.Is(err, core.ErrChanged) || calls != 2 {
		t.Fatal("repeated an already committed operation", err)
	}
}

func TestPluginServerControls(t *testing.T) {
	d, h := isolatedPluginEditor(t)
	e := plugin.Entry{Spec: "probe@1.0.0"}
	writePluginJSON(t, plugin.ListPath(), plugin.List{Plugins: []plugin.Entry{e}})
	writePluginFixture(t, filepath.Join(plugin.Target(e.Spec), "package.json"), `{"name":"probe","version":"1.0.0","main":"index.js"}`)
	writePluginJSON(t, filepath.Join(settings.Dir(), "library.json"), library.Library{MCP: []*library.Server{{Plugin: "probe", Name: "probe-tools", Transport: "http", URL: "https://example.invalid", Agents: []string{"claude"}}}})
	d.pluginInfo(installedExtension(e))
	if h.sheet == nil || h.sheet.Body == nil {
		t.Fatal("missing plugin")
	}
	if err := ui.NewTester(h.sheet.Body, 460, 1200).Click("启用服务"); err != nil {
		t.Fatal(err)
	}
	if h.sheet.Submit != "隐藏工具" {
		t.Fatal("switch must confirm before saving")
	}
	if _, err := h.sheet.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s, ok := library.PluginServers()["probe"]; !ok || s.On {
		t.Fatal("server not hidden")
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale plugin action", err)
	}
	writePluginJSON(t, filepath.Join(settings.Dir(), "library.json"), library.Library{MCP: []*library.Server{
		{Plugin: "probe", Name: "probe-tools", Hidden: true, Transport: "http", URL: "https://example.invalid"},
	}})
	d.pluginInfo(installedExtension(e))
	if err := ui.NewTester(h.sheet.Body, 460, 1200).Click("启用服务"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	if scope := pluginServerScope(library.PluginServers()["probe"]); scope != "已启用，未分配" {
		t.Fatalf("enabled service expanded its assignment: %q", scope)
	}
}

func TestPluginRuntimeReports(t *testing.T) {
	d, host := isolatedPluginEditor(t)
	t.Setenv("MAGPIE_BUN", "")
	const probe = "probe@2.0.0"
	const bad = "blocked@1.0.0"
	const unsafe = "@magpie-community/opencode-agy-tui-auth"
	entries := []plugin.Entry{{Spec: probe}, {Spec: bad, Off: true}, {Spec: unsafe}}
	data := writePluginJSON(t, plugin.ListPath(), plugin.List{Plugins: entries})
	for spec, version := range map[string]string{probe: "2.0.0", bad: "1.0.0", unsafe: "0.1.117"} {
		writePluginFixture(t, filepath.Join(plugin.Target(spec), "package.json"), fmt.Sprintf(`{"name":%q,"version":%q,"main":"index.js"}`, plugin.Name(spec), version))
	}
	writePluginFixture(t, filepath.Join(settings.Dir(), "plugin-malware.json"),
		`{"flagged":[{"package":"blocked","version":"1.0.0","id":"GHSA-example"}]}`)
	writePluginJSON(t, filepath.Join(settings.Dir(), "plugin-loaded.json"), map[string]any{
		"list": fmt.Sprintf("%x", sha256.Sum256(data)),
		"plugins": []plugin.Loaded{
			{Spec: probe, Crashed: true, Error: "test crash"},
			{Spec: bad, Error: "stale error"},
		},
	})
	cfg, err := readPlugins(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for spec, want := range map[string]string{probe: "上次加载时宿主崩溃", bad: "GHSA-example", unsafe: "0.1.118"} {
		d.pluginFilter = spec
		tt := ui.NewTester(func(c *ui.Context) { d.SettingView(c, cfg) }, 536, 300)
		if !tt.HasText(want) {
			t.Fatal("catalog missing diagnostic", spec, tt.Texts())
		}
		if spec == bad {
			_ = tt.Click("启用 blocked")
			if !plugin.Load().Plugins[1].Off {
				t.Fatal("re-enabled a flagged version")
			}
		}
		if err := tt.Click("插件详情 " + plugin.Name(spec)); err != nil {
			t.Fatal(err)
		}
		sheet := ui.NewTester(host.sheet.Body, 430, 400)
		if _, ok := sheet.Find("检查运行状态"); ok != (spec == probe) {
			t.Fatal("wrong host check availability", spec, sheet.Texts())
		}
		host.PromptSheet(nil)
	}
	if plugin.Running() {
		t.Fatal("reading the catalog or detail started a host")
	}
	info, err := readPluginInfo(probe, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		item plugin.Loaded
		want string
	}{
		{plugin.Loaded{Spec: probe}, "宿主已加载"},
		{plugin.Loaded{Spec: probe, Error: "invalid export"}, "加载失败，invalid export"},
		{plugin.Loaded{Spec: probe, Ended: "process.exit(1)", Error: "refused"}, "尝试退出宿主，process.exit(1)"},
		{plugin.Loaded{Spec: probe, Crashed: true}, "宿主崩溃"},
	} {
		status, err := info.checkRuntime(t.Context(), func(context.Context) ([]plugin.Loaded, error) {
			return []plugin.Loaded{{Spec: "probe@1.0.0", Error: "wrong version"}, test.item}, nil
		})
		if err != nil || status == nil || !strings.Contains(status.status, test.want) {
			t.Fatal("unexpected load result", test.want, status, err)
		}
	}
	for _, failure := range []error{nil, errors.New("host unavailable")} {
		status, err := info.checkRuntime(t.Context(), func(context.Context) ([]plugin.Loaded, error) {
			return []plugin.Loaded{{Spec: "probe@1.0.0"}}, failure
		})
		if status != nil || err == nil || failure != nil && !errors.Is(err, failure) {
			t.Fatal("reported success without a matching host response", err)
		}
	}
	entries[0].Off = true
	writePluginJSON(t, plugin.ListPath(), plugin.List{Plugins: entries})
	if _, err := info.checkRuntime(t.Context(), func(context.Context) ([]plugin.Loaded, error) {
		t.Fatal("consulted the host for a stale plugin")
		return nil, nil
	}); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale detail did not reject check", err)
	}
	if len(cachedPluginRuntime().lastErrors) != 0 {
		t.Fatal("trusted an obsolete host report")
	}
}

func TestPluginHookPageDiagnostics(t *testing.T) {
	d, host := isolatedPluginEditor(t)
	t.Setenv("MAGPIE_BUN", "")
	dir := t.TempDir()
	writePluginFixture(t, filepath.Join(dir, "package.json"), `{"name":"hook-page","magpie":{
		"page":{"file":"index.html","service":{"port":3457}},"hooks":"hook.ts",
		"permissions":["providers:list","skills:read","unknown:read","unknown:read"]
	}}`)
	writePluginFixture(t, filepath.Join(dir, "index.html"), "<p>Local</p>")
	writePluginFixture(t, filepath.Join(dir, "hook.ts"), "export function onRequest() {}")
	entry := plugin.Entry{Spec: dir}
	writePluginJSON(t, plugin.ListPath(), plugin.List{Plugins: []plugin.Entry{entry}})
	info, err := readPluginInfo(dir, true)
	if err != nil || !info.hosted || info.hookFile == "" || !info.requestsSkills ||
		!slices.Equal(info.unsupported, []string{"unknown:read"}) || !slices.Equal(info.window.Reads, []string{"providers:list"}) {
		t.Fatalf("wrong host or permissions: %+v %v", info, err)
	}
	d.pluginInfo(*info.installed)
	sheet := ui.NewTester(host.sheet.Body, 480, 850)
	for _, want := range []string{"检查运行状态", "请求钩子需要 Bun", "本机缺少 Bun", "工具权限声明", "不支持的权限", "unknown:read"} {
		if !sheet.HasText(want) {
			t.Fatal("missing diagnostic", want, sheet.Texts())
		}
	}
	pages, err := magpieapi.Local.PluginPages(t.Context())
	if err != nil || len(pages) != 1 {
		t.Fatal("a hook must not hide its static page", err)
	}
	frame, err := magpieapi.Local.Frame(t.Context(), pages[0], false, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer frame.Close()
	if !frame.NeedsBun() || frame.ServicePreload() != "" || !strings.Contains(pluginHostWarning(frame), "缺少 Bun") {
		t.Fatal("hook lost its diagnostic or gained access to a service")
	}
	if _, err := info.inspectRuntime(t.Context(), false); err == nil || !strings.Contains(err.Error(), "缺少 Bun") {
		t.Fatal("missing runtime did not fail locally", err)
	}
	t.Setenv("MAGPIE_BUN", filepath.Join(dir, "missing.exe"))
	if _, err := info.inspectRuntime(t.Context(), true); err == nil || !strings.Contains(err.Error(), "MAGPIE_BUN") || plugin.Running() {
		t.Fatal("an invalid override was treated as a usable runtime", err)
	}
	result, err := info.checkRuntime(t.Context(), func(context.Context) ([]plugin.Loaded, error) {
		return []plugin.Loaded{{Spec: dir}}, nil
	})
	if err != nil || result.failed || !strings.Contains(result.skills, "未授予") || !strings.Contains(result.hooks, "未返回") {
		t.Fatal("manifest claims were treated as live permissions or activity", result, err)
	}
	states := map[string]plugin.GatewayState{dir: {Calls: 3, Failures: 1, LastOutcome: "timeout"}}
	if got := pluginHookStatus(states, dir); got != "调用 3 次，失败 1 次，最近结果为超时" {
		t.Fatal(got)
	}
	result, err = info.checkRuntime(t.Context(), func(context.Context) ([]plugin.Loaded, error) {
		return []plugin.Loaded{{Spec: dir, ReadsSkills: true}}, nil
	})
	if err != nil || !strings.Contains(result.skills, "工具可读取") {
		t.Fatal("missed the host's skills permission", result, err)
	}
	_, err = info.checkRuntime(t.Context(), func(context.Context) ([]plugin.Loaded, error) {
		entry.Options = map[string]any{"changed": true}
		writePluginJSON(t, plugin.ListPath(), plugin.List{Plugins: []plugin.Entry{entry}})
		return []plugin.Loaded{{Spec: dir}}, nil
	})
	if !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale runtime result was accepted", err)
	}
}

func TestPluginRuntimeLayout(t *testing.T) {
	d, _ := isolatedPluginEditor(t)
	defer widgets.Theme(false)
	detail := pluginDetail{canCheck: true}
	detail.info.Data = &pluginInfo{installed: &extension{name: "状态探针", id: "probe", enabled: true}}
	detail.runtime.Issue = strings.Repeat("无法启动插件宿主。", 6)
	for _, size := range []struct {
		width, height int
		dark          bool
		scale         float32
	}{
		{560, 420, true, 1.5},
		{660, 600, false, 1},
		{1024, 760, true, 2},
	} {
		// Match the 510 DIP side sheet and its fixed header and footer.
		tt := pluginTester(func(c *ui.Context) {
			ui.Column(c).Width(510).FillHeight().PaddingX(26).PaddingY(67).Children(func() {
				widgets.ScrollPage(c, "form", func() {
					ui.Box(c).Height(20)
					detail.installedBody(c, d)
				})
			})
		}, size.width-24, size.height, size.dark, size.scale)
		for _, label := range []string{"检查运行状态", "必要时会启动插件宿主", "检查失败", detail.runtime.Issue, "编辑插件选项", "查看插件说明"} {
			r, ok := tt.Find(label)
			if !ok || r.X < 38 || r.X+r.W > 12+510-26 || r.Y < 67 || r.Y+r.H > float32(size.height-67) {
				t.Fatalf("clipped %s at %d×%d: %v", label, size.width, size.height, r)
			}
		}
	}
}
