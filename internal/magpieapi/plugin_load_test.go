package magpieapi

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestPluginFrameLoad(t *testing.T) {
	frame := testPluginFrame(t)
	defer frame.Close()
	next, err := Local.Frame(t.Context(), frame.Page(), true, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	var updates []PluginLoad
	frame.LoadChanged = func() { updates = append(updates, frame.LoadState()) }
	open := func() {
		t.Helper()
		out := httptest.NewRecorder()
		frame.ServeHTTP(out, httptest.NewRequest("GET", "relaypage://probe/", nil))
		if out.Code != 200 || !strings.Contains(out.Body.String(), `"localService":false`) ||
			!strings.Contains(out.Body.String(), `"service":""`) {
			t.Fatalf("page-only wrapper did not render: %d", out.Code)
		}
		if frame.ServicePreload() != "" || frame.Reusable(next) {
			t.Fatal("wrapper navigation alone made a page ready or granted a service")
		}
	}
	post := func(origin, nonce, body string) int {
		req := httptest.NewRequest("POST", "relaypage://probe/load", strings.NewReader(body))
		req.Header.Set("Origin", origin)
		req.Header.Set("X-Relayouter-Frame", nonce)
		out := httptest.NewRecorder()
		frame.ServeHTTP(out, req)
		return out.Code
	}
	const origin = "http://probe.relaypage.localhost"
	const ready = `{"document":1,"state":"ready"}`
	const timeout = `{"document":1,"state":"timeout"}`
	const failed = `{"document":1,"state":"failed","message":"script failed"}`
	open()
	if post("null", frame.nonce, ready) != 404 || post(origin, "", ready) != 404 ||
		post(origin, frame.nonce, `{"document":1,"state":"unknown"}`) != 400 ||
		bridgeRequest(frame, `{"method":"load","params":{"state":"ready"}}`).Code != 400 || len(updates) != 0 {
		t.Fatal("untrusted or invalid load report reached the host")
	}
	report := func(body string) int { return post(origin, frame.nonce, body) }
	if report(timeout) != 200 || frame.LoadState().Timeout == "" || frame.Reusable(next) {
		t.Fatal("unresponsive page became reusable")
	}
	if report(ready) != 200 || !frame.Reusable(next) || frame.LoadState().Timeout != "" {
		t.Fatal("late readiness did not recover the page")
	}
	if report(timeout) != 200 || !frame.Reusable(next) || len(updates) != 2 {
		t.Fatal("late timeout replaced a healthy page")
	}
	if report(failed) != 200 || frame.Reusable(next) || frame.LoadState().Failure != "script failed" {
		t.Fatal("script failure did not invalidate a ready page")
	}
	if report(ready) != 200 || frame.Reusable(next) || len(updates) != 3 {
		t.Fatal("a late greeting resurrected a failed page")
	}
	open()
	if report(ready) != http.StatusGone || frame.Reusable(next) {
		t.Fatal("previous wrapper changed the new document")
	}
	if report(`{"document":2,"state":"ready"}`) != 200 || !frame.Reusable(next) {
		t.Fatal("a fresh document could not recover")
	}
	frame.Close()
	if report(failed) != 404 || frame.Reusable(next) || len(updates) != 5 {
		t.Fatal("retired frame accepted an update")
	}
}

func TestPluginFrameInitialData(t *testing.T) {
	frame := testPluginFrame(t)
	defer frame.Close()
	const name = "</script><script>untrusted</script>\n\"{{.Nonce}}\u2028"
	frame.context = map[string]any{"provider": map[string]any{"id": "sample", "name": name}}
	out := httptest.NewRecorder()
	frame.ServeHTTP(out, httptest.NewRequest("GET", "relaypage://probe/", nil))
	body := out.Body.String()
	if out.Code != 200 || strings.Count(body, "</script>") != 1 ||
		!strings.Contains(body, `<script nonce="`+frame.nonce+`">`) ||
		!strings.Contains(out.Header().Get("Content-Security-Policy"), "'nonce-"+frame.nonce+"'") {
		t.Fatal("frame script or nonce changed")
	}
	_, data, ok := strings.Cut(body, "const initial = ")
	var initial struct {
		Context map[string]map[string]string
	}
	if !ok || json.NewDecoder(strings.NewReader(data)).Decode(&initial) != nil || initial.Context["provider"]["name"] != name {
		t.Fatal("provider name did not survive the wrapper's JSON encoding")
	}
}

func TestPluginHostedLoad(t *testing.T) {
	testenv.IsolateAccounts(t)
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:3456")
	dir := t.TempDir()
	list, err := json.Marshal(plugin.List{Plugins: []plugin.Entry{{Spec: dir}}})
	if err != nil {
		t.Fatal(err)
	}
	write := func(file string, data []byte) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	// Only ask for the wrapper. The actual entry would warm a real host.
	write(filepath.Join(dir, "package.json"), []byte(`{"name":"sample","main":"unused.js","magpie":{"page":{"file":"boot.html","service":{"port":3434}}}}`))
	write(filepath.Join(dir, "boot.html"), []byte("local launcher"))
	write(plugin.ListPath(), list)
	pages, err := Local.PluginPages(t.Context())
	if err != nil || len(pages) != 1 {
		t.Fatal("missing hosted page", err)
	}
	frame, err := Local.Frame(t.Context(), pages[0], false, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer frame.Close()
	script := frame.ServicePreload()
	if !strings.Contains(script, "http://127.0.0.1:3434") || strings.Contains(script, frame.nonce) {
		t.Fatal("the observer must be scoped to the service and contain no bridge secret")
	}
	out := httptest.NewRecorder()
	frame.ServeHTTP(out, httptest.NewRequest("GET", "relaypage://probe/", nil))
	if out.Code != 200 || !strings.Contains(out.Body.String(), `"localService":true`) ||
		!strings.Contains(out.Body.String(), `"service":"http://127.0.0.1:3434/"`) ||
		!strings.Contains(out.Header().Get("Content-Security-Policy"), "frame-src 'self' http://127.0.0.1:3434;") {
		t.Fatal("the launcher and its navigation policy must agree on the local service")
	}
	req := httptest.NewRequest("POST", "relaypage://probe/load", strings.NewReader(`{"document":1,"state":"timeout"}`))
	req.Header.Set("X-Relayouter-Frame", frame.nonce)
	frame.ServeHTTP(httptest.NewRecorder(), req)
	if state := frame.LoadState(); !strings.Contains(state.Timeout, "本机服务") || state.Ready {
		t.Fatal("missing service failure diagnosis", state)
	}
	note := filepath.Join(filepath.Dir(plugin.ListPath()), "plugin-loaded.json")
	write(note, []byte(fmt.Sprintf(`{"List":"%x","Plugins":[{"spec":"another","error":"unrelated"},{"spec":%q,"error":"broken host","crashed":true}]}`, sha256.Sum256(list), dir)))
	if got := frame.LastHostLoad(); !got.Crashed || got.Error != "broken host" {
		t.Fatal("missed matching host report", got)
	}
	write(plugin.ListPath(), append(list, '\n'))
	if got := frame.LastHostLoad(); got.Spec != "" {
		t.Fatal("used a stale report for a different plugin list")
	}
}

func TestPluginServiceScope(t *testing.T) {
	testenv.IsolateAccounts(t)
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:3456")
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(plugin.ListPath()), 0700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"package.json": `{"name":"scope","main":"unused.js","magpie":{
			"page":{"file":"page.html","service":{"port":3434,"option":"port"}},
			"panels":[{"file":"panel.html","slot":"settings"}]}}`,
		"page.html": "launcher", "panel.html": "settings",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, port := range []int{3457, 3456} {
		entry := plugin.Entry{Spec: dir, Options: map[string]any{"port": port}}
		data, err := json.Marshal(plugin.List{Plugins: []plugin.Entry{entry}})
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
		for _, p := range pages {
			frame, err := Local.Frame(t.Context(), p, false, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			out := httptest.NewRecorder()
			frame.ServeHTTP(out, httptest.NewRequest("GET", "relaypage://probe/", nil))
			frame.Close()
			want := ""
			if port == 3457 && p.Slot == "" {
				want = "http://127.0.0.1:3457/"
			}
			if out.Code != 200 || !strings.Contains(out.Body.String(), `"service":"`+want+`"`) ||
				(frame.ServicePreload() != "") != (want != "") {
				t.Fatalf("wrong service for port %d, slot %q: %q", port, p.Slot, frame.serviceOrigin)
			}
		}
	}
}
