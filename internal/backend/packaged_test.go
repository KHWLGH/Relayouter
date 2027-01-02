//go:build windows && smoke

package backend_test

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/yetone/magpie/internal/agentenv"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/clientprefs"
	"github.com/yetone/magpie/relayouter/internal/datadir"
	"golang.org/x/sys/windows"
)

func waitUntil(t *testing.T, label string, check func() bool) {
	t.Helper()
	waitFor(t, 15*time.Second, label, check)
}

func waitFor(t *testing.T, timeout time.Duration, label string, check func() bool) {
	t.Helper()
	until := time.Now().Add(timeout)
	for time.Now().Before(until) {
		if check() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal(label)
}

var nativeTray = flag.Bool("native-tray", false, "show the main window and exercise the Windows tray menu")

func desktopProfile(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Chdir(root)
	// Keep MyGo's per-instance Unix socket short even under a long TEMP.
	// Both processes resolve this directory inside the disposable profile.
	t.Setenv("XDG_RUNTIME_DIR", ".")
	for _, name := range agentenv.Vars {
		t.Setenv(name, "")
	}
	for _, name := range []string{"USERPROFILE", "HOME", "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "TEMP", "TMP", "CODEX_HOME", "CLAUDE_CONFIG_DIR"} {
		t.Setenv(name, root)
	}
	t.Setenv("PATH", filepath.Join(os.Getenv("SystemRoot"), "System32"))
	t.Setenv("MAGPIE_NO_KEYCHAIN", "1")
	t.Setenv("RELAYOUTER_NO_CODEX_RESTART", "1")
	t.Setenv("MYGO_AUTOMATION", "")
	if appdir.Config() != filepath.Join(root, "magpie") || settings.Dir() != appdir.Config() {
		t.Fatal("expected a disposable desktop profile")
	}
	// Both the tray and background automation fixtures open an existing
	// Magpie profile, with the initial choice already made.
	s, err := datadir.Read()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Select(datadir.Shared); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "config.toml"), []byte("model = \"before\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return root
}

func launchDesktop(t *testing.T, ctx context.Context, exe string, hidden bool) *exec.Cmd {
	t.Helper()
	cmd := exec.CommandContext(ctx, exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: hidden}
	var log bytes.Buffer
	cmd.Stderr = &log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			cmd.Process.Kill()
			cmd.Wait()
		}
		if t.Failed() {
			t.Log(log.String())
		}
	})
	return cmd
}

func gatewayAlive(addr string, pid int, clientVersion string) bool {
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: time.Second}
	res, err := client.Get("http://" + addr + "/")
	if err != nil {
		return false
	}
	defer res.Body.Close()
	var status struct {
		Name, Version, Serves string
		Client, ClientVersion string
		PID                   int
		Window                bool
	}
	return json.NewDecoder(res.Body).Decode(&status) == nil && status.Name == "magpie" &&
		(clientVersion == "" || status.Client == "Relayouter" && status.ClientVersion == clientVersion && status.Serves == "relayouter") &&
		status.PID == pid && status.Window && status.Version != "" && status.Version != "dev"
}

