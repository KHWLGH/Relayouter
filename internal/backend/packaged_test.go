//go:build windows && smoke

package backend_test

import (
	"bytes"
	"context"
	"encoding/json"
	"hash/fnv"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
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

func TestPackagedDesktop(t *testing.T) {
	exe, err := filepath.Abs("../../dist/Relayouter.exe")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for _, name := range []string{"USERPROFILE", "HOME", "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR", "TEMP", "TMP", "CODEX_HOME", "CLAUDE_CONFIG_DIR"} {
		t.Setenv(name, root)
	}
	t.Setenv("PATH", filepath.Join(os.Getenv("SystemRoot"), "System32"))
	t.Setenv("MAGPIE_NO_KEYCHAIN", "1")
	codex := filepath.Join(root, "config.toml")
	if err := os.WriteFile(codex, []byte("model = \"before\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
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
	initial := settings.Defaults()
	initial.AgentOrder = []string{"codex"}
	initial.OnTop, initial.Theme, initial.Contrast = true, "dark", settings.ContrastMore
	if err := settings.Save(initial); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 85*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe)
	cmd.Dir = root
	var log bytes.Buffer
	cmd.Stderr = &log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			cmd.Process.Kill()
			cmd.Wait()
		}
		if t.Failed() {
			t.Log(log.String())
		}
	}()
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: time.Second}
	alive := func() bool {
		res, err := client.Get("http://" + addr + "/")
		if err != nil {
			return false
		}
		defer res.Body.Close()
		var status struct {
			Name, Version string
			PID           int
			Window        bool
		}
		return json.NewDecoder(res.Body).Decode(&status) == nil && status.Name == "magpie" &&
			status.PID == cmd.Process.Pid && status.Window && status.Version != "" && status.Version != "dev"
	}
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
		return app != 0 && win != 0 && windows.IsWindowVisible(win)
	})
	user32 := windows.NewLazySystemDLL("user32.dll")
	style := user32.NewProc("GetWindowLongW")
	pinned := func() bool {
		exStyle, _, _ := style.Call(uintptr(win), ^uintptr(19)) // GWL_EXSTYLE
		return exStyle&0x00000008 != 0                          // WS_EX_TOPMOST
	}
	waitUntil(t, "saved pin was not applied on startup", pinned)
	post := user32.NewProc("PostMessageW")
	hide := func() {
		post.Call(uintptr(win), 0x10, 0, 0) // WM_CLOSE
		waitUntil(t, "close did not hide the window", func() bool { return !windows.IsWindowVisible(win) })
		if !alive() {
			t.Fatal("hiding the window stopped the gateway")
		}
	}
	hide()
	checkForwarding(t, root, addr)
	// The MyGo Windows backend assigns the high bit plus FNV-1a of the
	// stable icon ID. Exercise the same callback as a notification-area click.
	hash := fnv.New32a()
	hash.Write([]byte("Relayouter"))
	id := hash.Sum32() | 1<<31
	post.Call(uintptr(app), 0x8003, uintptr(id), 0x202)
	waitUntil(t, "tray click did not open the quick panel", func() bool {
		windows.EnumWindows(enum, nil)
		return panel != 0 && windows.IsWindowVisible(panel)
	})
	checkTraySwitch(t, panel, codex)
	if windows.IsWindowVisible(win) {
		t.Fatal("quick panel also restored the main window")
	}
	post.Call(uintptr(app), 0x8003, uintptr(id), 0x202)
	waitUntil(t, "quick panel did not close", func() bool { return !windows.IsWindowVisible(panel) })
	selection, err := settings.LoadChecked()
	if err != nil {
		t.Fatal(err)
	}
	selection.Tray = "window"
	selection.OnTop, selection.Theme = false, "light"
	if err := settings.Save(selection); err != nil {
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
	// Select the final item of this process's tray menu, without injecting
	// input into the user's active application.
	post.Call(uintptr(app), 0x8003, uintptr(id), 0x205)
	waitUntil(t, "menu missing", func() bool {
		windows.EnumWindows(enum, nil)
		return popup != 0 && windows.IsWindowVisible(popup)
	})
	send := user32.NewProc("SendMessageW")
	menu, _, _ := send.Call(uintptr(popup), 0x1e1, 0, 0) // MN_GETHMENU
	count, _, _ := user32.NewProc("GetMenuItemCount").Call(menu)
	if count < 1 || count > 32 {
		t.Fatal("invalid tray menu")
	}
	send.Call(uintptr(popup), 0x1E5, count-1, 0) // MN_SELECTITEM
	post.Call(uintptr(popup), 0x100, 0x0D, 0x1C0001)
	post.Call(uintptr(popup), 0x102, 0x0D, 0x1C0001)
	waitUntil(t, "menu ignored enter", func() bool {
		return !windows.IsWindowVisible(win)
	})
	if err := cmd.Wait(); err != nil || alive() {
		t.Fatalf("tray exit did not release the listener: %v", err)
	}
}

// Exercise the packaged native panel, targeting only its own MyGo surface.
// The first row is the isolated Codex above, the model comes from checkForwarding.
func checkTraySwitch(t *testing.T, panel windows.HWND, path string) {
	t.Helper()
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
	// FitContent grows when Agent rows replace the loading message.
	waitUntil(t, "no Agent rows in tray", func() bool {
		_, h := size()
		return h >= 365 && h < 480
	})
	width, before := size()
	point := uintptr((101*width/358)<<16 | (95 * width / 358))
	send := user.NewProc("PostMessageW")
	send.Call(surface, 0x200, 0, point)
	send.Call(surface, 0x201, 1, point)
	send.Call(surface, 0x202, 0, point)
	waitUntil(t, "model picker missing", func() bool {
		_, h := size()
		return h != before && h > 150
	})
	// Submit in the same burst as the search text, before the next frame.
	for _, r := range "localtest/demo" {
		send.Call(surface, 0x102, uintptr(r), 1)
	}
	send.Call(surface, 0x100, 0x0D, 0x1C0001)
	send.Call(surface, 0x101, 0x0D, 0xC01C0001)
	waitUntil(t, "tray selection did not reach isolated Codex", func() bool {
		data, err := os.ReadFile(path)
		return err == nil && bytes.Contains(data, []byte(`model = "localtest/demo"`))
	})
}

// Start empty, add a provider while the app is hidden, then make a real
// request to the local listener. The only upstream is in this test.
func checkForwarding(t *testing.T, root, addr string) {
	t.Helper()
	if appdir.Config() != filepath.Join(root, "magpie") {
		t.Fatal("expected a fresh configuration")
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer sample-key" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"test","model":"demo","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"relay-ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":2,"total_tokens":3}}`)
	}))
	defer upstream.Close()
	if err := provider.Save(provider.Provider{ID: "localtest", Name: "Local", Chat: upstream.URL + "/v1", Key: "sample-key", Models: []string{"other", "demo"}}); err != nil {
		t.Fatal(err)
	}
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 4 * time.Second}
	body := `{"model":"localtest/demo","messages":[{"role":"user","content":"ping"}]}`
	res, err := client.Post("http://"+addr+"/v1/chat/completions", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	reply, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != 200 || !bytes.Contains(reply, []byte("relay-ok")) {
		t.Fatalf("gateway returned %d %s: %v", res.StatusCode, reply, err)
	}
}
