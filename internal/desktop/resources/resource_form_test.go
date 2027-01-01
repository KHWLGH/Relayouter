package resources

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/tooldefaults"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func compactResourceView(form *core.Sheet) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { form.Body(c) })
	}, 300, 1650)
}

func checkCompactActions(t *testing.T, view *ui.Tester, actions ...string) {
	t.Helper()
	for _, label := range actions {
		r, ok := view.Find(label)
		if !ok || r.W < 16 || r.X < 0 || r.X+r.W > 300.5 {
			t.Fatalf("%s is missing or clipped at 300 dp: %v", label, r)
		}
	}
}

func TestResourceFormServerArguments(t *testing.T) {
	const private = "fixture-private"
	s := &library.Server{Name: "sample", Command: "fixture", Transport: "stdio",
		Args: []string{"line\nbreak", "", private, " space "}, Env: map[string]string{"SAMPLE": private}}
	d, h := editorFixture(t, &library.Library{MCP: []*library.Server{s}})
	lib := readCatalog(t)
	d.serverOverview(lib, onlyRow(t, lib, "MCP 服务"))
	checkCompactActions(t, compactResourceView(h.sheet), "检查连接", "工具与参数", "连接设置", "分配与启停")
	clickAccount(t, h, "连接设置")
	h.back(t)
	clickAccount(t, h, "连接设置")
	view := compactResourceView(h.sheet)
	groupTestClick(t, view, "显示并编辑连接详情")
	drawMCPPreview(t, h.sheet, "server-command", 1160)
	checkCompactActions(t, view, "下移参数 1", "移除参数 4", "移除环境变量 1", "添加参数", "批量追加")
	if h.sheet.Dirty() || h.sheet.Validate() != "" || strings.Contains(strings.Join(view.Texts(), ""), private) {
		t.Fatal("initial masked arguments changed or became visible")
	}
	groupTestClick(t, view, "显示参数值（可能包含密钥）")
	groupTestClick(t, view, "显示参数值（可能包含密钥）")
	if h.sheet.Dirty() {
		t.Fatal("revealing values is not an edit")
	}
	groupTestClick(t, view, "下移参数 1")
	groupTestClick(t, view, "移除参数 3")
	groupTestClick(t, view, "撤销移除参数 3")
	groupTestClick(t, view, "批量追加")
	enterEditorText(t, view, "启动参数   /   每行一个", "one two\nthree")
	groupTestClick(t, view, "拆分为独立参数")
	groupTestClick(t, view, "环境变量 1设为空值")
	enterEditorText(t, view, "名称", "renamed")
	if !h.sheet.Dirty() || h.sheet.Validate() != "" {
		t.Fatal("missing or invalid edit", h.sheet.Validate())
	}
	h.submit("")
	if h.sheet == nil || h.sheet.Title != "renamed" {
		t.Fatal("save should reopen the renamed service")
	}
	got, err := storedServer("renamed")
	if err != nil || !slices.Equal(got.Args, []string{"", "line\nbreak", private, " space ", "one two", "three"}) {
		t.Fatal("argument order or whitespace lost", err)
	}
	if value, ok := got.Env["SAMPLE"]; !ok || value != "" {
		t.Fatal("explicitly clearing a value must preserve its name")
	}
}

