package resources

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/mcpauth"
	"github.com/yetone/magpie/internal/mcpauth/mcpauthtest"
	"github.com/yetone/magpie/internal/settings"
)

func TestTrashMCPLoginLifecycle(t *testing.T) {
	isolateResources(t)
	fake := mcpauthtest.New(t)
	s := &library.Server{Name: "audit-mock", Transport: "http", URL: fake.URL}
	writeCatalog(t, &library.Library{MCP: []*library.Server{s}})
	if err := settings.Edit(func(cfg *settings.Settings) error { cfg.SignInLinkOnly = true; return nil }); err != nil {
		t.Fatal(err)
	}
	p, err := readMCPAccounts(t.Context(), readCatalog(t), s.Name)
	if err != nil {
		t.Fatal(err)
	}
	state, err := p.startLogin(t.Context(), false, "")
	if err != nil || state.State != "waiting" || !state.PasteCallback {
		t.Fatal("test sign-in setup failed")
	}
	defer mcpauth.Cancel(state.ID)
	client := &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(state.URL)
	if err != nil {
		t.Fatal("local mock authorization failed")
	}
	resp.Body.Close()
	if err := mcpauth.Submit(state.ID, resp.Header.Get("Location")); err != nil {
		t.Fatal("mock callback failed")
	}
	if !mcpauth.SignedIn(s.Name, s.URL) {
		t.Fatal("no test login")
	}
	lib := readCatalog(t)
	if err := lib.remove("MCP 服务", onlyRow(t, lib, "MCP 服务")); err != nil {
		t.Fatal(err)
	}
	lib = readCatalog(t)

	if mcpauth.SignedIn(s.Name, s.URL) {
		t.Fatal("sign-in still active in trash")
	}
	if err := lib.restore(onlyRow(t, lib, trashKind), true); err != nil {
		t.Fatal(err)
	}
	if !mcpauth.SignedIn(s.Name, s.URL) {
		t.Fatal("sign-in not restored")
	}
	lib = readCatalog(t)
	if err := lib.remove("MCP 服务", onlyRow(t, lib, "MCP 服务")); err != nil {
		t.Fatal(err)
	}
	lib = readCatalog(t)
	if err := lib.purge(onlyRow(t, lib, trashKind)); err != nil {
		t.Fatal(err)
	}
	if _, err := library.SaveServer("", *s); err != nil {
		t.Fatal(err)
	}
	p, err = readMCPAccounts(t.Context(), readCatalog(t), s.Name)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.signIns) != 0 || mcpauth.SignedIn(s.Name, s.URL) {
		t.Fatal("recreated service inherited sign-in")
	}
}

func TestTrashMCPAccountOwnership(t *testing.T) {
	for _, mode := range []string{"restore", "recreate", "different-url", "conflict"} {
		t.Run(mode, func(t *testing.T) {
			isolateResources(t)
			s := &library.Server{Name: "service", Transport: "http", URL: "https://example.invalid/mcp"}
			writeCatalog(t, &library.Library{MCP: []*library.Server{s}})
			path := filepath.Join(settings.Dir(), "mcp-signins.json")
			signin := func(url, token string) {
				t.Helper()
				entry := mcpauth.Record{URL: url, Access: token, ID: "one", Spare: []*mcpauth.Record{{ID: "two", URL: url, Access: "spare"}}}
				raw, err := json.Marshal(entry)
				if err != nil {
					t.Fatal(err)
				}
				if err := writeSignIns(path, map[string]json.RawMessage{s.Name: raw, "unrelated": raw}); err != nil {
					t.Fatal(err)
				}
			}
			url := s.URL
			if mode == "different-url" {
				url += "/another"
			}
			signin(url, "original")
			lib := readCatalog(t)
			if err := lib.remove("MCP 服务", onlyRow(t, lib, "MCP 服务")); err != nil {
				t.Fatal(err)
			}
			lib = readCatalog(t)
			row := onlyRow(t, lib, trashKind)
			if !mcpauth.SignedIn("unrelated", url) {
				t.Fatal("unrelated login lost")
			}
			switch mode {
			case "restore":
				if err := lib.restore(row, true); err != nil {
					t.Fatal(err)
				}
				if len(mcpauth.Accounts(s.Name)) != 2 {
					t.Fatal("lost spare account")
				}
				return
			case "conflict":
				signin(url, "new")
				if err := lib.restore(row, true); err == nil {
					t.Fatal("overwrote new login")
				}
			case "recreate":
				if _, err := library.SaveServer("", *s); err != nil {
					t.Fatal(err)
				}
				signin(url, "new")
				if err := readCatalog(t).restore(row, true); err == nil {
					t.Fatal("overwrote new service")
				}
			}
			if err := readCatalog(t).purge(row); err != nil {
				t.Fatal(err)
			}
			want := "new"
			if mode == "different-url" {
				want = "original"
			}
			if got, ok := mcpauth.Get(s.Name); !ok || got.URL != url || got.Access != want {
				t.Fatal("purge touched another login")
			}
		})
	}
}

