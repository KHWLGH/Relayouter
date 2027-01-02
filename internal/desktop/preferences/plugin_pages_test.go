package preferences

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

// Request the outer document only. The page and its provider panel share
// one manifest but have separate origins and lifetimes.
func pluginLoadFixture(t *testing.T) (*Editor, *pluginProbeHost, []magpieapi.PluginPage) {
	t.Helper()
	d, h := isolatedPluginEditor(t)
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:3456")
	dir := t.TempDir()
	writePluginFixture(t, filepath.Join(dir, "package.json"), `{
		"name":"local-probe","main":"unused.js","magpie":{
		"page":{"file":"boot.html","title":"本机服务","service":{"port":3434},"keepAlive":true},
		"panels":[{"file":"notes.html","slot":"provider","title":"供应商便签"}]
	}}`)
	writePluginFixture(t, filepath.Join(dir, "boot.html"), "<h1>Launcher</h1>")
	writePluginFixture(t, filepath.Join(dir, "notes.html"), "<h1>Panel</h1>")
	data, err := json.Marshal(plugin.List{Plugins: []plugin.Entry{{Spec: dir}}})
	if err != nil {
		t.Fatal(err)
	}
	writePluginFixture(t, plugin.ListPath(), string(data))
	pages, err := magpieapi.Local.PluginPages(t.Context())
	if err != nil || len(pages) != 2 || !pages[0].KeepAlive || pages[1].Slot != "provider" {
		t.Fatal("missing plugin fixture", err)
	}
	d.pluginViews = make(map[string]*pluginView)
	t.Cleanup(d.ClosePluginPages)
	// A zero window has no native content. NewWebView will take its
	// documented failure path without creating a window or a renderer.
	d.Win = &mygo.Window{}
	return d, h, pages
}

func openPluginDocument(t *testing.T, d *Editor, page magpieapi.PluginPage, id string) (*pluginView, func(string)) {
	t.Helper()
	frame, err := magpieapi.Local.Frame(t.Context(), page, false, map[string]any{"id": id}, nil)
	if err != nil {
		t.Fatal(err)
	}
	v := &pluginView{frame: frame, id: id, visible: true}
	d.pluginActive, d.pluginViews[v.key()] = v, v
	pluginFrames.Store(v.id, pluginBinding{frame: frame})
	d.watchPluginLoad(v)
	frame.LoadChanged = func() { d.pluginLoadChanged(v, pluginLoadError(frame.LastHostLoad())) }
	out := httptest.NewRecorder()
	frame.ServeHTTP(out, httptest.NewRequest("GET", "relaypage://probe/", nil))
	_, tail, found := strings.Cut(out.Header().Get("Content-Security-Policy"), "'nonce-")
	nonce, _, _ := strings.Cut(tail, "'")
	if out.Code != 200 || !found || nonce == "" {
		t.Fatal("missing wrapper nonce", out.Code)
	}
	return v, func(state string) {
		t.Helper()
		body := `{"document":1,"state":"` + state + `","message":"插件运行出错　无法启动本机服务"}`
		req := httptest.NewRequest("POST", "relaypage://probe/load", strings.NewReader(body))
		req.Header.Set("X-Relayouter-Frame", nonce)
		reply := httptest.NewRecorder()
		frame.ServeHTTP(reply, req)
		if reply.Code != 200 {
			t.Fatal("wrapper report failed", reply.Code)
		}
	}
}

func TestPluginPageLoadRecovery(t *testing.T) {
	d, _, pages := pluginLoadFixture(t)
	first, _ := openPluginDocument(t, d, pages[0], "launching")
	first.busy = true
	d.leavePlugin(first)
	if first.opening != nil || len(d.pluginViews) != 0 {
		t.Fatal("closing a launcher kept a busy keepAlive view")
	}
	second, signal := openPluginDocument(t, d, pages[0], "timeout")
	signal("timeout")
	if second.opening != nil || !strings.Contains(second.warning, "本机服务") || second.issue != "" {
		t.Fatal("missing recoverable service timeout", second.warning)
	}
	d.leavePlugin(second)
	if _, ok := pluginFrames.Load(second.id); ok || len(d.pluginViews) != 0 {
		t.Fatal("timed out service was retained")
	}
	active, report := openPluginDocument(t, d, pages[0], "reopened")
	d.failPlugin(first, "stale failure")
	d.pluginLoadChanged(second, "stale status")
	if d.pluginActive != active || active.issue != "" || active.opening == nil {
		t.Fatal("an old callback affected the reopened view")
	}
	report("timeout")
	report("ready")
	if active.warning != "" || active.opening != nil || !active.frame.Reusable(active.frame) {
		t.Fatal("late service response did not recover")
	}
	d.leavePlugin(active)
	if d.pluginViews[active.key()] != active || active.idle != nil {
		t.Fatal("a healthy keepAlive page was lost")
	}
	report("failed")
	if _, ok := pluginFrames.Load(active.id); ok || active.issue == "" || len(d.pluginViews) != 0 {
		t.Fatal("background failure did not retire the origin")
	}
}

