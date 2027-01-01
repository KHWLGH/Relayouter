package resources

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestMCPPasteParsing(t *testing.T) {
	for _, tc := range []struct{ text, name, transport string }{
		{`{"mcpServers":{"my tool":{"command":"npx","args":["-y","demo"]}}}`, "my-tool", "stdio"},
		{`{"servers":{"remote":{"serverUrl":"https://example.invalid/mcp"}}}`, "remote", "http"},
		{`{"mcp":{"demo":{"httpUrl":"https://example.invalid/sse/"}}}`, "demo", "sse"},
		{`{"context_servers":{"demo":{"uri":"https://example.invalid","type":"sse"}}}`, "demo", "sse"},
		{`"standalone":{"command":"fixture"},`, "standalone", "stdio"},
		{`{"command":"fixture","name":"one"}`, "one", "stdio"},
		{`{"command":"fixture"}`, "", "stdio"},
		{"```json\n{\"command\":\"fixture\"}\n```", "", "stdio"},
	} {
		if !looksLikeServerConfig(tc.text) {
			t.Fatal("configuration could become a registry search")
		}
		rows, err := parseServerConfig(tc.text)
		if err != nil || len(rows) != 1 || rows[0].Name != tc.name || rows[0].Transport != tc.transport {
			t.Fatal("unexpected parsed entry", tc.name, tc.transport, err)
		}
	}
	for _, invalid := range []string{
		`{"command":"fixture","env":{"PRIVATE":"fixture-secret"}`,
		`{"command":"fixture","url":"https://example.invalid"}`,
		`{"command":"first","command":"second"}`,
		`{"command":"fixture","args":"one"}`,
		`{"servers":{"x":{"command":"fixture"},"y":{"unknown":"fixture-secret"}}}`,
	} {
		if !looksLikeServerConfig(invalid) {
			t.Fatal("malformed configuration could reach the market")
		}
		if _, err := parseServerConfig(invalid); err == nil || strings.Contains(err.Error(), "fixture-secret") {
			t.Fatal("invalid configuration leaked or accepted", err)
		}
		if _, err := readMarket("MCP 服务", invalid); !errors.Is(err, invalidServerConfig) {
			t.Fatal("expected local rejection", err)
		}
	}
	for _, secret := range []string{"Authorization: Bearer fixture", "Bearer sample", "mytool --api-key private", "access_token=private"} {
		if !privateSearchTerm(secret) {
			t.Fatal("unprotected credentials")
		}
	}
}

func TestMCPPasteMarketAndProject(t *testing.T) {
	p := &library.Project{Dir: t.TempDir()}
	d, h := agentEditorFixture(t, &library.Library{Projects: []*library.Project{p}})
	d.OpenResourceKind("MCP 服务")
	d.SetResourceFilters(p.Dir, "")
	d.addServer(readCatalog(t))
	market := h.sheet
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { market.FullBody(c) })
	}, 300, 560)
	checkCompactActions(t, view, "手动填写", "导入 JSON", "搜索")
	groupTestClick(t, view, "导入 JSON")
	if h.sheet.Validate() == "" {
		t.Fatal("accepted empty import")
	}
	h.back(t)
	groupTestClick(t, view, "添加 MCP 服务搜索")
	text := `{"name":"demo","url":"https://example.invalid/fixture-secret","headers":{"Authorization":"fixture-secret"},"agents":["claude"],"hidden":true,"plugin":"other"}`
	view.Type(text)
	if strings.Contains(strings.Join(view.Texts(), ""), "fixture-secret") {
		t.Fatal("configuration visible in search")
	}
	groupTestClick(t, view, "搜索")
	if h.sheet.Title != "导入 MCP 配置" || h.sheet.Validate() != "" {
		t.Fatal("paste was not diverted to local import")
	}
	if strings.Contains(strings.Join(compactResourceView(h.sheet).Texts(), ""), "fixture-secret") {
		t.Fatal("configuration visible in import")
	}
	h.sheet.SubmitLocal()
	if h.sheet.Title != "添加 MCP 服务" || h.sheet.Validate() == "" {
		t.Fatal("missing project validation", h.sheet.Issue)
	}
	view = compactResourceView(h.sheet)
	if !view.HasText(p.Dir) || strings.Contains(strings.Join(view.Texts(), ""), "fixture-secret") {
		t.Fatal("project lost or credential exposed")
	}
	drawMCPPreview(t, h.sheet, "mcp-paste-one", 925)
	groupTestClick(t, view, "选择 codex")
	if issue := h.sheet.Validate(); issue != "" {
		t.Fatal(issue)
	}
	if len(readCatalog(t).Categories["MCP 服务"]) != 0 {
		t.Fatal("preview wrote data")
	}
	h.submit("确认添加")
	s, err := storedServer("demo")
	if err != nil || s.Plugin != "" || s.Hidden || len(s.Agents) != 0 || s.Headers["Authorization"] != "fixture-secret" ||
		!slices.Equal(readCatalog(t).projects[0].Servers[s.Name], []string{"codex"}) {
		t.Fatal("scope or credential changed", err)
	}
}

