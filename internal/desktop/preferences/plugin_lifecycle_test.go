package preferences

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

type pluginProbeHost struct {
	Host
	sheet        *core.Sheet
	section, sub string
	location     core.Location
}

func (h *pluginProbeHost) Prepare(_ string, read func(context.Context) (*core.Sheet, error)) {
	s, err := read(context.Background())
	if err != nil {
		panic(err)
	}
	h.PromptSheet(s)
}

func (h *pluginProbeHost) PromptSheet(s *core.Sheet) {
	if h.sheet != nil && h.sheet.Dismiss != nil {
		h.sheet.Dismiss()
	}
	h.sheet = s
	if s != nil && s.Opened != nil {
		s.Opened()
	}
}

func (h *pluginProbeHost) ChangeAfter(_ string, apply func() error, after func()) {
	if err := apply(); err != nil {
		panic(err)
	}
	after()
}

func (h *pluginProbeHost) Visit(section, sub string) {
	h.section, h.sub = section, sub
}

func (h *pluginProbeHost) Navigate(to core.Location) {
	h.location = to
}

func TestPluginLinkConfirmation(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	h := &pluginProbeHost{}
	d := &Editor{Runtime: &core.Runtime{Ctx: t.Context()}, Host: h}
	const name = "github:sample/page"
	info, err := readPluginInfo(name, false)
	if err != nil || info.installed != nil || info.publisher != "sample" {
		t.Fatal("missing GitHub detail", err)
	}
	view := &pluginView{detail: &pluginDetail{name: name}}
	view.detail.info.Data = info
	tt := ui.NewTester(func(c *ui.Context) { d.pluginDetailBody(c, view) }, 420, 350)
	if err := tt.Click("安装插件…"); err != nil {
		t.Fatal(err)
	}
	if h.sheet == nil || h.sheet.Submit != "安装" || h.sheet.Apply == nil || len(plugin.Load().Plugins) != 0 {
		t.Fatal("linked install did not wait for confirmation")
	}
}

