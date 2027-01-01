package preferences

import (
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/pluginrt"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

const longPluginTitle = "请求分析与自定义日志导出工具（Request Inspector for Development Teams）"

func pluginLayoutFixture(d *Editor) *Configuration {
	d.PluginPages.Data = &[]magpieapi.PluginPage{
		{Spec: "magpie-usage-glance", Key: "glance", URL: "glance", Title: "Usage Glance", Titles: map[string]string{"zh": "用量速览"}, Replaces: "usage"},
		{Spec: "magpie-provider-notes", Key: "notes", Slot: "provider", Title: "供应商便签"},
	}
	d.pluginViews = map[string]*pluginView{"glance": {busy: true}}
	return &Configuration{plugins: []extension{
		{id: "magpie-usage-glance", name: "magpie-usage-glance", enabled: true},
		{id: "magpie-provider-notes", name: "magpie-provider-notes", enabled: true},
		{id: "@example/request-inspector", name: "@example/request-inspector", pageTitle: longPluginTitle},
		{id: "groups", builtin: true, enabled: true, opens: "groups"},
		{id: "library", builtin: true, enabled: true, parts: []pluginrt.Part{{Slot: "nav.page", Key: "library"}, {Slot: "nav.page", Key: "artifacts"}}},
		{id: "search", builtin: true, settings: "models"},
		{id: "sessions", builtin: true, enabled: true, inUse: true, opens: "sessions"},
		{id: "warmups", builtin: true, enabled: true, opens: "providers"},
		{id: "budget", builtin: true, enabled: true, essential: true, opens: "gateway"},
		{id: "gateway", builtin: true, enabled: true, essential: true, opens: "gateway", settings: "network #portList"},
		{id: "middleware", builtin: true, enabled: true, essential: true, opens: "plugins"},
		{id: "redact", builtin: true, enabled: true, essential: true, opens: "masking", settings: "privacy #maskMasterList"},
		{id: "tools", builtin: true, enabled: true, essential: true, opens: "plugins"},
		{id: "usage", builtin: true, enabled: true, essential: true, opens: "usage"},
	}}
}

func pluginTester(view func(*ui.Context), width, height int, dark bool, scale float32) *ui.Tester {
	widgets.Theme(dark)
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().PaddingX(12).Background(widgets.Paper).Font(widgets.Tokens.Font.En).
			TextColor(widgets.Ink).FontSize(widgets.Tokens.Type.Body).Children(func() { view(c) })
	}, width+24, height)
	tt.SetDark(dark)
	tt.SetScale(scale)
	tt.Frame()
	return tt
}

