package resources

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type modelSettingsHost struct {
	*resourceDialog
	group, query string
}

func (h *modelSettingsHost) FindSetting(group, query string) {
	h.group, h.query = group, query
}

func TestModelMCPSetupAndReuse(t *testing.T) {
	d, h := agentEditorFixture(t, &library.Library{})
	host := &modelSettingsHost{resourceDialog: h}
	d.Host = host
	if err := settings.Edit(func(s *settings.Settings) error {
		s.ImageGen, s.Vision = "off", "off"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ id, label, note string }{
		{"magpie-image", "图像生成模型", "图像生成已关闭"},
		{"magpie-vision", "视觉模型", "图片识别已关闭"},
		{"magpie-web-search", "搜索模型", "搜索"},
	} {
		d.OpenModelMCP(tc.id)
		drawMCPPreview(t, h.sheet, "assign-"+tc.id, 600)
		view := editorView(h.sheet)
		text := strings.Join(view.Texts(), " ")
		if h.sheet.Submit != "确认安装" || !strings.Contains(text, tc.note) || !strings.Contains(text, "费用") || !strings.Contains(text, "仅入库") {
			t.Fatal("missing setup details or implicit grant", text)
		}
		if err := view.Click(tc.label); err != nil || host.group != "模型与路由" || host.query != tc.label || h.sheet != nil {
			t.Fatal("missing model settings link", err, host.query)
		}
	}
	if len(readCatalog(t).Categories["MCP 服务"]) != 0 {
		t.Fatal("opening settings installed a service")
	}
	d.OpenModelMCP("magpie-image")
	h.submit("确认安装")
	s, err := storedServer("magpie-image")
	if err != nil || len(s.Agents) != 0 {
		t.Fatal("empty installation granted access", err)
	}
	s.Name = "renamed"
	writeCatalog(t, &library.Library{MCP: []*library.Server{s}})
	d.OpenModelMCP("magpie-image")
	if h.sheet.Submit != "保存分配" || h.sheet.Title != "renamed" {
		t.Fatal("renamed server should open assignments", h.sheet.Title)
	}
	s.Command = "unrelated"
	if installedMCPID(s) != "" {
		t.Fatal("same arguments identified a custom command as an internal server")
	}
}

func TestMCPToolPins(t *testing.T) {
	d, h := editorFixture(t, &library.Library{MCP: []*library.Server{{
		Name: "test", Command: "fixture", Transport: "stdio", ShownTools: []string{"unlisted", "find"},
	}}})
	health := &library.ServerHealth{Tools: 2, ToolList: []library.Tool{{Name: "save"}, {Name: "find"}}}
	d.serverTools(readCatalog(t), "test", health)
	drawMCPPreview(t, h.sheet, "tool-pins", 490)
	if h.sheet.Dirty() {
		t.Fatal("sorting pins changed the draft")
	}
	clickAccount(t, h, "常驻 save")
	if !h.sheet.Dirty() {
		t.Fatal("pin edit not detected")
	}
	h.submit("")
	s, err := storedServer("test")
	if err != nil || !slices.Equal(s.ShownTools, []string{"find", "save", "unlisted"}) {
		t.Fatal("lost pins", s, err)
	}
	d.serverTools(readCatalog(t), "test", health)
	clickAccount(t, h, "启用 save")
	clickAccount(t, h, "常驻 find")
	h.submit("")
	s, err = storedServer("test")
	if err != nil || !slices.Equal(s.ShownTools, []string{"save", "unlisted"}) || !slices.Equal(s.DisabledTools, []string{"save"}) {
		t.Fatal("mixed edits lost disabled or unseen pins", s, err)
	}
	d.serverTools(readCatalog(t), "test", nil)
	clickAccount(t, h, "常驻 save")
	clickAccount(t, h, "常驻 unlisted")
	h.submit("")
	s, err = storedServer("test")
	if err != nil || len(s.ShownTools) > 0 || len(s.DisabledTools) != 1 {
		t.Fatal("clearing the last pin changed permissions", s, err)
	}
}

func TestAgentRouteReasons(t *testing.T) {
	d, h := agentEditorFixture(t, &library.Library{MCPHub: true, MCP: []*library.Server{{Name: "unassigned", Transport: "stdio", Command: "fixture"}}})
	lib := readCatalog(t)
	if r := onlyRow(t, lib, "MCP 服务"); strings.Contains(d.rowNote("MCP 服务", r, nil), "Hub") {
		t.Fatal("unassigned server claims to use the hub")
	}
	d.hubSettings(lib)
	clickAccount(t, h, "查看 Agent 路由")
	drawMCPPreview(t, h.sheet, "agent-routes", 405)
	if !editorView(h.sheet).HasText("MCP Hub") {
		t.Fatal("missing route sheet")
	}
	for reason, want := range map[string]string{"on": "共享", "unreadable": "无法读取", "commands": "命令启动", "taken": "占用", "own": "已有", "no-remote": "无法接入"} {
		if note := hubRouteNote(library.AgentView{Hub: reason}, true, nil); !strings.Contains(note, want) {
			t.Fatal(reason, note)
		}
	}
	vision := &library.ServerView{Server: &library.Server{Transport: "stdio", Command: "magpie-windows-arm64.exe", Args: []string{"mcp", "vision"}}}
	if note := hubRouteNote(library.AgentView{ID: "claude@wsl:Ubuntu", Hub: "on"}, true, vision); !strings.Contains(note, "WSL") {
		t.Fatal(note)
	}
	if note := skillRouteNote(library.AgentView{SkillRouter: "on", RouterUnnamed: 11}, true); !strings.Contains(note, "11") {
		t.Fatal(note)
	}
	if note := skillRouteNote(library.AgentView{CopyWhy: "shared"}, true); !strings.Contains(note, "共用目录") {
		t.Fatal(note)
	}
}

func TestSkillRepoSearch(t *testing.T) {
	d, h := editorFixture(t, &library.Library{})
	d.OpenResourceMarket(readCatalog(t), "技能")
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { h.sheet.FullBody(c) })
	}, 460, 420)
	if err := view.Click("GitHub 仓库"); err != nil || !strings.Contains(strings.Join(view.Texts(), " "), "发送给 GitHub") {
		t.Fatal("missing explicit repository search", err, view.Texts())
	}
	for _, rejected := range []string{"", "x", "owner/repo", "https://user:token@github.com/org/project"} {
		if _, err := searchSkillRepos(rejected); err == nil || strings.Contains(err.Error(), "token") {
			t.Fatal("invalid query allowed", err)
		}
	}
	repos := []library.SkillRepo{{Repo: "org/one", Stars: 3}, {Repo: "org/two", Stars: 25, About: "Review work"}}
	rows := marketRepoEntries(repos, true)
	if rows[0].repo != "org/two" || rows[0].skill.Description != "Review work" || !strings.Contains(rows[0].note, "25") || repos[0].Repo != "org/one" {
		t.Fatal("repository metadata or cached ordering lost", rows)
	}
}
