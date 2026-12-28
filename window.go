package main

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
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
	if icons[v.sub] != nil {
		return v.sub
	}
	return v.id
}

func (d *desktop) active(v entry) bool {
	if d.section != v.id {
		return false
	}
	switch v.id {
	case "Library", "Sessions":
		return true
	case "Advanced":
		return (v.sub == "插件") == (d.sub == "插件")
	}
	return v.sub == d.sub
}

func (d *desktop) openEntry(v entry) {
	if v.id == "02-Requests" && v.sub == "" {
		d.selectTab("请求")
		return
	}
	if v.id == "Sessions" {
		d.requestedSession = ""
		d.linkedSession = nil
	}
	if v.id == "01-Usage" {
		d.selectTab(fallback(v.sub, "概览"))
		return
	}
	if v.sub == "Magpie 设置" {
		d.openSettings("")
		return
	}
	d.visit(v.id, v.sub)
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
	c.SetTheme(windowTheme)
	d.shortcuts(c)
	width := min(tokens.Sizes.Sidebar, max(156, w*.173))
	padding := min(tokens.Sizes.PagePadding, max(24, (w-650)*.09))
	if w >= 860 && d.section == "01-Usage" {
		padding = max(padding, 32)
	}
	if narrow {
		width = 62
	}
	d.contentWidth = w - width - 2*padding
	ui.Column(c).Fill().Background(paper).Font(tokens.Font.En).TextColor(ink).FontSize(tokens.Type.Body).Children(func() {
		d.caption(c, width)
		ui.Row(c).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
			d.sidebar(c, width, h-captionHeight, narrow)
			flex(ui.Column(c)).FillHeight().PaddingX(padding).Children(func() {
				d.header(c, d.contentWidth)
				if d.section == "01-Usage" || d.section == "02-Requests" && d.sub == "" {
					d.usagePage(c, d.contentWidth)
				} else {
					rule(c)
					d.workView(c)
				}
			})
		})
		d.overlays(c, h)
	})
}

func empty(c *ui.Context, msg string) {
	row(c, 110).Center().Children(func() { label(c, msg, 15, body) })
}
func (d *desktop) railButton(c *ui.Context, v entry, h float32, onlyIcon, paired bool) {
	b := action(c, "导航 "+v.name, func() { d.openEntry(v) }).Label(v.name).Height(h).Shrink(0)
	color := ink
	if onlyIcon {
		b.Tooltip(v.name)
		if paired {
			b.Width(34)
			color = body
		} else {
			b.FillWidth()
		}
	} else {
		flex(b).Justify(ui.Start).PaddingX(9).Gap(8)
	}
	active := d.active(v)
	if active {
		b.Background(ink)
		color = reverse
	} else if b.Hovered() {
		b.Background(paper)
		color = ink
	}
	b.Children(func() {
		icon(c, v.icon(), 17, color)
		if onlyIcon {
			return
		}
		t := label(c, v.name, 14, color).Shrink(0)
		if active {
			t.FontWeight(670)
			if !paired {
				ui.Spacer(c)
				label(c, "///", 15, color).LetterSpacing(-1)
			}
		}
	})
}

