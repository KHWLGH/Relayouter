//go:build windows && smoke

package backend_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Deliver events directly to the hidden MyGo window.
// Only this temporary executable links the automation plugin.
func TestBackgroundUI(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "Relayouter.exe")
	build := exec.CommandContext(t.Context(), "go", "build", "-trimpath", "-tags", "nogui,e2e", "-ldflags", "-s -w -H=windowsgui", "-o", exe, "../..")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build automation client: %v\n%s", err, out)
	}
	previews := os.Getenv("RELAYOUTER_PREVIEWS")
	if previews != "" {
		var err error
		previews, err = filepath.Abs(previews)
		if err != nil {
			t.Fatal(err)
		}
	}
	root := desktopProfile(t)
	s := settings.Defaults()
	// Automation must stay invisible even with the normal window preference.
	s.OpenInTray = false
	s.AgentOrder = []string{"codex"}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct{ Model string }
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer sample-key" ||
			json.NewDecoder(r.Body).Decode(&input) != nil || (input.Model != "demo" && input.Model != "other") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":"test","object":"chat.completion","model":%q,"choices":[{"index":0,"message":{"role":"assistant","content":"served %s"},"finish_reason":"stop"}]}`, input.Model, input.Model)
	}))
	defer upstream.Close()
	if err := provider.Save(provider.Provider{
		ID: "localtest", Name: "Local", Chat: upstream.URL + "/v1", Key: "sample-key",
		Models: []string{"demo", "other"}, NoBalanceProbe: true,
	}); err != nil {
		t.Fatal(err)
	}
	port, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := port.Addr().String()
	port.Close()
	t.Setenv("MAGPIE_ADDR", addr)
	const socket = "ui.sock"
	t.Setenv("MYGO_AUTOMATION", socket)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cmd := launchDesktop(t, ctx, exe, true)
	var conn net.Conn
	waitUntil(t, "MyGo automation socket did not open", func() bool {
		conn, err = net.DialTimeout("unix", socket, time.Second)
		return err == nil
	})
	defer conn.Close()
	ui := automation{t: t, conn: conn, send: json.NewEncoder(conn), recv: json.NewDecoder(conn)}
	defer func() {
		if t.Failed() && previews != "" && cmd.ProcessState == nil && ui.window != 0 {
			ui.snapshot(previews, "background-failure.png")
		}
	}()
	main := ui.hiddenWindows(1)[0].ID
	ui.window = main
	waitUntil(t, "missing isolated gateway", func() bool { return gatewayAlive(addr, cmd.Process.Pid) })
	ui.search("localtest/demo", "demo")
	ui.press(ui.find("设为主模型 localtest/demo"))
	// A single available Agent saves immediately. Otherwise the same
	// action opens a destination picker inside the current window.
	chosen := false
	config := filepath.Join(root, "config.toml")
	waitUntil(t, "hidden model assignment did not reach isolated Codex", func() bool {
		if !chosen {
			if id := ui.element("选择设为主模型 localtest/demo codex"); id != "" {
				ui.press(id)
				chosen = true
			}
		}
		model, _ := edit.GetTOMLTop(config, "model")
		return model == "localtest/demo"
	})
	// Saving the file precedes the refresh of the Agent and provider lists.
	// The other model becomes selectable again once both reads finish.
	ui.press(ui.find("清除模型搜索"))
	ui.find("设为主模型 localtest/other")
	ui.search("codex", "Codex")
	ui.find("断开接入")
	ui.hiddenWindows(1)
	ui.snapshot(previews, "background-codex.png")
	checkCodexRoute(t, config, addr, "codex-auto-review", "demo")

	// The palette and the tray's native menu open the same MyGo flyout.
	// Address its own surface explicitly while both windows are hidden.
	ui.search("切换模型", "切换模型")
	ui.window = ui.hiddenWindows(2)[1].ID
	ui.find("搜索 Agent 或当前模型")
	ui.input("text", "codex")
	ui.find("切换模型 codex")
	ui.input("key", "Enter")
	ui.find("使用 localtest/demo")
	ui.input("text", "localtest/other")
	ui.find("使用 localtest/other")
	ui.snapshot(previews, "background-tray.png")
	ui.input("key", "Enter")
	ui.find("返回快速面板")
	waitUntil(t, "tray did not update isolated Codex", func() bool {
		model, _ := edit.GetTOMLTop(config, "model")
		return model == "localtest/other"
	})
	ui.hiddenWindows(2)
	if !gatewayAlive(addr, cmd.Process.Pid) {
		t.Fatal("switching from the hidden tray lost the gateway")
	}
	checkCodexRoute(t, config, addr, "codex-auto-review", "other")
	checkCodexRoute(t, config, addr, "localtest/demo", "demo")
	t.Log("hidden and unfocused: Codex switched to localtest/demo in Providers and localtest/other in the tray")
	ui.window = main
	// Settle the main window after closing the palette.
	ui.find("断开接入")
	ui.input("key", "Ctrl+Q")
	// Flush the pending shortcut. The process can close the socket in
	// the middle of that frame, so verify the exit code and port below.
	_ = ui.request("capture", nil, nil)
	if err := cmd.Wait(); err != nil {
		t.Fatal("hidden client exit", err)
	}
	if gateway, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		gateway.Close()
		t.Fatal("listener still open after quitting")
	}
}

