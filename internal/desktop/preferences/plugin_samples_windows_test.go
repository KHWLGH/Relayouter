package preferences

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

// Exercise the public entry with a live MyGo update queue. The only
// catalog in this test process is served on loopback.
func checkMarketEntry(d *Editor, h *pluginProbeHost) error {
	var reads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reads.Add(1)
		_, _ = io.WriteString(w, `{"plugins":[{"package":"relayouter-probe","community":true,"kind":"page","name":"探针"}]}`)
	}))
	defer server.Close()
	if err := os.Setenv("MAGPIE_PLUGIN_MARKET", server.URL); err != nil {
		return err
	}
	defer os.Setenv("MAGPIE_PLUGIN_MARKET", "off")
	plugin.RefreshMarket()
	var tt *ui.Tester
	var err error
	mygo.RunOnMain(func() {
		local := ui.NewTester(func(c *ui.Context) { d.plugins(c, &Configuration{}) }, 366, 350)
		if reads.Load() != 0 || h.sheet != nil {
			err = fmt.Errorf("market opened before activation")
			return
		}
		if err = local.Click("插件市场"); err != nil {
			return
		}
		if h.sheet == nil || h.sheet.FullBody == nil {
			err = fmt.Errorf("market sheet missing")
			return
		}
		tt = ui.NewTester(h.sheet.FullBody, 508, 350)
	})
	if err != nil {
		return err
	}
	defer mygo.RunOnMain(func() { h.PromptSheet(nil) })
	for start := time.Now(); time.Since(start) < 4*time.Second; time.Sleep(30 * time.Millisecond) {
		loaded := false
		mygo.RunOnMain(func() {
			tt.Frame()
			loaded = tt.HasText("探针") && tt.HasText("已安装")
		})
		if loaded && reads.Load() == 1 {
			return nil
		}
	}
	return fmt.Errorf("market entry did not load its catalog and installed status once (%d reads)", reads.Load())
}

// Use a real window's Update queue and an in-memory npm answer. Neither
// typing nor choosing a result can run Add.
func checkMarketProbe(d *Editor, h *pluginProbeHost) error {
	if err := checkMarketEntry(d, h); err != nil {
		return err
	}
	var requests atomic.Int32
	m := &pluginMarket{editor: d, tab: "发现", search: func(ctx context.Context, q string) ([]plugin.Hit, error) {
		requests.Add(1)
		if q != "样例" {
			return nil, fmt.Errorf("unexpected search %q", q)
		}
		return []plugin.Hit{{Package: "demo-page", Kind: "page", NPM: plugin.NPM{Version: "1.0.1", Publisher: "demo"}}}, nil
	}}
	var tt *ui.Tester
	var err error
	mygo.RunOnMain(func() {
		tt = ui.NewTester(m.body, 508, 350)
		if err = tt.Click("搜索插件市场"); err != nil {
			return
		}
		tt.Type("样例")
		if m.hits.Busy || requests.Load() != 0 {
			err = fmt.Errorf("typing submitted an npm search")
			return
		}
		tt.Key(0, ui.KeyEnter)
	})
	if err != nil {
		return err
	}
	for start := time.Now(); time.Since(start) < 4*time.Second; time.Sleep(30 * time.Millisecond) {
		done := false
		mygo.RunOnMain(func() {
			tt.Frame()
			switch {
			case m.hits.Issue != "":
				err = fmt.Errorf("search: %s", m.hits.Issue)
			case m.hits.Data == nil:
				return
			case m.detail == nil:
				err = tt.Click("市场详情 demo-page")
			case m.detail.info.Data != nil:
				if err = tt.Click("安装插件…"); err != nil {
					return
				}
				if requests.Load() != 1 || h.sheet == nil || h.sheet.Submit != "安装" || len(plugin.Load().Plugins) != 2 {
					err = fmt.Errorf("search or install confirmation failed")
					return
				}
				h.PromptSheet(nil)
				m.dismiss()
				done = true
			}
		})
		if err != nil || done {
			return err
		}
	}
	return fmt.Errorf("market search timed out after %d submissions", requests.Load())
}

