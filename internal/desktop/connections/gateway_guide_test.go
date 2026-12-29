package connections

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestGatewayGuideKeyList(t *testing.T) {
	gatewayLoopback(t, os.Getpid()+1)
	group := "自动化构建与发布测试组 Build-Team"
	if err := access.Restore([]access.Key{
		{ID: "runner", Name: "Runner - 非常长的应用名称", Group: group, Off: true, Secret: "synthetic-hidden-391C"},
		{ID: "panel", Name: "统计看板", ReadOnly: true, Secret: "synthetic-panel-0002"},
		{ID: "extension", Name: "Extension", Browser: true, ReadOnly: true, Secret: "synthetic-addon-0003"},
		{ID: "default", Name: "共享", LAN: true, Secret: "synthetic-lan-0004"},
		{ID: "short", Name: "短期访问", Issuer: "runner", Secret: "synthetic-short-0005"},
	}); err != nil {
		t.Fatal(err)
	}
	g, err := ReadGateway(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for query, id := range map[string]string{
		"build-team": "runner", "已停用": "runner", "391c": "runner", "只读": "panel",
		"浏览器扩展": "extension", "默认共享": "default", "临时": "short",
	} {
		if rows := g.filterKeys(query); len(rows) != 1 || rows[0].ID != id {
			t.Errorf("search %q should select %s", query, id)
		}
	}
	if len(g.filterKeys("不分组")) != 4 || len(g.filterKeys("已启用")) != 4 || len(g.filterKeys("synthetic")) != 0 {
		t.Fatal("incorrect key status or unmasked search results")
	}
	row := g.Keys[0]
	if !strings.HasPrefix(row.Name, "已停用") || !strings.HasPrefix(row.Note, "普通 · "+group) {
		t.Fatal("disabled status or type could be clipped after a long name")
	}
	widgets.LoadDesign()
	d := &Manager{Host: &gatewayKeyHost{}, Runtime: &core.Runtime{Ctx: t.Context(), Section: "Gateway", Sub: "网关密钥", ContentWidth: 536}}
	d.Gate.Data = g
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { d.GatewayPage(c, g) })
	}, 536, 304)
	if !tt.HasText("已停用") || !tt.HasText("普通 · ") || !tt.HasText("浏览器扩展") {
		t.Fatal("compact key list is missing state, type or group")
	}
	if err := tt.Click("搜索网关密钥"); err != nil {
		t.Fatal(err)
	}
	tt.Type("build-team")
	tt.Frame()
	if !tt.HasText("1 项") || !tt.HasText("已停用") || tt.HasText("统计看板") {
		t.Fatal("group search did not filter the list and detail together")
	}
}

func TestGatewayGuideRequests(t *testing.T) {
	const base = "http://127.0.0.1:3425"
	const model = "team/A'B’C\"D"
	for _, tc := range []struct{ api, path, header string }{
		{"models", "/v1/models", "Authorization"},
		{"chat", "/v1/chat/completions", "Authorization"},
		{"responses", "/v1/responses", "Authorization"},
		{"messages", "/v1/messages", "anthropic-version"},
		{"gemini", "/v1beta/models/team%2FA%27B%E2%80%99C%22D:generateContent", "x-goog-api-key"},
		{"systemone", "/v1/systemone", "Authorization"},
	} {
		example := gatewayPowerShell(base, tc.api, model)
		for _, part := range []string{base + tc.path, tc.header, "$env:MAGPIE_GATEWAY_KEY", "Invoke-RestMethod"} {
			if !strings.Contains(example, part) {
				t.Errorf("missing %q in %s", part, example)
			}
		}
		if tc.api == "models" {
			if strings.Contains(example, "$gatewayBody") || !strings.Contains(example, "-Method Get") {
				t.Error("model discovery must be a GET with no request body")
			}
			continue
		}
		_, jsonLine, _ := strings.Cut(example, "$gatewayBody = '")
		body, _, _ := strings.Cut(jsonLine, "'\n")
		var payload struct{ Model string }
		if err := json.Unmarshal([]byte(body), &payload); err != nil || strings.ContainsAny(body, "'’") ||
			(tc.api != "gemini" && payload.Model != model) {
			t.Errorf("unsafe or invalid JSON in %s", example)
		}
	}
	for _, invalid := range []string{"", "file:///foo", "http://secret@127.0.0.1", base + "?key=private", base + "#fragment", base + "\nextra", "http://0.0.0.0:3425"} {
		if gatewayPowerShell(invalid, "chat", "id") != "" {
			t.Fatal("unsafe URL was included in a copyable example")
		}
	}
}

