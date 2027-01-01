package desktop

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/history"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestCommandAddPreset(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	d := fixture()
	d.find = "添加 硅基流动"
	results := d.matchingCommands()
	if len(results) == 0 || results[0].brand != "siliconflow" || results[0].mark != provider.Preset("siliconflow").Icon {
		t.Fatal("quick find missed the brand or preset alias")
	}
	results[0].run()
	tt := ui.NewTester(d.view, 840, 680)
	if d.Dialog == nil || d.Dialog.Dirty() || !tt.HasText("SiliconFlow") {
		t.Fatal("expected the preset in a clean add-provider sheet")
	}
}

func TestProviderPresetPicker(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	t.Cleanup(func() { widgets.Theme(false) })
	for _, size := range []struct {
		w, h int
		dark bool
		name string
	}{{560, 420, true, "small"}, {860, 700, false, "normal"}} {
		d := fixture()
		d.Night = size.dark
		widgets.Theme(size.dark)
		d.Section = "03-Providers"
		d.AddProvider()
		tt := ui.NewTester(d.view, size.w, size.h)
		tt.SetScale(1.5)
		click := func(key string) { clickOn(t, tt, key) }
		click("供应商预设")
		saveUIPreview(t, tt, "provider-presets-"+size.name)
		if !tt.Focused("查找供应商预设") {
			t.Fatal("search was not focused on open")
		}
		for _, k := range []struct{ kind, id string }{
			{"模型厂商", "anthropic"}, {"中转平台", "openrouter"}, {"本地服务", "ollama"}, {"远程服务", provider.RemoteMagpiePreset},
		} {
			click("预设分类 " + k.kind)
			b, ok := tt.Find("选择供应商预设 " + k.id)
			if !ok || b.X < 0 || b.X+b.W > float32(size.w) || b.Y < 0 || b.Y+b.H > float32(size.h) {
				t.Fatalf("%dx%d: %s missing or clipped %v", size.w, size.h, k.kind, b)
			}
		}
		click("预设分类 本地服务")
		tt.Type("cloud")
		tt.Frame()
		if !tt.HasText("没有找到匹配的预设") {
			t.Fatal("local filter included cloud service")
		}
		click("重置筛选")
		tt.Type("本地 localhost")
		tt.Frame()
		tt.Key(0, ui.KeyDown)
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if !tt.HasText("LM Studio") || !tt.HasText("输入服务器地址") || d.Dialog.Dirty() {
			t.Fatalf("keyboard selection did not load the local preset: %v", tt.Texts())
		}
		click("供应商预设")
		tt.Type("abc")
		tt.Frame()
		click("清除预设搜索")
		tt.Type("api.deepseek.com")
		tt.Frame()
		click("选择供应商预设 deepseek")
		if !tt.HasText("预设图标") || !tt.HasText("输入OpenAI Chat") || tt.HasText("输入服务器地址") {
			t.Fatal("host search did not switch forms")
		}
		saveUIPreview(t, tt, "provider-preset-selected-"+size.name)
		click("供应商预设")
		tt.Key(0, ui.KeyEscape)
		if d.Dialog == nil || !tt.HasText("DeepSeek") || tt.HasText("预设分类 全部") {
			t.Fatal("Escape should close only the picker")
		}
	}
}

func TestCommandSearchTargets(t *testing.T) {
	widgets.LoadDesign()
	model := previewProviders[0].models[1].ID
	for _, sample := range []struct{ query, title string }{
		{"openia", "OpenAI"}, {"电脑休眠与平幕常亮", "电脑休眠与屏幕常亮"}, {"暗色模式", "主题"}, {"开机自启", "登录系统时启动 Relayouter"}, {"WebDAV", "备份与恢复"},
		{"openAI 代理", "代理与兼容"}, {"openai primary", "Primary"}, {"Claude 上下文", "上下文与压缩"},
		{"OpenAI favicon", "供应商图标"}, {"OpenAI 请求体", "额外请求体"}, {"Codex 推理强度", "推理强度"},
		{"Codex RTK", "RTK"}, {"Claude Context Mode", "Context Mode"}, {"OpenAI 网关密钥授权", "网关密钥授权"}, {"MCP 复制", "生成项目配置"}, {"MCP run_code", "Hub 工具与说明"},
		{"导入子智能体", "导入子 Agent"}, {"新建子智能体", "新建子 Agent"}, {"安装技能", "安装技能"},
		{"技能 自动更新", "技能管理"}, {"MCP Hub", "MCP 管理"}, {"Notebook 工具", "Notebook"}, {"资源 还原", "资源回收站"},
		{"代码审查 依赖", "技能依赖 代码审查"}, {"OpenAI " + model + " 模型代理", "模型代理 " + model},
		{"技能 codex 审查", "代码审查"}, {"Claude 插件 团队", "团队开发工具"}, {"作品 趋势", "用量趋势对照"},
		{"Relayouter 首次", "用量页首次打开优化"}, {"#5501", "查看请求路由 #5501"},
		{"动态路由 模板", "从模板新建路由组"}, {"全局模型显隐", "全局模型显隐"},
		{"自动发现 批量移除", "路由组管理"}, {"联网搜索 Tavily", "搜索 API"},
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

func TestCommandSessionPermissionChange(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	d := fixture()
	d.openCommands()
	d.scope, d.find = "会话", "旧记录"
	d.matchingCommands()
	hits := &history.SessionHits{Phrase: d.find, Matches: map[string]sessions.Hit{"0": {Match: d.find}}}
	d.hits.Data, d.BookHits.Data = hits, hits
	d.matchingCommands()
	stopped := false
	d.hits.Stop = func() { stopped = true }
	d.discardUsage()
	if !stopped || d.hitBook != nil || d.hits.Data != nil || d.hitTerm != "" ||
		d.source.book != nil || d.source.hits != nil || d.matches != nil ||
		d.BookHits.Data != nil || d.Reader.Data != nil || d.Books.Data != nil {
		t.Fatal("read permissions changed but a search snapshot survived")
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