// Each event is a local asset request from a copied fixture, attributed
// to its own WebView by MyGo. It signals a DOM change, never a fake save.
type sampleEvent struct {
	page *mygo.Page
	step string
}

func copyPublicPlugins(t *testing.T, samples, root string) {
	t.Helper()
	for _, name := range []string{"page-plugin", "panel-plugin"} {
		dir := filepath.Join(root, name)
		if err := os.CopyFS(dir, os.DirFS(filepath.Join(samples, name))); err != nil {
			t.Fatal(err)
		}
		if w, only := plugin.Window(dir); !only || w == nil || w.Hooks {
			t.Fatal("expected a page-only fixture", name)
		}
	}
	const observe = `
function signal(step) {
  parent.postMessage({magpie:1, method:"asset", params:{url:"relay-test-event?step=" + encodeURIComponent(step)}}, "*")
}
function watch(action) {
  const poll = setInterval(() => { if (action()) clearInterval(poll) }, 40)
}
`
	for file, action := range map[string]string{
		"page-plugin/page/app.js": `
const cost = document.querySelector("#cost")
const hide = document.querySelector("#hide")
watch(() => {
  if (document.querySelector("#calls").textContent !== "0 calls, 0 tokens" || cost.textContent !== "$0.00") return
  const changes = new MutationObserver(() => {
    if (cost.textContent === "") {
      signal("hidden")
      hide.click()
    } else if (cost.textContent === "$0.00") {
      changes.disconnect()
      signal("shown again")
    }
  })
  changes.observe(cost, {childList:true})
  hide.click()
  return true
})`,
		"panel-plugin/ui/notes.js": `
watch(() => {
  const box = document.querySelector("#note")
  if (!box.oninput) return
  const id = magpie.context.provider.id
  if (box.value) {
    signal("restored " + id + " " + box.value)
    return true
  }
  magpie.onVisibility(visible => {
    if (visible) signal("resumed " + id + " " + box.value)
  })
  box.value = id + " note"
  box.dispatchEvent(new Event("input"))
  signal("input " + id)
  watch(() => {
    if (document.querySelector("#saved").textContent !== "Saved") return
    signal("saved " + id)
    return true
  })
  return true
})`,
		"panel-plugin/ui/settings.js": `
watch(() => {
  const count = document.querySelector("#count")
  if (count.textContent !== "2 notes") return
  document.querySelector("#clear").click()
  watch(() => {
    if (count.textContent !== "0 notes") return
    signal("cleared")
    return true
  })
  return true
})`,
		"panel-plugin/ui/spend.js": `
watch(() => {
  if (document.querySelector("#none").hidden) return
  signal("empty usage")
  return true
})`,
	} {
		path := filepath.Join(root, file)
		original, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(original, observe+action...), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Log("isolated Magpie usage-glance and provider-notes fixtures", samples)
}

func checkPublicPlugins(d *Editor, h *pluginProbeHost, root string, events <-chan sampleEvent) error {
	defer mygo.RunOnMain(func() {
		h.PromptSheet(nil)
		d.ClosePluginPages()
	})
	for _, name := range []string{"page-plugin", "panel-plugin"} {
		if _, err := plugin.Add(d.Ctx, filepath.Join(root, name)); err != nil {
			return err
		}
	}
	pages, err := magpieapi.Local.PluginPages(d.Ctx)
	if err != nil {
		return err
	}
	public := map[string]magpieapi.PluginPage{}
	for _, p := range pages {
		if p.Spec == filepath.Join(root, "page-plugin") || p.Spec == filepath.Join(root, "panel-plugin") {
			public[p.Slot] = p
		}
	}
	if len(public) != 4 {
		return fmt.Errorf("expected one upstream page and three panels, got %d", len(public))
	}
	open := func(slot, id string) *pluginView {
		var view *pluginView
		mygo.RunOnMain(func() {
			d.PluginPages.Data = &pages
			d.OpenPlugin(public[slot], map[string]any{"id": id, "name": "本机"}, nil)
			view = d.pluginActive
			d.Win.Invalidate()
		})
		return view
	}
	wait := func(view *pluginView, step string) error {
		select {
		case event := <-events:
			var match bool
			mygo.RunOnMain(func() {
				match = !d.Win.IsVisible() && view != nil && view.web != nil && event.page == view.web.Page()
			})
			if !match || event.step != step {
				return fmt.Errorf("expected %q in its own hidden WebView, got %q (matched %t)", step, event.step, match)
			}
			return nil
		case <-time.After(18 * time.Second):
			var page *mygo.Page
			var issue string
			mygo.RunOnMain(func() {
				if view != nil {
					issue = view.issue
					if view.web != nil {
						page = view.web.Page()
					}
				}
			})
			if page == nil {
				return fmt.Errorf("no WebView for %q: %s", step, issue)
			}
			ctx, cancel := context.WithTimeout(d.Ctx, time.Second)
			defer cancel()
			result, evalErr := page.EvalContext(ctx, `document.querySelector("output")?.innerText.slice(0,200)`)
			return fmt.Errorf("timeout at %q: %v %v", step, result, evalErr)
		}
	}
	options := func(slot string) map[string]any {
		for _, entry := range plugin.Load().Plugins {
			if entry.Spec == public[slot].Spec {
				return entry.Options
			}
		}
		return nil
	}

	glance := open("", "")
	if err := wait(glance, "hidden"); err != nil {
		return err
	}
	if options("")["hideCost"] != true {
		return fmt.Errorf("first Hide cost click did not persist")
	}
	if err := wait(glance, "shown again"); err != nil {
		return err
	}
	if options("")["hideCost"] != false {
		return fmt.Errorf("second immediate Hide cost click did not persist")
	}

	// Close before the fixture's 1200 ms debounce, resume the same input,
	// close again and switch providers while the first is still unsaved.
	first := open("provider", "alpha")
	if err := wait(first, "input alpha"); err != nil {
		return err
	}
	mygo.RunOnMain(func() { h.PromptSheet(nil) })
	if options("provider")["notes"] != nil || open("provider", "alpha") != first {
		return fmt.Errorf("immediate reopen lost the unsaved panel")
	}
	if err := wait(first, "resumed alpha alpha note"); err != nil {
		return err
	}
	mygo.RunOnMain(func() { h.PromptSheet(nil) })
	second := open("provider", "beta")
	if second == first || options("provider")["notes"] != nil {
		return fmt.Errorf("expected separate provider contexts before the debounce fired")
	}
	if err := wait(first, "saved alpha"); err != nil {
		return err
	}
	if err := wait(second, "input beta"); err != nil {
		return err
	}
	var released bool
	mygo.RunOnMain(func() {
		_, registered := pluginFrames.Load(first.id)
		released = first.web == nil && first.idle == nil && !registered && d.pluginActive == second
	})
	if !released {
		return fmt.Errorf("previous provider survived the save grace period or retired the new panel")
	}
	if err := wait(second, "saved beta"); err != nil {
		return err
	}
	notes, _ := options("provider")["notes"].(map[string]any)
	if notes["alpha"] != "alpha note" || notes["beta"] != "beta note" {
		return fmt.Errorf("provider notes lost an update: %v", notes)
	}
	if err := wait(open("provider", "alpha"), "restored alpha alpha note"); err != nil {
		return err
	}
	if err := wait(open("settings", ""), "cleared"); err != nil {
		return err
	}
	notes, _ = options("settings")["notes"].(map[string]any)
	if notes == nil || len(notes) != 0 {
		return fmt.Errorf("settings panel did not clear the notes")
	}
	return wait(open("usage", ""), "empty usage")
}