type gatewayGuideHost struct {
	Host
	t      *testing.T
	recent bool
	sheet  *core.Sheet
}

func (h *gatewayGuideHost) OpenRecentCalls()          { h.recent = true }
func (h *gatewayGuideHost) PromptSheet(s *core.Sheet) { h.sheet = s }
func (h *gatewayGuideHost) Prepare(_ string, read func(context.Context) (*core.Sheet, error)) {
	s, err := read(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	h.sheet = s
}

func TestGatewayGuideWindow(t *testing.T) {
	pid := os.Getpid() + 1
	state := gatewayLoopback(t, pid)
	writeRecord := func(owner int, addr string) {
		t.Helper()
		data, err := json.Marshal(gateway.Listening{Addr: addr, Pid: owner})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(gateway.ListeningPath(), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeRecord(pid+1, state.savedAddr())
	if stale, err := ReadGateway(t.Context()); err != nil || stale.Listening != "" {
		t.Fatal("accepted a stale listener record", err)
	}
	writeRecord(pid, state.savedAddr())
	g, err := ReadGateway(t.Context())
	if err != nil || g.Listening != state.savedAddr() || g.LAN || g.Url != "http://"+state.savedAddr() {
		t.Fatal("unexpected gateway status", err)
	}
	widgets.LoadDesign()
	h := &gatewayGuideHost{t: t}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	d.Section, d.ContentWidth = "Gateway", 536
	d.Gate.Data = g
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { d.GatewayPage(c, g) })
	}, 536, 304)
	if !tt.HasText("监听地址") || !tt.HasText("由外部网关管理") {
		t.Fatal("missing listener ownership")
	}
	if err := tt.Click("最近调用"); err != nil || !h.recent {
		t.Fatal("recent calls not connected", err)
	}
	if err := tt.Click("接入示例"); err != nil || h.sheet == nil || h.sheet.Title != "接入示例" {
		t.Fatal("examples not reachable from the status page", err)
	}
	preview := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).FillWidth().Children(func() { h.sheet.Body(c) })
	}, 458, 670)
	if !preview.HasText(g.Url+"/v1/models") || !preview.HasText("复制示例") {
		t.Fatal("no copyable discovery example")
	}
	for _, target := range []string{"模型列表", "选择接入协议 messages"} {
		if err := preview.Click(target); err != nil {
			t.Fatal(err)
		}
		preview.Frame()
	}
	if !preview.HasText("anthropic-version") || !preview.HasText(g.Url+"/v1/messages") {
		t.Fatal("protocol choice did not update request")
	}
	// Simulate a dual-stack status record without creating a second
	// listener or consulting the machine's real network interfaces.
	alternate := g.Url + "/proxy"
	t.Setenv("MAGPIE_PUBLIC_URL", alternate)
	t.Setenv("LAZYCAT_APP_DOMAIN", "")
	wildcard := strings.Replace(state.savedAddr(), "127.0.0.1", "[::]", 1)
	writeRecord(pid, wildcard)
	g, err = ReadGateway(t.Context())
	if err != nil || g.Listening != wildcard || !g.LAN || len(g.LANURLs) != 1 || g.LANURLs[0] != alternate {
		t.Fatal("missing shared address", err)
	}
	d.Gate.Data = g
	tt.Frame()
	if !tt.HasText(wildcard) || !tt.HasText(alternate) {
		t.Fatal("missing listener and client addresses in the compact status view")
	}
	d.ConnectGuide()
	preview.Frame()
	if !preview.HasText("接入 Agent") || !preview.HasText("管理密钥") || !preview.HasText("接入示例") {
		t.Fatal("missing original guide actions")
	}
	for _, target := range []string{"接入地址", "选择接入地址 " + alternate, "接入示例"} {
		if err := preview.Click(target); err != nil {
			t.Fatal(err)
		}
		preview.Frame()
	}
	if !preview.HasText(alternate+"/v1/models") || g.Url != "http://"+state.savedAddr() {
		t.Fatal("selected endpoint did not carry into the example or modified the saved base")
	}
}
