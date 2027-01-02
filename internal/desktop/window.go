package desktop

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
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
	{"Gateway", "模型列表", "Gateway models", "模型列表"},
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
	return primarySection(d.Section, d.Sub)
}

func primarySection(section, sub string) string {
	if section == "02-Requests" {
		if sub == "" {
			return "01-Usage"
		}
		return "Gateway"
	}
	return section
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
	width := d.sidebarWidth(w)
	d.ContentHeight = h - widgets.CaptionHeight
	if width == 0 {
		d.ContentHeight -= topNavHeight
	}
	available := w - width
	padding := min(widgets.Tokens.Sizes.PagePadding, max(12, (available-410)*.06))
	d.ContentWidth = available - 2*padding
	ui.Column(c).Fill().Background(widgets.Paper).Font(widgets.Tokens.Font.En).TextColor(widgets.Ink).FontSize(widgets.Tokens.Type.Body).Children(func() {
		d.caption(c, width)
		if width == 0 {
			d.topNavigation(c, w)
		}
		ui.Row(c).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
			if width > 0 {
				d.sidebar(c, d.ContentHeight)
			}
			widgets.Flex(ui.Column(c)).FillHeight().PaddingX(padding).Children(func() {
				d.header(c, d.ContentWidth)
				if d.primarySection() == "01-Usage" {
					d.usagePage(c, d.ContentWidth)
				} else {
					d.workView(c)
				}
			})
		})
		d.overlays(c, h)
	})
	d.TrackResourceReview(d.Dialog != nil)
}

func (d *desktop) ledgerAction() (func(), string, string) {
	refresh, tip, glyph := d.Refresh, "刷新本机账本，右键设置自动刷新", "refresh"
	if d.Refreshing {
		refresh, tip, glyph = d.cancelIndex, i18n.T(d.refreshStage)+i18n.T("，点击取消"), ""
	} else if d.RefreshError != "" || d.ReadError != "" {
		refresh, tip = d.retryLedger, widgets.Fallback(d.ReadError, d.RefreshError)
	} else if d.Page != nil && !d.Page.Updated.IsZero() {
		tip = i18n.T(tip) + "\n" + i18n.T("上次同步") + " " + d.Page.Updated.Local().Format("15:04:05")
	}
	return refresh, tip, glyph
}

const topNavHeight = 36

// In these locales, a row of labels needs more space than the short
// Chinese captions. Keep the vertical budget for forms and lists when
// the user has enough horizontal space.
func wideLabels() bool {
	switch i18n.Lang() {
	case "en", "de", "ja", "ko":
		return true
	}
	return false
}

func (d *desktop) navButton(c *ui.Context, v entry, icon, vertical, text bool, size float32) ui.Element {
	b := widgets.Action(c, "导航 "+v.name, func() { d.openEntry(v) }).Label(i18n.T(v.name)).Shrink(0)
	if !text {
		widgets.Tip(c, b, v.name)
	}
	active := d.active(v)
	color := widgets.Body
	if active {
		color = widgets.SelectedInk
		b.Background(widgets.SelectedFill)
	} else if b.Hovered() {
		color = widgets.Ink
		b.Background(widgets.Rail.Mix(widgets.Ink, .07))
	}
	return b.Children(func() {
		if v.sub == "Magpie 设置" && d.Updates.Badge() {
			ui.Box(c).Absolute().Top(4).Right(3).Size(6, 6).Radius(3).Background(ui.Hex("#de653b")).IgnoreInput(true)
		}
		var layout ui.Element
		symbol := float32(16)
		if vertical {
			layout = ui.Column(c).Gap(2)
			symbol = 18
		} else {
			layout = ui.Row(c).Gap(4)
		}
		layout.AlignItems(ui.Center).Children(func() {
			if icon {
				widgets.Icon(c, v.icon(), symbol, color)
			}
			if !text {
				return
			}
			label := widgets.Label(c, v.label(), size, color)
			if active {
				label.FontWeight(700)
			}
		})
	})
}

func (d *desktop) topNavigation(c *ui.Context, width float32) {
	// The labels are very different lengths in e.g. German and Japanese.
	// Budget for the actual visible tabs. At the smallest sizes, keep every
	// destination one click away with tooltips and full accessible names.
	sizes := make([]float32, len(navigation))
	var space, count float32
	size, margin, inset := float32(13), float32(8), float32(5)
	if wideLabels() && width < 660 {
		size, margin, inset = 12, 4, 4
	}
	for {
		space, count = width-28, 0
		for i, v := range navigation {
			if d.DisabledPages.Hides(v.id, v.sub) {
				continue
			}
			if v.beginsGroup() {
				space -= 1 + 2*margin
			}
			w, _ := c.MeasureText(0, ui.Span{Text: i18n.T(v.label()), Font: c.Theme().Font, Size: size, Weight: 700})
			sizes[i] = max(31, w+2*inset)
			space -= sizes[i]
			count++
		}
		if space >= 0 || size == 11 {
			break
		}
		size, margin, inset = 11, 4, 3
	}
	symbols, text := space >= count*27, space >= 0
	if symbols {
		space -= count * 20
	}
	padding := min(float32(30), max(0, space)/max(1, count))
	widgets.Row(c, topNavHeight).PaddingX(12).Background(widgets.Rail).Children(func() {
		ui.Spacer(c)
		for i, v := range navigation {
			if sizes[i] == 0 {
				continue
			}
			if v.beginsGroup() {
				ui.Box(c).Size(1, 14).Background(widgets.Line).MarginX(margin)
			}
			w := sizes[i] + padding
			if !text {
				w = min(72, (width-62)/count)
			} else if symbols {
				w += 20
			}
			d.navButton(c, v, symbols || !text, false, text, size).Size(w, 28)
		}
		ui.Spacer(c)
	})
}

func (d *desktop) sidebar(c *ui.Context, h float32) {
	space := min(float32(19), max(6, (h-400)/8))
	step := min(float32(56), (h-2*space-8)/float32(len(navigation)))
	ui.Column(c).Width(navigationRail()).FillHeight().Shrink(0).Background(widgets.Rail).PaddingY(4).Children(func() {
		for _, v := range navigation {
			if d.DisabledPages.Hides(v.id, v.sub) {
				continue
			}
			if v.sub == "Magpie 设置" {
				ui.Spacer(c)
			}
			if v.beginsGroup() {
				ui.Box(c).Height(space)
			}
			d.navButton(c, v, true, true, true, 11).FillWidth().Height(step - 2).MarginBottom(2).Radius(0)
		}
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
		if section == "Gateway" && d.Sub != "模型列表" {
			wrap = wrap || width < 615 || wideLabels() && (width < 790 || !d.Live && d.Sub == "请求路由" && width < 960)
		}
		ui.Row(c).FillWidth().Wrap().Gap(6).PaddingY(9).AlignItems(ui.Center).Shrink(0).Children(func() {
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
			widgets.Tip(c, widgets.Label(c, title, widgets.Tokens.Type.Title, widgets.Ink).MinWidth(0).Shrink(1).LetterSpacing(-.7).FontWeight(740), title)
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
