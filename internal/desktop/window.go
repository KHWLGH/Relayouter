package desktop

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type entry struct {
	id, name, subtitle, sub string
}

// On a labelled rail, the adjacent icon is a direct action. The compact
// rail gives those actions their own place so every destination stays one click away.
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
	w, h := c.Size()
	// Reflow at the minimum window size. Only reduce the type scale if
	// the display itself is smaller or the rail was explicitly expanded.
	widthDIP := float32(math.Round(float64(w * c.Zoom())))
	narrow := d.railCollapsed(widthDIP)
	required := float32(minWidth)
	if !narrow {
		required += 156 - 62
	}
	scale := min(1, widthDIP/required, float32(math.Round(float64(h*c.Zoom())))/minHeight)
	if scale > 0 {
		c.SetZoom(scale)
	}
	w, h = c.Size()
	c.SetTheme(widgets.WindowTheme)
	d.shortcuts(c)
	width := min(widgets.Tokens.Sizes.Sidebar, max(156, w*.173))
	padding := min(widgets.Tokens.Sizes.PagePadding, max(24, (w-650)*.09))
	if w >= 860 && d.Section == "01-Usage" {
		padding = max(padding, 32)
	}
	if narrow {
		width = 62
	}
	d.ContentWidth = w - width - 2*padding
	ui.Column(c).Fill().Background(widgets.Paper).Font(widgets.Tokens.Font.En).TextColor(widgets.Ink).FontSize(widgets.Tokens.Type.Body).Children(func() {
		d.caption(c, width)
		ui.Row(c).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
			d.sidebar(c, width, h-widgets.CaptionHeight, narrow)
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

func (d *desktop) railButton(c *ui.Context, v entry, h float32, onlyIcon, paired bool) {
	b := widgets.Action(c, "导航 "+v.name, func() { d.openEntry(v) }).Label(v.name).Height(h).Shrink(0)
	color := widgets.Ink
	if onlyIcon {
		b.Tooltip(v.name)
		if paired {
			b.Width(34)
			color = widgets.Body
		} else {
			b.FillWidth()
		}
	} else {
		widgets.Flex(b).Justify(ui.Start).PaddingX(9).Gap(8)
	}
	active := d.active(v)
	if active {
		b.Background(widgets.Ink)
		color = widgets.Reverse
	} else if b.Hovered() {
		b.Background(widgets.Paper)
		color = widgets.Ink
	}
	b.Children(func() {
		widgets.Icon(c, v.icon(), 17, color)
		if onlyIcon {
			return
		}
		t := widgets.Label(c, v.name, 14, color).Shrink(0)
		if active {
			t.FontWeight(670)
			if !paired {
				ui.Spacer(c)
				widgets.Label(c, "///", 15, color).LetterSpacing(-1)
			}
		}
	})
}

func (d *desktop) sidebar(c *ui.Context, width, h float32, narrow bool) {
	ui.Column(c).Width(width).FillHeight().Shrink(0).Background(widgets.Rail).PaddingX(9).Children(func() {
		ui.Box(c).Absolute().Right(0).Top(0).Bottom(0).Width(1).Background(widgets.Line)
		footerHeight, groupHeight := float32(63), float32(29)
		n := 0
		for _, g := range railGroups {
			n += len(g.rows)
		}
		showGroups := !narrow && h >= 475
		if !showGroups {
			footerHeight = 46
			groupHeight = 12
		}
		if narrow {
			n = len(navigation)
		}
		step := min(49, (h-3*groupHeight-footerHeight-20)/float32(n))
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
				if narrow {
					for _, v := range []entry{item.primary, item.shortcut} {
						if v.id != "" {
							widgets.Row(c, step).Children(func() { d.railButton(c, v, step-3, true, false) })
						}
					}
					continue
				}
				paired := item.shortcut.id != ""
				widgets.Row(c, step).Gap(3).Children(func() {
					d.railButton(c, item.primary, step-4, false, paired)
					if paired {
						d.railButton(c, item.shortcut, step-4, true, true)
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
			refresh, tip, glyph := d.Refresh, "刷新本机账本   ·   右键设置自动刷新", "refresh"
			if d.Refreshing {
				refresh, tip, glyph = d.cancelIndex, d.refreshStage+" · 点击取消", ""
			} else if d.RefreshError != "" || d.ReadError != "" {
				refresh, tip = d.retryLedger, widgets.Fallback(d.ReadError, d.RefreshError)
			}
			b := widgets.Action(c, "刷新本机账本", refresh).FillWidth().Height(35).Gap(8).Tooltip(tip).PopoverMenu(d.refreshMenu)
			b.Children(func() {
				if !narrow {
					ui.Box(c).Size(14, 14).Border(1, widgets.Dim).Radius(7).Center().Children(func() { ui.Box(c).Size(8, 8).Radius(4).Background(widgets.Ink) })
					widgets.Label(c, state, 14, widgets.Ink).FontWeight(650)
					ui.Spacer(c)
				}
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
	widgets.Row(c, 56).PaddingBottom(4).Children(func() {
		for _, item := range navigation {
			if !d.active(item) {
				continue
			}
			title := item.name
			if (d.Section == "Advanced" || d.Section == "Sessions") && d.Sub != "" && d.Sub != "Magpie 设置" {
				title = d.Sub
			}
			widgets.Label(c, title, widgets.Tokens.Type.Title, widgets.Ink).LetterSpacing(-.7).FontWeight(740)
			if width > 800 {
				widgets.Label(c, "/  "+item.subtitle, 12, widgets.Body).LetterSpacing(1.2).MarginLeft(13).MarginTop(5)
			}
			break
		}
		ui.Spacer(c)
		d.workspaceActions(c)
	})
}

func (d *desktop) preferencePage(c *ui.Context) {
	if d.prefError != "" {
		widgets.Paragraph(c, d.prefError)
	}
	widgets.Row(c, 84).Children(func() {
		widgets.Heading(c, "外观")
		ui.Spacer(c)
		for i, title := range []string{"日间", "夜间"} {
			widgets.TabButton(c, title, d.Night == (i == 1), func() { d.Night = i == 1; widgets.Theme(d.Night); d.SavePreferences() })
		}
	})
	widgets.Rule(c)
	widgets.Row(c, 68).Children(func() {
		widgets.Heading(c, "自动检查本机用量")
		ui.Spacer(c)
		widgets.SelectValue(c, "自动刷新间隔", widgets.Fallback(d.Options.RefreshEvery, "5"), refreshChoices, d.setRefreshEvery).Width(150)
	})
	widgets.Rule(c)
	widgets.Row(c, 84).Children(func() {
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
