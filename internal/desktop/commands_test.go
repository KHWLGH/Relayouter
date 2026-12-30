package desktop

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/history"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestCommandSearchTargets(t *testing.T) {
	widgets.LoadDesign()
	for _, sample := range []struct{ query, title string }{
		{"openia", "OpenAI"}, {"电脑休眠与平幕常亮", "电脑休眠与屏幕常亮"}, {"暗色模式", "主题"}, {"开机自启", "登录系统时启动 Relayouter"}, {"WebDAV", "备份与恢复"},
		{"openAI 代理", "代理与兼容"}, {"openai primary", "Primary"}, {"Claude 上下文", "上下文与压缩"},
		{"OpenAI favicon", "供应商图标"}, {"OpenAI 请求体", "额外请求体"}, {"Codex 推理强度", "推理强度"},
		{"Codex RTK", "RTK"}, {"Claude Context Mode", "Context Mode"}, {"OpenAI 网关密钥授权", "网关密钥授权"}, {"MCP 复制", "生成项目配置"}, {"MCP run_code", "Hub 工具与说明"},
		{"导入子智能体", "导入子 Agent"}, {"新建子智能体", "新建子 Agent"}, {"安装技能", "安装技能"},
		{"技能 自动更新", "技能管理"}, {"MCP Hub", "MCP 管理"}, {"Notebook 工具", "Notebook"}, {"资源 还原", "资源回收站"},
		{"代码审查 依赖", "技能依赖 · 代码审查"}, {"OpenAI gpt-5.4-mini 模型代理", "模型代理 · gpt-5.4-mini"},
		{"技能 codex 审查", "代码审查"}, {"Claude 插件 团队", "团队开发工具"}, {"作品 趋势", "用量趋势对照"},
		{"Relayouter 首次", "用量页首次打开优化"}, {"#5501", "查看请求路由 #5501"},
	} {
		d := fixture()
		d.openCommands()
		d.find = sample.query
		results := d.matchingCommands()
		if len(results) == 0 || results[0].title != sample.title {
			t.Errorf("%q expected %q, got %v", sample.query, sample.title, results)
		}
	}
}

func TestCommandSkillDependenciesKeepScope(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.Visit("Library", "技能")
	d.SetAgentFilter("Codex")
	project := t.TempDir()
	d.SetResourceFilters(project, "assigned")
	d.openCommands()
	d.find = "代码审查 补全"
	results := d.matchingCommands()
	if len(results) == 0 {
		t.Fatal("missing dependency action")
	}
	results[0].run()
	dir, status := d.ResourceFilters()
	if d.Dialog == nil || d.Dialog.Title != "技能依赖" || d.AgentFilter != "Codex" || dir != project || status != "assigned" {
		t.Fatal("lost dependency scope", d.here())
	}
}

func TestCommandHighlights(t *testing.T) {
	widgets.LoadDesign()
	spans := commandSpans("İtem 代码审查 / OpenAI", []string{"item", "代码", "码审", "openai"})
	if len(spans) != 5 || spans[0].Text != "İtem" || spans[2].Text != "代码审" || spans[4].Text != "OpenAI" || spans[2].Weight == 0 || spans[3].Weight != 0 {
		t.Fatal("overlap or case changed source text", spans)
	}
}

func TestCommandScopedNavigation(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	tt := ui.NewTester(d.view, 560, 420)
	d.AgentFilter = "Other"
	d.ResourceMenu.Search = "previous"
	tt.Key(ui.Cmd, ui.KeyK)
	clickOn(t, tt, "查找范围 资源")
	tt.Type("技能 代码")
	tt.Key(0, ui.KeyEnter)
	if d.Section != "Library" || d.Sub != "技能" || d.ResourceQuery != "代码审查" || d.AgentFilter != "" || d.ResourceMenu.Search != "" || !tt.HasText("代码审查") {
		t.Fatal("resource match did not isolate the selected resource", d.here(), tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyK)
	clickOn(t, tt, "查找范围 设置")
	tt.Type("不存在的设置xx")
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if !d.commands || len(d.matches) != 0 || d.cursor != 0 {
		t.Fatal("empty scope ran an unrelated action")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("夜间模式")
	tt.Key(0, ui.KeyEnter)
	if group, filter := d.SettingsSelection(); group != "通用" || filter != "主题" || !tt.HasText("跟随系统") {
		t.Fatal("theme result", group, filter, tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("#5501")
	tt.Key(0, ui.KeyEnter)
	if d.Section != "02-Requests" || d.Query.Route != 5501 {
		t.Fatal("route lookup", d.Query)
	}
}

func TestCommandSessionSearch(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.openCommands()
	d.scope, d.find = "会话", "正文测试"
	d.matchingCommands()
	d.hits.Data = &history.SessionHits{Phrase: d.find, Matches: map[string]sessions.Hit{"0": {}}}
	hits := d.matchingCommands()
	if len(hits) != 2 || hits[0].title != "用量页首次打开优化" {
		t.Fatal("missing full-text result")
	}
	hits[0].run()
	if d.Section != "Sessions" || d.Phrase != "正文测试" || d.BookHits.Data != d.hits.Data {
		t.Fatal("lost full-text match")
	}
	d.find = "查询已改变"
	if len(d.matchingCommands()) != 1 || d.hits.Data != nil {
		t.Fatal("stale body match")
	}
	d.scope, d.find = "", "代码审查"
	d.DisabledPages.Library = true
	for _, hit := range d.matchingCommands() {
		if hit.title == "代码审查" {
			t.Fatal("disabled library appeared in results")
		}
	}
}
