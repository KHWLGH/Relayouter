package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

// A filter or page change replaces this result rather than adding an
// entry to the navigation stack for every control the user touched.
func (d *desktop) filterRequests(q stats.Query) {
	if d.query.Model != q.Model && d.query.Answer == q.Answer {
		q.Answer = ""
	}
	if q.Period != d.query.Period || q.Since != d.query.Since || q.Before != d.query.Before {
		q.Pick = stats.Span{}
		q.Rank = stats.RankPick{}
	}
	if d.requestJump {
		d.keepManualFilters(q)
	}
	d.showFilters = false
	d.inspected = nil
	d.selected, d.selectedOnRead = 0, 0
	d.requestList.ScrollTo(0, ui.Start)
	d.query = q
	d.read()
}

// A chart, account or route lends its constraints to one visit. Remember
// only what the reader changed there for the next ordinary visit. History
// navigation still restores the exact temporary list and its position.
func (d *desktop) keepManualFilters(q stats.Query) {
	if d.lastRequests.section == "" {
		d.lastRequests = location{section: "02-Requests", tab: "请求", query: d.base()}
	}
	last := &d.lastRequests
	before := last.query
	prev := d.query
	for _, f := range []struct {
		was, value string
		stored     *string
	}{
		{prev.Agent, q.Agent, &last.query.Agent},
		{prev.Model, q.Model, &last.query.Model},
		{prev.Answer, q.Answer, &last.query.Answer},
		{prev.Provider, q.Provider, &last.query.Provider},
		{prev.Outcome, q.Outcome, &last.query.Outcome},
		{prev.Measure, q.Measure, &last.query.Measure},
		{prev.Search, q.Search, &last.query.Search},
		{prev.Account, q.Account, &last.query.Account},
		{prev.Caller, q.Caller, &last.query.Caller},
		{prev.Purpose, q.Purpose, &last.query.Purpose},
		{prev.Computer, q.Computer, &last.query.Computer},
	} {
		if f.was != f.value {
			*f.stored = f.value
		}
	}
	if q.Source != prev.Source || q.Through != prev.Through {
		last.query.Source, last.query.Through = q.Source, q.Through
	}
	if q.Masked != prev.Masked {
		last.query.Masked = q.Masked
	}
	if q.Period != prev.Period || q.Since != prev.Since || q.Before != prev.Before {
		last.query.Period, last.query.Since, last.query.Before = q.Period, q.Since, q.Before
	}
	if last.query != before {
		last.query.Offset, last.firstRow, last.lastRow, last.selected = 0, 0, 0, 0
	}
}

func (d *desktop) resetRequestFilters() {
	d.requestJump = false
	d.filterRequests(d.base())
}

