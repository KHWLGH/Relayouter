package desktop

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/backend"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type entry struct {
	id, name, subtitle, sub string
}

// Keep every destination directly addressable in both layouts.
var navigation = []entry{
	{"01-Usage", "用量概览", "USAGE", ""},
	{"Agents", "Agents", "WORKSPACE", ""},
	{"03-Providers", "供应商", "PROVIDERS", ""},
	{"Sessions", "会话", "SESSIONS", ""},
	{"Library", "资源库", "LIBRARY", ""},
	{"Artifacts", "作品", "ARTIFACTS", ""},
	{"Gateway", "网关", "GATEWAY", ""},
	{"Gateway", "网关密钥", "API KEYS", "网关密钥"},
	{"03-Providers", "路由组", "GROUPS", "路由组"},
	{"02-Requests", "请求记录", "REQUESTS", ""},
	{"02-Requests", "请求路由", "ROUTING", "请求路由"},
	{"02-Requests", "脱敏记录", "MASKING", "脱敏记录"},
	{"Advanced", "插件", "PLUGINS", "插件"},
	{"Advanced", "设置", "SETTINGS", "Magpie 设置"},
}

func (v entry) icon() string {
	if widgets.Icons[v.sub] != nil {
		return v.sub
	}
	return v.id
}

func (d *desktop) active(v entry) bool {
	if d.Section != v.id {
		return false
	}
	switch v.id {
	case "Library", "Sessions":
		return true
	case "Advanced":
		return (v.sub == "插件") == (d.Sub == "插件")
	}
	return v.sub == d.Sub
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
		return
	}
	if v.sub == "Magpie 设置" {
		d.OpenSettings("")
		return
	}
	d.Visit(v.id, v.sub)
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
				if d.Section == "01-Usage" || d.Section == "02-Requests" && d.Sub == "" {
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
	if title != v.name {
		widgets.Tip(c, b, v.name)
	}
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
		if title != "" {
			label := widgets.Label(c, title, 13, color)
			if active {
				label.FontWeight(650)
			}
		}
	})
}

func navBreak(v entry) bool {
	return v.name == "网关" || v.name == "请求记录" || v.name == "插件"
}

func (d *desktop) topNavigation(c *ui.Context, width float32) {
	// Use stable slots. A selection never displaces the next click target.
	full := width >= 868
	symbols := width >= 704
	compact := min(float32(36), 28+(width-560)/24)
	primary := min(float32(88), (width-50-9*compact)/5)
	widgets.Row(c, topNavHeight).PaddingX(8).Background(widgets.Rail).Children(func() {
		ui.Spacer(c)
		for i, v := range navigation {
			if navBreak(v) {
				ui.Box(c).Size(1, 14).Background(widgets.Line).MarginX(5)
			}
			title, w, icon := "", compact, true
			if full {
				title, icon = v.name, width >= 1160
				w = 65
				if len([]rune(title)) < 4 {
					w = 47
				}
				if icon {
					w += 21
				}
			} else if i < 5 {
				title, w, icon = v.name, primary, symbols
				if v.id == "01-Usage" {
					title = "用量"
				}
			}
			d.navButton(c, v, title, icon, w, 28)
		}
		ui.Spacer(c)
	})
}