// Codex's auto-review uses a name outside the provider's catalog. Exercise
// the endpoint written by the UI and check what reached the upstream.
func checkCodexRoute(t *testing.T, config, addr, asked, want string) {
	t.Helper()
	table, err := edit.GetTOMLTable(config, "model_providers.magpie")
	if err != nil || table["base_url"] != "http://"+addr+"/v1" {
		t.Fatalf("Codex does not point at the isolated gateway: %v", err)
	}
	body := fmt.Sprintf(`{"model":%q,"input":"check","stream":false}`, asked)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, table["base_url"]+"/responses", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+gateway.TokenFor("codex"))
	req.Header.Set("User-Agent", "codex_cli_rs/0.160.0")
	if asked == "codex-auto-review" {
		req.Header.Set("x-openai-subagent", "guardian")
	}
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 10 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	reply, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != http.StatusOK || !bytes.Contains(reply, []byte("served "+want)) {
		t.Fatalf("Codex %s expected %s: HTTP %d, %v, %.300s", asked, want, res.StatusCode, err, reply)
	}
	t.Logf("Codex %s reached %s", asked, want)
}

type automation struct {
	t      *testing.T
	conn   net.Conn
	send   *json.Encoder
	recv   *json.Decoder
	window int
}

func (ui *automation) call(method string, params map[string]any, result any) {
	ui.t.Helper()
	if err := ui.request(method, params, result); err != nil {
		ui.t.Fatal(method, err)
	}
}

func (ui *automation) request(method string, params map[string]any, result any) error {
	if err := ui.conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return err
	}
	if method != "windows" {
		if params == nil {
			params = map[string]any{}
		}
		params["window"] = ui.window
	}
	if err := ui.send.Encode(map[string]any{"id": 1, "method": method, "params": params}); err != nil {
		return err
	}
	reply := struct {
		Result any
		Error  *struct{ Code, Message string }
	}{Result: result}
	if err := ui.recv.Decode(&reply); err != nil {
		return err
	}
	if reply.Error != nil {
		return fmt.Errorf("%s: %s", reply.Error.Code, reply.Error.Message)
	}
	return nil
}

type windowInfo struct {
	ID               int
	Title, Kind      string
	Visible, Focused bool
}

func (ui *automation) hiddenWindows(count int) []windowInfo {
	t := ui.t
	t.Helper()
	var state struct{ Windows []windowInfo }
	waitUntil(t, "expected hidden MyGo windows", func() bool {
		ui.call("windows", nil, &state)
		for _, w := range state.Windows {
			if w.Kind != "content" || w.Visible || w.Focused {
				t.Fatalf("unexpected window: %+v", w)
			}
		}
		return len(state.Windows) >= count
	})
	if len(state.Windows) != count || state.Windows[0].Title != "Relayouter" {
		t.Fatalf("unexpected windows: %+v", state.Windows)
	}
	return state.Windows
}

// Windows can defer paint while hidden. Capture builds that frame
// before querying its accessibility tree, including after input.
func (ui *automation) element(label string) string {
	ui.t.Helper()
	ui.call("capture", nil, nil)
	var tree struct {
		Nodes []struct {
			ID, Label, Role string
			States          []string
		}
	}
	ui.call("tree", nil, &tree)
	for _, node := range tree.Nodes {
		if node.Label == label && (node.Role == "button" || node.Role == "textField") && !slices.Contains(node.States, "disabled") {
			return node.ID
		}
	}
	return ""
}

func (ui *automation) find(label string) string {
	ui.t.Helper()
	var id string
	waitUntil(ui.t, "missing enabled element: "+label, func() bool {
		id = ui.element(label)
		return id != ""
	})
	return id
}

func (ui *automation) press(id string) {
	ui.t.Helper()
	ui.call("act", map[string]any{"id": id, "action": "press"}, nil)
	ui.call("capture", nil, nil)
}

func (ui *automation) input(kind, value string) {
	ui.t.Helper()
	ui.call("input", map[string]any{"events": []map[string]string{{"type": kind, kind: value}}}, nil)
}

func (ui *automation) search(query, title string) {
	ui.t.Helper()
	ui.find("快速查找")
	ui.input("key", "Ctrl+K")
	ui.find("快速查找输入")
	ui.input("text", query)
	ui.press(ui.find("打开 " + title))
}

func (ui *automation) snapshot(previews, name string) {
	t := ui.t
	t.Helper()
	var frame struct {
		PNG           []byte
		Width, Height int
	}
	ui.call("capture", nil, &frame)
	img, err := png.Decode(bytes.NewReader(frame.PNG))
	if err != nil || img.Bounds().Dx() != frame.Width || img.Bounds().Dy() != frame.Height || frame.Width < 320 || frame.Height < 150 {
		t.Fatalf("invalid hidden frame %dx%d: %v", frame.Width, frame.Height, err)
	}
	if previews != "" {
		if err := os.MkdirAll(previews, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(previews, name), frame.PNG, 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("captured %s %dx%d", name, frame.Width, frame.Height)
}
