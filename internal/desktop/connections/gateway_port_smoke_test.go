//go:build windows && smoke

package connections

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

// Exercise the real listener and Agent config writer together in a disposable
// profile. A failed move must leave both pointing at the original address.
func TestLiveGatewayPort(t *testing.T) {
	root := testenv.IsolateAccounts(t)
	// This test starts Magpie directly, outside the desktop's startup path.
	route := provider.CodexAppRoute
	provider.CodexAppRoute = nil
	t.Cleanup(func() { provider.CodexAppRoute = route })
	t.Setenv("XDG_RUNTIME_DIR", root)
	t.Setenv("MAGPIE_ADDR", "")
	first, err := freePort(0, false)
	if err != nil {
		t.Fatal(err)
	}
	s := settings.Defaults()
	s.Port = first
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "config.toml")
	if err := os.WriteFile(path, []byte("model = \"original\"\n# keep comment\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Local", Chat: "http://127.0.0.1:1/v1", Key: "example", Models: []string{"first"}}); err != nil {
		t.Fatal(err)
	}
	agent.Rescan()
	t.Cleanup(agent.Rescan)
	live, err := agent.Find("codex")
	if err != nil || !strings.EqualFold(live.Path, path) {
		t.Fatal("expected isolated Codex", err)
	}
	if err := live.Connect(); err != nil {
		t.Fatal(err)
	}
	for _, a := range agent.OnGateway() {
		if a.ID != "codex" || !strings.EqualFold(a.Path, path) {
			t.Fatal("unexpected Agent in test profile")
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	server := gateway.New()
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe(ctx) }()
	// Magpie publishes the bound socket before it finishes initializing
	// the HTTP handler. Wait for this process to answer on that socket.
	for server.Addr() == "" || gateway.ServedBy().Pid != os.Getpid() {
		select {
		case err := <-done:
			t.Fatalf("listener: %v", err)
		case <-ctx.Done():
			t.Fatalf("gateway did not become ready, configured %q, listening %q: %v", gateway.Addr(), server.Addr(), ctx.Err())
		case <-time.After(20 * time.Millisecond):
		}
	}
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil && !errors.Is(err, context.Canceled) {
				t.Error(err)
			}
		case <-time.After(10 * time.Second):
			t.Error("gateway did not stop")
		}
	}()
	check := func(port int) {
		t.Helper()
		want := "127.0.0.1:" + strconv.Itoa(port)
		if gateway.Addr() != want || server.Addr() != want || !gateway.Running() {
			t.Fatalf("listener unreachable at %s", want)
		}
		data, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(data), want) || !strings.Contains(string(data), "# keep comment") {
			t.Fatal("Codex config did not follow the listener", err)
		}
	}
	check(first)
	run := &core.LocalGateway{Server: server, Stop: cancel}
	busy, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	if _, err := movePort(ctx, run, gateway.Addr(), busy.Addr().(*net.TCPAddr).Port); err == nil {
		t.Fatal("occupied port accepted")
	}
	check(first)
	next, err := freePort(0, false)
	if err != nil {
		t.Fatal(err)
	}
	manager := Manager{Runtime: &core.Runtime{Running: run}}
	sheet := manager.gatewayPortSheet(run, false, gateway.Addr(), next)
	widgets.LoadDesign()
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).FillWidth().Children(func() { sheet.Body(c) })
	}, 455, 344)
	if err := tt.Click("使用空闲端口 " + strconv.Itoa(next)); err != nil {
		t.Fatal(err)
	}
	port, err := sheet.Apply(ctx)
	if err != nil || port != strconv.Itoa(next) {
		t.Fatal("move", port, err)
	}
	check(next)
	if _, err := sheet.Apply(ctx); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale port editor must not rewrite a live port")
	}
	old, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(first))
	if err != nil {
		t.Fatal("original port remained occupied", err)
	}
	old.Close()
}
