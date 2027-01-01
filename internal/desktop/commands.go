package desktop

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/connections"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/history"
	"github.com/yetone/magpie/relayouter/internal/desktop/resources"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

type commandState struct {
	keyNames              core.Dataset[[]widgets.Item]
	scope, hitTerm        string
	hits                  core.Dataset[history.SessionHits]
	hitBook               *history.Conversations
	commands, focusSearch bool
	find                  string
	cursor                int
	results               ui.ListState
	source                commandSource
	matches               []command
}

type commandSource struct {
	locale    string
	scope     string
	keyNames  *[]widgets.Item
	shelf     *resources.ResourceLibrary
	native    *resources.NativeCatalog
	works     *resources.ArtCollection
	hits      *history.SessionHits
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
	rank              int
	title, note, icon string
	brand, mark       string
	run               func()
}

func (d *desktop) openCommands() {
	d.HideKeyValues()
	core.DiscardData(&d.hits)
	core.DiscardData(&d.keyNames)
	d.commandState = commandState{commands: true, focusSearch: true}
	if !d.DisabledPages.Sessions {
		core.LoadData(d.Runtime, &d.Books, false, history.ReadSessions)
	}
	if !d.DisabledPages.Library {
		core.LoadData(d.Runtime, &d.Shelf, false, resources.ReadLibrary)
		core.LoadData(d.Runtime, &d.Works, false, resources.ReadWorks)
	}
	d.LoadPluginPages(false)
	core.LoadData(d.Runtime, &d.keyNames, false, func(ctx context.Context) (*[]widgets.Item, error) {
		keys, err := access.List()
		if err != nil {
			return nil, err
		}
		var names []widgets.Item
		for _, key := range keys {
			if key.Name != "" {
				names = append(names, widgets.Item{ID: key.ID, Name: key.Name})
			}
		}
		return &names, ctx.Err()
	})
	core.LoadData(d.Runtime, &d.Agents, false, connections.ReadAgents)
	core.LoadData(d.Runtime, &d.Providers, false, connections.ReadProviders)
}

func (d *desktop) chooseModel() {
	if !d.canOpenPanel() {
		d.OpenAgent("")
		return
	}
	d.Win.Update(func() { d.openPanel(true, nil) })
}

var morePages = []entry{
	{"01-Usage", "额度", "Quota  配额 / 余量", "额度"}, {"01-Usage", "上下文", "Context", "上下文"},
	{"01-Usage", "会话分析", "会话用量  Sessions", "会话"},
	{"02-Requests", "请求记录", "用量 → Requests", ""},
	{"02-Requests", "脱敏规则", "请求脱敏  敏感词 / 掩码", "脱敏规则"},
	{"02-Requests", "测试脱敏", "网关 → 本机测试", "测试脱敏"}, {"Advanced", "本机偏好", "通用设置", "本机偏好"},
	{"Advanced", "会话权限", "Permissions", "会话权限"},
	{"Library", "MCP 服务", "MCP", "MCP 服务"}, {"Library", "技能", "Skills", "技能"},
	{"Library", "记忆", "Memory", "记忆"}, {"Library", "项目", "Projects", "项目"},
	{"Library", "资源回收站", "Trash", "回收站"},
	{"Sessions", "会话回收站", "Trash", "回收站"},
}

// Page subtitles also serve as search aliases. Show the localized
// destination on secondary pages while retaining those original aliases.
func (v entry) commandNote() string {
	if i18n.Lang() == "zh" {
		return v.subtitle
	}
	for _, parent := range navigation {
		if parent.id == primarySection(v.id, v.sub) && parent.sub != "插件" {
			if v.sub == "插件" || parent == v {
				return ""
			}
			return parent.label()
		}
	}
	return ""
}