func TestTrashMCPBundleAndLegacy(t *testing.T) {
	for _, mode := range []string{"bundle", "old", "new", "recreated"} {
		t.Run(mode, func(t *testing.T) {
			isolateResources(t)
			server := &library.Server{Name: "demo", Transport: "http", URL: "https://example.invalid/mcp"}
			account := mcpauth.Record{URL: server.URL, At: time.Now().Add(-time.Hour).UnixMilli(), Access: "fixture"}
			if mode == "new" {
				account.At = time.Now().Add(time.Hour).UnixMilli()
			}
			raw, err := json.Marshal(account)
			if err != nil {
				t.Fatal(err)
			}
			if err := writeSignIns(filepath.Join(settings.Dir(), "mcp-signins.json"), map[string]json.RawMessage{server.Name: raw}); err != nil {
				t.Fatal(err)
			}
			saved := &library.Library{}
			if mode == "bundle" {
				server.Bundle = "fixture"
				saved.MCP = []*library.Server{server}
				saved.Plugins = []*library.Plugin{{Name: server.Bundle, MCP: []string{server.Name}}}
				if err := edit.WritePrivate(filepath.Join(library.Dir(), "plugins", server.Bundle, ".claude-plugin", "plugin.json"), []byte("{}")); err != nil {
					t.Fatal(err)
				}
				writeCatalog(t, saved)
				lib := readCatalog(t)
				if err := lib.remove("插件", onlyRow(t, lib, claudeKind)); err != nil {
					t.Fatal(err)
				}
				if mcpauth.SignedIn(server.Name, server.URL) {
					t.Fatal("bundle sign-in remained active")
				}
				lib = readCatalog(t)
				if err := lib.restore(onlyRow(t, lib, trashKind), true); err != nil {
					t.Fatal(err)
				}
				if !mcpauth.SignedIn(server.Name, server.URL) {
					t.Fatal("bundle lost login")
				}
				return
			}
			if mode == "recreated" {
				saved.MCP = []*library.Server{server}
			}
			writeCatalog(t, saved)
			def, err := json.Marshal(server)
			if err != nil {
				t.Fatal(err)
			}
			e := &trashRecord{ID: rand.Text(), Removed: time.Now(), Parts: []trashPart{{Kind: "MCP 服务", Key: server.Name, Definition: def}}}
			dir, err := e.store()
			if err != nil {
				t.Fatal(err)
			}
			if err := moveExclusive(filepath.Join(dir, pendingFile), filepath.Join(dir, recordFile)); err != nil {
				t.Fatal(err)
			}
			lib := readCatalog(t)
			if err := lib.purge(onlyRow(t, lib, trashKind)); err != nil {
				t.Fatal(err)
			}
			if mcpauth.SignedIn(server.Name, server.URL) != (mode != "old") {
				t.Fatal("legacy purge attributed login incorrectly")
			}
		})
	}
}

func TestTrashMCPIconAfterPrune(t *testing.T) {
	isolateResources(t)
	s := &library.Server{Name: "test-server", Transport: "stdio", Command: "fake"}
	writeCatalog(t, &library.Library{MCP: []*library.Server{s}})
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 24, 24))); err != nil {
		t.Fatal(err)
	}
	if _, err := library.SetServerIcon(s.Name, b.Bytes()); err != nil {
		t.Fatal(err)
	}
	h, err := storedServer(s.Name)
	if err != nil {
		t.Fatal(err)
	}
	exists := func() bool { p, _ := library.ServerIconFile(h.OwnIcon); return p != "" }
	if !exists() {
		t.Fatal("fixture has no custom icon")
	}
	lib := readCatalog(t)
	if err := lib.remove("MCP 服务", onlyRow(t, lib, "MCP 服务")); err != nil {
		t.Fatal(err)
	}

	if _, err := library.SaveServer("", library.Server{Name: "unrelated", Transport: "stdio", Command: "mock"}); err != nil {
		t.Fatal(err)
	}

	lib = readCatalog(t)
	if err := lib.restore(onlyRow(t, lib, trashKind), true); err != nil {
		t.Fatal(err)
	}
	v, err := storedServer(s.Name)
	if err != nil {
		t.Fatal(err)
	}
	if v.OwnIcon != h.OwnIcon || !exists() {
		t.Fatal("missing icon after pruning and restore")
	}
	if _, err := library.SetServerIcon("unrelated", b.Bytes()); err != nil {
		t.Fatal(err)
	}
	shared, err := storedServer("unrelated")
	if err != nil || shared.OwnIcon != v.OwnIcon {
		t.Fatal("missing shared icon", err)
	}
	lib = readCatalog(t)
	if err := lib.remove("MCP 服务", Resource{Name: s.Name}); err != nil {
		t.Fatal(err)
	}
	lib = readCatalog(t)
	if err := lib.purge(onlyRow(t, lib, trashKind)); err != nil {
		t.Fatal(err)
	}
	if !exists() {
		t.Fatal("purge deleted shared icon")
	}
}