func TestMCPPasteManyAndCollision(t *testing.T) {
	d, h := editorFixture(t, &library.Library{MCP: []*library.Server{{Name: "existing", Transport: "stdio", Command: "original"}}})
	const text = `{
		// JSONC copied from a client
		"mcpServers": {
			"existing":{"command":["fixture", "x,]"],"args":["", " space "],"environment":{"TOKEN":"fixture-secret"}},
			"extra":{"url":"https://example.invalid/mcp","http_headers":{"Authorization":"fixture-secret"}},
		},
	}`
	d.pasteServerConfig(readCatalog(t), "", text, d.Tell)
	h.sheet.SubmitLocal()
	if h.sheet.Title != "选择要导入的服务" {
		t.Fatal(h.sheet.Issue)
	}
	drawMCPPreview(t, h.sheet, "mcp-paste-many", 345)
	if strings.Contains(strings.Join(compactResourceView(h.sheet).Texts(), ""), "fixture-secret") {
		t.Fatal("picker showed a credential")
	}
	clickAccount(t, h, "1. existing")
	if !strings.Contains(h.sheet.Validate(), "同名") {
		t.Fatal("name collision missed")
	}
	enterEditorText(t, compactResourceView(h.sheet), "名称", "new")
	h.submit("确认添加")
	if h.sheet == nil || h.sheet.Title != "选择要导入的服务" || !compactResourceView(h.sheet).HasText("已添加") {
		t.Fatal("multiple import did not resume")
	}
	if prior, err := storedServer("existing"); err != nil || prior.Command != "original" {
		t.Fatal("overwrote existing server", err)
	}
	if got, err := storedServer("new"); err != nil || got.Env["TOKEN"] != "fixture-secret" || !slices.Equal(got.Args, []string{"x,]", "", " space "}) {
		t.Fatal("argument order or environment lost", err)
	}
	clickAccount(t, h, "2. extra")
	h.submit("确认添加")
	if got, err := storedServer("extra"); err != nil || got.Headers["Authorization"] != "fixture-secret" {
		t.Fatal("remote credentials lost", err)
	}
}

func TestMCPPasteLongAddedName(t *testing.T) {
	d, h := editorFixture(t, &library.Library{})
	name := strings.Repeat("service-name-", 8) + "1"
	p := &serverImport{
		servers: []library.Server{{Name: name}, {Name: "next", Transport: "stdio", Command: "fixture"}},
		added:   []string{name, ""},
	}
	picker := p.picker(d, readCatalog(t))
	tt := compactResourceView(picker)
	tt.SetScale(2)
	tt.Frame()
	drawMCPPreview(t, picker, "mcp-paste-long", 345)
	checkCompactActions(t, tt, "已添加", "2. next")
	title, ok := tt.Find("1. " + name)
	status, _ := tt.Find("已添加")
	if !ok || title.X+title.W > status.X {
		t.Fatal("long service name hides its status", title, status)
	}
	groupTestClick(t, tt, "2. next")
	if h.sheet == nil || h.sheet.Submit != "确认添加" {
		t.Fatal("cannot review remaining import")
	}
}

func TestMCPStartHereAndRestore(t *testing.T) {
	s := &library.Server{Name: "example", Transport: "stdio", Command: "shared", Args: []string{"--flag", "sample"}, Env: map[string]string{"TOKEN": "fixture-secret"}}
	d, h := editorFixture(t, &library.Library{MCP: []*library.Server{s}})
	lib := readCatalog(t)
	d.serverOverview(lib, onlyRow(t, lib, "MCP 服务"))
	clickAccount(t, h, "本机启动命令")
	view := compactResourceView(h.sheet)
	if h.sheet.Dirty() || strings.Contains(strings.Join(view.Texts(), ""), "fixture-secret") {
		t.Fatal("unexpected draft or credential")
	}
	enterEditorText(t, view, "本机命令", "local")
	groupTestClick(t, view, "移除参数 2")
	if !h.sheet.Dirty() || !strings.Contains(h.sheet.Validate(), "确认") {
		t.Fatal("command should require confirmation before reusing environment")
	}
	groupTestClick(t, view, "已确认连接变更")
	h.submit("应用到本机")
	got, err := storedServer(s.Name)
	if err != nil || got.Local || got.Command != "local" || !slices.Equal(got.Args, []string{"--flag"}) ||
		got.Shared == nil || got.Shared.Command != s.Command || !slices.Equal(got.Shared.Args, s.Args) || !maps.Equal(got.Shared.Env, s.Env) {
		t.Fatal("shared startup was not preserved", err)
	}
	d.serverStartHere(lib, s)
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale edit allowed", err)
	}
	d.serverStartHere(readCatalog(t), got)
	drawMCPPreview(t, h.sheet, "mcp-start-here", 770)
	groupTestClick(t, compactResourceView(h.sheet), "恢复共享启动配置")
	h.submit("应用到本机")
	got, err = storedServer(s.Name)
	if err != nil || got.Shared != nil || got.Command != s.Command || !slices.Equal(got.Args, s.Args) || !maps.Equal(got.Env, s.Env) {
		t.Fatal("shared startup was not restored", err)
	}
	if canOverrideStart(&library.Server{Transport: "http"}) || canOverrideStart(&library.Server{Transport: "stdio", Local: true}) {
		t.Fatal("offered startup overrides for an ineligible server")
	}
}