func (d *desktop) quickFilters(c *ui.Context, p *stats.Page) {
	row(c, 58).Gap(10).Children(func() {
		q := d.query
		for _, f := range []struct {
			kind   string
			value  *string
			groups []stats.Group
		}{
			{"模型", &q.Model, p.Models}, {"供应商", &q.Provider, p.Providers}, {"Agent", &q.Agent, p.Agents},
		} {
			title := *f.value
			if title != "" {
				title = d.groupName(f.kind, stats.Group{ID: title})
			} else if d.contentWidth < 655 {
				title = f.kind
			}
			d.picker.field(c, f.kind, *f.value, title, true, func() []item {
				opts := make([]item, 0, len(f.groups))
				for _, g := range f.groups {
					n := d.countTokens(g.Tokens, g.Input, g.Output)
					opts = append(opts, item{g.ID, d.groupName(f.kind, g), shortNum(n)})
				}
				return opts
			}, func(selected string) {
				*f.value = selected
				q.Offset = 0
				d.filterRequests(q)
			})
		}
		src := make([]namedValue, 0, len(sources)+1)
		for i, v := range sources {
			src = append(src, namedValue{v.id, v.name})
			if i == 0 {
				src = append(src, namedValue{"scoped", "经 Magpie"})
			}
		}
		source := d.query.Source
		if d.query.Through {
			source = "scoped"
		}
		selectValue(c, "来源", source, src, func(value string) {
			q := d.query
			q.Source = value
			q.Through = false
			if value == "scoped" {
				q.Source = ""
				q.Through = true
			}
			q.Offset = 0
			d.filterRequests(q)
		}).Width(123).MinWidth(0).Height(35)
		term := d.query.Search
		search := flex(searchField(c, "search", &term, "搜索请求")).Grow(1.25).Label("搜索请求").Tooltip("搜索模型、供应商或 Agent   Ctrl + F").OnChange(func() { d.searchRequests(term) }).OnSubmit(d.read)
		if d.focusLedgerSearch {
			search.Focus()
			d.focusLedgerSearch = false
		}
	})
	extra := d.query
	extra.Through = false
	extra.Offset = 0
	extra.Outcome, extra.Search, extra.Source, extra.Model, extra.Provider, extra.Agent = "", "", "", "", "", ""
	filter := d.query
	filter.Offset = 0
	if !filter.Overview() {
		row(c, 33).Gap(8).Children(func() {
			if p.Query == d.query {
				v := p.Selection
				vendor := rankedVendor(d.query.Provider, d.query.Rank)
				label(c, fmt.Sprintf("%s 次请求    /    %s Token    /    %s", number(v.Calls), number(v.Tokens), money(v.Cost, vendor, 4)), 13, ink).Tooltip("当前筛选范围内的全部用量\n" + costDetails(v.Cost, vendor)).MinWidth(0)
			} else {
				label(c, "正在查询…", 13, body)
			}
			if d.query.Pick.Active() || d.query.Rank.By != "" {
				ui.Spacer(c)
				if d.query.Rank.By != "" {
					title := d.rankTitle(d.query.Rank)
					action(c, "取消排行筛选", func() { d.pickRank(stats.RankPick{}) }).Height(29).PaddingX(8).Gap(6).Background(shade).Tooltip(title).Children(func() {
						label(c, title, 13, ink).MaxWidth(125).MinWidth(0)
						label(c, "×", 13, ink)
					})
				}
				if !d.query.Pick.Active() {
					return
				}
				action(c, "取消时段筛选", func() { d.pickInterval(stats.Span{}) }).Height(29).PaddingX(8).Background(shade).Children(func() {
					label(c, intervalLabel(d.query.Pick)+"  ×", 13, ink)
				})
				return
			}
			if !extra.Overview() {
				description := filterDescription(extra)
				flex(label(c, description, 13, body)).TextAlign(ui.End).Tooltip(description)
				action(c, "清除附加条件", func() {
					q := d.query
					d.filterRequests(stats.Query{Period: q.Period, Outcome: q.Outcome, Search: q.Search, Source: q.Source, Through: q.Through, Model: q.Model, Provider: q.Provider, Agent: q.Agent})
				}).Padding(5).Children(func() { label(c, "移除 ×", 13, ink) })
			}
		})
	}
	rule(c)
}

