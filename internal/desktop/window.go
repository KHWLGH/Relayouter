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

// Both layouts expose the shortcuts beside their parent pages.
type railRow struct{ primary, shortcut entry }

var railGroups = []struct {
	name string
	rows []railRow
}{
	{"工作区", []railRow{
		{primary: entry{"Agents", "Agents", "WORKSPACE", ""}},
		{primary: entry{"Sessions", "会话", "SESSIONS", ""}},
		{primary: entry{"Library", "资源库", "LIBRARY", ""}},
		{primary: entry{"Artifacts", "作品", "ARTIFACTS", ""}},
	}},
	{"模型与接入", []railRow{
		{entry{"03-Providers", "供应商", "PROVIDERS", ""}, entry{"03-Providers", "路由组", "GROUPS", "路由组"}},
		{entry{"Gateway", "网关", "GATEWAY", ""}, entry{"Gateway", "网关密钥", "API KEYS", "网关密钥"}},
	}},
	{"用量与诊断", []railRow{
		{primary: entry{"01-Usage", "用量概览", "USAGE", ""}},
		{primary: entry{"02-Requests", "请求记录", "REQUESTS", ""}},
		{entry{"02-Requests", "请求路由", "ROUTING", "请求路由"}, entry{"02-Requests", "脱敏记录", "MASKING", "脱敏记录"}},
	}},
	{"", []railRow{
		{entry{"Advanced", "设置", "SETTINGS", "Magpie 设置"}, entry{"Advanced", "插件", "PLUGINS", "插件"}},
	}},
}

var navigation = func() []entry {
	var all []entry
	for _, group := range railGroups {
		for _, item := range group.rows {
			all = append(all, item.primary)
			if item.shortcut.id != "" {
				all = append(all, item.shortcut)
			}
		}
	}
	return all
}()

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
		width = min(190, max(sidebarMin, w*.165))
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

// At Magpie's default size the page has the full window width. Keep a
// stable hit target and accessible name when shortening a tab's text.
func (d *desktop) topNavigation(c *ui.Context, width float32) {
	icons := width >= 825
	room := width - 456
	if icons {
		room -= 190
	}
	gap := min(float32(11), max(3, room/26))
	widgets.Row(c, topNavHeight).PaddingX(10).Background(widgets.Rail).Children(func() {
		ui.Spacer(c)
		for i, group := range railGroups {
			if i > 0 {
				ui.Box(c).Size(1, 13).Background(widgets.Line).MarginX(gap)
			}
			for _, row := range group.rows {
				v := row.primary
				title := v.name
				switch v.name {
				case "用量概览":
					title = "用量"
				case "请求记录":
					title = "请求"
				case "请求路由":
					title = "路由"
				}
				b := widgets.Action(c, "导航 "+v.name, func() { d.openEntry(v) }).Label(v.name).Height(27).PaddingX(gap).Gap(4).Radius(6)
				active := d.active(v)
				color := widgets.Body
				if active || b.Hovered() {
					b.Background(widgets.Paper)
					color = widgets.Ink
				}
				b.Children(func() {
					if icons {
						widgets.Icon(c, v.icon(), 15, color)
					}
					label := widgets.Label(c, title, 13, color)
					if active {
						label.FontWeight(680)
					}
				})
				if row.shortcut.id != "" {
					d.railButton(c, row.shortcut, 27, true)
				}
			}
		}
		ui.Spacer(c)
	})
}

func (d *desktop) railButton(c *ui.Context, v entry, h float32, onlyIcon bool) {
	b := widgets.Action(c, "导航 "+v.name, func() { d.openEntry(v) }).Label(v.name).Height(h).Shrink(0)
	color := widgets.Ink
	if onlyIcon {
		widgets.Tip(c, b, v.name).Width(30)
		color = widgets.Body
	} else {
		widgets.Flex(b).Justify(ui.Start).PaddingX(8).Gap(7)
	}
	active := d.active(v)
	if active || b.Hovered() {
		b.Background(widgets.Paper)
		color = widgets.Ink
	}
	b.Children(func() {
		widgets.Icon(c, v.icon(), 16, color)
		if onlyIcon {
			return
		}
		t := widgets.Label(c, v.name, 13, color).Shrink(0)
		if active {
			t.FontWeight(670)
		}
	})
}

func (d *desktop) sidebar(c *ui.Context, width, h float32) {
	ui.Column(c).Width(width).FillHeight().Shrink(0).Background(widgets.Rail).PaddingX(9).Children(func() {
		ui.Box(c).Absolute().Right(0).Top(0).Bottom(0).Width(1).Background(widgets.Line)
		footerHeight, groupHeight := float32(63), float32(29)
		n := 0
		for _, g := range railGroups {
			n += len(g.rows)
		}
		showGroups := h >= 475
		if !showGroups {
			footerHeight = 46
			groupHeight = 12
		}
		step := min(34, (h-3*groupHeight-footerHeight-20)/float32(n))
		for i, g := range railGroups {
			if g.name == "" {
				ui.Spacer(c)
				widgets.Row(c, 18).PaddingX(9).Children(func() { widgets.Rule(c) })
			} else {
				widgets.Row(c, groupHeight).PaddingX(10).Children(func() {
					if showGroups {
						widgets.Label(c, g.name, 12, widgets.Body).FontWeight(580)
					} else if i > 0 {
						widgets.Rule(c)
					}
				})
			}
			for _, item := range g.rows {
				paired := item.shortcut.id != ""
				widgets.Row(c, step).Gap(3).Children(func() {
					d.railButton(c, item.primary, step-4, false)
					if paired {
						d.railButton(c, item.shortcut, step-4, true)
					}
				})
			}
		}
		ui.Column(c).Height(footerHeight).FillWidth().PaddingX(5).Justify(ui.Center).Children(func() {
			state := "本机账本"
			if d.Refreshing {
				state = "同步中…"
			} else if d.RefreshError != "" || d.ReadError != "" {
				state = "重试同步"
			}
			if d.Reading && d.Page != nil {
				state = "查询中…"
			}
			refresh, tip, glyph := d.ledgerAction()
			b := widgets.Tip(c, widgets.Action(c, "刷新本机账本", refresh).FillWidth().Height(35).Gap(8), tip).PopoverMenu(d.refreshMenu)
			b.Children(func() {
				ui.Box(c).Size(14, 14).Border(1, widgets.Dim).Radius(7).Center().Children(func() { ui.Box(c).Size(8, 8).Radius(4).Background(widgets.Ink) })
				widgets.Label(c, state, 13, widgets.Ink).FontWeight(650)
				ui.Spacer(c)
				if glyph == "" {
					ui.Icon(c, widgets.CloseIcon).Size(15, 15).TextColor(widgets.Body)
				} else {
					widgets.Icon(c, glyph, 16, widgets.Body)
				}
			})
			if footerHeight > 50 {
				at := "—"
				if d.Page != nil {
					at = d.Page.Updated.Local().Format("15:04:05")
				}
				widgets.Label(c, "MAGPIE / "+at, 10, widgets.Body).Font(widgets.Tokens.Font.Mo).MarginLeft(3)
			}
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
		widgets.Tip(c, widgets.Button(c, fmt.Sprintf("%d%%", d.zoomPercent), false, func() { d.setZoom(100) }), "重置缩放   Ctrl 0")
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
