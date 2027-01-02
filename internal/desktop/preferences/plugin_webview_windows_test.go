package preferences

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

const pluginProbe = "--relayouter-hidden-plugin-test"

// A WebView2 event loop has to start on the process's main thread.
func init() {
	if len(os.Args) == 2 && os.Args[1] == pluginProbe && os.Getenv("RELAYOUTER_PLUGIN_WEBVIEW_TEST") == "1" {
		if err := runPluginProbe(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
}

func TestPluginWebView(t *testing.T) {
	if os.Getenv("RELAYOUTER_PLUGIN_WEBVIEW_TEST") != "1" {
		t.Skip("opt in to the hidden WebView2 test")
	}
	root := testenv.IsolateAccounts(t)
	t.Chdir(root)
	profile := filepath.Join(root, "webview")
	t.Setenv("WEBVIEW2_USER_DATA_FOLDER", profile)
	t.Setenv("TEMP", root)
	t.Setenv("TMP", root)
	// The browser process can finish closing its profile after App.Run.
	t.Cleanup(func() {
		lock := filepath.Join(profile, "EBWebView", "lockfile")
		for start := time.Now(); time.Since(start) < 10*time.Second; time.Sleep(100 * time.Millisecond) {
			file, err := os.OpenFile(lock, os.O_RDWR, 0)
			if err == nil {
				file.Close()
				return
			}
			if os.IsNotExist(err) {
				return
			}
		}
	})
	t.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "")
	t.Setenv("MYGO_AUTOMATION", "")
	t.Setenv("MYGO_GENERATE", "")
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:3456")
	t.Setenv("MAGPIE_BUN", "")
	t.Setenv("MAGPIE_PLUGIN_MARKET", "off")
	if samples := os.Getenv("RELAYOUTER_MAGPIE_TESTDATA"); samples != "" {
		copyPublicPlugins(t, samples, root)
	}
	if err := os.MkdirAll(filepath.Dir(plugin.ListPath()), 0700); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "sample")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	// A local fixture answers only after WebView2 has actually navigated
	// its sandbox to the service and completed a second bridge handshake.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, `<!doctype html><script>
			addEventListener("message", e => {
				if (e.source === parent && e.data.id === "probe" && e.data.result?.dark)
					parent.postMessage({magpie:1,method:"busy",params:{busy:true}}, "*")
			})
			parent.postMessage({magpie:1,method:"hello",id:"probe"}, "*")
		</script>`)
	}))
	defer server.Close()
	service := filepath.Join(root, "service")
	if err := os.Mkdir(service, 0700); err != nil {
		t.Fatal(err)
	}
	list, err := json.Marshal(plugin.List{Plugins: []plugin.Entry{
		{Spec: dir, Options: map[string]any{"initial": 42}},
		{Spec: service, Options: map[string]any{"port": server.Listener.Addr().(*net.TCPAddr).Port}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for file, body := range map[string]string{
		plugin.ListPath(): string(list),
		"service/package.json": `{"name":"service-test","main":"unused.js","magpie":{
			"page":{"file":"entry.html","service":{"port":3434,"option":"port"}}
		}}`,
		"service/entry.html": `<!doctype html><script src="_magpie/bridge.js"></script><script src="boot.js"></script>`,
		"service/boot.js": `magpie.ready.then(async () => {
			const options = await magpie.options.get()
			// A launcher that only recognizes Magpie's own desktop hostname
			// needs the explicit service URL on a private Relayouter origin.
			if (magpie.service !== "http://127.0.0.1:" + options.port + "/") {
				throw new Error("missing local plugin service")
			}
			location.replace(magpie.service)
		})`,
		"sample/package.json": `{"name":"relayouter-probe","magpie":{
			"page":{"file":"测试 1.html","title":"Probe","keepAlive":true,"replaces":"usage"},
			"panels":[{"file":"测试 1.html","slot":"provider"}],
			"actions":[{"id":"inspect","menu":"agent"}],
			"permissions":["providers:list"]
		}}`,
		"sample/测试 1.html": `<!doctype html><meta charset="utf-8"><script src="_magpie/bridge.js"></script><script src="probe.js"></script>`,
		"sample/probe.txt": "local asset",
		"sample/probe.js": `(async () => {
			await magpie.ready
			if (magpie.service) throw new Error("unexpected service on a static page or panel")
			const opts = await magpie.options.get()
			if (document.documentElement.hasAttribute("data-magpie-panel")) {
				const row = magpie.context.provider
				if (row?.id !== "sample" || row?.name !== "本地" || row.private || !opts.resumed) return
				await magpie.options.set({panel:true})
				return
			}
			if (opts.initial !== 42 || !Array.isArray(await magpie.read("providers:list"))) return
			const denied = magpie.read("usage:summary")
			try { await denied; return } catch (reason) {
				if (reason.code !== "permission_denied" || !reason.message.includes("usage:summary")) return
				dispatchEvent(new PromiseRejectionEvent("unhandledrejection", {promise:denied, reason}))
			}
			const limited = magpie.options.set({probeLimit:true})
			try { await limited; return } catch (reason) {
				if (reason.code !== "options_rate_limited") return
				// Cross-origin scripts can suppress this browser event. Also
				// exercise the original Magpie bridge's rejection reporter.
				dispatchEvent(new PromiseRejectionEvent("unhandledrejection", {promise:limited, reason}))
			}
			if ((await magpie.options.get()).initial !== 42) return
			try { await magpie.openPlugin("sample"); return } catch {}
			const asset = await new Promise(resolve => {
				addEventListener("message", e => {
					if (e.source === parent && e.data.id === "asset") resolve(e.data.result)
				})
				parent.postMessage({magpie:1, id:"asset", method:"asset", params:{url:"probe.txt"}}, "*")
			})
			if (!asset || new TextDecoder().decode(asset.data) !== "local asset") return
			let away = false
			magpie.onVisibility(visible => { if (!visible) away = true })
			magpie.onAction(async action => {
				if (!away || !magpie.visible || !magpie.theme.dark || document.documentElement.lang !== "de") return
				if (action.id !== "inspect" || action.agent?.id !== "sample" || action.agent.private) return
				const saved = magpie.options.set({resumed:true})
				const snapshot = magpie.options.get()
				if (!(await saved).resumed || !(await snapshot).resumed) return
				magpie.busy(false)
			})
			magpie.busy(true)
		})()`,
	} {
		if err := os.WriteFile(file, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, pluginProbe)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

func runPluginProbe() error {
	root := os.Getenv("USERPROFILE")
	if os.Getenv("RELAYOUTER_NO_CODEX_RESTART") != "1" || os.Getenv("MAGPIE_NO_KEYCHAIN") != "1" ||
		root == "" || os.Getenv("TEMP") != root || os.Getenv("WEBVIEW2_USER_DATA_FOLDER") != filepath.Join(root, "webview") ||
		filepath.Dir(plugin.ListPath()) != filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "magpie") {
		return fmt.Errorf("expected isolated plugin probe")
	}
	plugin.ListInBackground(false)
	widgets.LoadDesign()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pages, err := magpieapi.Local.PluginPages(ctx)
	if err != nil || len(pages) != 3 || pages[0].Spec != filepath.Join(root, "sample") || pages[1].Spec != filepath.Join(root, "service") || pages[2].Slot != "provider" {
		return fmt.Errorf("expected two test pages and a panel: %v", err)
	}
	events := make(chan sampleEvent, 32)
	var limited, resumed atomic.Int32
	// The synthetic service bootstrap would otherwise launch a host.
	// Only the synthetic page gets injected 429s. Public sample calls
	// always hit the normal route with Magpie's own rate limit.
	if err := mygo.Protocol.HandleFunc(pluginScheme, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/relay-test-event") {
			events <- sampleEvent{mygo.CallerPage(r.Context()), r.URL.Query().Get("step")}
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.URL.Path == pages[1].URL {
			w.Header().Set("Content-Type", "text/html")
			http.ServeFile(w, r, filepath.Join(root, "service", "entry.html"))
			return
		}
		if binding, ok := pluginFrames.Load(r.URL.Host); ok && r.URL.Path == "/bridge" && binding.(pluginBinding).frame.Page().Spec == pages[0].Spec {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if bytes.Contains(body, []byte(`"probeLimit":true`)) {
				limited.Add(1)
				http.Error(w, "persistent limit", http.StatusTooManyRequests)
				return
			}
			if bytes.Contains(body, []byte(`"resumed":true`)) && resumed.Add(1) == 1 {
				http.Error(w, "transient limit", http.StatusTooManyRequests)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		servePluginFrame(w, r)
	}); err != nil {
		return err
	}
	h := &pluginProbeHost{}
	d := &Editor{Runtime: &core.Runtime{Ctx: ctx}, Host: h}
	d.PluginPages.Data = &pages
	mygo.App.SetName("RelayouterPluginTest")
	result := make(chan error, 1)
	mygo.App.WhenReady(func() {
		d.Win = mygo.NewWindow(mygo.WindowOptions{Hidden: true, SkipTaskbar: true, Width: 560, Height: 420, Content: ui.View(func(c *ui.Context) {
			if h.sheet != nil && h.sheet.FullBody != nil {
				h.sheet.FullBody(c)
			}
		})})
		if d.Win.IsVisible() || !d.OpenPluginReplacement("usage") {
			result <- fmt.Errorf("expected a hidden window and a replacement")
			mygo.App.Quit()
			return
		}
		view := d.pluginActive
		go func() {
			defer mygo.App.Quit()
			err := checkPluginProbe(d, h, view, pages)
			if err != nil {
				err = fmt.Errorf("%w (persistent / transient 429 attempts: %d / %d)", err, limited.Load(), resumed.Load())
			} else if limited.Load() != 3 || resumed.Load() != 2 {
				err = fmt.Errorf("unexpected attempts for persistent / transient 429: %d / %d", limited.Load(), resumed.Load())
			}
			if err == nil {
				err = checkMarketProbe(d, h)
			}
			if err == nil && os.Getenv("RELAYOUTER_MAGPIE_TESTDATA") != "" {
				err = checkPublicPlugins(d, h, root, events)
			}
			result <- err
		}()
	})
	if err := mygo.App.Run(); err != nil {
		return err
	}
	return <-result
}

func checkPluginProbe(d *Editor, h *pluginProbeHost, view *pluginView, pages []magpieapi.PluginPage) error {
	row := map[string]any{"id": "sample", "name": "本地", "private": true}
	stage := "ready"
	for start := time.Now(); time.Since(start) < 18*time.Second; time.Sleep(100 * time.Millisecond) {
		list, err := plugin.LoadNow()
		if err != nil || len(list.Plugins) != 2 {
			return fmt.Errorf("unexpected plugin list: %v", err)
		}
		opts := list.Plugins[0].Options
		var warningPage *mygo.Page
		mygo.RunOnMain(func() {
			if d.Win.IsVisible() || d.pluginActive == nil || d.pluginActive.issue != "" {
				err = fmt.Errorf("window state at %s: %#v", stage, d.pluginActive)
				return
			}
			switch stage {
			case "ready":
				if !view.busy {
					return
				}
				warningPage = view.web.Page()
				d.showPluginDetail(view, "relayouter-probe")
				stage = "detail"
			case "detail":
				if view.detail == nil || view.visible || view.detail.info.Issue != "" {
					err = fmt.Errorf("detail failed to cover its caller")
					return
				}
				info := view.detail.info.Data
				if info == nil {
					return
				}
				if info.installed == nil || info.installed.id != pages[0].Spec {
					err = fmt.Errorf("wrong linked package")
					return
				}
				h.PromptSheet(nil)
				if view.idle != nil || view.visible || view.web == nil {
					err = fmt.Errorf("lost background page")
					return
				}
				shortcut := ui.NewTester(d.BusyPlugins, 140, 34)
				if err = shortcut.Click("返回运行中的插件 Probe"); err != nil {
					return
				}
				shortcut.Frame()
				if _, shown := shortcut.Find("返回运行中的插件 Probe"); shown || d.pluginActive != view {
					err = fmt.Errorf("busy shortcut did not resume the existing page")
					return
				}
				h.PromptSheet(nil)
				d.Night = true
				// A hidden page must receive the new host language without
				// losing its state or the queued action when it resumes.
				i18n.Set("de")
				d.UpdatePluginLanguage()
				menu := ui.NewTester(func(c *ui.Context) {
					d.PluginActions(c, "agent", "sample", "本地")
				}, 120, 44)
				if err = menu.Click("Probe"); err != nil {
					return
				}
				if d.pluginActive != view {
					err = fmt.Errorf("keepAlive page reloaded")
				}
				stage = "action"
			case "action":
				if view.busy || opts["resumed"] != true {
					return
				}
				i18n.Set("zh")
				d.UpdatePluginLanguage()
				d.OpenPlugin(pages[2], row, nil)
				stage = "panel"
			case "panel":
				if opts["panel"] != true {
					return
				}
				panel := d.pluginActive
				h.PromptSheet(nil)
				if panel.visible || panel.web == nil || panel.idle == nil || view.web == nil || view.idle != nil {
					err = fmt.Errorf("dismissed panel did not enter its own save grace period")
					return
				}
				d.OpenPlugin(pages[1], nil, nil)
				// This test starts its HTTP service outside the plugin host.
				if h.sheet == nil || h.sheet.Submit != "下载 Bun 并打开" || h.sheet.Body == nil {
					err = fmt.Errorf("expected service setup before launching without Bun")
					return
				}
				if err = ui.NewTester(h.sheet.Body, 458, 420).Click("服务已启动，直接打开"); err != nil {
					return
				}
				stage = "service"
			case "service":
				if !d.pluginActive.busy {
					return
				}
				h.PromptSheet(nil)
				view.busy = true
				shortcut := ui.NewTester(d.BusyPlugins, 280, 180)
				if err = shortcut.Click("后台运行的插件（2）"); err != nil {
					return
				}
				if err = shortcut.Click("Probe"); err != nil || d.pluginActive != view {
					err = fmt.Errorf("busy menu: %v %v", err, shortcut.Texts())
					return
				}
				h.PromptSheet(nil)
				d.ClosePluginPages()
				if _, ok := pluginFrames.Load(view.id); ok || view.web != nil || len(d.pluginViews) > 0 {
					err = fmt.Errorf("frame survived shutdown")
				}
				stage = "done"
			}
		})
		if err != nil || stage == "done" {
			return err
		}
		if warningPage != nil {
			ctx, cancel := context.WithTimeout(d.Ctx, 2*time.Second)
			warning, evalErr := warningPage.EvalContext(ctx, `document.querySelector("output.warning:not([hidden]) span")?.textContent`)
			cancel()
			if evalErr != nil || !strings.Contains(fmt.Sprint(warning), "插件选项保存过于频繁") {
				return fmt.Errorf("missing recoverable save warning: %v %v", warning, evalErr)
			}
		}
	}
	var page *mygo.Page
	mygo.RunOnMain(func() {
		if d.pluginActive != nil && d.pluginActive.web != nil {
			page = d.pluginActive.web.Page()
		}
	})
	if page != nil {
		ctx, cancel := context.WithTimeout(d.Ctx, time.Second)
		defer cancel()
		status, err := page.EvalContext(ctx, `document.querySelector("output")?.innerText.slice(0,200)`)
		return fmt.Errorf("timed out waiting for %s: %v %v", stage, status, err)
	}
	return fmt.Errorf("timed out waiting for %s", stage)
}