func (d *desktop) records(c *ui.Context, width float32) {
	p := d.page
	rule(c)
	if d.inspected != nil {
		d.requestInspector(c, *d.inspected)
		return
	}
	d.quickFilters(c, p)
	small := width < 665
	row(c, 52).Gap(min(6, max(3, (width-510)/20))).Children(func() {
		for _, t := range outcomes {
			b := tabControl(c, t.name, t.name, d.query.Outcome == t.id, func() { q := d.query; q.Outcome = t.id; q.Offset = 0; d.filterRequests(q) })
			if small {
				b.PaddingX(4)
			}
		}
		ui.Spacer(c)
		q := d.query
		q.Offset = 0
		if !q.Overview() {
			action(c, "清空筛选", d.resetRequestFilters).Padding(6).Children(func() { label(c, "重置", 14, body) })
		}
		for _, title := range []string{"趋势", "热力图"} {
			tabControl(c, "请求"+title, title, d.options.RequestChart == title, func() { d.toggleRequestChart(title) })
		}
		button(c, "筛选", !q.Overview(), d.openFilters)
		title := "导出 CSV"
		if d.exporting {
			title = "导出中…"
		}
		disabled := d.index == nil || d.exporting || d.reading || d.page.Total == 0 || d.preview != nil || p.Query != d.query
		if small {
			action(c, title, d.exportRequests).Disabled(disabled).Size(34, 34).Tooltip(title).Children(func() {
				icon(c, "export", 17, body)
			})
		} else {
			button(c, title, false, d.exportRequests).Disabled(disabled)
		}
	})
	d.requestRows(c, p, width)
	rule(c)
	row(c, 49).Gap(7).Children(func() {
		start := p.Query.Offset
		if p.Total > 0 {
			start++
		}
		label(c, fmt.Sprintf("%s – %s   /   %s", number(start), number(p.Query.Offset+len(p.Rows)), number(p.Total)), 14, body)
		ui.Spacer(c)
		last := max(0, (p.Total-1)/stats.PageSize*stats.PageSize)
		for _, v := range []struct {
			title  string
			offset int
		}{
			{"首页", 0}, {"prev", p.Query.Offset - stats.PageSize}, {"next", p.Query.Offset + stats.PageSize}, {"末页", last},
		} {
			at := max(0, min(last, v.offset))
			disabled := at == p.Query.Offset || d.reading || p.Query != d.query
			color := ink
			if disabled {
				color = dim
			}
			action(c, v.title, func() { q := d.query; q.Offset = at; d.filterRequests(q) }).Disabled(disabled).Size(44, 34).Children(func() {
				if icons[v.title] != nil {
					icon(c, v.title, 19, color)
				} else {
					label(c, v.title, 14, color)
				}
			})
		}
	})
}

// The plot scrolls away with the rows. Its successor, the column names,
// stays pinned even when a small window also has a second row of presets.
func (d *desktop) requestRows(c *ui.Context, p *stats.Page, width float32) {
	headers := 0
	d.requestList.Header = nil
	if d.options.RequestChart != "" {
		headers = 2
		d.requestList.Header = func(i int) bool { return i < 2 }
	} else {
		tableHeader(c, true)
	}
	count := len(p.Rows)
	if p.Query != d.query {
		count = 0
	}
	chosen := d.selected + headers
	d.requestList.Selected = &chosen
	if count == 0 {
		d.requestList.Selected = nil
	}
	d.requestList.SelectionColor = shade
	d.requestList.SelectionTextColor = ink
	list := ui.List(c.Key("请求结果"), &d.requestList, headers+max(1, count), func(i int) {
		switch i - headers {
		case -2:
			ui.Column(c).FillWidth().Background(paper).Children(func() { d.requestChart(c, width) })
		case -1:
			ui.Column(c).FillWidth().Background(paper).Children(func() { tableHeader(c, true) })
		default:
			if count == 0 {
				msg := "没有符合条件的请求"
				if p.Query != d.query {
					msg = "正在筛选请求…"
				}
				empty(c, msg)
				return
			}
			d.requestRow(c, i-headers, p.Rows[i-headers], true)
		}
	}).FillWidth().Grow(1).Basis(0).MinHeight(0)
	if list.Changed() && chosen >= headers && chosen < headers+count {
		d.selected = chosen - headers
	}
}

func (d *desktop) leaveRequest() {
	d.inspected = nil
	row := d.selected
	if d.options.RequestChart != "" {
		row += 2
	}
	if row >= d.inspectFirst && row <= d.inspectLast {
		d.requestList.ScrollTo(d.inspectFirst, ui.Start)
	} else {
		d.requestList.ScrollIntoView(row)
	}
}

func sameRequest(a, b stats.Request) bool {
	return a.Route == b.Route && a.At.Equal(b.At) && a.Agent == b.Agent && a.Model == b.Model &&
		a.Provider == b.Provider && a.Source == b.Source && a.Attempt == b.Attempt && a.Session == b.Session
}

func (d *desktop) canMoveInspector(delta int) bool {
	if d.page == nil || d.inspected == nil || d.reading || d.page.Query != d.query {
		return false
	}
	i := d.selected
	rows := d.page.Rows
	return i >= 0 && i < len(rows) && i+delta >= 0 && i+delta < len(rows) && sameRequest(rows[i], *d.inspected)
}

