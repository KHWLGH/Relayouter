//go:build windows && packedassets

package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/agentenv"
	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/iconproxy"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/pluginrt"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

// Agent configuration is written with os.Executable. Re-enter this test
// with the shipping filename so reading the same command exercises the
// recognition rules as well as the configuration writer.
func TestEngineIdentity(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(filepath.Base(exe), "Relayouter.exe") {
		copy := filepath.Join(t.TempDir(), "Relayouter.exe")
		if err := os.Link(exe, copy); err != nil {
			data, err := os.ReadFile(exe)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(copy, data, 0700); err != nil {
				t.Fatal(err)
			}
		}
		if out, err := exec.CommandContext(t.Context(), copy, "-test.run=^TestEngineIdentity$").CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return
	}

	for _, key := range agentenv.Vars {
		t.Setenv(key, "")
	}
	root := testenv.IsolateAccounts(t)
	t.Setenv("PATH", root)
	s := settings.Defaults()
	s.NoWSLAgents = true
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	for file, data := range map[string]string{"config.toml": "model = \"fixture\"\n", "settings.json": "{}"} {
		if err := os.WriteFile(filepath.Join(root, file), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"codex", "claude"} {
		a, err := agent.Find(name)
		if err != nil || filepath.Dir(a.Path) != root || a.Field("statusline") == nil {
			t.Fatalf("unexpected %s fixture: %v", name, err)
		}
		field := a.Field("statusline")
		if err := field.Set("on"); err != nil || field.Get() != "on" {
			t.Fatalf("%s status line not recognized: %v", name, err)
		}
		if err := field.Set("off"); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(a.Path)
		if err != nil || bytes.Contains(data, []byte(filepath.Base(exe))) {
			t.Fatalf("%s status command left behind: %v", name, err)
		}
	}
	custom := filepath.Join(root, "custom.exe")
	lib := library.Library{MCP: []*library.Server{
		{Name: "builtin", Transport: "stdio", Command: exe, Args: []string{"mcp", "image"}},
		{Name: "legacy", Transport: "stdio", Command: "magpie.exe", Args: []string{"mcp", "image"}},
		{Name: "custom", Transport: "stdio", Command: custom, Args: []string{"mcp", "image"}},
	}}
	raw, err := json.Marshal(&lib)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(settings.Dir(), "library.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	export, err := library.Collect()
	if err != nil || len(export.MCP) != 3 {
		t.Fatalf("MCP export: %v", err)
	}
	for _, item := range export.MCP {
		want := "magpie"
		if item.Name == "custom" {
			want = custom
		}
		if item.Command != want {
			t.Errorf("%s command = %q, want %q", item.Name, item.Command, want)
		}
	}
	// Simulate a restore on a different installation. A pre-migration
	// snapshot may include an old absolute path instead of the portable ID.
	for _, item := range export.MCP {
		if item.Name == "legacy" {
			item.Command = filepath.Join(root, "missing", "Relayouter.exe")
		}
	}
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := library.Put(export); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	var restored library.Library
	if err != nil || json.Unmarshal(data, &restored) != nil || len(restored.MCP) != 3 {
		t.Fatalf("restored library: %v", err)
	}
	for _, item := range restored.MCP {
		want := exe
		if item.Name == "custom" {
			want = custom
		}
		if strings.EqualFold(item.Command, want) {
			continue
		}
		// The loader may expand the 8.3 path in TEMP to its long form.
		actual, err := os.Stat(item.Command)
		expected, wantErr := os.Stat(want)
		if err != nil || wantErr != nil || !os.SameFile(actual, expected) {
			t.Errorf("restored %s command = %q, want %q", item.Name, item.Command, want)
		}
	}
}

func TestEnginePluginIcons(t *testing.T) {
	testenv.IsolateAccounts(t)
	t.Setenv("MAGPIE_ICON_PROXY", "https://old.example/proxy")
	t.Setenv("RELAYOUTER_ICON_PROXY", "")
	const remote = "https://plugin.example/icon.png"
	const inline = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
	for _, src := range []string{remote, "https://usemagpie.ai/icon.png"} {
		if iconproxy.URL(src) != "" {
			t.Fatal("unexpected default icon service")
		}
	}
	icon := provider.PluginOwnIcon(inline)
	if !strings.HasPrefix(icon, "file:") || provider.MarketIcon("deepseek-color") != "deepseek-color" {
		t.Fatal("inline or bundled icon unavailable")
	}
	icons := provider.RepoIcons([]string{remote, inline}, time.Second)
	if len(icons) != 2 || icons[0] != "" || icons[1] != icon {
		t.Fatalf("unexpected repository icons: %v", icons)
	}
	t.Setenv("RELAYOUTER_ICON_PROXY", "https://images.example/proxy")
	if iconproxy.URL(remote) != "https://images.example/proxy?url=https%3A%2F%2Fplugin.example%2Ficon.png" {
		t.Fatal("custom icon proxy unavailable")
	}
}

func TestEnginePrivacy(t *testing.T) {
	testenv.IsolateAccounts(t)
	var calls atomic.Int32
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Write([]byte("{}"))
	}))
	defer sink.Close()
	t.Setenv("MAGPIE_OTEL_ENABLED", "true")
	t.Setenv("MAGPIE_PARTNERS", sink.URL)
	t.Setenv("MAGPIE_STATS_HOST", sink.URL)
	t.Setenv("MAGPIE_NO_STATS", "0")
	ConfigureProcess()
	s := settings.Defaults()
	s.NoWSLAgents = true
	s.OTel = settings.OTel{Enabled: true, Endpoint: sink.URL, Bodies: true}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	if err := LoadPlugins(); err != nil {
		t.Fatal(err)
	}
	rt := pluginrt.Running()
	if rt == nil || rt.Active("otel") || !rt.Active("middleware") || !rt.Active("usage") {
		t.Fatal("incorrect built-in plugin set")
	}
	// Even a later environment override must not register an exporter.
	t.Setenv("MAGPIE_OTEL_ENABLED", "true")
	t.Setenv("MAGPIE_PARTNERS", sink.URL)
	t.Setenv("MAGPIE_NO_STATS", "0")
	stop := usage.ServeObservers()
	for _, observer := range usage.Observers() {
		observer.Ledger(usage.Record{Time: time.Now(), Provider: "fixture", Model: "demo", Agent: "demo", Status: 200, BodyIn: "input", BodyOut: "reply"})
	}
	stop()
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	provider.KeepPartnersFresh(ctx)
	if calls.Load() != 0 {
		t.Fatalf("unexpected reporting or promotion requests: %d", calls.Load())
	}
	for _, name := range []string{"install-id", "stats-sent"} {
		if _, err := os.Stat(filepath.Join(settings.Dir(), name)); !os.IsNotExist(err) {
			t.Errorf("unexpected stats file %s", name)
		}
	}
	for _, keys := range []bool{false, true} {
		b, err := backup.Collect(keys, "Relayouter")
		if err != nil || b.Settings == nil {
			t.Fatalf("collect: %v", err)
		}
		if b.Settings.OTel.Enabled || b.Settings.OTel.Endpoint != "" || !b.Settings.NoStats || !b.Settings.NoUsageStats {
			t.Fatal("backup retained telemetry settings")
		}
		b.Settings.OTel = settings.OTel{Enabled: true, Endpoint: sink.URL + "/imported"}
		b.Settings.Theme = "dark"
		b.Settings.NoAutoUpdate = !s.NoAutoUpdate
		b.Settings.AutoRestart = !s.AutoRestart
		b.Settings.UpdateMirror = "https://mirror.example/"
		b.Settings.DayStart = 3
		if _, err := backup.Restore(b, backup.Parts{Settings: true}); err != nil {
			t.Fatal(err)
		}
		got := settings.Load()
		if got.OTel.Endpoint != s.OTel.Endpoint || got.NoStats != s.NoStats || got.NoUsageStats != s.NoUsageStats || got.Theme != s.Theme || got.DayStart != 3 {
			t.Fatal("backup did not isolate local and shared settings")
		}
		if got.NoAutoUpdate != s.NoAutoUpdate || got.AutoRestart != s.AutoRestart || got.UpdateMirror != s.UpdateMirror {
			t.Fatal("backup changed the original client's update preferences")
		}
	}
}