func (d *desktop) sidebar(c *ui.Context, width, h float32) {
	ui.Column(c).Width(width).FillHeight().Shrink(0).Background(widgets.Rail).PaddingX(8).Children(func() {
		ui.Box(c).Absolute().Right(0).Top(0).Bottom(0).Width(1).Background(widgets.Line)
		space := min(float32(19), max(6, (h-400)/8))
		step := min(float32(38), (h-3*space-44)/float32(len(navigation)))
		for _, v := range navigation {
			if v.name == "插件" {
				ui.Spacer(c)
			}
			if navBreak(v) {
				widgets.Row(c, space).PaddingX(10).Children(func() { widgets.Rule(c) })
			}
			widgets.Row(c, step).Children(func() {
				d.navButton(c, v, v.name, true, width-16, step-3).Justify(ui.Start).PaddingX(11).Gap(10)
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
	if d.Section == "01-Usage" || d.Section == "02-Requests" && d.Sub == "" {
		d.usageHeader(c, width)
		return
	}
	widgets.Row(c, 46).Children(func() {
		for _, item := range navigation {
			if !d.active(item) {
				continue
			}
			title := item.name
			if (d.Section == "Advanced" || d.Section == "Sessions") && d.Sub != "" && d.Sub != "Magpie 设置" {
				title = d.Sub
			}
			widgets.Label(c, title, widgets.Tokens.Type.Title, widgets.Ink).LetterSpacing(-.7).FontWeight(740)
			break
		}
		ui.Spacer(c)
		d.workspaceActions(c)
	})
}

func (d *desktop) TrayCloseControl(c *ui.Context) {
	d.localToggle(c, "关闭窗口后驻留托盘", &d.quitOnClose)
}

func (d *desktop) localToggle(c *ui.Context, title string, off *bool) {
	widgets.SwitchRow(c, title, !*off, false, func(enabled bool) {
		*off = !enabled
		d.SavePreferences()
	})
}

func (d *desktop) preferencePage(c *ui.Context) {
	if d.prefError != "" {
		widgets.Paragraph(c, d.prefError)
	}
	d.ThemeRow(c)
	widgets.Row(c, 58).Gap(6).Children(func() {
		widgets.Heading(c, "界面缩放")
		ui.Spacer(c)
		widgets.Tip(c, widgets.Button(c, "−", false, func() { d.stepZoom(-1) }).Disabled(d.zoomPercent == zoomSteps[0]), "缩小   Ctrl −")
		widgets.Tip(c, ui.ButtonBase(c.Key("界面缩放")).Label("界面缩放").Size(73, 28).Border(1, widgets.Line).Radius(6).Cursor(ui.CursorPointer), "选择缩放比例   Ctrl + / − / 0").PopoverMenuButton(d.zoomMenu).Children(func() { widgets.Label(c, fmt.Sprintf("%d%%  ⌄", d.zoomPercent), 13, widgets.Ink) })
		widgets.Tip(c, widgets.Button(c, "＋", false, func() { d.stepZoom(1) }).Disabled(d.zoomPercent == zoomSteps[len(zoomSteps)-1]), "放大   Ctrl +")
		widgets.Button(c, "恢复默认窗口", false, d.resetWindow).MarginLeft(8)
	})
	widgets.Rule(c)
	d.TrayCloseControl(c)
	d.localToggle(c, "启动时自动运行内置网关", &d.manualGateway)
	locked := backend.CodexRestartLocked()
	widgets.SwitchRow(c, "允许内置网关重启 Codex 后台服务", d.allowCodexRestart && !locked, locked, func(enabled bool) {
		d.allowCodexRestart = enabled
		d.SavePreferences()
		if d.prefError != "" {
			d.allowCodexRestart = false
		}
		backend.AllowCodexRestart(d.allowCodexRestart)
	})
	hint := "接入或断开后，可在当前任务完成时手动重启 Codex。"
	if locked {
		hint = "环境变量 RELAYOUTER_NO_CODEX_RESTART 已关闭自动重启。"
	} else if d.allowCodexRestart {
		hint = "接入或断开时，Magpie 可能重启本机其他配置目录的 Codex 后台服务。"
	}
	ui.Text(c, hint).FontSize(13).TextColor(widgets.Body).FillWidth().MarginTop(8).PaddingX(6)
	widgets.Row(c, 58).Children(func() {
		widgets.Heading(c, "自动检查本机用量")
		ui.Spacer(c)
		current := widgets.Fallback(d.Options.RefreshEvery, "5")
		for _, v := range refreshChoices[:4] {
			widgets.Segment(c, "间隔 "+v.Name, v.Name, current == v.Value, func() { d.setRefreshEvery(v.Value) })
		}
		title := "更多"
		if d.RefreshInterval() >= time.Minute {
			title = widgets.NameOf(refreshChoices, current)
		}
		widgets.PickValue(c, "自动刷新间隔", "clock", title, current, refreshChoices[4:], d.setRefreshEvery).Width(99).MarginLeft(6)
	})
	widgets.Rule(c)
	widgets.Row(c, 58).Children(func() {
		widgets.Heading(c, "本机用量索引")
		ui.Spacer(c)
		if d.Page != nil {
			widgets.Label(c, fmt.Sprintf("上次同步    %s", d.Page.Updated.Local().Format(time.DateTime)), 14, widgets.Body).MarginRight(24)
		}
		widgets.Button(c, "重新同步", true, d.Refresh)
	})
	widgets.Rule(c)
	if d.Page != nil {
		widgets.Row(c, 66).Children(func() {
			widgets.Label(c, "统计范围", 15, widgets.Body)
			ui.Spacer(c)
			widgets.Label(c, widgets.PeriodName(d.Query.Period)+"    /    "+widgets.Number(d.Page.Total)+" 条记录", 15, widgets.Ink)
		})
	}
}