func TestPluginManagement(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	dir := t.TempDir()
	manifest := `{"name":"sample-page","version":"1.0.0","magpie":{
		"page":{"file":"index.html","title":"Probe","titles":{"zh":"本机验证"},"replaces":"routing","keepAlive":true},
		"panels":[{"slot":"settings","title":"选项面板","file":"index.html"}],
		"actions":[{"menu":"provider","id":"probe","title":"检查供应商"}],
		"permissions":["providers:list"]
	}}`
	for name, body := range map[string]string{"package.json": manifest, "index.html": "<h1>Local</h1>"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	h := &pluginProbeHost{}
	d := &Editor{Runtime: &core.Runtime{Ctx: t.Context(), Section: "Advanced", Sub: "插件"}, Host: h}
	defer d.ClosePluginPages()
	var cfg Configuration
	refresh := func() {
		t.Helper()
		list, err := plugin.LoadNow()
		if err != nil {
			t.Fatal(err)
		}
		cfg.plugins = nil
		for _, e := range list.Plugins {
			cfg.plugins = append(cfg.plugins, installedExtension(e))
		}
		pages, err := magpieapi.Local.PluginPages(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		d.reconcilePluginViews(pages)
		d.PluginPages.Data = &pages
	}
	refresh()
	tt := ui.NewTester(func(c *ui.Context) {
		if h.sheet != nil {
			h.sheet.Body(c)
			return
		}
		d.SettingView(c, &cfg)
	}, 366, 350)
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
	}
	click("安装插件")
	click("输入插件来源")
	if !tt.Focused("输入插件来源") {
		t.Fatal("local plugin input did not receive focus")
	}
	tt.Type(dir)
	spec, err := h.sheet.Apply(t.Context())
	if err != nil || spec != dir {
		t.Fatal("install local plugin", err)
	}
	h.sheet.Success(spec)
	h.PromptSheet(nil)
	refresh()
	tt.Frame()
	for _, name := range []string{"打开原生请求路由", "打开插件 本机验证", "插件详情 本机验证", "启用 本机验证", "卸载 本机验证", "打开插件 选项面板"} {
		if r, ok := tt.Find(name); !ok || r.X < 0 || r.W < 20 || r.X+r.W > 366 {
			t.Fatalf("missing or clipped %s: %v", name, r)
		}
	}
	click("打开原生请求路由")
	if h.section != "02-Requests" || h.sub != "请求路由" {
		t.Fatal("native page was intercepted")
	}
	info, err := readPluginInfo("sample-page", false)
	if err != nil || info.installed == nil || info.installed.id != spec || info.window == nil || !info.window.Page.KeepAlive {
		t.Fatal("plugin.open did not find the installed package", err)
	}
	click("插件详情 本机验证")
	click("编辑插件选项")
	if h.sheet == nil || h.sheet.Title != "插件选项" {
		t.Fatal("missing options editor")
	}
	p := *info.installed
	if p.saveOptions(nil, "[]") == nil {
		t.Fatal("accepted non-object options")
	}
	if err := p.saveOptions(nil, `{"active":true}`); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale edit lost another write", err)
	}
	h.PromptSheet(nil)
	tt.Frame()
	page, ok := d.PluginReplacement("routing")
	if !ok {
		t.Fatal("no routing replacement")
	}
	frame, err := magpieapi.Local.Frame(t.Context(), page, false, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	v := &pluginView{frame: frame, id: "lifecycle"}
	d.pluginViews = map[string]*pluginView{page.URL: v}
	pluginFrames.Store(v.id, pluginBinding{frame: frame})
	dismissPanel := func(id string) *pluginView {
		t.Helper()
		for _, panel := range *d.PluginPages.Data {
			if panel.Spec != spec || panel.Slot != "settings" {
				continue
			}
			frame, err := magpieapi.Local.Frame(t.Context(), panel, false, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			view := &pluginView{id: id, frame: frame, visible: true}
			d.pluginViews[view.key()] = view
			pluginFrames.Store(id, pluginBinding{frame: frame})
			d.pluginActive = view
			d.leavePlugin(view)
			if view.visible || view.idle == nil || d.pluginActive != nil || d.pluginViews[view.key()] != view {
				t.Fatal("dismissed panel did not get a hidden save interval")
			}
			return view
		}
		t.Fatal("missing settings panel")
		return nil
	}
	panel := dismissPanel("before-disable")
	click("启用 本机验证")
	if _, ok := pluginFrames.Load(v.id); ok || len(d.pluginViews) != 0 || d.OpenPluginReplacement("routing") {
		t.Fatal("disabled plugin kept its frame or replacement")
	}
	if _, ok := pluginFrames.Load(panel.id); ok || panel.idle != nil {
		t.Fatal("disabled plugin kept a pending save")
	}
	if err := p.toggle(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale toggle accepted", err)
	}
	refresh()
	tt.Frame()
	if _, ok := tt.Find("打开插件 本机验证"); ok || cfg.plugins[0].enabled {
		t.Fatal("disabled page still accessible")
	}
	click("启用 本机验证")
	refresh()
	tt.Frame()
	if _, ok := d.PluginReplacement("routing"); !ok || plugin.Load().Plugins[0].Options["active"] != true {
		t.Fatal("re-enabled plugin lost options or page")
	}
	panel = dismissPanel("before-uninstall")
	click("卸载 本机验证")
	if h.sheet == nil || h.sheet.Submit != "卸载" || len(plugin.Load().Plugins) != 1 {
		t.Fatal("uninstall confirmation missing")
	}
	result, err := h.sheet.Apply(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	h.sheet.Success(result)
	if _, ok := pluginFrames.Load(panel.id); ok || panel.idle != nil || len(d.pluginViews) != 0 {
		t.Fatal("uninstalled plugin kept a pending save")
	}
	h.PromptSheet(nil)
	refresh()
	if len(cfg.plugins) != 0 || len(*d.PluginPages.Data) != 0 {
		t.Fatal("uninstalled plugin still listed")
	}
	if _, err := os.Stat(filepath.Join(dir, "index.html")); err != nil {
		t.Fatal("uninstall removed local source", err)
	}
}

func TestPluginPageLifecycle(t *testing.T) {
	testenv.IsolateAccounts(t)
	d := &Editor{Runtime: &core.Runtime{Ctx: t.Context()}}
	defer d.ClosePluginPages()
	if d.OpenPluginReplacement("usage") {
		t.Fatal("unloaded catalog captured navigation")
	}
	entries := []magpieapi.PluginPage{
		{Spec: "a", Key: "panel", URL: "/one", Slot: "usage", Replaces: "usage"},
		{Spec: "a", Key: "invalid", Replaces: "usage"},
		{Spec: "a", Key: "first", URL: "/first", Replaces: "usage"},
		{Spec: "b", Key: "second", URL: "/second", Replaces: "usage"},
		{Spec: "c", Key: "invalid", URL: "/third", Replaces: "gateway"},
	}
	d.PluginPages.Data = &entries
	if got, ok := d.PluginReplacement("usage"); !ok || got.Key != "first" || d.OpenPluginReplacement("gateway") {
		t.Fatal("invalid replacement selection", got)
	}
	dir := t.TempDir()
	for name, body := range map[string]string{"package.json": `{"name":"idle-page","magpie":{"page":{"file":"index.html"}}}`, "index.html": "<h1>Idle</h1>"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := plugin.Add(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	pages, err := magpieapi.Local.PluginPages(t.Context())
	if err != nil || len(pages) != 1 {
		t.Fatal(err)
	}
	frame, err := magpieapi.Local.Frame(t.Context(), pages[0], false, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	v := &pluginView{id: "idle", frame: frame, visible: true}
	d.pluginActive = v
	d.pluginViews = map[string]*pluginView{pages[0].URL: v}
	d.SetPluginVisibility(false)
	if v.visible || v.idle != nil {
		t.Fatal("minimizing retired the current page")
	}
	d.SetPluginVisibility(true)
	if !v.visible {
		t.Fatal("restoring lost visibility")
	}
	d.leavePlugin(v)
	if v.idle == nil || v.visible {
		t.Fatal("left page did not enter idle period")
	}
	v.busy = true
	d.schedulePluginRelease(v)
	if v.idle != nil {
		t.Fatal("busy page scheduled for release")
	}
	v.busy = false
	d.schedulePluginRelease(v)
	if v.idle == nil {
		t.Fatal("finished page kept alive indefinitely")
	}
	pages[0].Reads = []string{"providers:list"}
	d.reconcilePluginViews(pages)
	if v.idle != nil || len(d.pluginViews) != 0 {
		t.Fatal("manifest change kept old frame")
	}
}