func TestResourceFormHubOptions(t *testing.T) {
	d, h := editorFixture(t, &library.Library{})
	d.OpenMCPPrivacy()
	checkCompactActions(t, compactResourceView(h.sheet), "Hub 工具与说明", "启用 MCP Hub")
	clickAccount(t, h, "Hub 工具与说明")
	if h.sheet.Dirty() || h.sheet.Validate() != "" {
		t.Fatal("new Hub draft should be clean")
	}
	view := compactResourceView(h.sheet)
	checkCompactActions(t, view, "始终列出全部工具", "允许代码模式", "本机标识")
	drawMCPPreview(t, h.sheet, "hub-options", 650)
	enterEditorText(t, view, "本机标识", strings.Repeat("测", settings.RouterNoteMost+1))
	if h.sheet.Validate() == "" || !h.sheet.Dirty() {
		t.Fatal("invalid label not detected")
	}
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("overlong label submitted")
	}
	enterEditorText(t, view, "本机标识", "办公   电脑")
	if issue := h.sheet.Validate(); issue != "" {
		t.Fatal(issue)
	}
	h.submit("")
	if h.sheet == nil || h.sheet.Title != "MCP 管理" || settings.Ref().RouterNote != "办公 电脑" {
		t.Fatal("saved label or parent lost")
	}
	clickAccount(t, h, "Hub 工具与说明")
	if h.sheet.Dirty() {
		t.Fatal("reopened Hub options retained a stale draft")
	}
}

func TestResourceFormServerCredentialChange(t *testing.T) {
	const private = "fixture-private"
	s := &library.Server{Name: "sample", URL: "https://example.invalid/mcp?token=" + private, Transport: "http",
		Headers: map[string]string{"Authorization": private}, OAuth: &library.OAuthApp{ClientID: "fixture", ClientSecret: private}}
	d, h := editorFixture(t, &library.Library{MCP: []*library.Server{s, {Name: "taken", Command: "fixture", Transport: "stdio"}}})
	d.editServer(s.Name)
	view := compactResourceView(h.sheet)
	groupTestClick(t, view, "显示并编辑连接详情")
	groupTestClick(t, view, "超时与本机偏好")
	drawMCPPreview(t, h.sheet, "server-http", 1160)
	checkCompactActions(t, view, "请求头 1", "移除请求头 1", "空闲回收", "通过 Hub 调用时传递客户端名称")
	if strings.Contains(strings.Join(view.Texts(), ""), private) || h.sheet.Dirty() {
		t.Fatal("secret exposed or expansion changed draft")
	}
	enterEditorText(t, view, "名称", "taken")
	if !strings.Contains(h.sheet.Validate(), "同名") {
		t.Fatal("missing duplicate name warning")
	}
	enterEditorText(t, view, "名称", s.Name)
	enterEditorText(t, view, "地址", "https://other.invalid/mcp")
	if !strings.Contains(h.sheet.Validate(), "确认") {
		t.Fatal("credentials would move without warning")
	}
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("unconfirmed change committed")
	}
	groupTestClick(t, view, "已确认连接变更")
	if issue := h.sheet.Validate(); issue != "" {
		t.Fatal(issue)
	}
	enterEditorText(t, view, "地址", "https://new.invalid/mcp")
	if h.sheet.Validate() == "" {
		t.Fatal("confirmation applied to a different destination")
	}
	groupTestClick(t, view, "stdio")
	enterEditorText(t, view, "命令", "fixture")
	if !strings.Contains(h.sheet.Validate(), "确认") {
		t.Fatal("switching transport would drop OAuth without confirmation")
	}
	groupTestClick(t, view, "http")
	groupTestClick(t, view, "已确认连接变更")
	h.submit("")
	got, err := storedServer("sample")
	if err != nil || got.URL != "https://new.invalid/mcp" || got.Headers["Authorization"] != private || got.OAuth == nil || got.OAuth.ClientSecret != private {
		t.Fatal("confirmed edit did not preserve credentials", err)
	}
}

