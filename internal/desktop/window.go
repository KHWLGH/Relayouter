package desktop

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type entry struct {
	id, name, subtitle, sub string
}

// The rail and the top bar share the same nine destinations. Subpages
// also appear by name in quick search.
var navigation = []entry{
	{"01-Usage", "用量概览", "USAGE", ""},
	{"Agents", "Agents", "WORKSPACE", ""},
	{"03-Providers", "供应商", "PROVIDERS", ""},
	{"Sessions", "会话", "SESSIONS", ""},
	{"Library", "资源库", "LIBRARY", ""},
	{"Artifacts", "作品", "ARTIFACTS", ""},
	{"Gateway", "网关", "GATEWAY", ""},
	{"Advanced", "插件", "PLUGINS", "插件"},
	{"Advanced", "设置", "SETTINGS", "Magpie 设置"},
}

var gatewayTabs = []entry{
	{"Gateway", "网关状态", "Gateway", ""},
	{"Gateway", "网关密钥", "API Keys", "网关密钥"},
	{"02-Requests", "请求路由", "Routing", "请求路由"},
	{"02-Requests", "脱敏记录", "Masking", "脱敏记录"},
}

func (d *desktop) maskingPage() bool {
	return d.Section == "02-Requests" && (d.Sub == "脱敏记录" || d.Sub == "脱敏规则" || d.Sub == "测试脱敏")
}

var providerTabs = []entry{
	{"03-Providers", "供应商列表", "Providers", ""},
	{"03-Providers", "路由组", "Groups", "路由组"},
}

func (v entry) icon() string {
	if widgets.Icons[v.sub] != nil {
		return v.sub
	}
	return v.id
}

func (v entry) label() string {
	if v.id == "01-Usage" {
		return "用量"
	}
	return v.name
}

func (v entry) beginsGroup() bool {
	return v.id == "Gateway" || v.sub == "Magpie 设置"
}

// Request history keeps its own filters and scroll state. Its list and
// inspector belong to Usage, while live routing and masking belong to Gateway.
func (d *desktop) primarySection() string {
	if d.Section == "02-Requests" {
		if d.Sub == "" {
			return "01-Usage"
		}
		return "Gateway"
	}
	return d.Section
}

func (d *desktop) active(v entry) bool {
	if v.id == "Advanced" {
		return d.Section == v.id && (v.sub == "插件") == (d.Sub == "插件")
	}
	return v.id == d.primarySection()
}

func (d *desktop) openEntry(v entry) {
	if v.id == "02-Requests" && v.sub == "" {
		d.SelectTab("请求")
		return
	}
	if v.id == "Sessions" {
		d.RequestedSession = ""
		d.LinkedSession = nil
	}
	if v.id == "01-Usage" {
		d.SelectTab(widgets.Fallback(v.sub, "概览"))
		if v.sub == "" || v.sub == "概览" {
			d.OpenPluginReplacement("usage")
		}
		return
	}
	if v.sub == "Magpie 设置" {
		d.OpenSettings("")
		return
	}
	d.Visit(v.id, v.sub)
	// Entering the native page first makes a failed or dismissed plugin
	// recoverable. Deep links, subpages and Back retain their exact target.
	switch {
	case v.id == "Sessions" && v.sub == "":
		d.OpenPluginReplacement("sessions")
	case v.id == "Library" && v.sub == "":
		d.OpenPluginReplacement("library")
	case v.id == "02-Requests" && v.sub == "请求路由":
		d.OpenPluginReplacement("routing")
	}
}

func (d *desktop) view(c *ui.Context) {
	d.applyZoom(c)
	w, h := c.Size()
	c.SetTheme(widgets.WindowTheme)
	d.shortcuts(c)
	width := float32(0)
	d.ContentHeight = h - widgets.CaptionHeight
	if d.railCollapsed(w) {
		d.ContentHeight -= topNavHeight
	} else {
		width = sidebarMin
	}
	available := w - width
	padding := min(widgets.Tokens.Sizes.PagePadding, max(12, (available-380)*.06))
	d.ContentWidth = available - 2*padding
	ui.Column(c).Fill().Background(widgets.Paper).Font(widgets.Tokens.Font.En).TextColor(widgets.Ink).FontSize(widgets.Tokens.Type.Body).Children(func() {
		d.caption(c, width)
		if width == 0 {
			d.topNavigation(c, w)
		}
		ui.Row(c).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
			if width > 0 {
				d.sidebar(c, width, d.ContentHeight)
			}
			widgets.Flex(ui.Column(c)).FillHeight().PaddingX(padding).Children(func() {
				d.header(c, d.ContentWidth)
				if d.primarySection() == "01-Usage" {
					d.usagePage(c, d.ContentWidth)
				} else {
					widgets.Rule(c)
					d.workView(c)
				}
			})
		})
		d.overlays(c, h)
	})
}

func (d *desktop) ledgerAction() (func(), string, string) {
	refresh, tip, glyph := d.Refresh, "刷新本机账本   ·   右键设置自动刷新", "refresh"
	if d.Refreshing {
		refresh, tip, glyph = d.cancelIndex, d.refreshStage+" · 点击取消", ""
	} else if d.RefreshError != "" || d.ReadError != "" {
		refresh, tip = d.retryLedger, widgets.Fallback(d.ReadError, d.RefreshError)
	}
	return refresh, tip, glyph
}

const topNavHeight = 36

