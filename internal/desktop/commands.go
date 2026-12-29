package desktop

import (
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type commandState struct {
	commands, focusSearch bool
	find                  string
	cursor                int
	results               ui.ListState
}

type command struct {
	title, note, icon string
	run               func()
}

func (d *desktop) openCommands() {
	d.commandState = commandState{commands: true, focusSearch: true}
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
	var results []command
	for _, pages := range [][]entry{navigation, morePages} {
		for _, v := range pages {
			if widgets.Matches(term, v.name, v.subtitle) {
				results = append(results, command{v.name, v.subtitle, v.icon(), func() { d.openEntry(v) }})
			}
		}
	}
	for _, v := range []command{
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
		if widgets.Matches(term, v.title, v.note) {
			results = append(results, v)
		}
	}
	if term != "" {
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
	return results
}

func (d *desktop) commandPalette(c *ui.Context, height float32) {
	ui.DialogBase(c, &d.commands, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, .23))
		panel.Width(480).Padding(8).Background(widgets.Paper).Border(1, widgets.Line).Radius(12)
		search := widgets.SearchField(c, "find", &d.find, "查找页面、操作，或搜索请求与会话").Label("快速查找输入").Height(39).FontSize(15)
		if d.focusSearch {
			search.Focus()
			d.focusSearch = false
		}
		if search.Changed() {
			d.cursor = 0
			d.results.ScrollTo(0, ui.Start)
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
		run := func(i int) {
			d.commands = false
			results[i].run()
		}
		search.OnSubmit(func() { run(d.cursor) })
		ui.List(c.Key("命令列表"), &d.results, len(results), func(i int) {
			v := results[i]
			b := widgets.Action(c, "打开 "+v.title, func() { run(i) }).KeepFocus().FillWidth().Height(35).PaddingX(10).Gap(10)
			if d.cursor == i {
				b.Background(widgets.Shade)
			}
			b.Children(func() {
				widgets.Icon(c, v.icon, 16, widgets.Ink)
				widgets.Label(c, v.title, 14, widgets.Ink)
				ui.Spacer(c)
				widgets.Label(c, v.note, 12, widgets.Body).MaxWidth(180)
			})
		}).FillWidth().Height(min(float32(len(results)*35), height*.55, 350)).MarginY(6)
		widgets.Rule(c)
		widgets.Row(c, 27).PaddingX(9).Children(func() {
			widgets.Label(c, "↑ ↓  选择      Enter  打开", 12, widgets.Body)
			ui.Spacer(c)
			widgets.Label(c, "Esc  关闭", 12, widgets.Body)
		})
	})
}
