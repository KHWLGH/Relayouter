package resources

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/tooldefaults"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestMCPToolWorkflow(t *testing.T) {
	var requests atomic.Int32
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		var req struct {
			ID     int
			Method string
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "initialize":
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"2025-03-26","capabilities":{"tools":{}}}}`, req.ID)
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"tools":[{"name":"find_notes","description":"按内容查找笔记","inputSchema":{"type":"object","properties":{"limit":{"type":"integer"}}}},{"name":"save_notes","description":"保存笔记"}]}}`, req.ID)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer service.Close()
	s := &library.Server{Name: "Notebook", Transport: "http", URL: service.URL, Note: "项目笔记", Headers: map[string]string{"Authorization": "fixture-private"}, DisabledTools: []string{"old_tool"},
		ToolDefaults: tooldefaults.Tools{"old_tool": {"secret": json.RawMessage(`"fixture-private"`)}}}
	d, h := editorFixture(t, &library.Library{MCP: []*library.Server{s}})
	lib := readCatalog(t)
	row := onlyRow(t, lib, "MCP 服务")
	terms := lib.SearchTerms(row)
	if strings.Contains(terms, "fixture-private") || !strings.Contains(terms, "old_tool") || !strings.Contains(terms, "OAuth") {
		t.Fatal("incorrect service search terms")
	}
	d.serverOverview(lib, row)
	open := func(label string) {
		t.Helper()
		view := editorView(h.sheet)
		if strings.Contains(strings.Join(view.Texts(), ""), "fixture-private") {
			t.Fatal("private data in tool view")
		}
		if err := view.Click(label); err != nil {
			t.Fatal(label, err)
		}
	}
	drawMCPPreview(t, h.sheet, "mcp-overview", 810)
	open("工具与参数")
	open("检查并读取工具")
	if requests.Load() != 0 {
		t.Fatal("connected before confirmation")
	}
	h.submit("开始检查")
	drawMCPPreview(t, h.sheet, "mcp-tools", 490)
	open("启用 save_notes")
	open("参数 find_notes")
	open("limit")
	view := editorView(h.sheet)
	enterEditorText(t, view, "整数默认值", "true")
	h.sheet.SubmitLocal()
	if h.sheet.Issue == "" {
		t.Fatal("wrong type accepted")
	}
	enterEditorText(t, view, "整数默认值", "12")
	h.sheet.SubmitLocal()
	if h.sheet.Title != "find_notes" {
		t.Fatal(h.sheet.Issue)
	}
	h.back(t)
	h.submit("")
	current, err := storedServer(s.Name)
	if err != nil || !slices.Equal(current.DisabledTools, []string{"old_tool", "save_notes"}) ||
		string(current.ToolDefaults["find_notes"]["limit"]) != "12" || string(current.ToolDefaults["old_tool"]["secret"]) != `"fixture-private"` ||
		current.Headers["Authorization"] != "fixture-private" {
		t.Fatal("mixed edit did not preserve unseen tool and private settings", err)
	}
	changed := newToolPanel(current, nil)
	if _, err = changed.save(t.Context(), lib); !errors.Is(err, core.ErrChanged) {
		t.Fatal("saved from stale view", err)
	}
	for _, e := range changed.entries {
		e.enabled = true
		for key := range current.ToolDefaults[e.Name] {
			if err := changed.setDefault(e, key, ""); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err = changed.save(t.Context(), readCatalog(t)); err != nil {
		t.Fatal(err)
	}
	current, err = storedServer(s.Name)
	if err != nil || len(current.DisabledTools)+len(current.ToolDefaults) != 0 {
		t.Fatal("last settings not cleared", err)
	}
}

func TestMCPBatchSelection(t *testing.T) {
	d, h := editorFixture(t, &library.Library{MCP: []*library.Server{
		{Name: "a", Transport: "stdio", Command: "fixture", Agents: []string{"offline"}},
		{Name: "b", Transport: "stdio", Command: "fixture"},
	}})
	for _, enable := range []bool{false, true} {
		lib := readCatalog(t)
		action := batchDisable
		if enable {
			action = batchEnable
		}
		if _, err := lib.planBatch(t.Context(), "MCP 服务", "", nil, action, nil); err == nil {
			t.Fatal("accepted empty selection")
		}
		d.previewBatch(lib, "MCP 服务", lib.Categories["MCP 服务"][:1], action, nil)
		h.submit("确认" + action)
		a, err := storedServer("a")
		if err != nil || a.Hidden == enable || enable && !slices.Contains(a.Agents, "offline") || !enable && !slices.Contains(a.Paused, "offline") {
			t.Fatal("lost assignment", err)
		}
		b, err := storedServer("b")
		if err != nil || b.Hidden {
			t.Fatal("unselected service changed", err)
		}
	}
}

func TestMCPHubControls(t *testing.T) {
	d, h := editorFixture(t, &library.Library{MCP: []*library.Server{
		{Name: "notes", Transport: "stdio", Command: "fixture", Env: map[string]string{"SECRET": "private-fixture"}},
		{Name: "events", Transport: "sse", URL: "http://localhost/test"},
	}})
	lib := readCatalog(t)
	d.hubSettings(lib)
	drawMCPPreview(t, h.sheet, "mcp-management", 676)
	clickAccount(t, h, "Hub 工具与说明")
	editor := editorView(h.sheet)
	for _, label := range []string{"始终列出全部工具", "允许代码模式"} {
		if err := editor.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	enterEditorText(t, editor, "本机标识", "test  hub")
	orig := h.sheet
	h.submit("")
	got := settings.Ref()
	if !got.RouterNoCode || !got.RouterAllTools || got.RouterNote != "test hub" {
		t.Fatal("missing router settings")
	}
	if _, err := orig.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale router save", err)
	}
	d.OpenServerConfig(lib)
	clickAccount(t, h, "选择服务 notes")
	h.sheet.SubmitLocal()
	if h.sheet.Submit != "复制完整配置" {
		t.Fatal("missing preview")
	}
	clickAccount(t, h, "显示完整配置")
	if !strings.Contains(strings.Join(editorView(h.sheet).Texts(), ""), "private-fixture") {
		t.Fatal("configuration missing env")
	}
	h.sheet.Dismiss()
	d.serverConfigPreview(lib, "codex", []string{"events"})
	if h.sheet.Apply != nil || !strings.Contains(strings.Join(editorView(h.sheet).Texts(), ""), "events") {
		t.Fatal("SSE skip missing")
	}
	d.OpenHubClients()
	if strings.Contains(strings.Join(editorView(h.sheet).Texts(), ""), "mcp/install") {
		t.Fatal("generated link visible")
	}
}

func TestMCPOptionsRoutingIcon(t *testing.T) {
	s := &library.Server{Name: "Sample", Transport: "stdio", Command: "fixture"}
	d, h := editorFixture(t, &library.Library{MCP: []*library.Server{s}})
	editor := newServerEditor(s)
	editor.options = serverOptions{startup: "45", call: "15", idle: "-1", local: true, passClient: true}
	if _, err := editor.server(); err == nil {
		t.Fatal("negative idle accepted")
	}
	editor.options.idle = "60"
	v, err := editor.server()
	if err != nil || v.StartupTimeout != 45 || v.IdleTimeout != 60 || !v.Local || !v.PassClient {
		t.Fatal("lost server options", err)
	}
	lib := readCatalog(t)
	d.hubSettings(lib)
	if err := editorView(h.sheet).Click("启用 MCP Hub"); err != nil {
		t.Fatal(err)
	}
	h.submit("应用")
	lib = readCatalog(t)
	if !lib.hub {
		t.Fatal("hub not enabled")
	}
	d.serverOverview(lib, onlyRow(t, lib, "MCP 服务"))
	if err := editorView(h.sheet).Click("始终直连此服务"); err != nil {
		t.Fatal(err)
	}
	h.submit("应用")
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 24, 24))); err != nil {
		t.Fatal(err)
	}
	if err := libraryResult(library.SetServerIcon(s.Name, b.Bytes())); err != nil {
		t.Fatal(err)
	}
	lib = readCatalog(t)
	item := onlyRow(t, lib, "MCP 服务")
	if item.mark == nil || !strings.Contains(d.rowNote("MCP 服务", item, nil), "直连") {
		t.Fatal("missing icon or incorrect routing")
	}
	d.serverOverview(lib, item)
	if err := editorView(h.sheet).Click("恢复默认图标"); err != nil {
		t.Fatal(err)
	}
	h.submit("应用")
	if item = onlyRow(t, readCatalog(t), "MCP 服务"); item.mark != nil {
		t.Fatal("icon persisted after removal")
	}
}

func drawMCPPreview(t *testing.T, sheet *core.Sheet, name string, height int) {
	t.Helper()
	folder := os.Getenv("RELAYOUTER_PREVIEWS")
	if folder == "" {
		return
	}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Background(widgets.Paper).PaddingX(26).Children(func() {
			widgets.Row(c, 66).Children(func() { widgets.Label(c, sheet.Title, 24, widgets.Ink).FontWeight(700) })
			widgets.Rule(c)
			ui.Box(c).Height(20)
			sheet.Body(c)
		})
	}, 510, height)
	view.Frame()
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(folder, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = png.Encode(f, view.Image()); err != nil {
		t.Fatal(err)
	}
}