func TestPluginPageForceReload(t *testing.T) {
	d, h, pages := pluginLoadFixture(t)
	// Reach WebView creation even on a machine with no Bun installed.
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MAGPIE_BUN", exe)
	defer widgets.Theme(false)
	for _, p := range pages {
		subject := map[string]any{"id": "sample"}
		v, report := openPluginDocument(t, d, p, "sample")
		report("ready")
		h.PromptSheet(&core.Sheet{FullBody: func(c *ui.Context) {
			d.pluginPageBody(c, v, subject)
		}, Dismiss: func() { d.leavePlugin(v) }})
		tt := pluginTester(func(c *ui.Context) { h.sheet.FullBody(c) }, 508, 308, false, 1)
		if err := tt.Click("重新加载"); err != nil || !v.retiring {
			t.Fatal("healthy page had no native reload", err)
		}
		tt.Frame()
		if !tt.HasText("无法打开插件页面") || !tt.HasText("无法启动 WebView2") || d.pluginActive != nil {
			t.Fatal("failed WebView creation had no recovery UI", tt.Texts())
		}
		if p.Slot == "" {
			if len(d.pluginViews) != 0 {
				t.Fatal("forced reload retained the old keepAlive page")
			}
		} else if d.pluginViews[v.key()] != v || v.idle == nil || v.visible {
			t.Fatal("panel reload dropped its pending save interval")
		}
		previous := h.sheet
		if err := tt.Click("重新加载"); err != nil || previous == h.sheet {
			t.Fatal("failed creation could not be retried", err)
		}
		h.PromptSheet(nil)
		d.ClosePluginPages()
	}
}

func TestPluginPageBunSetup(t *testing.T) {
	d, h, pages := pluginLoadFixture(t)
	t.Setenv("MAGPIE_BUN", "")
	var downloads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		downloads.Add(1)
		http.NotFound(w, r)
	}))
	defer server.Close()
	defer plugin.BunReleaseForTest(server.URL, time.Second)()

	d.OpenPlugin(pages[0], nil, nil)
	setup := h.sheet
	if setup == nil || setup.Apply == nil || setup.Success == nil || setup.Submit != "下载 Bun 并打开" {
		t.Fatal("no download action for a service without a runtime")
	}
	body := ui.NewTester(setup.Body, 458, 420)
	for _, label := range []string{"宿主可以联网", "MAGPIE_BUN", "权限与恢复", "服务已启动，直接打开"} {
		if !body.HasText(label) {
			t.Fatal("missing setup information", label, body.Texts())
		}
	}
	if downloads.Load() != 0 || plugin.Running() || len(d.pluginViews) != 0 {
		t.Fatal("opening setup started a download, host or WebView")
	}
	if _, err := setup.Apply(t.Context()); err == nil || downloads.Load() == 0 || plugin.HasBun() || plugin.Running() {
		t.Fatal("the download failure was not surfaced", err)
	}

	t.Setenv("MAGPIE_BUN", filepath.Join(t.TempDir(), "missing.exe"))
	d.OpenPlugin(pages[0], nil, nil)
	if h.sheet.Apply != nil || h.sheet.Body == nil || !ui.NewTester(h.sheet.Body, 458, 420).HasText("找不到 MAGPIE_BUN") {
		t.Fatal("an invalid override must be corrected before a download can help")
	}
	d.OpenPlugin(pages[1], map[string]any{"id": "sample"}, nil)
	if h.sheet.FullBody == nil || h.sheet.Apply != nil {
		t.Fatal("the page's service blocked its provider panel")
	}
}

func TestPluginPageErrorLayout(t *testing.T) {
	d, _, pages := pluginLoadFixture(t)
	defer widgets.Theme(false)
	v, report := openPluginDocument(t, d, pages[0], "error-layout")
	report("ready")
	d.pluginLoadChanged(v, pluginLoadError(plugin.Loaded{Crashed: true, Error: "本机服务初始化失败"}))
	if !strings.Contains(v.warning, "宿主") || v.issue != "" {
		t.Fatal("last host report should explain a failure without blocking the page")
	}
	d.failPlugin(v, "插件本机服务返回 HTTP 503，请检查插件服务和端口。")
	for _, size := range []struct {
		name          string
		width, height int
		dark          bool
		scale         float32
	}{
		{"small", 560, 420, false, 1},
		{"default", 660, 600, true, 1.5},
		{"wide", 1080, 720, false, 2},
	} {
		t.Run(size.name, func(t *testing.T) {
			// Reserve the desktop caption and the sheet's fixed title row.
			width, height := size.width-52, size.height-widgets.CaptionHeight-67
			tt := pluginTester(func(c *ui.Context) { d.pluginPageBody(c, v, nil) }, width, height, size.dark, size.scale)
			for _, label := range []string{"重新加载", "无法打开插件页面", v.issue, v.warning} {
				r, ok := tt.Find(label)
				if !ok || r.X < 12 || r.X+r.W > float32(width+12) || r.Y < 0 || r.Y+r.H > float32(height) {
					t.Fatalf("missing or clipped %q: %v", label, r)
				}
			}
			pluginScreenshot(t, tt, "plugin-load-"+size.name)
		})
	}
}