func (d *desktop) sidebar(c *ui.Context, width, h float32, narrow bool) {
	ui.Column(c).Width(width).FillHeight().Shrink(0).Background(rail).PaddingX(9).Children(func() {
		ui.Box(c).Absolute().Right(0).Top(0).Bottom(0).Width(1).Background(line)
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
				row(c, 18).PaddingX(9).Children(func() { rule(c) })
			} else {
				row(c, groupHeight).PaddingX(10).Children(func() {
					if showGroups {
						label(c, g.name, 12, body).FontWeight(580)
					} else if i > 0 {
						rule(c)
					}
				})
			}
			for _, item := range g.rows {
				if narrow {
					for _, v := range []entry{item.primary, item.shortcut} {
						if v.id != "" {
							row(c, step).Children(func() { d.railButton(c, v, step-3, true, false) })
						}
					}
					continue
				}
				paired := item.shortcut.id != ""
				row(c, step).Gap(3).Children(func() {
					d.railButton(c, item.primary, step-4, false, paired)
					if paired {
						d.railButton(c, item.shortcut, step-4, true, true)
					}
				})
			}
		}
		ui.Column(c).Height(footerHeight).FillWidth().PaddingX(5).Justify(ui.Center).Children(func() {
			state := "本机账本"
			if d.refreshing {
				state = "同步中…"
			} else if d.refreshError != "" || d.readError != "" {
				state = "重试同步"
			}
			if d.reading && d.page != nil {
				state = "查询中…"
			}
			refresh, tip, glyph := d.refresh, "刷新本机账本   ·   右键设置自动刷新", "refresh"
			if d.refreshing {
				refresh, tip, glyph = d.cancelIndex, d.refreshStage+" · 点击取消", ""
			}
			b := action(c, "刷新本机账本", refresh).FillWidth().Height(35).Gap(8).Tooltip(tip).PopoverMenu(d.refreshMenu)
			b.Children(func() {
				if !narrow {
					ui.Box(c).Size(14, 14).Border(1, dim).Radius(7).Center().Children(func() { ui.Box(c).Size(8, 8).Radius(4).Background(ink) })
					label(c, state, 14, ink).FontWeight(650)
					ui.Spacer(c)
				}
				if glyph == "" {
					ui.Icon(c, closeIcon).Size(15, 15).TextColor(body)
				} else {
					icon(c, glyph, 16, body)
				}
			})
			if footerHeight > 50 {
				at := "—"
				if d.page != nil {
					at = d.page.Updated.Local().Format("15:04:05")
				}
				label(c, "MAGPIE / "+at, 10, body).Font(tokens.Font.Mo).MarginLeft(3)
			}
		})
	})
}

func (d *desktop) header(c *ui.Context, width float32) {
	if d.section == "01-Usage" || d.section == "02-Requests" && d.sub == "" {
		d.usageHeader(c, width)
		return
	}
	row(c, 56).PaddingBottom(4).Children(func() {
		for _, item := range navigation {
			if !d.active(item) {
				continue
			}
			title := item.name
			if (d.section == "Advanced" || d.section == "Sessions") && d.sub != "" && d.sub != "Magpie 设置" {
				title = d.sub
			}
			label(c, title, tokens.Type.Title, ink).LetterSpacing(-.7).FontWeight(740)
			if width > 800 {
				label(c, "/  "+item.subtitle, 12, body).LetterSpacing(1.2).MarginLeft(13).MarginTop(5)
			}
			break
		}
		ui.Spacer(c)
		d.workspaceActions(c)
	})
}

func (d *desktop) preferencePage(c *ui.Context) {
	if d.prefError != "" {
		paragraph(c, d.prefError)
	}
	row(c, 84).Children(func() {
		heading(c, "外观")
		ui.Spacer(c)
		for i, title := range []string{"日间", "夜间"} {
			tabButton(c, title, d.night == (i == 1), func() { d.night = i == 1; theme(d.night); d.savePreferences() })
		}
	})
	rule(c)
	row(c, 68).Children(func() {
		heading(c, "自动检查本机用量")
		ui.Spacer(c)
		selectValue(c, "自动刷新间隔", fallback(d.options.RefreshEvery, "5"), refreshChoices, d.setRefreshEvery).Width(150)
	})
	rule(c)
	row(c, 84).Children(func() {
		heading(c, "本机用量索引")
		ui.Spacer(c)
		if d.page != nil {
			label(c, fmt.Sprintf("上次同步    %s", d.page.Updated.Local().Format(time.DateTime)), 14, body).MarginRight(24)
		}
		button(c, "重新同步", true, d.refresh)
	})
	rule(c)
	if d.page != nil {
		row(c, 66).Children(func() {
			label(c, "统计范围", 15, body)
			ui.Spacer(c)
			label(c, periodName(d.query.Period)+"    /    "+number(d.page.Total)+" 条记录", 15, ink)
		})
	}
}
