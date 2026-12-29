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
	term      string
	agents    *connections.AgentCatalog
	providers *connections.ProviderCatalog
	book      *history.Conversations
	bookSize  int
	reveal    bool
}

type command struct {
	title, note, icon string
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
	{"01-Usage", "会话用量", "Sessions", "会话"},
	{"Advanced", "测试脱敏", "Privacy", "脱敏"}, {"Advanced", "本机偏好", "Appearance", "本机偏好"},
	{"Advanced", "会话权限", "Permissions", "会话权限"}, {"Advanced", "备份与恢复", "Backup", "备份"},
	{"Advanced", "运行诊断", "Diagnostics", "诊断"},
	{"Library", "MCP 服务", "MCP", "MCP 服务"}, {"Library", "技能", "Skills", "技能"},
}

// Keep the palette local. Only the chosen command can start a ledger
// query, a transcript search or a network-backed refresh.
func (d *desktop) matchingCommands() []command {
	term := strings.TrimSpace(d.find)
	key := commandSource{term: term, agents: d.Agents.Data, providers: d.Providers.Data, reveal: d.Options.RevealAccounts}
	key.plugins = d.PluginPages.Data
	if book := d.Books.Data; book != nil && !d.Books.Stale {
		key.book, key.bookSize = book, len(book.Items)
	}
	if d.matches != nil && d.source == key {
		return d.matches
	}
	var results []command
	for _, pages := range [][]entry{navigation, morePages} {
		for _, v := range pages {
			if widgets.Matches(term, v.name, v.subtitle) {
				results = append(results, command{v.name, v.subtitle, v.icon(), func() { d.openEntry(v) }})
			}
		}
	}
	var hints []command
	for _, v := range []command{
		{"切换模型", "Agent 与推理强度", "model", d.chooseModel},
		{"全局备用模型", "上游故障转交顺序", "路由组", d.EditGlobalFallbacks},
		{"查找会话窗口", "上下文", "Sessions", func() {
			d.Navigate(core.Location{Section: "01-Usage", Tab: "上下文", Query: d.Base()})
			d.ContextJump = "会话窗口"
			d.FocusContextSearch = true
		}},
		{"查看失败请求", "请求", "02-Requests", func() {
			q := d.Base()
			q.Outcome = "failed"
			d.Requests(q)
		}},
		{"复制网关地址", "OpenAI", "copy", func() { d.CopyText(gateway.URL() + "/v1") }},
		{"托盘设置", "固定账号与额度窗口", "tray", func() { d.OpenSettings("托盘") }},
		{"主题与字体", "外观", "sun", func() { d.OpenSettings("通用") }},
		{"新建网关密钥", "网关", "网关密钥", func() { d.Visit("Gateway", "网关密钥"); d.CreateKey() }},
		{"登录订阅", "供应商", "额度", func() { d.Visit("03-Providers", ""); d.ChooseLogin() }},
		{"添加供应商", "API Key", "plus", func() { d.Visit("03-Providers", ""); d.AddProvider() }},
		{"退出 Relayouter", "Ctrl Q", "collapse", func() { d.Win.Update(mygo.App.Quit) }},
		{"恢复默认窗口", "660 × 600", "collapse", d.resetWindow},
		{"放大界面", "Ctrl +", "up", func() { d.stepZoom(1) }},
		{"缩小界面", "Ctrl −", "down", func() { d.stepZoom(-1) }},
		{"重置缩放", "Ctrl 0", "collapse", func() { d.setZoom(100) }},
	} {
		if widgets.Matches(term, v.title) {
			results = append(results, v)
		} else if widgets.Matches(term, v.note) {
			hints = append(hints, v)
		}
	}
	if term != "" {
		if key.plugins != nil {
			for _, page := range *key.plugins {
				if page.Slot != "provider" && widgets.Matches(term, page.Label(), page.Title, page.Key) {
					results = append(results, command{page.Label(), "插件页面", "插件", func() { d.OpenPlugin(page, nil, nil) }})
				}
			}
		}
		results = append(results, d.catalogCommands(key)...)
		results = append(results, hints...)
		results = append(results,
			command{"在请求记录中搜索", term, "02-Requests", func() {
				q := d.Base()
				q.Search = term
				d.Requests(q)
			}},
			command{"在会话标题和正文中搜索", term, "Sessions", func() {
				d.ResetBookNavigation()
				d.RequestedSession, d.LinkedSession = "", nil
				d.Phrase = term
				d.EditBookSearch()
				d.Visit("Sessions", "")
			}},
		)
	}
	if term != d.source.term {
		d.cursor = 0
		d.results.ScrollTo(0, ui.Start)
	} else if d.cursor > 0 && d.cursor < len(d.matches) {
		// A catalog may have arrived while the user was moving through
		// the list. Keep the selected command under Enter.
		was := d.matches[d.cursor]
		for i, cmd := range results {
			if cmd.icon == was.icon && cmd.title == was.title && cmd.note == was.note {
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
				widgets.Icon(c, v.icon, 16, widgets.Ink)
				widgets.Tip(c, widgets.Flex(widgets.Label(c, v.title, 14, widgets.Ink)), v.title)
				widgets.Tip(c, widgets.Label(c, v.note, 12, widgets.Body).MaxWidth(180), v.note)
			})
		}).FillWidth().Height(float32(rows * 35)).MarginY(6)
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
