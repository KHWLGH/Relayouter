//go:build windows && packedassets

package backend

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

// Exercise the same HTTP entry point as an external client. In particular,
// a local request without a recognized key can still reach the hub.
func TestEngineLocalHubSkills(t *testing.T) {
	testenv.IsolateAccounts(t)
	for _, name := range []string{"MAGPIE_ADDR", "MAGPIE_PUBLIC_URL", "MAGPIE_TRUST_PROXY"} {
		t.Setenv(name, "")
	}
	dir := filepath.Join(library.Dir(), "skills", "fixture")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	const text = "Private skill contents"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: fixture\ndescription: Sample skill\n---\n"+text), 0600); err != nil {
		t.Fatal(err)
	}
	const catalog = `{"mcpHub":true,"skills":[{"name":"fixture","agents":["codex"]}]}`
	write := func(data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(settings.Dir(), "library.json"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(catalog)
	secret, err := access.Update("add-key", access.Change{Name: "Library client"})
	if err != nil {
		t.Fatal(err)
	}
	keys, err := access.List()
	if err != nil || len(keys) == 0 {
		t.Fatal("missing gateway key", err)
	}
	update := func(action string, change access.Change) {
		t.Helper()
		change.Key = keys[len(keys)-1].ID
		if _, err := access.Update(action, change); err != nil {
			t.Fatal(err)
		}
	}
	h := gateway.New().Front()
	const (
		host = "http://127.0.0.1:3425"
		init = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`
		list = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
		call = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_skill","arguments":{"name":"fixture"}}}`
	)
	request := func(path, body, key string, change func(*http.Request)) *httptest.ResponseRecorder {
		method := http.MethodPost
		if body == "" {
			method = http.MethodGet
		}
		r := httptest.NewRequest(method, host+path, strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:45678"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		if key != "" {
			r.Header.Set("Authorization", "Bearer "+key)
		}
		if change != nil {
			change(r)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	check := func(label, path, key string, change func(*http.Request), allow bool) {
		t.Helper()
		for _, body := range []string{init, list, call} {
			w := request(path, body, key, change)
			if !allow {
				if strings.Contains(w.Body.String(), text) || strings.Contains(w.Body.String(), "Sample skill") || strings.Contains(w.Body.String(), `"name":"get_skill"`) {
					t.Errorf("%s: exposed skill in %s", label, body)
				}
				continue
			}
			var reply struct {
				Error  any
				Result struct {
					Instructions string
					Tools        []struct{ Name string }
					Content      []struct{ Text string }
					IsError      bool
				}
			}
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &reply) != nil || reply.Error != nil || reply.Result.IsError {
				t.Fatalf("%s: %s returned %d %.540s", label, body, w.Code, w.Body.String())
			}
			switch body {
			case init:
				if !strings.Contains(reply.Result.Instructions, "Sample skill") {
					t.Errorf("%s: missing skill instructions", label)
				}
			case list:
				count := 0
				for _, tool := range reply.Result.Tools {
					if tool.Name == "memory_search" {
						t.Error("unexpected memory access")
					}
					if tool.Name == "get_skill" {
						count++
					}
				}
				if count != 1 {
					t.Errorf("%s: got %d get_skill tools", label, count)
				}
			case call:
				if len(reply.Result.Content) == 0 || !strings.Contains(reply.Result.Content[0].Text, text) {
					t.Errorf("%s: missing skill body", label)
				}
			}
		}
	}
	const hub = gateway.HubMCPAll
	check("default key permissions", hub, secret, nil, false)
	update("admin-key", access.Change{Admin: access.AdminLocal})
	check("admin alone", hub, secret, nil, false)
	update("admin-key", access.Change{})
	update("library-key", access.Change{Library: access.AdminLocal})
	check("local library client", hub, secret, nil, true)
	check("assigned agent", gateway.HubMCPPath+"codex", secret, nil, true)
	check("other agent", gateway.HubMCPPath+"claude", secret, nil, false)
	check("no key", hub, "", nil, false)
	check("invalid key", hub, "sk-magpie-wrong", nil, false)
	check("foreign host", hub, secret, func(r *http.Request) { r.Host = "foreign.invalid" }, false)
	check("unshared network", hub, secret, func(r *http.Request) { r.RemoteAddr = "192.0.2.7:45678" }, false)
	for header, value := range map[string]string{
		"Origin": "https://example.invalid", "Sec-Fetch-Site": "same-origin", "Sec-Fetch-Mode": "cors",
		"User-Agent": "Mozilla/5.0", gateway.RouterHeader: "1", "X-Forwarded-For": "192.0.2.7",
	} {
		check(header, hub, secret, func(r *http.Request) { r.Header.Set(header, value) }, false)
	}
	if w := request(gateway.SkillsArchivePath, "", secret, nil); w.Code == http.StatusOK {
		t.Fatal("local key received a bulk archive")
	}
	update("mcp-key", access.Change{MCP: []string{"notes"}})
	check("MCP allow list", hub, secret, nil, false)
	update("mcp-key", access.Change{})
	update("models-key", access.Change{Models: []string{"openai/gpt-5"}})
	check("model allow list", hub, secret, nil, false)
	update("models-key", access.Change{})
	update("library-key", access.Change{Library: access.AdminAny})
	check("library any", hub, secret, nil, true)
	update("library-key", access.Change{})
	check("revoked", hub, secret, nil, false)
	// A shared gateway still uses the upstream remote policy. No local
	// Library grant is required for an unrestricted remote key.
	cfg := settings.Load()
	cfg.LAN = true
	if err := settings.Save(cfg); err != nil {
		t.Fatal(err)
	}
	check("shared network", hub, secret, func(r *http.Request) { r.RemoteAddr = "192.0.2.7:45678" }, true)
	check("local while shared", hub, secret, nil, false)
	update("library-key", access.Change{Library: access.AdminLocal})
	write(strings.Replace(catalog, "true", "false", 1))
	check("hub disabled", hub, secret, nil, false)
}
