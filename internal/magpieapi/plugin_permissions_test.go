package magpieapi

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestPluginPageRevocation(t *testing.T) {
	testenv.IsolateAccounts(t)
	const spec = "report@1.0.0"
	const manifest = `{"name":"report","magpie":{
		"page":{"file":"index.html","keepAlive":true},
		"panels":[{"slot":"settings","file":"index.html"}],
		"permissions":["providers:list","usage:day","skills:read","unknown:read"]
	}}`
	dir := plugin.Target(spec)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	const installed = `{"plugins":[{"spec":"report@1.0.0","options":{"keep":true}}]}`
	for path, data := range map[string]string{
		plugin.ListPath():                  installed,
		filepath.Join(dir, "package.json"): manifest,
		filepath.Join(dir, "index.html"):   "<p>Report</p>",
	} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	pages, err := Local.PluginPages(t.Context())
	if err != nil || len(pages) != 2 {
		t.Fatal("missing page or panel", err)
	}
	const read = `{"method":"read","params":{"spec":"other","name":"providers:list"}}`
	const link = `{"method":"url.open","params":{"url":"https://example.invalid/"}}`
	var frames []*PluginFrame
	opened := 0
	for _, page := range pages {
		f, err := Local.Frame(t.Context(), page, false, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		f.OpenURL = func(string) error { opened++; return nil }
		frames = append(frames, f)
		if out := bridgeRequest(f, read); out.Code != http.StatusOK {
			t.Fatal("default access", out.Code, out.Body.String())
		}
	}
	if _, err := os.Stat(restrictionsPath()); !os.IsNotExist(err) {
		t.Fatal("passive read created a policy file", err)
	}
	for _, name := range []string{"usage:summary", "unknown:read", plugin.SkillsRead} {
		if _, err := SetPluginPageAccess(spec, name, true); err == nil {
			t.Fatal("allowed an undeclared or non-page permission", name)
		}
	}
	done := make(chan error, 2)
	for _, name := range []string{"providers:list", PageOpenURL} {
		go func() {
			_, err := SetPluginPageAccess(spec, name, false)
			done <- err
		}()
	}
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	blocked := func(f *PluginFrame, body string) {
		t.Helper()
		out := bridgeRequest(f, body)
		if out.Code != http.StatusForbidden || !strings.Contains(out.Body.String(), "permission_denied") {
			t.Fatalf("denial for %s: %d %s", body, out.Code, out.Body.String())
		}
	}
	for _, f := range frames {
		blocked(f, read)
		blocked(f, link)
		if out := bridgeRequest(f, `{"method":"options.get"}`); out.Code != 200 || !strings.Contains(out.Body.String(), "keep") {
			t.Fatal("permission change disabled plugin options", out.Body.String())
		}
	}
	rules, err := ReadPluginRestrictions()
	if err != nil || !rules.Blocks("report", PageOpenURL) || !rules.Blocks("report@2.0.0", "providers:list") ||
		rules.Blocks(spec, "usage:day") || rules.Blocks("./report", PageOpenURL) || rules.Blocks("another", PageOpenURL) {
		t.Fatal("wrong scope after version change", rules, err)
	}
	if opened != 0 {
		t.Fatal("revoked link reached the system callback")
	}
	if _, err := SetPluginPageAccess(spec, "providers:list", true); err != nil {
		t.Fatal(err)
	}
	for _, f := range frames {
		if out := bridgeRequest(f, read); out.Code != http.StatusOK {
			t.Fatal("live frame did not regain access", out.Code)
		}
		blocked(f, link)
	}
	if _, err := SetPluginPageAccess(spec, PageOpenURL, true); err != nil {
		t.Fatal(err)
	}
	if out := bridgeRequest(frames[0], link); out.Code != http.StatusOK || opened != 1 {
		t.Fatal("external link still blocked", out.Code)
	}
	for path, want := range map[string]string{plugin.ListPath(): installed, filepath.Join(dir, "package.json"): manifest} {
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Fatal("permissions changed upstream files", err)
		}
	}
}

func TestPluginPermissionsUnreadable(t *testing.T) {
	f := testPluginFrame(t)
	defer f.Close()
	f.OpenURL = func(string) error {
		t.Fatal("opened blocked URL")
		return nil
	}
	for _, malformed := range []string{"{", "null", `{"other":null}`, `{"other":[null]}`} {
		if err := os.WriteFile(restrictionsPath(), []byte(malformed), 0600); err != nil {
			t.Fatal(err)
		}
		for _, req := range []string{
			`{"method":"read","params":{"name":"providers:list"}}`,
			`{"method":"url.open","params":{"url":"https://example.invalid/"}}`,
		} {
			if out := bridgeRequest(f, req); out.Code != http.StatusForbidden {
				t.Fatal("invalid policy failed open", out.Code)
			}
		}
		if out := bridgeRequest(f, `{"method":"options.get"}`); out.Code != http.StatusOK {
			t.Fatal("invalid policy blocked unrelated operations")
		}
		if _, err := SetPluginPageAccess(f.Page().Spec, "providers:list", true); err == nil {
			t.Fatal("invalid policy overwritten")
		}
		if data, err := os.ReadFile(restrictionsPath()); err != nil || string(data) != malformed {
			t.Fatal("corrupt preferences changed", err)
		}
	}
	if err := os.WriteFile(restrictionsPath(), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plugin.ListPath(), []byte(`{"plugins":[{"spec":"sample","off":null}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := SetPluginPageAccess(f.Page().Spec, PageOpenURL, false); err == nil {
		t.Fatal("changed a malformed catalog")
	}
}