func (d *desktop) moveInspector(delta int) {
	if !d.canMoveInspector(delta) {
		return
	}
	d.selected += delta
	d.inspected = &d.page.Rows[d.selected]
}

func (d *desktop) requestInspector(c *ui.Context, r stats.Request) {
	row(c, 54).Gap(12).Children(func() {
		for i, v := range []string{"上一条", "下一条"} {
			delta := 2*i - 1
			button(c, v, false, func() { d.moveInspector(delta) }).Disabled(!d.canMoveInspector(delta)).Tooltip(v + "   " + []string{"←", "→"}[i])
		}
		ui.Spacer(c)
		if r.Session != "" {
			button(c, "同一会话", false, func() { d.requests(stats.Query{Period: usage.All, Session: r.Session}) })
			button(c, "阅读会话", false, func() { d.openConversation(r.Session) })
		}
		if r.Route > 0 || r.Session != "" {
			button(c, "上下文", true, func() { d.openRequestContext(r) })
		}
	})
	rule(c)
	scrollPage(c, fmt.Sprintf("请求详情-%d-%d", d.selected, d.page.Query.Offset), func() {
		d.detail(c, r)
	})
}

func fields(c *ui.Context, wide bool, values []string, color ui.Color, size float32, active bool) {
	weights := []float32{1.45, 2.4, 1.65, 1.0, .72}
	if wide {
		weights = []float32{1.6, 2.43, 1.5, 1.02, 1.43, 1.98}
	}
	for i, s := range values {
		align := ui.Start
		if i == len(values)-1 || i == len(values)-2 || wide && i == 3 {
			align = ui.End
		}
		ui.Row(c).Grow(weights[i]).Basis(0).MinWidth(0).Justify(align).AlignItems(ui.Center).Children(func() {
			if wide && i == len(values)-1 && size > 13 {
				bad := strings.HasSuffix(s, "失败") || strings.HasSuffix(s, "拒绝") || strings.HasSuffix(s, "限流")
				if bad {
					ui.Box(c).Size(16, 16).Background(ink).Radius(2).Center().MarginRight(8).Children(func() { label(c, "!", 12, reverse).FontWeight(700) })
				} else if strings.HasSuffix(s, "成功") || s == "本地" {
					ui.Box(c).Size(16, 16).Border(1, color).Radius(8).Center().MarginRight(8).Children(func() { icon(c, "ok", 12, color) })
				}
			}
			t := label(c, display(s), size, color).MinWidth(0).MarginRight(8)
			if active && i == 1 {
				t.FontWeight(700)
			}
			if i == 1 || i == 2 {
				t.Tooltip(display(s))
			}
		})
	}
}
func tableHeader(c *ui.Context, wide bool) {
	cols := []string{"时间", "模型", "供应商", "耗时", "状态"}
	if wide {
		cols = []string{"时间", "模型", "供应商", "Tokens", "耗时", "状态"}
	}
	row(c, 31).Children(func() { fields(c, wide, cols, body, 13, false) })
	rule(c)
}
func (d *desktop) requestRow(c *ui.Context, i int, r stats.Request, wide bool) {
	height := tokens.Sizes.LogRow
	if wide {
		height = 46
	}
	active := d.section == "02-Requests" && i == d.selected
	b := action(c, fmt.Sprintf("请求 %d", i+1), func() {
		if d.section == "01-Usage" {
			q := d.base()
			q.Through = d.options.Through
			d.navigate(location{section: "02-Requests", tab: "请求", query: q, requestJump: true, selected: i, inspected: &r})
			return
		}
		d.selected = i
		d.inspectFirst, d.inspectLast = d.requestList.Visible()
		d.inspected = &r
	}).FillWidth().Height(height - 1).Justify(ui.Start).Disabled(d.page.Query != d.query)
	color := ink
	if active {
		b.Background(shade)
	}
	b.Children(func() {
		stamp := r.At.Format("15:04:05")
		if d.query.Period != usage.Today || d.query.Pick.Active() {
			stamp = r.At.Format("01/02 15:04")
		}
		status := r.Status
		if r.Code > 0 {
			status = strconv.Itoa(r.Code)
			if wide {
				status += "   " + r.Status
			}
		}
		values := []string{stamp, r.Model, r.Provider, seconds(r.Duration), status}
		if wide {
			values = []string{stamp, r.Model, r.Provider, number(r.Input + r.Output + r.Read + r.Write), seconds(r.Duration), status}
		}
		fields(c, wide, values, color, 14, active)
	})
	rule(c)
}