func (d *desktop) matchingCommands() []command {
	term := strings.TrimSpace(d.find)
	if d.scope == "会话" && d.DisabledPages.Sessions || d.scope == "资源" && d.DisabledPages.Library {
		d.scope = ""
	}
	key := commandSource{term: term, scope: d.scope, locale: i18n.Lang(), agents: d.Agents.Data, providers: d.Providers.Data,
		reveal: d.Options.RevealAccounts, plugins: d.PluginPages.Data, disabled: d.DisabledPages, hits: d.commandHits(term)}
	key.keyNames = d.keyNames.Data
	if key.keyNames == nil && d.Gate.Data != nil && !d.Gate.Stale {
		key.keyNames = &d.Gate.Data.Keys
	}
	if !key.disabled.Library {
		if !d.Works.Stale {
			key.works = d.Works.Data
		}
		if !d.Shelf.Stale && !d.Shelf.Busy {
			key.shelf = d.Shelf.Data
			if d.scope == "" && term != "" || d.scope == "资源" {
				key.native = d.NativeCatalog(key.shelf)
			}
		}
	}
	if book := d.Books.Data; book != nil && !d.Books.Stale && !key.disabled.Sessions {
		book.IncludeSearchHits(key.hits)
		key.book, key.bookSize = book, len(book.Items)
	}
	if d.matches != nil && d.source == key {
		return d.matches
	}
	f := newCommandFinder(term, d.scope)
	if d.scope == "" {
		for _, pages := range [][]entry{navigation, providerTabs[1:], gatewayTabs[1:], morePages} {
			for _, v := range pages {
				if !key.disabled.Hides(v.id, v.sub) {
					f.builtin(command{title: v.name, note: v.commandNote(), icon: v.icon(), run: func() { d.openEntry(v) }}, v.subtitle)
				}
			}
		}
		d.actionCommands(f)
		if raw, ok := strings.CutPrefix(term, "#"); ok {
			if route, err := strconv.ParseInt(raw, 10, 64); err == nil && route > 0 {
				f.results = append(f.results, command{title: i18n.T("查看请求路由") + " " + term, note: i18n.T("全部时间的关联请求"), icon: "请求路由", rank: 110, run: func() {
					q := d.Base()
					q.Route, q.Period = route, usage.All
					d.Requests(q)
				}})
			}
		}
	}
	if term != "" || d.scope != "" {
		if f.includes("设置") {
			d.settingCommands(f)
		}
		if f.includes("连接") || f.includes("模型") {
			d.connectionCommands(f, key)
		}
		if f.includes("资源") {
			d.resourceCommands(f, key)
		}
		if f.includes("会话") {
			d.conversationCommands(f, key)
		}
	}
	results := f.results
	if len(results) == 0 && len(f.near) > 0 {
		results = f.near
	}
	if term != "" {
		slices.SortStableFunc(results, func(a, b command) int { return b.rank - a.rank })
	}
	if term != "" && d.scope == "" {
		results = append(results, command{title: i18n.T("在请求记录中搜索"), note: term, icon: "02-Requests", run: func() {
			q := d.Base()
			q.Search = term
			d.Requests(q)
		}})
	}
	if term != "" && f.includes("会话") && !key.disabled.Sessions {
		results = append(results, command{title: i18n.T("在会话标题和正文中搜索"), note: term, icon: "Sessions", run: func() {
			d.ResetBookNavigation()
			d.RequestedSession, d.LinkedSession = "", nil
			d.Phrase = term
			d.EditBookSearch()
			d.Visit("Sessions", "")
		}})
	}
	if term != d.source.term || d.scope != d.source.scope || key.locale != d.source.locale {
		d.cursor = 0
		d.results.ScrollTo(0, ui.Start)
	} else if d.cursor > 0 && d.cursor < len(d.matches) {
		// Keep the selected item under Enter when a catalog arrives.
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
	d.cursor = max(0, min(d.cursor, len(results)-1))
	return results
}

func (d *desktop) actionCommands(f *commandFinder) {
	actions := []command{
		{title: "切换模型", note: "Agent 与推理强度", icon: "model", run: d.chooseModel},
		{title: "全局备用模型", note: "上游故障转交顺序", icon: "路由组", run: d.EditGlobalFallbacks},
		{title: "全局模型显隐", note: "在所有 Agent 中隐藏或恢复模型", icon: "Agents", run: d.EditGlobalAgentModels},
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
		{title: "插件市场", note: "发现、安装和检查更新", icon: "插件", run: func() {
			d.Visit("Advanced", "插件")
			d.OpenPluginMarket()
		}},
		{title: "退出 Relayouter", note: "Ctrl Q", icon: "collapse", run: func() { d.Win.Update(mygo.App.Quit) }},
		{title: "恢复默认窗口", note: "660 × 600", icon: "collapse", run: d.resetWindow},
		{title: "放大界面", note: "Ctrl +", icon: "up", run: func() { d.stepZoom(1) }},
		{title: "缩小界面", note: "Ctrl −", icon: "down", run: func() { d.stepZoom(-1) }},
		{title: "重置缩放", note: "Ctrl 0", icon: "collapse", run: func() { d.setZoom(100) }},
	}
	if !d.DisabledPages.Groups {
		actions = append(actions, command{title: "路由组管理", note: "排序、批量移除、自动发现、等待与限流", icon: "路由组", run: d.OpenGroupManager})
		actions = append(actions, command{title: "从模板新建路由组", note: "动态路由、跨供应商备用、套餐优先等", icon: "路由组", run: func() {
			d.Visit("03-Providers", "路由组")
			d.OpenGroupTemplates()
		}})
	}
	if !d.DisabledPages.Library {
		actions = append(actions,
			command{title: "新建记忆", note: "资源库 → 记忆", icon: "记忆", run: func() {
				d.Visit("Library", "记忆")
				d.NewMemory()
			}},
			command{title: "Claude 插件", note: "资源库 → Claude Code", icon: "Claude 插件", run: func() { d.Visit("Library", "Claude 插件") }},
			command{title: "Pi 包", note: "资源库 → Pi packages", icon: "Pi 包", run: func() { d.Visit("Library", "Pi 包") }},
			command{title: "导出技能", note: "资源库 → ZIP", icon: "技能", run: d.ExportSkill},
			command{title: "检查技能更新", note: "资源库 → 技能", icon: "技能", run: func() {
				d.Visit("Library", "技能")
				d.CheckSkillUpdates()
			}},
		)
	}
	for _, v := range actions {
		if v.title == "退出 Relayouter" {
			// Never offer Quit on a partial match, in any language.
			if f.term != "退出" && f.term != "退出 relayouter" && !strings.EqualFold(f.term, i18n.T("退出")) && !strings.EqualFold(f.term, i18n.T(v.title)) {
				continue
			}
		}
		f.builtin(v)
	}
}

func (d *desktop) commandPalette(c *ui.Context, height float32) {
	ui.DialogBase(c, &d.commands, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, .23))
		panel.Width(480).Padding(8).Background(widgets.Paper).Border(1, widgets.Line).Radius(12)
		search := widgets.SearchField(c, "find", &d.find, "搜索名称、模型、设置或项目，可用空格组合关键词").Label(i18n.T("快速查找输入")).Height(39).FontSize(15).PaddingX(12)
		if d.focusSearch {
			search.Focus()
			d.focusSearch = false
		}
		padding, gap := float32(6), float32(4)
		if wideLabels() {
			padding, gap = 4, 2
		}
		ui.Row(c).FillWidth().Wrap().Gap(gap).Padding(5, 3).Children(func() {
			for _, scope := range []string{"", "连接", "模型", "资源", "会话", "设置"} {
				if scope == "资源" && d.DisabledPages.Library || scope == "会话" && d.DisabledPages.Sessions {
					continue
				}
				title := widgets.Fallback(scope, "全部")
				if scope == "连接" {
					title = "供应商与 Agent"
				}
				if scope == "资源" {
					title = "资源与作品"
				}
				button := widgets.Action(c, "查找范围 "+widgets.Fallback(scope, "全部"), func() { d.scope = scope; d.focusSearch = true }).KeepFocus().Height(27).PaddingX(padding)
				if i18n.Lang() != "zh" {
					button.Label(i18n.T(title))
				}
				if scope == d.scope {
					button.Background(widgets.Shade)
				}
				button.Children(func() {
					label := widgets.Label(c, title, 13, widgets.Body)
					if scope == d.scope {
						label.TextColor(widgets.Ink).FontWeight(600)
					}
				})
			}
		})
		widgets.Rule(c)
		results := d.matchingCommands()
		before := d.cursor
		if panel.OverlayShortcut(0, ui.KeyDown) {
			d.cursor++
		}
		if panel.OverlayShortcut(0, ui.KeyUp) {
			d.cursor--
		}
		d.cursor = max(0, min(len(results)-1, d.cursor))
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
			if len(current) > 0 {
				run(current[d.cursor])
			}
		})
		if len(results) == 0 {
			widgets.Row(c, 68).PaddingX(12).Children(func() {
				ui.Text(c, i18n.T("当前范围内没有匹配项，试试更短的关键词或切换到全部")).FillWidth().Font(c.Theme().Font).FontSize(13).TextColor(widgets.Body)
			})
		}
		words := commandWords(strings.ToLower(d.source.term))
		rows := min(len(results), 10, max(1, int((height-204)/35)))
		ui.List(c.Key("命令列表"), &d.results, len(results), func(i int) {
			v := results[i]
			b := widgets.Action(c.Key(i), "打开 "+v.title, func() { run(v) }).KeepFocus().FillWidth().Height(35).PaddingX(10).Gap(10)
			if i18n.Lang() != "zh" {
				b.Label(v.title)
			}
			if d.cursor == i {
				b.Background(widgets.Shade)
			}
			b.Children(func() {
				if v.brand != "" {
					widgets.Brand(c, v.brand, v.mark, 18)
				} else {
					widgets.Icon(c, v.icon, 16, widgets.Ink)
				}
				widgets.RawTip(c, widgets.Flex(commandLabel(c, v.title, words, 14, widgets.Ink)), v.title)
				widgets.RawTip(c, commandLabel(c, v.note, words, 12, widgets.Body).MaxWidth(180), v.note)
			})
		}).PaddingRight(widgets.ScrollGutter).FillWidth().Height(float32(rows * 35)).MarginY(6)
		widgets.Rule(c)
		widgets.Row(c, 27).PaddingX(9).Children(func() {
			widgets.Label(c, "↑ ↓  选择      Enter  打开", 12, widgets.Body)
			status := i18n.F("%d 项", len(results))
			switch {
			case d.hits.Busy:
				status = "正在查找正文…"
			case d.hits.Issue != "":
				status = "正文查找失败"
			case d.hits.Data != nil:
				status = d.hits.Data.Status
			case d.Providers.Busy || d.Agents.Busy || d.Shelf.Busy || d.Books.Busy || d.Works.Busy:
				status = "正在读取本机目录…"
			}
			widgets.Tip(c, widgets.Flex(widgets.Label(c, status, 12, widgets.Body)).TextAlign(ui.End).MarginLeft(8).MarginRight(15), status)
			widgets.Label(c, "Esc  关闭", 12, widgets.Body)
		})
	})
}