func TestPackagedDesktop(t *testing.T) {
	exe, err := filepath.Abs("../../dist/Relayouter.exe")
	if err != nil {
		t.Fatal(err)
	}
	root := desktopProfile(t)
	// Upgrade in place. Neither startup nor shutdown owns old user pages.
	page := filepath.Join(settings.Dir(), "artifacts", "example", "v1", "index.html")
	const contents = "<h1>existing user page</h1>"
	if err := os.MkdirAll(filepath.Dir(page), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(page, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if data, err := os.ReadFile(page); err != nil || string(data) != contents {
			t.Errorf("packaged app changed an existing page: %v", err)
		}
	})
	// Route all legacy telemetry destinations to loopback. The complete
	// startup, forwarding and shutdown cycle must leave this server unused.
	var reports atomic.Int32
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reports.Add(1)
		w.Write([]byte("{}"))
	}))
	defer func() {
		sink.Close()
		if reports.Load() != 0 {
			t.Errorf("unexpected telemetry or promotion traffic: %d requests", reports.Load())
		}
		for _, file := range []string{"install-id", "stats-sent", "partner-counts.json"} {
			if _, err := os.Stat(filepath.Join(root, "magpie", file)); !os.IsNotExist(err) {
				t.Errorf("unexpected statistics file: %s", file)
			}
		}
	}()
	t.Setenv("MAGPIE_STATS_HOST", sink.URL)
	t.Setenv("MAGPIE_PARTNERS", sink.URL)
	t.Setenv("MAGPIE_OTEL_ENABLED", "true")
	t.Setenv("MAGPIE_OTEL_ENDPOINT", sink.URL)
	t.Setenv("MAGPIE_OTEL_BODIES", "true")
	versionLine, err := exec.CommandContext(t.Context(), exe, "--version").CombinedOutput()
	if err != nil || !bytes.HasPrefix(versionLine, []byte("Relayouter ")) || !bytes.Contains(versionLine, []byte("(Magpie v")) {
		t.Fatalf("version helper: %s %v", versionLine, err)
	}
	clientVersion := strings.Fields(string(versionLine))[1]
	codex := filepath.Join(root, "config.toml")
	// Occupy the address until the desktop has checked the owner both
	// before and after its failed bind. The same process must recover.
	var probes atomic.Int32
	occupied := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" && r.Method == http.MethodGet {
			probes.Add(1)
		}
		http.NotFound(w, r)
	}))
	defer occupied.Close()
	addr := occupied.Listener.Addr().String()
	t.Setenv("MAGPIE_ADDR", addr)
	// Seed the Claude Code tier before any desktop reader can cache a
	// missing settings.json while the forwarding checks are in flight.
	claude := fmt.Sprintf(`{"env":{"ANTHROPIC_BASE_URL":"http://%s","ANTHROPIC_DEFAULT_HAIKU_MODEL":"localtest/demo"}}`, addr)
	if err := os.WriteFile(filepath.Join(root, "settings.json"), []byte(claude), 0600); err != nil {
		t.Fatal(err)
	}
	initial := settings.Defaults()
	initial.AgentOrder = []string{"codex"}
	initial.OTel = settings.OTel{Enabled: true, Endpoint: sink.URL, Bodies: true}
	initial.OpenInTray, initial.OnTop = !*nativeTray, *nativeTray
	initial.Theme, initial.Contrast = "dark", settings.ContrastMore
	// Keep signed release tests off the production feed. WM_CLOSE can
	// shut down the hidden process without opening a menu.
	dir := filepath.Join(root, "Relayouter")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	prefs := fmt.Sprintf(`{"QuitOnClose":%t,"Updates":{"Manual":true}}`, initial.OpenInTray)
	if err := os.WriteFile(filepath.Join(dir, "window.json"), []byte(prefs), 0600); err != nil {
		t.Fatal(err)
	}
	if err := settings.Save(initial); err != nil {
		t.Fatal(err)
	}
	// The real timer first wakes two minutes after startup. Exercise it
	// on demand without delaying the normal listener smoke test.
	checkBackup := initial.OpenInTray && os.Getenv("RELAYOUTER_CHECK_AUTO_BACKUP") == "1"
	timeout := 100 * time.Second
	if checkBackup {
		timeout += 150 * time.Second
		if err := backup.SaveAuto(backup.AutoConfig{Dir: filepath.Join(root, "scheduled")}); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	cmd := launchDesktop(t, ctx, exe, initial.OpenInTray)
	alive := func() bool { return gatewayAlive(addr, cmd.Process.Pid, clientVersion) }
	waitFor(t, 25*time.Second, "gateway did not identify the occupied address", func() bool { return probes.Load() >= 2 })
	occupied.Close()
	waitFor(t, 30*time.Second, "no embedded Magpie listener after releasing the port", alive)
	if data, err := os.ReadFile(filepath.Join(root, "magpie", "plugins.yml")); err != nil || !bytes.Contains(data, []byte("preset: all")) {
		t.Fatalf("built-in plugins missing: %v", err)
	}
	if out, err := exec.CommandContext(ctx, exe, "healthcheck").CombinedOutput(); err != nil {
		t.Fatalf("helper did not reach the gateway: %v %s", err, out)
	}

	var win, app, popup, panel windows.HWND
	enum := windows.NewCallback(func(hwnd windows.HWND, _ uintptr) uintptr {
		var pid uint32
		windows.GetWindowThreadProcessId(hwnd, &pid)
		if int(pid) == cmd.Process.Pid {
			var name [80]uint16
			windows.GetClassName(hwnd, &name[0], int32(len(name)))
			switch windows.UTF16ToString(name[:]) {
			case "MyGoWindow":
				win = hwnd
			case "MyGoFlyoutShadow":
				panel = hwnd
			case "#32768":
				popup = hwnd
			case "MyGoApp":
				app = hwnd
			}
		}
		return 1
	})
	waitUntil(t, "desktop window missing", func() bool {
		windows.EnumWindows(enum, nil)
		return app != 0 && win != 0 && (initial.OpenInTray || windows.IsWindowVisible(win))
	})
	user32 := windows.NewLazySystemDLL("user32.dll")
	post := user32.NewProc("PostMessageW")
	display, err := clientprefs.Load()
	if err != nil || display.OpenInTray != initial.OpenInTray || display.OnTop != initial.OnTop ||
		display.Theme != initial.Theme || display.Contrast != initial.Contrast || display.Tray != initial.Tray {
		t.Fatalf("desktop did not migrate the existing display preferences: %v", err)
	}
	if initial.OpenInTray {
		if windows.IsWindowVisible(win) {
			t.Fatal("background startup revealed the window")
		}
		checkForwarding(t, root, addr, cmd.Process.Pid)
		if checkBackup {
			t.Logf("waiting for scheduled backup in isolated tray process %d", cmd.Process.Pid)
			expected := filepath.Join(root, "scheduled")
			waitFor(t, 150*time.Second, "scheduled backup missing", func() bool {
				if entries, _ := os.ReadDir(expected); len(entries) == 0 {
					return false
				}
				status := backup.AutoStatus()
				return status.Dir == expected && len(status.Backups) == 1 && status.Backups[0].Reason == backup.ReasonAuto && status.Backups[0].Size > 0
			})
		}
		if windows.IsWindowVisible(win) || !alive() {
			t.Fatal("background forwarding changed the window or listener")
		}
		post.Call(uintptr(win), 0x10, 0, 0) // WM_CLOSE
		if err := cmd.Wait(); err != nil || alive() {
			t.Fatalf("hidden exit did not release the listener: %v", err)
		}
		return
	}
	style := user32.NewProc("GetWindowLongW")
	pinned := func() bool {
		exStyle, _, _ := style.Call(uintptr(win), ^uintptr(19)) // GWL_EXSTYLE
		return exStyle&0x00000008 != 0                          // WS_EX_TOPMOST
	}
	waitUntil(t, "saved pin was not applied on startup", pinned)
	hide := func() {
		post.Call(uintptr(win), 0x10, 0, 0) // WM_CLOSE
		waitUntil(t, "close did not hide the window", func() bool { return !windows.IsWindowVisible(win) })
		if !alive() {
			t.Fatal("hiding the window stopped the gateway")
		}
	}
	hide()
	checkForwarding(t, root, addr, cmd.Process.Pid)
	// The MyGo Windows backend assigns the high bit plus FNV-1a of the
	// stable icon ID. Exercise the same callback as a notification-area click.
	hash := fnv.New32a()
	hash.Write([]byte("Relayouter"))
	id := hash.Sum32() | 1<<31
	post.Call(uintptr(app), 0x8003, uintptr(id), 0x202)
	panelVisible := func() bool {
		windows.EnumWindows(enum, nil)
		return panel != 0 && windows.IsWindowVisible(panel)
	}
	waitUntil(t, "tray click did not open the quick panel", panelVisible)
	checkTraySwitch(t, panel, codex, "localtest/demo", false)
	if windows.IsWindowVisible(win) {
		t.Fatal("quick panel also restored the main window")
	}
	post.Call(uintptr(app), 0x8003, uintptr(id), 0x202)
	waitUntil(t, "quick panel did not close", func() bool { return !windows.IsWindowVisible(panel) })
	if err := clientprefs.Edit(func(p *clientprefs.Display) error {
		p.Tray, p.OnTop, p.Theme = "window", false, "light"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	post.Call(uintptr(app), 0x8003, uintptr(id), 0x202)
	waitUntil(t, "tray ignored the window setting", func() bool { return windows.IsWindowVisible(win) })
	waitUntil(t, "restoring did not apply updated pin preference", func() bool { return !pinned() })
	hide()
	if err := exec.CommandContext(ctx, exe).Run(); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "second launch did not restore the window", func() bool { return windows.IsWindowVisible(win) })
	if !alive() {
		t.Fatal("second launch replaced the gateway")
	}
	// Target only the popup owned by the isolated executable. MyGo uses
	// owner-drawn items on Windows 11, so select by position.
	choose := func(index int) {
		t.Helper()
		popup = 0
		post.Call(uintptr(app), 0x8003, uintptr(id), 0x205)
		waitUntil(t, "menu missing", func() bool {
			windows.EnumWindows(enum, nil)
			return popup != 0 && windows.IsWindowVisible(popup)
		})
		send := user32.NewProc("SendMessageW")
		menu, _, _ := send.Call(uintptr(popup), 0x1e1, 0, 0) // MN_GETHMENU
		count, _, _ := user32.NewProc("GetMenuItemCount").Call(menu)
		if count < 3 || count > 32 {
			t.Fatal("invalid tray menu")
		}
		if index < 0 {
			index = int(count) - 1
		}
		send.Call(uintptr(popup), 0x1E5, uintptr(index), 0) // MN_SELECTITEM
		post.Call(uintptr(popup), 0x100, 0x0D, 0x1C0001)
		post.Call(uintptr(popup), 0x102, 0x0D, 0x1C0001)
		waitUntil(t, "menu ignored enter", func() bool { return !windows.IsWindowVisible(popup) })
	}
	quit := func() {
		t.Helper()
		choose(-1)
		if err := cmd.Wait(); err != nil || alive() {
			t.Fatalf("tray exit did not release the listener: %v", err)
		}
	}
	quit()

	// Start directly in the tray, still with left click set to "window".
	// The right-click shortcut must open the directory independently.
	if err := clientprefs.Edit(func(p *clientprefs.Display) error {
		p.OpenInTray = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	shared, err := settings.LoadChecked()
	if err != nil || shared.OpenInTray != initial.OpenInTray || shared.Tray != initial.Tray ||
		shared.OnTop != initial.OnTop || shared.Theme != initial.Theme {
		t.Fatalf("desktop display changes leaked into Magpie: %v", err)
	}
	win, app, panel, popup = 0, 0, 0, 0
	cmd = launchDesktop(t, ctx, exe, false)
	waitUntil(t, "no gateway on hidden startup", alive)
	waitUntil(t, "hidden startup did not create the tray host", func() bool {
		windows.EnumWindows(enum, nil)
		return app != 0 && win != 0
	})
	if windows.IsWindowVisible(win) {
		t.Fatal("OpenInTray showed the main window")
	}
	choose(2) // 切换模型
	waitUntil(t, "model directory did not open", panelVisible)
	checkTraySwitch(t, panel, codex, "localtest/other", true)
	if windows.IsWindowVisible(win) || !alive() {
		t.Fatal("switching from tray changed the window or listener")
	}
	post.Call(uintptr(app), 0x8003, uintptr(id), 0x202)
	waitUntil(t, "could not restore after hidden startup", func() bool { return windows.IsWindowVisible(win) })
	if pinned() {
		t.Fatal("restart reapplied Magpie's pin over the local choice")
	}
	quit()
}

// Measure both in the calling process's screen coordinates. In particular,
// test the first visible position before sending any input to the flyout.
func checkTrayPosition(t *testing.T, panel windows.HWND) {
	t.Helper()
	user := windows.NewLazySystemDLL("user32.dll")
	var monitor struct {
		size         uint32
		screen, work [4]int32
		flags        uint32
	}
	monitor.size = uint32(unsafe.Sizeof(monitor))
	mon, _, _ := user.NewProc("MonitorFromWindow").Call(uintptr(panel), 2)
	if ok, _, err := user.NewProc("GetMonitorInfoW").Call(mon, uintptr(unsafe.Pointer(&monitor))); ok == 0 {
		t.Fatal(err)
	}
	var box [4]int32
	if ok, _, err := user.NewProc("GetWindowRect").Call(uintptr(panel), uintptr(unsafe.Pointer(&box))); ok == 0 {
		t.Fatal(err)
	}
	// A taskbar normally occupies the bottom strip. Check the other
	// orientations in TestTrayPanelBounds, including negative origins.
	work, screen := monitor.work, monitor.screen
	if work[3] < screen[3] || screen == work {
		gap := work[3] - box[3]
		t.Logf("tray panel %v in work area %v, gap %d", box, work, gap)
		if gap < 1 || gap > 28 || box[1] < work[1]-1 || box[0] < work[0]-1 || box[2] > work[2]+1 {
			t.Fatalf("panel %v detached from taskbar in %v", box, work)
		}
	}
}

// Exercise the packaged native panel, targeting only its own MyGo surface.
// The first row is the isolated Codex above, the model comes from checkForwarding.
func checkTraySwitch(t *testing.T, panel windows.HWND, path, model string, directory bool) {
	t.Helper()
	checkTrayPosition(t, panel)
	user := windows.NewLazySystemDLL("user32.dll")
	class, err := windows.UTF16PtrFromString("MyGoSurface")
	if err != nil {
		t.Fatal(err)
	}
	surface, _, _ := user.NewProc("FindWindowExW").Call(uintptr(panel), 0, uintptr(unsafe.Pointer(class)), 0)
	if surface == 0 {
		t.Fatal("tray surface missing")
	}
	getRect := user.NewProc("GetClientRect")
	// Windows converts the sender's client coordinates to the target DPI.
	// Use the sender's client rectangle even if the app is per-monitor aware.
	size := func() (width, height int) {
		var box [4]int32
		if ok, _, _ := getRect.Call(surface, uintptr(unsafe.Pointer(&box[0]))); ok == 0 || box[2] == 0 {
			return 0, 0
		}
		return int(box[2]), int(box[3] * 358 / box[2])
	}
	send := user.NewProc("PostMessageW")
	submit := func(query string) {
		for _, r := range query {
			send.Call(surface, 0x102, uintptr(r), 1)
		}
		send.Call(surface, 0x100, 0x0D, 0x1C0001)
		send.Call(surface, 0x101, 0x0D, 0xC01C0001)
	}
	// FitContent resizes when Agent rows replace the loading message.
	waitUntil(t, "no Agent rows in tray", func() bool {
		_, h := size()
		if directory {
			return h >= 165 && h < 340
		}
		return h >= 365 && h < 480
	})
	width, before := size()
	checkTrayPosition(t, panel)
	if directory {
		submit("codex")
	} else {
		point := uintptr((101*width/358)<<16 | (95 * width / 358))
		send.Call(surface, 0x200, 0, point)
		send.Call(surface, 0x201, 1, point)
		send.Call(surface, 0x202, 0, point)
	}
	waitUntil(t, "model picker missing", func() bool {
		_, h := size()
		return h != before && h > 150
	})
	checkTrayPosition(t, panel)
	// Submit in the same burst as the search text, before the next frame.
	submit(model)
	waitUntil(t, "tray selection did not reach isolated Codex", func() bool {
		data, err := os.ReadFile(path)
		return err == nil && bytes.Contains(data, []byte(fmt.Sprintf("model = %q", model)))
	})
}

// Start empty, add a provider while the app is hidden, then make a real
// request to the local listener. The only upstream is in this test.
func checkForwarding(t *testing.T, root, addr string, owner int) {
	t.Helper()
	if appdir.Config() != filepath.Join(root, "magpie") || gateway.Addr() != addr {
		t.Fatal("expected a fresh configuration and isolated listener")
	}
	var liveID, liveSeq atomic.Int64
	var budgetCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if r.URL.Path != "/v1/chat/completions" || (auth != "Bearer sample-key" && auth != "Bearer backup-key") {
			http.NotFound(w, r)
			return
		}
		var request struct{ Model string }
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch request.Model {
		case "budget-with-reads", "budget-without-reads":
			budgetCalls.Add(1)
		case "demo":
			// The upstream is still answering, so the same trace the
			// inspector follows must show a real in-flight request.
			state, ok := gateway.OwnerTrace(r.Context(), 0, 0)
			if !ok || state.By == nil || state.By.Pid != owner {
				t.Error("the packaged listener did not serve its own trace")
			}
			for _, route := range state.Routes {
				if !route.Done && strings.TrimPrefix(route.Model, "localtest/") == "demo" {
					liveID.Store(route.ID)
					liveSeq.Store(state.Seq)
				}
			}
		case "other":
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `{"error":{"message":"invalid input","type":"invalid_request_error"}}`)
			return
		case "failover":
			if auth == "Bearer sample-key" {
				w.Header().Set("Retry-After", "60")
				w.WriteHeader(http.StatusTooManyRequests)
				io.WriteString(w, `{"error":{"message":"Rate limit reached for requests","type":"requests","code":"rate_limit_exceeded"}}`)
				return
			}
		default:
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"id":"test","model":%q,"object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"relay-ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":7,"prompt_tokens_details":{"cached_tokens":3},"completion_tokens":2,"total_tokens":9}}`, request.Model)
	}))
	defer upstream.Close()
	// The test writes from a different process. Overlapping gateway requests
	// can share a cached catalog. Publish the model and its budget in one
	// write, then observe that revision without spending tokens on a retry.
	configure := func(model string, budgets ...provider.SpendCap) {
		t.Helper()
		if err := provider.Save(provider.Provider{
			ID: "localtest", Name: "Local", Chat: upstream.URL + "/v1", Key: "sample-key",
			Keys: []provider.KeyAccount{{Name: "Standby", Key: "backup-key"}}, Routing: provider.Ordered,
			Models: []string{"other", "demo", "failover", model}, NoBalanceProbe: true, Budgets: budgets,
		}); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, "gateway did not load localtest/"+model, func() bool {
			return slices.Contains(listedModels(t, addr, gateway.TokenFor("codex"), "codex_cli_rs/0.160.0"), "localtest/"+model)
		})
	}
	configure("budget")
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 10 * time.Second}
	call := func(model string, status int) {
		t.Helper()
		body := fmt.Sprintf(`{"model":"localtest/%s","messages":[{"role":"user","content":"ping"}]}`, model)
		res, err := client.Post("http://"+addr+"/v1/chat/completions", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		reply, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != status || status == 200 && !bytes.Contains(reply, []byte("relay-ok")) {
			t.Fatalf("gateway %s returned %d, want %d: %v", model, res.StatusCode, status, err)
		}
	}
	call("demo", 200)
	call("other", 400)
	call("failover", 200)
	if liveID.Load() == 0 || liveSeq.Load() == 0 {
		t.Fatal("active request missing from the native gateway's trace")
	}
	checkTraceAndLedger(t, liveID.Load(), liveSeq.Load())
	// Two paid calls consumed 12 ordinary tokens plus 6 cache reads.
	// Changing the cache policy must take effect in the running gateway.
	limit := provider.SpendCap{Period: provider.SpendDay, Tokens: 13, CacheReads: true}
	configure("budget-with-reads", limit)
	call("budget-with-reads", http.StatusTooManyRequests)
	if budgetCalls.Load() != 0 {
		t.Fatal("the gateway contacted the upstream after reaching a token budget")
	}
	limit.CacheReads = false
	configure("budget-without-reads", limit)
	call("budget-without-reads", 200)
	call("budget-without-reads", http.StatusTooManyRequests)
	if budgetCalls.Load() != 1 {
		t.Fatal("the edited budget should allow exactly one additional upstream request")
	}
	configure("budget")
	checkClaudeTier(t, addr, client)
}

