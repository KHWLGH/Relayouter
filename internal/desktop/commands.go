package desktop

import (
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/relayouter/internal/desktop/connections"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/history"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

type commandState struct {
	commands, focusSearch bool
	find                  string
	cursor                int
	results               ui.ListState
	source                commandSource
	matches               []command
}

type commandSource struct {
	plugins   *[]magpieapi.PluginPage
	disabled  core.DisabledPages
	term      string
	agents    *connections.AgentCatalog
	providers *connections.ProviderCatalog
	book      *history.Conversations
	bookSize  int
	reveal    bool
}

type command struct {
	title, note, icon string
	brand, mark       string
	run               func()
}

func (d *desktop) openCommands() {
	d.HideKeyValues()
	d.commandState = commandState{commands: true, focusSearch: true}
	core.LoadData(d.Runtime, &d.Agents, false, connections.ReadAgents)
	core.LoadData(d.Runtime, &d.Providers, false, connections.ReadProviders)
}

func (d *desktop) chooseModel() {
	if !d.canOpenPanel() {
		d.OpenAgent("")
		return
	}
	d.Win.Update(func() { d.openPanel(true) })
}

var morePages = []entry{
	{"01-Usage", "额度", "Quota", "额度"}, {"01-Usage", "上下文", "Context", "上下文"},
	{"01-Usage", "会话分析", "会话用量 · Sessions", "会话"},
	{"02-Requests", "请求记录", "用量 · Requests", ""},
	{"02-Requests", "脱敏规则", "请求脱敏 · 敏感词与例外", "脱敏规则"},
	{"02-Requests", "测试脱敏", "网关 · 本机测试", "测试脱敏"}, {"Advanced", "本机偏好", "通用设置", "本机偏好"},
	{"Advanced", "会话权限", "Permissions", "会话权限"}, {"Advanced", "备份与恢复", "自动备份与同步 · Backup", "备份"},
	{"Advanced", "运行诊断", "Diagnostics", "诊断"},
	{"Library", "MCP 服务", "MCP", "MCP 服务"}, {"Library", "技能", "Skills", "技能"},
	{"Library", "记忆", "Memory", "记忆"}, {"Library", "项目", "Projects", "项目"},
	{"Library", "资源回收站", "Trash", "回收站"},
	{"Sessions", "会话回收站", "Trash", "回收站"},
}

// Keep the palette local. Only the chosen command can start a ledger
// query, a transcript search or a network-backed refresh.
func (d *desktop) matchingCommands() []command {
	term := strings.TrimSpace(d.find)
	key := commandSource{term: term, agents: d.Agents.Data, providers: d.Providers.Data, reveal: d.Options.RevealAccounts}
	key.plugins = d.PluginPages.Data
	key.disabled = d.DisabledPages
	if book := d.Books.Data; book != nil && !d.Books.Stale && !key.disabled.Sessions {
		key.book, key.bookSize = book, len(book.Items)
	}
	if d.matches != nil && d.source == key {
		return d.matches
	}
	var results []command
	for _, pages := range [][]entry{navigation, providerTabs[1:], gatewayTabs[1:], morePages} {
		for _, v := range pages {
			if !key.disabled.Hides(v.id, v.sub) && widgets.Matches(term, v.name, v.subtitle) {
				results = append(results, command{title: v.name, note: v.subtitle, icon: v.icon(), run: func() { d.openEntry(v) }})
			}
		}
	}
	var hints []command
	actions := []command{
		{title: "切换模型", note: "Agent 与推理强度", icon: "model", run: d.chooseModel},
		{title: "全局备用模型", note: "上游故障转交顺序", icon: "路由组", run: d.EditGlobalFallbacks},
		{title: "查找会话窗口", note: "上下文", icon: "Sessions", run: func() {
			d.Navigate(core.Location{Section: "01-Usage", Tab: "上下文", Query: d.Base()})
			d.ContextJump = "会话窗口"
			d.FocusContextSearch = true
		}},
		{title: "查看失败请求", note: "请求", icon: "02-Requests", run: func() {
			q := d.Base()
			q.Outcome = "failed"
			d.Requests(q)
		}},
		{title: "复制网关地址", note: "OpenAI", icon: "copy", run: func() { d.CopyText(gateway.URL() + "/v1") }},
		{title: "托盘设置", note: "固定账号与额度窗口", icon: "tray", run: func() { d.OpenSettings("托盘") }},
		{title: "主题与字体", note: "外观", icon: "sun", run: func() { d.OpenSettings("通用") }},
		{title: "新建网关密钥", note: "网关", icon: "网关密钥", run: func() { d.Visit("Gateway", "网关密钥"); d.CreateKey() }},
		{title: "登录订阅", note: "供应商", icon: "额度", run: func() { d.Visit("03-Providers", ""); d.ChooseLogin() }},
		{title: "添加供应商", note: "API Key", icon: "plus", run: func() { d.Visit("03-Providers", ""); d.AddProvider() }},
		{title: "最近调用", note: "请求、响应与 HTTP 头", icon: "02-Requests", run: d.OpenRecentCalls},
		{title: "局域网共享", note: "网关 · LAN", icon: "Gateway", run: d.EditGatewayLAN},
		{title: "插件市场", note: "发现、安装和检查更新", icon: "插件", run: func() {
			d.Visit("Advanced", "插件")
			d.OpenPluginMarket()
		}},
		{title: "请求归档", note: "隐私与安全", icon: "Advanced", run: func() { d.FindSetting("隐私与安全", "请求归档") }},
		{title: "显示请求正文", note: "隐私与安全", icon: "Advanced", run: func() { d.FindSetting("隐私与安全", "显示请求正文") }},
		{title: "界面缩放", note: "通用设置", icon: "Advanced", run: func() { d.FindSetting("通用", "界面缩放") }},
		{title: "登录系统时启动 Relayouter", note: "开机自启 · 通用设置", icon: "Advanced", run: func() { d.FindSetting("通用", "登录系统时启动") }},
		{title: "退出 Relayouter", note: "Ctrl Q", icon: "collapse", run: func() { d.Win.Update(mygo.App.Quit) }},
		{title: "恢复默认窗口", note: "660 × 600", icon: "collapse", run: d.resetWindow},
		{title: "放大界面", note: "Ctrl +", icon: "up", run: func() { d.stepZoom(1) }},
		{title: "缩小界面", note: "Ctrl −", icon: "down", run: func() { d.stepZoom(-1) }},
		{title: "重置缩放", note: "Ctrl 0", icon: "collapse", run: func() { d.setZoom(100) }},
	}
	if !key.disabled.Library {
		actions = append(actions,
			command{title: "新建记忆", note: "资源库 · 记忆", icon: "记忆", run: func() {
				d.Visit("Library", "记忆")
				d.NewMemory()
			}},
			command{title: "Claude 插件", note: "资源库 · Claude Code", icon: "Claude 插件", run: func() { d.Visit("Library", "Claude 插件") }},
			command{title: "Pi 包", note: "资源库 · Pi packages", icon: "Pi 包", run: func() { d.Visit("Library", "Pi 包") }},
			command{title: "导出技能", note: "资源库 · ZIP", icon: "技能", run: d.ExportSkill},
			command{title: "检查技能更新", note: "资源库 · 技能", icon: "技能", run: func() {
				d.Visit("Library", "技能")
				d.CheckSkillUpdates()
			}},
		)
	}
	for _, v := range actions {
		if widgets.Matches(term, v.title) {
			results = append(results, v)
		} else if widgets.Matches(term, v.note) {
			hints = append(hints, v)
		}
	}
	if term != "" {
		if key.plugins != nil {
			for _, page := range *key.plugins {
				if widgets.Matches(term, page.Label(), page.Title, page.Key) {
					note := "插件页面"
					if page.Slot == "provider" {
						note = "插件面板 · 选择供应商"
					}
					results = append(results, command{title: page.Label(), note: note, icon: "插件", run: func() { d.OpenPlugin(page, nil, nil) }})
				}
			}
		}
		results = append(results, d.catalogCommands(key)...)
		results = append(results, hints...)
		results = append(results, command{title: "在请求记录中搜索", note: term, icon: "02-Requests", run: func() {
			q := d.Base()
			q.Search = term
			d.Requests(q)
		}})
		if !key.disabled.Sessions {
			results = append(results, command{title: "在会话标题和正文中搜索", note: term, icon: "Sessions", run: func() {
				d.ResetBookNavigation()
				d.RequestedSession, d.LinkedSession = "", nil
				d.Phrase = term
				d.EditBookSearch()
				d.Visit("Sessions", "")
			}})
		}
	}
	if term != d.source.term {
		d.cursor = 0
		d.results.ScrollTo(0, ui.Start)
	} else if d.cursor > 0 && d.cursor < len(d.matches) {
		// A catalog may have arrived while the user was moving through
		// the list. Keep the selected command under Enter.
		was := d.matches[d.cursor]
		for i, cmd := range results {
			if cmd.icon == was.icon && cmd.brand == was.brand && cmd.title == was.title && cmd.note == was.note {
				d.cursor = i
				d.results.ScrollIntoView(i)
				break
			}
		}
	}
	d.source, d.matches = key, results
	d.cursor = min(d.cursor, len(results)-1)
	return d.matches
}

func (d *desktop) commandPalette(c *ui.Context, height float32) {
	ui.DialogBase(c, &d.commands, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, .23))
		panel.Width(480).Padding(8).Background(widgets.Paper).Border(1, widgets.Line).Radius(12)
		search := widgets.SearchField(c, "find", &d.find, "查找模型、账号、会话或操作").Label("快速查找输入").Height(39).FontSize(15).PaddingX(12)
		if d.focusSearch {
			search.Focus()
			d.focusSearch = false
		}
		results := d.matchingCommands()
		before := d.cursor
		if panel.OverlayShortcut(0, ui.KeyDown) {
			d.cursor++
		}
		if panel.OverlayShortcut(0, ui.KeyUp) {
			d.cursor--
		}
		d.cursor = min(len(results)-1, max(0, d.cursor))
		if d.cursor != before {
			d.results.ScrollIntoView(d.cursor)
		}
		run := func(v command) {
			d.commands = false
			v.run()
		}
		search.OnSubmit(func() {
			// The last input and Enter can arrive before another frame.
			current := d.matchingCommands()
			run(current[d.cursor])
		})
		rows := min(len(results), 10, max(1, int(height*.55/35)))
		ui.List(c.Key("命令列表"), &d.results, len(results), func(i int) {
			v := results[i]
			b := widgets.Action(c, "打开 "+v.title, func() { run(v) }).KeepFocus().FillWidth().Height(35).PaddingX(10).Gap(10)
			if d.cursor == i {
				b.Background(widgets.Shade)
			}
			b.Children(func() {
				if v.brand != "" {
					widgets.Brand(c, v.brand, v.mark, 18)
				} else {
					widgets.Icon(c, v.icon, 16, widgets.Ink)
				}
				widgets.Tip(c, widgets.Flex(widgets.Label(c, v.title, 14, widgets.Ink)), v.title)
				widgets.Tip(c, widgets.Label(c, v.note, 12, widgets.Body).MaxWidth(180), v.note)
			})
		}).PaddingRight(widgets.ScrollGutter).FillWidth().Height(float32(rows * 35)).MarginY(6)
		widgets.Rule(c)
		widgets.Row(c, 27).PaddingX(9).Children(func() {
			widgets.Label(c, "↑ ↓  选择      Enter  打开", 12, widgets.Body)
			ui.Spacer(c)
			if d.Providers.Busy || d.Agents.Busy {
				widgets.Label(c, "正在读取本机目录…", 12, widgets.Body).MarginRight(15)
			}
			widgets.Label(c, "Esc  关闭", 12, widgets.Body)
		})
	})
}
