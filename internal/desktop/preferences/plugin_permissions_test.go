package preferences

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

func TestPluginPermissionsAndRecovery(t *testing.T) {
	d, h := isolatedPluginEditor(t)
	defer widgets.Theme(false)
	const spec = "@magpie-community/report"
	const title = "用量分析"
	dir := plugin.Target(spec)
	writePluginFixture(t, filepath.Join(dir, "package.json"), `{"name":"@magpie-community/report","version":"1.2.0","magpie":{
		"page":{"file":"report.html","title":"用量分析","keepAlive":true,"replaces":"usage"},
		"panels":[{"slot":"settings","file":"report.html"}],
		"permissions":["usage:summary","usage:day","providers:list","skills:read","unknown:read"]
	}}`)
	writePluginFixture(t, filepath.Join(dir, "report.html"), "<p>Report</p>")
	entry := plugin.Entry{Spec: spec, Options: map[string]any{"keep": true}}
	writePluginJSON(t, plugin.ListPath(), plugin.List{Plugins: []plugin.Entry{entry}})
	bindFrame := func() {
		t.Helper()
		pages, err := magpieapi.Local.PluginPages(t.Context())
		if err != nil || len(pages) != 2 {
			t.Fatal("missing plugin routes", err)
		}
		d.PluginPages.Data = &pages
		frame, err := magpieapi.Local.Frame(t.Context(), pages[0], false, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		d.pluginViews = map[string]*pluginView{pages[0].URL: {frame: frame, id: "report"}}
	}
	defer d.ClosePluginPages()
	bindFrame()
	open := func() *ui.Tester {
		t.Helper()
		h.PromptSheet(nil)
		catalog, err := readPlugins(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		tt := pluginTester(func(c *ui.Context) { d.SettingView(c, catalog) }, 536, 320, false, 1)
		if err := tt.Click("权限与恢复"); err != nil || h.sheet == nil || h.sheet.FullBody == nil {
			t.Fatal("missing permissions entry", err)
		}
		return pluginTester(h.sheet.FullBody, 508, 420, false, 1)
	}
	tt := open()
	if !tt.HasText("默认开启") || !tt.HasText("页面常驻") || !tt.HasText("工具申请读取技能") || tt.HasText("内置功能") {
		t.Fatal("incorrect initial access", tt.Texts())
	}
	if err := tt.Click("管理权限 " + title); err != nil {
		t.Fatal(err)
	}
	detail := pluginTester(func(c *ui.Context) {
		widgets.ScrollPage(c, "detail", func() { h.sheet.Body(c) })
	}, 458, 620, true, 1.5)
	pluginScreenshot(t, detail, "plugins-permission-controls")
	for _, label := range []string{"读取每日用量", "用浏览器打开外部链接", "自动更新插件"} {
		if err := detail.Click(label); err != nil {
			t.Fatal(label, err, detail.Texts())
		}
		detail.Frame()
	}
	if len(d.pluginViews) != 0 || d.OpenPluginReplacement("usage") {
		t.Fatal("old keepAlive view or replacement survived revocation")
	}
	if detail.HasText("开关 读取技能") || detail.HasText("开关 unknown:read") {
		t.Fatal("non-page declaration became editable")
	}
	verify := func(off bool, choice string) {
		t.Helper()
		l, err := plugin.LoadChecked()
		if err != nil || len(l.Plugins) != 1 {
			t.Fatal("missing plugin after edit", err)
		}
		e := l.Plugins[0]
		if e.Spec != spec || e.Off != off || e.AutoUpdate != choice || e.Options["keep"] != true {
			t.Fatalf("unexpected plugin state %+v", e)
		}
		rules, err := magpieapi.ReadPluginRestrictions()
		if err != nil || !rules.Blocks(spec, "usage:day") || !rules.Blocks(spec, magpieapi.PageOpenURL) || rules.Blocks(spec, "usage:summary") {
			t.Fatal("lost page controls", rules, err)
		}
	}
	verify(false, plugin.AutoUpdateOff)
	if err := detail.Click("恢复默认"); err != nil {
		t.Fatal(err, detail.Texts())
	}
	verify(false, "")
	tt = open()
	if !tt.HasText("已阻止 每日用量") || !tt.HasText("浏览器外链关闭") {
		t.Fatal(tt.Texts())
	}
	bindFrame()
	if err := tt.Click("停用 " + title); err != nil || len(d.pluginViews) != 0 {
		t.Fatal("failed to stop plugin", err)
	}
	verify(true, "")
	tt = open()
	if !tt.HasText("已暂停") || !tt.HasText("页面已停用") {
		t.Fatal("disabled plugin appeared active", tt.Texts())
	}
	if err := tt.Click("恢复 " + title); err != nil {
		t.Fatal(err)
	}
	verify(false, "")
	bindFrame()
	if plugin.Running() {
		t.Fatal("permission controls started a host")
	}
}

func TestPluginPermissionOverview(t *testing.T) {
	d, h := isolatedPluginEditor(t)
	defer widgets.Theme(false)
	t.Setenv("MAGPIE_BUN", filepath.Join(t.TempDir(), "missing.exe"))
	const spec = "request-inspector@1.2.3"
	const bad = "blocked@1.0.0"
	dir := plugin.Target(spec)
	writePluginFixture(t, filepath.Join(dir, "package.json"), `{"name":"request-inspector","version":"1.2.3","main":"index.js","magpie":{
		"page":{"file":"view.html","title":"请求分析与自定义日志导出工具（Request Inspector for Development Teams）","service":{"port":3891}},
		"hooks":"probe.ts","middleware":"request.js","permissions":["usage:day","providers:list","skills:read"]
	}}`)
	writePluginFixture(t, filepath.Join(dir, "view.html"), "<p>Inspector</p>")
	writePluginFixture(t, filepath.Join(plugin.Target(bad), "package.json"), `{"name":"blocked","version":"1.0.0"}`)
	writePluginFixture(t, filepath.Join(settings.Dir(), "plugin-malware.json"),
		`{"flagged":[{"package":"blocked","version":"1.0.0","id":"GHSA-example"}]}`)
	local := filepath.Join(t.TempDir(), "test.middleware.js")
	writePluginFixture(t, local, "export function onRequest() {}")
	data := writePluginJSON(t, plugin.ListPath(), plugin.List{Plugins: []plugin.Entry{
		{Spec: spec}, {Spec: bad, Off: true}, {Spec: local},
	}})
	writePluginJSON(t, filepath.Join(settings.Dir(), "plugin-loaded.json"), map[string]any{
		"list":    fmt.Sprintf("%x", sha256.Sum256(data)),
		"plugins": []plugin.Loaded{{Spec: spec, Crashed: true, Error: "test crash"}},
	})
	d.openPluginPermissions("")
	for _, size := range []struct {
		name          string
		width, height int
		dark          bool
		scale         float32
	}{
		{"compact", 366, 320, false, 1},
		{"small", 508, 312, true, 1.5},
		{"full", 568, 620, false, 1},
	} {
		tt := pluginTester(h.sheet.FullBody, size.width, size.height, size.dark, size.scale)
		pluginScreenshot(t, tt, "plugins-permissions-"+size.name)
		for _, label := range []string{"搜索已安装插件", "刷新权限与状态", "停用 " + longPluginTitle, "管理权限 " + longPluginTitle, "数据读取", "网络相关", "运行时钩子", "自动更新"} {
			if r, ok := tt.Find(label); !ok || r.W < 16 || r.X < 12 || r.X+r.W > float32(size.width+12) || r.Y+r.H > float32(size.height) {
				t.Fatalf("clipped %s at %s: %v", label, size.name, r)
			}
		}
		for _, text := range []string{"上次加载时宿主崩溃", "本机 HTTP 服务", "Bun 宿主可联网", "请求钩子（Bun）", "网关中间件", "版本已固定"} {
			if !tt.HasText(text) {
				t.Fatal(text, tt.Texts())
			}
		}
	}
	tt := pluginTester(h.sheet.FullBody, 568, 720, false, 1)
	if !tt.HasText("本机来源") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("异常"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("本机来源") || !tt.HasText("GHSA-example") || !tt.HasText("test crash") {
		t.Fatal("wrong problem filter", tt.Texts())
	}
	if err := tt.Click("已停用"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	_ = tt.Click("恢复 blocked")
	if !plugin.Load().Plugins[1].Off || tt.HasText("test crash") || plugin.Running() {
		t.Fatal("disabled filter or malware restriction failed", tt.Texts())
	}
	d.openPluginPermissions(spec)
	tt = pluginTester(h.sheet.FullBody, 568, 480, false, 1)
	if tt.HasText("GHSA-example") || !tt.HasText("test crash") {
		t.Fatal("recovery entry opened the wrong plugin", tt.Texts())
	}
	if err := tt.Click("管理权限 " + longPluginTitle); err != nil {
		t.Fatal(err)
	}
	detail := ui.NewTester(h.sheet.Body, 458, 1200)
	if !detail.HasText("检查运行状态") || detail.HasText("开关 自动更新插件") || plugin.Running() {
		t.Fatal("wrong host check or update switch", detail.Texts())
	}
}

func TestPluginAutoUpdateChoices(t *testing.T) {
	isolatedPluginEditor(t)
	for _, tc := range []struct {
		spec string
		want string
	}{
		{"./fixture", "本机来源"}, {"demo@1.2", "版本已固定"},
		{"demo", "默认关闭"}, {"github:sample/demo", "默认关闭"},
		{"@magpie-community/demo@latest", "默认开启"},
	} {
		i := pluginInfo{installed: &extension{id: tc.spec, enabled: true}}
		if status := i.updateStatus(); !strings.Contains(status, tc.want) {
			t.Fatal(tc.spec, status)
		}
	}
	const spec = "github:sample/demo"
	writePluginJSON(t, plugin.ListPath(), plugin.List{Plugins: []plugin.Entry{{Spec: spec, Off: true}}})
	i, err := readPluginInfo(spec, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := i.setAutoUpdate(plugin.AutoUpdateOn); err != nil {
		t.Fatal(err)
	}
	e := plugin.Load().Plugins[0]
	if !plugin.AutoUpdateWanted(e) || plugin.AutoUpdates(e) {
		t.Fatal("disabled plugin lost choice or started updating")
	}
	if err := i.setAutoUpdate(plugin.AutoUpdateOff); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale detail overwrote another update choice", err)
	}
	if err := os.WriteFile(plugin.ListPath(), []byte(`{"plugins":false}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readPluginPermissions(t.Context()); !errors.Is(err, plugin.ErrListUnreadable) {
		t.Fatal("malformed list was accepted", err)
	}
}