func (d *desktop) navButton(c *ui.Context, v entry, title string, icon bool, width, height float32) ui.Element {
	b := widgets.Action(c, "导航 "+v.name, func() { d.openEntry(v) }).Label(v.name).Size(width, height).Shrink(0).Gap(6)
	active := d.active(v)
	color := widgets.Body
	if active {
		b.Background(widgets.Ink)
		color = widgets.Reverse
	} else if b.Hovered() {
		b.Background(widgets.Line)
		color = widgets.Ink
	}
	return b.Children(func() {
		if icon {
			widgets.Icon(c, v.icon(), 16, color)
		}
		label := widgets.Label(c, title, 13, color)
		if active {
			label.FontWeight(650)
		}
	})
}

func (d *desktop) topNavigation(c *ui.Context, width float32) {
	// Keep every label visible down to the minimum window width.
	symbols := width >= 764
	slot := min(float32(100), (width-32-2*17-3*16)/float32(len(navigation)))
	if !symbols {
		slot = min(68, slot)
	}
	widgets.Row(c, topNavHeight).PaddingX(12).Background(widgets.Rail).Children(func() {
		ui.Spacer(c)
		for _, v := range navigation {
			if d.DisabledPages.Hides(v.id, v.sub) {
				continue
			}
			if v.beginsGroup() {
				ui.Box(c).Size(1, 14).Background(widgets.Line).MarginX(8)
			}
			title, w := v.label(), slot
			if len([]rune(title)) > 2 {
				w += 16
			}
			d.navButton(c, v, title, symbols, w, 28)
		}
		ui.Spacer(c)
	})
}

func (d *desktop) sidebar(c *ui.Context, width, h float32) {
	ui.Column(c).Width(width).FillHeight().Shrink(0).Background(widgets.Rail).PaddingX(8).Children(func() {
		ui.Box(c).Absolute().Right(0).Top(0).Bottom(0).Width(1).Background(widgets.Line)
		space := min(float32(19), max(6, (h-400)/8))
		step := min(float32(40), (h-2*space-44)/float32(len(navigation)))
		for _, v := range navigation {
			if d.DisabledPages.Hides(v.id, v.sub) {
				continue
			}
			if v.sub == "Magpie 设置" {
				ui.Spacer(c)
			}
			if v.beginsGroup() {
				widgets.Row(c, space).PaddingX(10).Children(func() { widgets.Rule(c) })
			}
			widgets.Row(c, step).Children(func() {
				d.navButton(c, v, v.label(), true, width-16, step-3).Justify(ui.Start).PaddingX(11).Gap(10)
			})
		}
		refresh, tip, glyph := d.ledgerAction()
		title := "同步账本"
		if d.Refreshing {
			title, glyph = "取消同步", "close"
		} else if d.RefreshError != "" || d.ReadError != "" {
			title = "重试同步"
		} else if d.Page != nil {
			title = d.Page.Updated.Local().Format("15:04:05")
		}
		widgets.Tip(c, widgets.Action(c, "刷新本机账本", refresh).FillWidth().Height(38).Gap(10).PaddingX(11).PopoverMenu(d.refreshMenu), tip).Children(func() {
			widgets.Icon(c, glyph, 15, widgets.Body)
			widgets.Label(c, title, 12, widgets.Body)
		})
	})
}

func (d *desktop) header(c *ui.Context, width float32) {
	section := d.primarySection()
	if section == "01-Usage" {
		d.usageHeader(c, width)
		return
	}
	if section == "Advanced" && d.Sub == "插件" {
		widgets.Row(c, 46).Gap(6).Children(func() {
			d.PluginTabs(c)
			ui.Spacer(c)
			d.workspaceActions(c)
		})
		return
	}
	if section == "Gateway" || section == "03-Providers" {
		tabs := gatewayTabs
		if section == "03-Providers" {
			tabs = providerTabs
		}
		wrap := false
		if d.Sub == "请求路由" && !d.RouteContext {
			_, replacement := d.PluginReplacement("routing")
			wrap = !d.Live && width < 730 || replacement && width < 562
		}
		widgets.Row(c, 46).Gap(6).Children(func() {
			for _, tab := range tabs {
				if d.DisabledPages.Hides(tab.id, tab.sub) {
					continue
				}
				if tab.sub == "脱敏记录" {
					widgets.TabControl(c, tab.name, "请求脱敏", d.maskingPage(), func() { d.openEntry(tab) })
				} else {
					widgets.TabButton(c, tab.name, d.Section == tab.id && d.Sub == tab.sub, func() { d.openEntry(tab) })
				}
			}
			if !wrap {
				ui.Spacer(c)
				d.workspaceActions(c)
			}
		})
		if wrap {
			widgets.Row(c, 38).PaddingBottom(4).Children(func() {
				ui.Spacer(c)
				d.workspaceActions(c)
			})
		}
		return
	}
	widgets.Row(c, 46).Children(func() {
		for _, item := range navigation {
			if !d.active(item) {
				continue
			}
			title := item.name
			if d.Section == "Library" && d.Sub == "回收站" {
				title = "资源回收站"
			} else if d.Section == "Sessions" && d.Sub != "" {
				title = d.Sub
			}
			widgets.Label(c, title, widgets.Tokens.Type.Title, widgets.Ink).LetterSpacing(-.7).FontWeight(740)
			break
		}
		ui.Spacer(c)
		d.workspaceActions(c)
	})
}

// Read the OS setting on entry or focus so changes in Task Manager are
// reflected here without querying the registry on every frame.
func (d *desktop) refreshLoginItem() {
	if d.Win != nil && d.Section == "Advanced" && d.Sub != "插件" {
		d.openAtLogin = mygo.App.OpenAtLogin()
	}
}

func (d *desktop) localToggle(c *ui.Context, title string, off *bool) {
	widgets.SwitchRow(c, title, !*off, false, func(enabled bool) {
		*off = !enabled
		d.SavePreferences()
	})
}