func TestResourceFormToolValues(t *testing.T) {
	d, h := editorFixture(t, &library.Library{})
	args := []tooldefaults.Arg{
		{Name: "note", Types: []string{"string"}},
		{Name: "owned", Types: []string{"boolean"}},
		{Name: "format", Types: []string{"string"}, Enum: []json.RawMessage{json.RawMessage(`"text"`), json.RawMessage(`"table"`)}},
	}
	e := &toolEntry{Tool: library.Tool{Name: "list", Takes: tooldefaults.Args{Args: args}}}
	p := newToolPanel(&library.Server{Name: "service"}, nil)
	previous := &core.Sheet{Title: e.Name}
	d.toolValue(p, e, args[0], previous)
	view := compactResourceView(h.sheet)
	enterEditorText(t, view, "文本默认值", "  a \"quote\"  ")
	h.sheet.SubmitLocal()
	if p.edits["list"]["note"] != `"  a \"quote\"  "` || h.sheet != previous {
		t.Fatal("text default was not quoted exactly once")
	}
	d.toolValue(p, e, args[0], previous)
	view = compactResourceView(h.sheet)
	if h.sheet.Dirty() || strings.Contains(strings.Join(view.Texts(), ""), "quote") {
		t.Fatal("opening an existing string must preserve and mask it")
	}
	groupTestClick(t, view, "清除默认值")
	groupTestClick(t, view, "使用空字符串")
	h.sheet.SubmitLocal()
	if p.edits["list"]["note"] != `""` {
		t.Fatal("empty string confused with removing a default")
	}
	d.toolValue(p, e, args[1], previous)
	groupTestClick(t, compactResourceView(h.sheet), "否")
	h.sheet.SubmitLocal()
	if p.edits["list"]["owned"] != "false" {
		t.Fatal("boolean false was lost")
	}
	d.toolValue(p, e, args[2], previous)
	view = compactResourceView(h.sheet)
	groupTestClick(t, view, "可选值")
	groupTestClick(t, view, "table")
	h.sheet.SubmitLocal()
	if p.edits["list"]["format"] != `"table"` {
		t.Fatal("enum choice lost")
	}
}

func TestResourceFormSkillDraft(t *testing.T) {
	d, h := editorFixture(t, &library.Library{Skills: []*library.Skill{{Name: "review"}}})
	path := filepath.Join(library.SkillPath("review"), "SKILL.md")
	if err := edit.WritePrivate(path, []byte("# Example")); err != nil {
		t.Fatal(err)
	}
	d.Shelf.Data = readCatalog(t)
	d.newSkill(d.Shelf.Data)
	view := compactResourceView(h.sheet)
	enterEditorText(t, view, "技能名称", "REVIEW")
	if !strings.Contains(h.sheet.Validate(), "同名") {
		t.Fatal("case-insensitive skill name collision not detected")
	}
	enterEditorText(t, view, "技能名称", "new-skill")
	enterEditorText(t, view, "说明", strings.Repeat("例", 1025))
	if !strings.Contains(h.sheet.Validate(), "1024") {
		t.Fatal("length of non-ASCII description ignored")
	}
	d.editSkill("review", "")
	view = compactResourceView(h.sheet)
	checkCompactActions(t, view, "技能设置", "导出技能")
	drawMCPPreview(t, h.sheet, "skill-file", 684)
	enterEditorText(t, view, "SKILL.md", "# Edited")
	groupTestClick(t, view, "还原原文")
	if h.sheet.Dirty() {
		t.Fatal("revert did not reset dirty state")
	}
	groupTestClick(t, view, "恢复编辑")
	if !h.sheet.Dirty() {
		t.Fatal("draft not restored")
	}
	h.submit("")
	if file, err := library.ReadSkillFile("review", ""); err != nil || file.Text != "# Edited" {
		t.Fatal("restored draft lost", err)
	}
	d.skillSettings(readCatalog(t), "review")
	clickAccount(t, h, "个人备注")
	view = compactResourceView(h.sheet)
	enterEditorText(t, view, "备注", strings.Repeat("例", 201))
	if !h.sheet.Dirty() || h.sheet.Validate() == "" {
		t.Fatal("invalid note not detected")
	}
	enterEditorText(t, view, "备注", "团队复核")
	h.submit("应用")
	if h.sheet == nil || h.sheet.Title != "review" || !compactResourceView(h.sheet).HasText("团队复核") {
		t.Fatal("updated skill settings not visible after save")
	}
}