func keyValue(c *ui.Context, name, value string) {
	row(c, 36).Gap(10).Children(func() {
		label(c, name, 14, body).Shrink(0)
		flex(label(c, display(value), 14, ink)).TextAlign(ui.End).Tooltip(display(value))
	})
}

func (d *desktop) detail(c *ui.Context, r stats.Request) {
	row(c, 41).Children(func() {
		heading(c, "请求详情")
		ui.Spacer(c)
		label(c, sourceName(r.Source), 14, body)
		action(c, "请求诊断", func() { d.inspectTiming(r) }).MarginLeft(12).Padding(7).Gap(6).Children(func() {
			label(c, "诊断", 14, ink).FontWeight(600)
			icon(c, "next", 16, body)
		})
	})
	code := strconv.Itoa(r.Code)
	if r.Code == 0 {
		code = "—"
	}
	ui.Box(c).FillWidth().Height(63).MarginTop(1).MarginBottom(4).Background(sky).Clip().Children(func() {
		echo(c, code, "", 11, 6, 40)
		label(c, r.Status, 14, skyInk).FontWeight(700).Absolute().Left(104).Bottom(18)
		ui.Box(c).Absolute().Right(10).Top(15).Size(66, 33).Draw(func(p *ui.Painter, b ui.Rect) {
			for i := 0; i < 3; i++ {
				col := ui.Hex("#FFFFFF")
				if i == 2 {
					col = skyInk
				}
				x, y := b.X+float32(i)*22, b.Y
				var path ui.Path
				path.MoveTo(x, y).LineTo(x+6, y).LineTo(x+17, y+16).LineTo(x+6, y+32).LineTo(x, y+32).LineTo(x+11, y+16).Close()
				p.FillPath(&path, col)
			}
		})
	})
	keyValue(c, "请求时间", r.At.Format(time.DateTime))
	if r.Kind != "" {
		keyValue(c, "请求用途", purposeLabel(usage.PurposeOf(r.Kind)))
	}
	for _, target := range []struct{ name, value string }{{"模型", r.Model}, {"供应商", r.Provider}, {"Agent", r.Agent}} {
		if target.value == "" {
			keyValue(c, target.name, "")
			continue
		}
		action(c, "筛选"+target.name, func() {
			q := d.query
			q.Offset = 0
			switch target.name {
			case "模型":
				q.Model = r.Model
			case "供应商":
				q.Provider = r.Provider
			case "Agent":
				q.Agent = r.Agent
			}
			d.filterRequests(q)
		}).FillWidth().Height(36).Gap(8).Tooltip("筛选" + target.name + "   /   " + target.value).Children(func() {
			label(c, target.name, 14, body)
			flex(label(c, target.value, 14, ink)).TextAlign(ui.End)
			icon(c, "next", 14, body)
		})
	}
	if r.Route != 0 {
		action(c, "打开请求路由", func() { d.openRoute(r) }).FillWidth().Height(36).Gap(10).Children(func() {
			label(c, "请求路由", 14, body)
			ui.Spacer(c)
			label(c, "#"+strconv.FormatInt(r.Route, 10), 15, ink)
			icon(c, "next", 16, ink)
		})
	}
	keyValue(c, "首字 / 总耗时", seconds(r.TTFT)+"   /   "+seconds(r.Duration))
	rule(c)
	row(c, 43).Children(func() { heading(c, "Token 明细") })
	keyValue(c, "输入 / 输出", number(r.Input)+"   /   "+number(r.Output))
	if r.Reasoning > 0 {
		keyValue(c, "其中推理", number(r.Reasoning))
	}
	keyValue(c, "缓存读取 / 写入", number(r.Read)+"   /   "+number(r.Write))
	cost := "暂无价格"
	if r.Source == usage.SourceProbe || r.Source == usage.SourceSearch || r.Source == usage.SourceMCP || r.Source == "rejected" {
		cost = "不计入统计"
	} else if r.Priced {
		cost = money(r.Cost, r.Provider, 6)
	}
	keyValue(c, "预估费用", cost)
	if r.Code == 429 {
		label(c, "上游请求频率受限", 14, body).MarginTop(8)
	}
	if r.Caller != "" {
		linkRow(c, "同一网关密钥", "请求", func() { d.requests(stats.Query{Period: d.query.Period, Caller: r.Caller}) })
	}
	if r.UpstreamKey != "" {
		linkRow(c, "同一上游密钥", "请求", func() {
			d.requests(stats.Query{Period: d.query.Period, Provider: r.Provider, UpstreamKey: r.UpstreamKey})
		})
	}
	if r.Provider != "" && r.Session == "" {
		button(c, "同一供应商", false, func() { q := d.base(); q.Provider = r.Provider; d.requests(q) })
	}
}