// The production binary must use Claude Code's configured tier, including
// requests that name the original model by its full vendor ID.
func checkClaudeTier(t *testing.T, addr string, client http.Client) {
	t.Helper()
	body := `{"model":"claude-haiku-4-5","max_tokens":10,"messages":[{"role":"user","content":"ping"}]}`
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+addr+"/v1/messages", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "claude-cli/2.1.287")
	req.Header.Set("x-api-key", gateway.TokenFor("claude"))
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	reply, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != http.StatusOK || !bytes.Contains(reply, []byte("relay-ok")) {
		t.Fatalf("Claude Code tier returned HTTP %d: %v, %.300s", res.StatusCode, err, reply)
	}
	waitUntil(t, "missing Claude Code tier in gateway trace", func() bool {
		state, ok := gateway.OwnerTrace(t.Context(), 0, 0)
		for _, r := range state.Routes {
			if r.Done && r.Agent == "claude" && r.Model == "claude-haiku-4-5" && r.Moved != nil {
				return ok && r.Moved.Why == "claude-tier" && r.Moved.To == "localtest/demo" && r.Status == http.StatusOK
			}
		}
		return false
	})
}

// Compare the terminal trace delta and the persisted call log by route
// ID. A failed attempt is diagnostic, only the answering key owns tokens.
func checkTraceAndLedger(t *testing.T, first, after int64) {
	t.Helper()
	routes := map[string]gateway.Route{}
	waitUntil(t, "missing terminal route deltas", func() bool {
		state, ok := gateway.OwnerTrace(t.Context(), after, 0)
		if !ok || state.Seq <= after || state.Totals.Requests < 3 {
			return false
		}
		for _, route := range state.Routes {
			if route.Done {
				routes[strings.TrimPrefix(route.Model, "localtest/")] = route
			}
		}
		return len(routes) >= 3
	})
	if r := routes["demo"]; r.ID != first || r.Status != 200 || r.Tokens != 9 || len(r.Tries) != 1 {
		t.Fatalf("in-flight request did not complete on the original route: %d %d %d %d", r.ID, r.Status, r.Tokens, len(r.Tries))
	}
	if r := routes["other"]; r.Status != 400 || r.Canceled {
		t.Fatalf("client error classification: %d, canceled %t", r.Status, r.Canceled)
	}
	r := routes["failover"]
	if r.Status != 200 || len(r.Tries) != 2 || r.Tries[0].Status != 429 || r.Tries[0].Rest == nil || r.Tries[1].Status != 200 {
		t.Fatalf("rate limit did not hand the request to the backup: status %d, attempts %d", r.Status, len(r.Tries))
	}
	waitUntil(t, "gateway did not record the completed requests", func() bool {
		var ok, failed int
		for _, call := range usage.Load(time.Time{}) {
			if call.Provider != "localtest" {
				continue
			}
			if call.Status == 400 && call.RouteID == routes["other"].ID {
				failed++
			}
			if call.Status != 200 {
				continue
			}
			want := "sample-key"
			if call.Model == "failover" {
				want = "backup-key"
			}
			if call.RouteID != routes[call.Model].ID || call.ProviderKeyID != provider.KeyID(want) ||
				call.Input != 4 || call.CacheRead != 3 || call.Output != 2 {
				t.Fatalf("unexpected billed route %d for %s: input %d read %d output %d", call.RouteID, call.Model, call.Input, call.CacheRead, call.Output)
			}
			ok++
		}
		return ok == 2 && failed == 1
	})
}