func pluginScreenshot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	folder := os.Getenv("RELAYOUTER_PREVIEWS")
	if folder == "" {
		return
	}
	if err := os.MkdirAll(folder, 0755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(folder, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestPluginLayout(t *testing.T) {
	d, host := isolatedPluginEditor(t)
	defer widgets.Theme(false)
	// Reserve the shell's caption, collapsed navigation and 46 DIP heading.
	const top = widgets.CaptionHeight + 36 + 46 + 1
	for _, size := range []struct {
		name          string
		width, height int
		dark          bool
		scale         float32
	}{
		{"plugins", 660 - 2*17, 600 - top, false, 1},
		{"plugins-small", 560 - 2*12, 420 - top, false, 1},
		{"plugins-dark", 560 - 2*12, 420 - top, true, 1.5},
		{"plugins-wide", 1024 - 138 - 61, 760 - (top - 36), true, 2},
		{"plugins-compact", 366, 350, false, 1},
	} {
		t.Run(size.name, func(t *testing.T) {
			cfg := pluginLayoutFixture(d)
			d.pluginFilter = ""
			d.ContentWidth = float32(size.width)
			tt := pluginTester(func(c *ui.Context) { d.SettingView(c, cfg) }, size.width, size.height, size.dark, size.scale)
			pluginScreenshot(t, tt, size.name)
			box := func(label string) ui.Rect {
				t.Helper()
				r, found := tt.Find(label)
				if !found || r.X < 12 || r.X+r.W > d.ContentWidth+12 || r.W < 18 || r.H < 12 || r.Y < 0 || r.Y+r.H > float32(size.height) {
					t.Fatalf("missing or clipped %s: %v", label, r)
				}
				return r
			}
			bar := box("搜索插件")
			if bar.X+bar.W > box("安装插件").X || box("插件市场").Y != bar.Y {
				t.Fatal("toolbar overlap or misalignment")
			}
			if box("启用 用量速览").X != box("启用 "+longPluginTitle).X || box("插件详情 用量速览").X != box("插件详情 "+longPluginTitle).X {
				t.Fatal("long titles moved the action columns")
			}
			title := box(longPluginTitle)
			if title.X+title.W > box("插件详情 "+longPluginTitle).X || title.X != box("供应商便签").X {
				t.Fatal("misaligned panel or title extending into the actions")
			}
			if size.width >= 536 {
				box("运行中")
				box("已停用")
			}
			box("打开原生用量")
			box("打开插件 用量速览")
			if err := tt.Click("选择供应商 供应商便签"); err != nil || host.sheet == nil || host.sheet.Title != "选择供应商" {
				t.Fatal("provider panel destination", err)
			}
			host.PromptSheet(nil)
			tt.Scroll(200, 180, 0, 900)
			tt.Frame()
			if box("搜索插件") != bar || tt.HasText("启用 用量与额度") {
				t.Fatal("toolbar scrolled or essential component received a switch")
			}
			box("打开用量")
			if size.name == "plugins" {
				pluginScreenshot(t, tt, "plugins-core")
			}
			if err := tt.Click("搜索插件"); err != nil {
				t.Fatal(err)
			}
			tt.Type("供应商面板")
			tt.Frame()
			box("选择供应商 供应商便签")
			if tt.HasText("模型路由组") {
				t.Fatal("panel search retained unrelated builtins")
			}
			tt.Type("无匹配")
			tt.Frame()
			box("没有匹配的插件")
			if size.name == "plugins" {
				pluginScreenshot(t, tt, "plugins-no-results")
			}
			if err := tt.Click("清空搜索插件"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			box("打开插件 用量速览")
			if !tt.Focused("搜索插件") {
				t.Fatal("clearing the search lost focus")
			}
			cfg.plugins = cfg.plugins[3:]
			tt.Frame()
			box("尚未安装第三方插件")
			if size.name == "plugins" {
				pluginScreenshot(t, tt, "plugins-builtins")
			}
			if box("启用 模型路由组").X != box("启用 资源库与作品").X {
				t.Fatal("multiple page links shifted the builtin switch")
			}
			if err := tt.Click("打开作品"); err != nil || host.section != "Artifacts" {
				t.Fatal("missing second builtin destination", err)
			}
			cfg.plugins = nil
			tt.Frame()
			box("尚未安装插件")
			if size.name == "plugins" {
				pluginScreenshot(t, tt, "plugins-empty")
			}
		})
	}
}

func TestPluginScopesAndPanelPicker(t *testing.T) {
	d, host := isolatedPluginEditor(t)
	cfg := pluginLayoutFixture(d)
	d.ContentWidth = 536
	tt := pluginTester(func(c *ui.Context) {
		widgets.Row(c, 46).Gap(6).Children(func() { d.PluginTabs(c) })
		d.plugins(c, cfg)
	}, 536, 365, false, 1)
	selectScope := func(tab, show, hidden string) {
		t.Helper()
		if err := tt.Click("筛选插件 " + tab); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.HasText(show) || tt.HasText(hidden) {
			t.Fatal(tab, tt.Texts())
		}
	}
	selectScope("页面与面板", "打开插件 用量速览", longPluginTitle)
	selectScope("已停用", longPluginTitle, "用量速览")
	selectScope("内置", "模型路由组", "用量速览")
	selectScope("已安装", "用量速览", "模型路由组")
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("no-match")
	if !tt.Focused("搜索插件") || !tt.HasText("没有匹配的插件") {
		t.Fatal("filter could not be reached by Ctrl+F")
	}
	tt.Key(0, ui.KeyEscape)
	if d.pluginFilter != "" || !tt.HasText("用量速览") {
		t.Fatal("escape failed to clear the filter")
	}
	for _, id := range []string{"selected", "excluded"} {
		if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "synthetic-" + id, Chat: "https://" + id + ".example.com/v1"}); err != nil {
			t.Fatal(err)
		}
	}
	(*d.PluginPages.Data)[1].Providers = []string{"selected"}
	tt.Frame()
	if err := tt.Click("选择供应商 供应商便签"); err != nil {
		t.Fatal(err)
	}
	picker := pluginTester(host.sheet.FullBody, 438, 300, false, 1)
	if !picker.HasText("打开供应商面板 selected") || picker.HasText("打开供应商面板 excluded") ||
		strings.Contains(strings.Join(picker.Texts(), " "), "synthetic-") {
		t.Fatal("provider picker did not enforce the panel's provider scope")
	}
}

func TestPluginPageOrder(t *testing.T) {
	d, host := isolatedPluginEditor(t)
	var list plugin.List
	for _, name := range []string{"alpha", "paused", "beta", "new"} {
		dir := filepath.Join(t.TempDir(), name)
		writePluginFixture(t, filepath.Join(dir, "index.html"), "<p>Test</p>")
		manifest := `{"name":"` + name + `","magpie":{"page":{"file":"index.html","title":"` + name + `"}`
		if name == "beta" {
			manifest += `,"panels":[{"file":"index.html","slot":"settings","title":"Beta panel"}]`
		}
		writePluginFixture(t, filepath.Join(dir, "package.json"), manifest+"}}")
		list.Plugins = append(list.Plugins, plugin.Entry{Spec: dir})
	}
	load := func() {
		t.Helper()
		writePluginJSON(t, plugin.ListPath(), list)
		if _, err := plugin.LoadNow(); err != nil {
			t.Fatal(err)
		}
		pages, err := magpieapi.Local.PluginPages(t.Context())
		if err != nil || len(pages) < 4 {
			t.Fatal("missing test pages", err)
		}
		d.PluginPages.Data = &pages
	}
	load()
	initial := *d.PluginPages.Data
	alpha, paused, beta, added := initial[0].Key, initial[1].Key, initial[2].Key, initial[3].Key
	if err := settings.Edit(func(s *settings.Settings) error {
		s.PluginPageOrder = []string{beta, paused, alpha}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	list.Plugins[1].Off = true
	load()
	cfg := &Configuration{}
	for _, entry := range list.Plugins {
		cfg.plugins = append(cfg.plugins, installedExtension(entry))
	}
	cfg.plugins = slices.Insert(cfg.plugins, 1, extension{id: "hook", name: "Hook", enabled: true})
	check := func(tt *ui.Tester, labels ...string) {
		t.Helper()
		var last float32 = -1
		for _, label := range labels {
			r, ok := tt.Find(label)
			if !ok || r.Y <= last {
				t.Fatalf("expected %v in order, got %v", labels, tt.Texts())
			}
			last = r.Y
		}
	}
	tt := pluginTester(func(c *ui.Context) { d.plugins(c, cfg) }, 536, 500, false, 1)
	check(tt, "打开插件 beta", "打开插件 Beta panel", "启用 Hook", "启用 paused", "打开插件 alpha", "打开插件 new")
	d.pluginScope, d.pluginFilter = "页面与面板", "alpha"
	d.ContentWidth = 366
	compact := pluginTester(func(c *ui.Context) { d.plugins(c, cfg) }, 366, 350, false, 1)
	search, found := compact.Find("搜索插件")
	order, ok := compact.Find("页面排序")
	if !found || !ok || search.W < 48 || search.X+search.W > order.X {
		t.Fatalf("compact sort control overlaps search: %v %v", search, order)
	}
	d.ContentWidth = 536
	tt.Frame()
	if err := tt.Click("页面排序"); err != nil || host.sheet == nil {
		t.Fatal("missing ordering action", err)
	}
	form := host.sheet
	picker := pluginTester(form.Body, 366, 300, false, 1)
	check(picker, "下移 beta", "下移 alpha", "下移 new")
	if err := picker.Click("上移 alpha"); err != nil {
		t.Fatal(err)
	}
	picker.Frame()
	check(picker, "下移 alpha", "下移 beta", "下移 new")
	if !slices.Equal(settings.Load().PluginPageOrder, []string{beta, paused, alpha}) {
		t.Fatal("draft changed the saved order")
	}
	if _, err := form.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := settings.Load().PluginPageOrder; !slices.Equal(got, []string{alpha, beta, paused, added}) {
		t.Fatal("lost an absent or filtered page, or included a panel", got)
	}
	if _, err := form.Apply(t.Context()); err != core.ErrChanged {
		t.Fatal("stale page order was accepted", err)
	}
	list.Plugins[1].Off = false
	load()
	cfg.plugins[2].enabled = true
	d.pluginFilter = ""
	tt.Frame()
	check(tt, "打开插件 alpha", "打开插件 beta", "打开插件 Beta panel", "打开插件 paused", "打开插件 new")
}

func TestPluginLayoutIdentity(t *testing.T) {
	d, _ := isolatedPluginEditor(t)
	d.PluginPages.Data = &[]magpieapi.PluginPage{
		{Spec: "library", Title: "独立页面", Key: "reader", URL: "page"},
		{Spec: "library", Title: "阅读选项", Key: "opts", Slot: "settings"},
	}
	cfg := &Configuration{plugins: []extension{
		{id: "library", name: "独立插件", enabled: true},
		{id: "library", name: "Library", builtin: true, enabled: true, opens: "library"},
	}}
	tt := pluginTester(func(c *ui.Context) { d.plugins(c, cfg) }, 536, 303, false, 1)
	for _, key := range []string{"打开插件 独立页面", "打开插件 阅读选项", "打开资源库", "启用 资源库与作品"} {
		if _, ok := tt.Find(key); !ok {
			t.Fatal("package shadowed the builtin", key)
		}
	}
	// The configuration can arrive before the page catalog is refreshed.
	cfg.plugins[0].enabled = false
	tt.Frame()
	if tt.HasText("独立页面") || tt.HasText("阅读选项") || !tt.HasText("打开资源库") {
		t.Fatal("stale plugin entries leaked into a builtin", tt.Texts())
	}
}

func TestPluginLayoutMarket(t *testing.T) {
	d, _ := isolatedPluginEditor(t)
	defer widgets.Theme(false)
	m := &pluginMarket{editor: d, tab: "发现"}
	m.catalog.Data = &marketResults{items: []marketItem{
		{title: "用量速览", spec: "magpie-usage-glance", kind: "page", source: "Magpie 社区", summary: "在一个页面上查看本周的请求、费用和剩余额度。"},
		{title: "供应商便签", spec: "magpie-provider-notes", kind: "provider", icon: "opencode", source: "Magpie 社区", summary: "在每个供应商的详情旁记录备注。", npm: plugin.NPM{Version: "1.2.0", Publisher: "example", License: "MIT"}},
		{title: longPluginTitle, spec: "@example/request-inspector", kind: "middleware", source: "Magpie 社区", summary: "根据项目筛选请求日志，并将结果导出到本机目录。", npm: plugin.NPM{Version: "2.3.1-beta.6+build.4556"}},
		{title: "隐私规则", spec: "@example/privacy", kind: "privacy", source: "Magpie 社区", summary: "管理项目的脱敏规则。"},
	}}
	m.installed.Data = &marketInstalls{"magpie-usage-glance": {icon: "kiro-color"}}
	tt := pluginTester(m.body, 508, 426, false, 1)
	pluginScreenshot(t, tt, "plugins-market")
	if !tt.HasText("已安装") || !tt.HasText(longPluginTitle) {
		t.Fatal("missing package status or title")
	}
	if err := tt.Click("搜索插件市场"); err != nil {
		t.Fatal(err)
	}
	tt.Type("无匹配")
	tt.Frame()
	if err := tt.Click("清除筛选"); err != nil || m.query != "" || m.hits.Busy {
		t.Fatal("failed to restore the local market", err)
	}
	m.detail = &marketDetail{item: m.catalog.Data.items[1]}
	m.detail.info.Data = &pluginInfo{}
	tt.Frame()
	pluginScreenshot(t, tt, "plugins-market-detail")
	m.detail.item.malware = &plugin.Malware{ID: "blocked"}
	tt.Frame()
	if tt.HasText("安装插件…") || !tt.HasText("已阻止安装") {
		t.Fatal("blocked package still offered installation", tt.Texts())
	}
	m.detail.info.Data.installed = &extension{id: "magpie-provider-notes"}
	tt.Frame()
	if tt.HasText("编辑插件选项") {
		t.Fatal("market exposed the local options editor")
	}
	if err := tt.Click("在插件管理中查看"); err != nil || d.pluginFilter != "magpie-provider-notes" {
		t.Fatal("missing management action", err)
	}
	m.closeDetail()
	m.tab = "检查更新"
	m.checks.Data = &plugin.VersionChecks{
		At: time.Date(2026, 1, 1, 10, 30, 0, 0, time.Local),
		Plugins: []plugin.VersionCheck{
			{Spec: "magpie-usage-glance", Package: "magpie-usage-glance", Status: "current", Version: "1.3.0"},
			{Spec: "magpie-provider-notes", Package: "magpie-provider-notes", Status: "update", Version: "1.1.0", Latest: "1.2.0"},
			{Spec: "./examples/" + strings.Repeat("demo-", 12) + "plugin", Status: "folder"},
		},
	}
	tt = pluginTester(m.body, 366, 306, true, 1.5)
	pluginScreenshot(t, tt, "plugins-updates")
	if r, ok := tt.Find("更新插件 magpie-provider-notes"); !ok || r.X+r.W > 378 || r.Y+r.H > 306 {
		t.Fatal("missing or clipped update button", r)
	}
}

func TestPluginLayoutInstalledDetail(t *testing.T) {
	d, _ := isolatedPluginEditor(t)
	defer widgets.Theme(false)
	path := "./extensions/" + strings.Repeat("long-package-name-", 4) + "example"
	detail := pluginDetail{name: path}
	detail.info.Data = &pluginInfo{
		installed: &extension{id: path, name: "example", pageTitle: "请求分析", enabled: true},
		version:   "1.2.0", description: "按项目查看请求历史，筛选失败记录。",
		window: &plugin.WindowSpec{
			Page:   &plugin.PageSpec{Title: "请求分析", Replaces: "routing", KeepAlive: true},
			Panels: []plugin.PanelSpec{{Slot: "settings", Title: "显示选项"}},
			Reads:  []string{"providers:list", "usage:read", "requests:list", "agents:list"},
		},
	}
	tt := pluginTester(func(c *ui.Context) {
		widgets.ScrollPage(c, "form", func() { detail.installedBody(c, d) })
	}, 366, 480, true, 1.5)
	pluginScreenshot(t, tt, "plugins-installed-detail")
	for _, value := range []string{path, strings.Join(detail.info.Data.window.Reads, "、")} {
		if r, ok := tt.Find(value); !ok || r.H < 24 || r.X+r.W > 378 {
			t.Fatalf("long value failed to wrap: %q %v", value, r)
		}
	}
	for _, label := range []string{"编辑插件选项", "页面读取权限", "保持运行", "查看插件说明"} {
		if r, ok := tt.Find(label); !ok || r.Y+r.H > 480 {
			t.Fatal("missing detail", label)
		}
	}
}
