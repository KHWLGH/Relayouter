package magpieapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func testPluginFrame(t *testing.T) *PluginFrame {
	t.Helper()
	testenv.IsolateAccounts(t)
	dir := t.TempDir()
	for name, body := range map[string]string{
		"package.json": `{"name":"test-page","magpie":{
			"page":{"file":"index.html","service":{"port":3355}},
			"actions":[{"id":"check","menu":"agent"}],
			"permissions":["providers:list"]
		}}`,
		"index.html": "<h1>Test</h1>",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := plugin.Add(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	pages, err := Local.PluginPages(t.Context())
	if err != nil || len(pages) != 1 || pages[0].Spec != dir {
		t.Fatal("missing isolated plugin", err)
	}
	f, err := Local.Frame(t.Context(), pages[0], false, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func bridgeRequest(f *PluginFrame, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "relaypage://probe/bridge", strings.NewReader(body))
	req.Header.Set("Origin", "http://probe.relaypage.localhost")
	req.Header.Set("X-Relayouter-Frame", f.nonce)
	out := httptest.NewRecorder()
	f.ServeHTTP(out, req)
	return out
}

func TestPluginOpen(t *testing.T) {
	f := testPluginFrame(t)
	var opened string
	f.OpenPlugin = func(name string) error { opened = name; return nil }
	post := func(name string) *httptest.ResponseRecorder {
		return bridgeRequest(f, `{"method":"plugin.open","params":{"name":"`+name+`"}}`)
	}
	for _, name := range []string{"@scope/sample", "github:owner/example"} {
		f.lastOpen = time.Time{}
		if out := post(name); out.Code != http.StatusOK || out.Body.String() != `{"opened":true}` || opened != name {
			t.Fatalf("open %q: %d %s", name, out.Code, out.Body.String())
		}
		if post("next").Code != http.StatusTooManyRequests || opened != name {
			t.Fatal("second plugin displaced the first")
		}
	}
	opened = ""
	for _, invalid := range []string{"../sample", "https://example.invalid", "sample@latest", "github:owner/name#branch", "github:owner/.."} {
		f.lastOpen = time.Time{}
		if post(invalid).Code != http.StatusBadRequest || post("next").Code != http.StatusTooManyRequests || opened != "" {
			t.Fatal("invalid link did not spend its turn", invalid)
		}
	}
	f.SetState(false, false)
	if post("sample").Code != http.StatusForbidden || opened != "" {
		t.Fatal("hidden page opened a detail")
	}
	f.Close()
	if post("sample").Code != http.StatusNotFound {
		t.Fatal("closed frame still accepts commands")
	}
}

func TestPluginFrameIsolation(t *testing.T) {
	f := testPluginFrame(t)
	if f.serviceOrigin != "" {
		t.Fatal("a page without a host received a service")
	}
	for _, path := range []string{"/api/plugin-pages", pluginRoot + "another/a.js", f.folder + "../secret.js", f.folder + "..%5Csecret.js"} {
		out := httptest.NewRecorder()
		f.ServeHTTP(out, httptest.NewRequest("GET", "relaypage://probe"+path, nil))
		if out.Code != http.StatusNotFound {
			t.Errorf("path accepted: %q", path)
		}
	}
	for _, pair := range [][2]string{{"null", f.nonce}, {"http://other.relaypage.localhost", f.nonce}, {"", ""}} {
		req := httptest.NewRequest("POST", "relaypage://probe/bridge", strings.NewReader(`{"method":"options.get"}`))
		req.Header.Set("Origin", pair[0])
		req.Header.Set("X-Relayouter-Frame", pair[1])
		out := httptest.NewRecorder()
		f.ServeHTTP(out, req)
		if out.Code != http.StatusNotFound {
			t.Fatal("accepted untrusted bridge request")
		}
	}
	if out := bridgeRequest(f, `{"method":"read","params":{"name":"usage:summary"}}`); out.Code != http.StatusForbidden {
		t.Fatal("undeclared read accepted")
	}
	out := bridgeRequest(f, `{"method":"options.set","spec":"other","params":{"spec":"other","options":{"saved":true}}}`)
	if out.Code != http.StatusOK || plugin.Load().Plugins[0].Options["saved"] != true {
		t.Fatal("options did not stay with the calling page", out.Code, out.Body.String())
	}
	if out := bridgeRequest(f, `{"method":"options.set","params":{"options":{}}}`); out.Code != http.StatusTooManyRequests {
		t.Fatal("Magpie write limit was lost", out.Code)
	}
	page := f.Page()
	action := map[string]any{"id": "check", "agent": map[string]any{"id": "a", "name": "A", "private": "secret"}}
	menu, err := Local.Frame(t.Context(), page, false, nil, action)
	if err != nil {
		t.Fatal(err)
	}
	got := menu.TakeAction()
	row, _ := got["agent"].(map[string]any)
	if len(row) != 2 || row["id"] != "a" || row["name"] != "A" || menu.TakeAction() != nil {
		t.Fatal("menu leaked data or replayed")
	}
	action["id"] = "unlisted"
	if _, err := Local.Frame(t.Context(), page, false, nil, action); err == nil {
		t.Fatal("unlisted action accepted")
	}
	page.Key = "another"
	if _, err := Local.Frame(t.Context(), page, false, nil, nil); err == nil {
		t.Fatal("forged page accepted")
	}
}

func TestPluginReadPermissions(t *testing.T) {
	f := testPluginFrame(t)
	defer f.Close()
	read := func(name string) *httptest.ResponseRecorder {
		return bridgeRequest(f, `{"method":"read","params":{"name":"`+name+`"}}`)
	}
	for _, name := range []string{"usage:day", plugin.SkillsRead, "unknown:read"} {
		reply := read(name)
		var issue struct{ Code string }
		if reply.Code != http.StatusForbidden || json.Unmarshal(reply.Body.Bytes(), &issue) != nil || issue.Code != "permission_denied" {
			t.Fatal("missing permission error", name, reply.Code, reply.Body.String())
		}
	}
	manifest := filepath.Join(f.Page().Spec, "package.json")
	// A page issued before a manifest change must also pass Magpie's
	// current permission check. New permissions require reopening it.
	if err := os.WriteFile(manifest, []byte(`{"name":"test-page","magpie":{"page":{"file":"index.html"},"permissions":["usage:day"]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"providers:list", "usage:day"} {
		if out := read(name); out.Code != http.StatusForbidden {
			t.Fatal("stale page used a changed permission", name, out.Code)
		}
	}
	if out := bridgeRequest(f, `{"method":"options.get"}`); out.Code != http.StatusOK {
		t.Fatal("permission denial disabled options", out.Code)
	}
	if f.NeedsBun() || plugin.Running() {
		t.Fatal("page-only plugin required a host")
	}
}

func TestPluginPageAccessChanges(t *testing.T) {
	testenv.IsolateAccounts(t)
	const spec = "local-panel@1.0.0"
	write := func(path, data string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const list = `{"plugins":[{"spec":"local-panel@1.0.0"}]}`
	write(plugin.ListPath(), list)
	write(filepath.Join(plugin.Target(spec), "package.json"), `{"name":"local-panel","version":"1.0.0","magpie":{
		"page":{"file":"index.html"},"panels":[{"slot":"settings","file":"index.html"}]}}`)
	write(filepath.Join(plugin.Target(spec), "index.html"), "<p>Local</p>")
	pages, err := Local.PluginPages(t.Context())
	if err != nil || len(pages) != 2 {
		t.Fatal("missing fixture", err)
	}
	f, err := Local.Frame(t.Context(), pages[0], false, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	checkBlocked := func(wantErr error) {
		t.Helper()
		if current, err := Local.PluginPages(t.Context()); !errors.Is(err, wantErr) || len(current) != 0 {
			t.Fatal("unexpected catalog", current, err)
		}
		if _, err := Local.Frame(t.Context(), pages[1], false, nil, nil); err == nil {
			t.Fatal("stale panel reopened")
		}
		if out := bridgeRequest(f, `{"method":"options.get"}`); out.Code != http.StatusNotFound {
			t.Fatal("revoked frame kept access", out.Code)
		}
		for _, path := range []string{"/", f.Page().URL, f.folder + "_magpie/bridge.js"} {
			out := httptest.NewRecorder()
			f.ServeHTTP(out, httptest.NewRequest("GET", "relaypage://probe"+path, nil))
			if out.Code != http.StatusNotFound {
				t.Fatal("revoked resource still available", path, out.Code)
			}
		}
	}
	write(plugin.ListPath(), `{"plugins":[{"spec":"local-panel@1.0.0","off":"invalid"}]}`)
	checkBlocked(plugin.ErrListUnreadable)
	write(plugin.ListPath(), `{"plugins":[{"spec":"local-panel@1.0.0","off":true}]}`)
	checkBlocked(nil)
	write(plugin.ListPath(), list)
	flags := filepath.Join(filepath.Dir(plugin.ListPath()), "plugin-malware.json")
	write(flags, `{"flagged":[{"package":"local-panel","version":"1.0.0","id":"test"}]}`)
	checkBlocked(nil)
	write(flags, `{"flagged":[]}`)
	if current, err := Local.PluginPages(t.Context()); err != nil || len(current) != 2 {
		t.Fatal("catalog did not recover", err)
	}
}

func TestPluginOptionsErrorCode(t *testing.T) {
	f := testPluginFrame(t)
	for _, n := range []int{plugin.MaxOptions, plugin.MaxOptions + (64 << 10)} {
		out := bridgeRequest(f, `{"method":"options.set","params":{"options":{"large":"`+strings.Repeat("x", n)+`"}}}`)
		var issue struct{ Code string }
		if out.Code < 400 || json.Unmarshal(out.Body.Bytes(), &issue) != nil || issue.Code != "options_too_large" {
			t.Fatalf("%d bytes: %d %s", n, out.Code, out.Body.String())
		}
	}
}

func TestPluginPanelSaveOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		newFrame := func(spec, slot string) *PluginFrame {
			return &PluginFrame{
				page:  PluginPage{Spec: spec, Slot: slot, URL: "/local.html"},
				nonce: "local", visible: true, done: make(chan struct{}),
				client: Client{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(http.StatusOK)
				})},
			}
		}
		document := func(f *PluginFrame) <-chan int {
			status := make(chan int, 1)
			go func() {
				out := httptest.NewRecorder()
				f.ServeHTTP(out, httptest.NewRequest("GET", "relaypage://probe/", nil))
				status <- out.Code
			}()
			return status
		}
		first := newFrame("notes", "provider")
		page := newFrame("notes", "")
		next := newFrame("notes", "provider")
		cancelled := newFrame("notes", "settings")
		other := newFrame("another", "provider")
		first.SetState(false, false)
		for _, f := range []*PluginFrame{page, next, cancelled, other} {
			f.AfterPanel(first)
		}
		// A slow write admitted before retirement can still replace the entire
		// object. Neither a new provider nor an existing page may read past it.
		first.client.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			time.Sleep(time.Second)
			w.WriteHeader(http.StatusOK)
		})
		write := make(chan int, 1)
		read := make(chan int, 1)
		go func() {
			write <- bridgeRequest(first, `{"method":"options.set","params":{"options":{"note":"a"}}}`).Code
		}()
		go func() {
			read <- bridgeRequest(page, `{"method":"options.get"}`).Code
		}()
		waiting, abandoned, independent := document(next), document(cancelled), document(other)
		synctest.Wait()
		if len(waiting)+len(abandoned)+len(read) != 0 || <-independent != http.StatusOK {
			t.Fatal("the wait must affect just the dismissed panel's spec")
		}
		cancelled.Close()
		first.Close()
		first.Close()
		synctest.Wait()
		if <-abandoned != http.StatusNotFound || len(waiting)+len(read) != 0 {
			t.Fatal("closing a pending document let a read overtake a write")
		}
		if <-write != http.StatusOK || <-waiting != http.StatusOK || <-read != http.StatusOK {
			t.Fatal("the next provider did not resume after the final write")
		}
		if bridgeRequest(first, `{"method":"options.set","params":{"options":{}}}`).Code != http.StatusNotFound {
			t.Fatal("retired panel accepted a late write")
		}
		next.SetState(false, false)
		page.AfterPanel(next)
		go func() {
			read <- bridgeRequest(page, `{"method":"options.get"}`).Code
		}()
		synctest.Wait()
		if len(read) != 0 {
			t.Fatal("the next dismissal did not protect its pending save")
		}
		next.SetState(true, false)
		if <-read != http.StatusOK {
			t.Fatal("reopening the same panel stranded a background page")
		}
	})
}

func TestPluginServicePolicy(t *testing.T) {
	testenv.IsolateAccounts(t)
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:3456")
	dir := t.TempDir()
	// Only inspect the outer document. Loading this manifest's HTML
	// through Magpie would ask it to warm a host.
	manifest := `{"name":"test-hosted","main":"host.js","magpie":{
		"page":{"file":"index.html","service":{"port":3400,"option":"port"}},
		"panels":[{"file":"index.html","slot":"settings"}]
	}}`
	for name, body := range map[string]string{"package.json": manifest, "index.html": "<h1>Fixture</h1>"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(plugin.ListPath()), 0700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(plugin.List{Plugins: []plugin.Entry{{Spec: dir, Options: map[string]any{"port": "3401"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plugin.ListPath(), data, 0600); err != nil {
		t.Fatal(err)
	}
	pages, err := Local.PluginPages(t.Context())
	if err != nil || len(pages) != 2 {
		t.Fatal("missing page or panel", err)
	}
	check := func(p PluginPage, want string) {
		t.Helper()
		frame, err := Local.Frame(t.Context(), p, false, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		out := httptest.NewRecorder()
		frame.ServeHTTP(out, httptest.NewRequest("GET", "relaypage://probe/", nil))
		policy := out.Header().Get("Content-Security-Policy")
		if out.Code != http.StatusOK || !strings.Contains(policy, "frame-src 'self'"+want+";") {
			t.Fatalf("unexpected plugin policy: %d %s", out.Code, policy)
		}
	}
	check(pages[0], " http://127.0.0.1:3401")
	check(pages[1], "")
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:3401")
	check(pages[0], "")
}