var outcomes = []struct{ id, name string }{{"", "全部"}, {"success", "成功"}, {"failed", "失败"}, {"retried", "重试成功"}, {"attempt", "转交"}, {"canceled", "取消"}}
var sources = []struct{ id, name string }{{"", "全部来源"}, {usage.SourceGateway, "网关"}, {usage.SourceSession, "本机会话"}, {usage.SourceReported, "上报"}, {usage.SourceProbe, "接口探测"}, {usage.SourceMCP, "MCP 工具"}, {usage.SourceSearch, "搜索接口"}, {"rejected", "网关拒绝"}}

func sourceName(id string) string {
	if id == "" {
		return "其他"
	}
	for _, s := range sources {
		if s.id == id {
			return s.name
		}
	}
	return id
}

func fallback(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
func choice(c *ui.Context, title string, ptr *string, items []string) {
	label(c, title, 14, body).MarginTop(13).MarginBottom(6)
	ui.Select(c.Key(title), ptr, items).FillWidth().Height(36).Background(soft).TextColor(ink).Border(1, line).Radius(4)
}
func (d *desktop) drawer(c *ui.Context, h float32) {
	if d.page == nil {
		return
	}
	ui.DialogBase(c, &d.showFilters, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, .31))
		panel.Absolute().Top(0).Right(0).Width(503).Height(h).Background(paper).PaddingX(26).Font(tokens.Font.En)
		row(c, 54).Children(func() {
			heading(c, "筛选请求")
			ui.Spacer(c)
			action(c, "关闭", func() { d.showFilters = false }).Size(36, 36).Children(func() { label(c, "×", 24, ink) })
		})
		rule(c)
		ui.Scroll(c).FillWidth().Grow(1).Basis(0).Children(func() {
			f, p := &d.filters, d.page
			var periodsList []string
			for _, k := range usagePeriods {
				periodsList = append(periodsList, periods[k])
			}
			if f.extra.Period.Last() > 0 && f.extra.Period != lastDay {
				periodsList = append(periodsList, periodName(f.extra.Period))
			}
			if f.window != "" {
				periodsList = append(periodsList, f.window)
			}
			choice(c, "时间范围", &f.Period, append(periodsList, customPeriod))
			if f.Period == customPeriod {
				f.dates(c)
			}
			d.extraFilters(c, f, p)
			ui.Box(c).Height(24)
		})
		if d.filters.issue != "" {
			paragraph(c, d.filters.issue)
		}
		rule(c)
		row(c, 68).Gap(10).Children(func() {
			button(c, "清空条件", false, d.resetRequestFilters)
			ui.Spacer(c)
			button(c, "取消", false, func() { d.showFilters = false })
			button(c, "查看请求", true, d.applyFilters)
		})
	})
}
