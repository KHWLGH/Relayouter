package ledger

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

// A filter or page change replaces this result rather than adding an
// entry to the navigation stack for every control the user touched.
func (d *Explorer) FilterRequests(q stats.Query) {
	if d.Query.Model != q.Model && d.Query.Answer == q.Answer {
		q.Answer = ""
	}
	if q.Period != d.Query.Period || q.Since != d.Query.Since || q.Before != d.Query.Before {
		q.Pick = stats.Span{}
		q.Rank = stats.RankPick{}
	}
	if d.RequestJump {
		d.keepManualFilters(q)
	}
	d.ShowFilters = false
	d.Inspected = nil
	d.Selected, d.SelectedOnRead = 0, 0
	d.RequestList.ScrollTo(0, ui.Start)
	d.Query = q
	d.Host.Read()
}

// A chart, account or route lends its constraints to one visit. Remember
// only what the reader changed there for the next ordinary visit. History
// navigation still restores the exact temporary list and its position.
func (d *Explorer) keepManualFilters(q stats.Query) {
	if d.LastRequests.Section == "" {
		d.LastRequests = core.Location{Section: "02-Requests", Tab: "请求", Query: d.Base()}
	}
	last := &d.LastRequests
	before := last.Query
	prev := d.Query
	for _, f := range []struct {
		was, value string
		stored     *string
	}{
		{prev.Agent, q.Agent, &last.Query.Agent},
		{prev.Model, q.Model, &last.Query.Model},
		{prev.Answer, q.Answer, &last.Query.Answer},
		{prev.Provider, q.Provider, &last.Query.Provider},
		{prev.Outcome, q.Outcome, &last.Query.Outcome},
		{prev.Measure, q.Measure, &last.Query.Measure},
		{prev.Search, q.Search, &last.Query.Search},
		{prev.Account, q.Account, &last.Query.Account},
		{prev.Caller, q.Caller, &last.Query.Caller},
		{prev.Purpose, q.Purpose, &last.Query.Purpose},
		{prev.Computer, q.Computer, &last.Query.Computer},
	} {
		if f.was != f.value {
			*f.stored = f.value
		}
	}
	if q.Source != prev.Source || q.Through != prev.Through {
		last.Query.Source, last.Query.Through = q.Source, q.Through
	}
	if q.Masked != prev.Masked {
		last.Query.Masked = q.Masked
	}
	if q.Period != prev.Period || q.Since != prev.Since || q.Before != prev.Before {
		last.Query.Period, last.Query.Since, last.Query.Before = q.Period, q.Since, q.Before
	}
	if last.Query != before {
		last.Query.Offset, last.FirstRow, last.LastRow, last.Selected = 0, 0, 0, 0
	}
}

func (d *Explorer) ResetRequestFilters() {
	d.RequestJump = false
	d.FilterRequests(d.Base())
}

func (d *Explorer) quickFilters(c *ui.Context, p *stats.Page) {
	widgets.Row(c, 58).Gap(10).Children(func() {
		q := d.Query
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
			} else if d.ContentWidth < 655 {
				title = f.kind
			}
			d.Picker.Field(c, f.kind, *f.value, title, true, func() []widgets.Item {
				opts := make([]widgets.Item, 0, len(f.groups))
				for _, g := range f.groups {
					n := d.CountTokens(g.Tokens, g.Input, g.Output)
					opts = append(opts, widgets.Item{ID: g.ID, Name: d.groupName(f.kind, g), Note: widgets.ShortNum(n)})
				}
				return opts
			}, func(selected string) {
				*f.value = selected
				q.Offset = 0
				d.FilterRequests(q)
			})
		}
		src := make([]widgets.NamedValue, 0, len(sources)+1)
		for i, v := range sources {
			src = append(src, widgets.NamedValue{Value: v.id, Name: v.name})
			if i == 0 {
				src = append(src, widgets.NamedValue{Value: "scoped", Name: "经 Magpie"})
			}
		}
		source := d.Query.Source
		if d.Query.Through {
			source = "scoped"
		}
		widgets.SelectValue(c, "来源", source, src, func(value string) {
			q := d.Query
			q.Source = value
			q.Through = false
			if value == "scoped" {
				q.Source = ""
				q.Through = true
			}
			q.Offset = 0
			d.FilterRequests(q)
		}).Width(123).MinWidth(0).Height(35)
		term := d.Query.Search
		search := widgets.Flex(widgets.SearchField(c, "search", &term, "搜索请求")).Grow(1.25).Label("搜索请求").Tooltip("搜索模型、供应商或 Agent   Ctrl + F").OnChange(func() { d.SearchRequests(term) }).OnSubmit(d.Host.Read)
		if d.FocusLedgerSearch {
			search.Focus()
			d.FocusLedgerSearch = false
		}
	})
	extra := d.Query
	extra.Through = false
	extra.Offset = 0
	extra.Outcome, extra.Search, extra.Source, extra.Model, extra.Provider, extra.Agent = "", "", "", "", "", ""
	filter := d.Query
	filter.Offset = 0
	if !filter.Overview() {
		widgets.Row(c, 33).Gap(8).Children(func() {
			if p.Query == d.Query {
				v := p.Selection
				vendor := widgets.RankedVendor(d.Query.Provider, d.Query.Rank)
				widgets.Label(c, fmt.Sprintf("%s 次请求    /    %s Token    /    %s", widgets.Number(v.Calls), widgets.Number(v.Tokens), widgets.Money(v.Cost, vendor, 4)), 13, widgets.Ink).Tooltip("当前筛选范围内的全部用量\n" + widgets.CostDetails(v.Cost, vendor)).MinWidth(0)
			} else {
				widgets.Label(c, "正在查询…", 13, widgets.Body)
			}
			if d.Query.Pick.Active() || d.Query.Rank.By != "" {
				ui.Spacer(c)
				if d.Query.Rank.By != "" {
					title := d.rankTitle(d.Query.Rank)
					widgets.Action(c, "取消排行筛选", func() { d.PickRank(stats.RankPick{}) }).Height(29).PaddingX(8).Gap(6).Background(widgets.Shade).Tooltip(title).Children(func() {
						widgets.Label(c, title, 13, widgets.Ink).MaxWidth(125).MinWidth(0)
						widgets.Label(c, "×", 13, widgets.Ink)
					})
				}
				if !d.Query.Pick.Active() {
					return
				}
				widgets.Action(c, "取消时段筛选", func() { d.PickInterval(stats.Span{}) }).Height(29).PaddingX(8).Background(widgets.Shade).Children(func() {
					widgets.Label(c, IntervalLabel(d.Query.Pick)+"  ×", 13, widgets.Ink)
				})
				return
			}
			if !extra.Overview() {
				description := FilterDescription(extra)
				widgets.Flex(widgets.Label(c, description, 13, widgets.Body)).TextAlign(ui.End).Tooltip(description)
				widgets.Action(c, "清除附加条件", func() {
					q := d.Query
					d.FilterRequests(stats.Query{Period: q.Period, Outcome: q.Outcome, Search: q.Search, Source: q.Source, Through: q.Through, Model: q.Model, Provider: q.Provider, Agent: q.Agent})
				}).Padding(5).Children(func() { widgets.Label(c, "移除 ×", 13, widgets.Ink) })
			}
		})
	}
	widgets.Rule(c)
}

func (d *Explorer) Records(c *ui.Context, width float32) {
	p := d.Page
	widgets.Rule(c)
	if d.Inspected != nil {
		d.requestInspector(c, *d.Inspected)
		return
	}
	d.quickFilters(c, p)
	small := width < 665
	widgets.Row(c, 52).Gap(min(6, max(3, (width-510)/20))).Children(func() {
		for _, t := range outcomes {
			b := widgets.TabControl(c, t.name, t.name, d.Query.Outcome == t.id, func() { q := d.Query; q.Outcome = t.id; q.Offset = 0; d.FilterRequests(q) })
			if small {
				b.PaddingX(4)
			}
		}
		ui.Spacer(c)
		q := d.Query
		q.Offset = 0
		if !q.Overview() {
			widgets.Action(c, "清空筛选", d.ResetRequestFilters).Padding(6).Children(func() { widgets.Label(c, "重置", 14, widgets.Body) })
		}
		for _, title := range []string{"趋势", "热力图"} {
			widgets.TabControl(c, "请求"+title, title, d.Options.RequestChart == title, func() { d.toggleRequestChart(title) })
		}
		widgets.Button(c, "筛选", !q.Overview(), d.OpenFilters)
		title := "导出 CSV"
		if d.exporting {
			title = "导出中…"
		}
		disabled := d.Index == nil || d.exporting || d.Reading || d.Page.Total == 0 || d.Preview != nil || p.Query != d.Query
		if small {
			widgets.Action(c, title, d.exportRequests).Disabled(disabled).Size(34, 34).Tooltip(title).Children(func() {
				widgets.Icon(c, "export", 17, widgets.Body)
			})
		} else {
			widgets.Button(c, title, false, d.exportRequests).Disabled(disabled)
		}
	})
	d.requestRows(c, p, width)
	widgets.Rule(c)
	widgets.Row(c, 49).Gap(7).Children(func() {
		start := p.Query.Offset
		if p.Total > 0 {
			start++
		}
		widgets.Label(c, fmt.Sprintf("%s – %s   /   %s", widgets.Number(start), widgets.Number(p.Query.Offset+len(p.Rows)), widgets.Number(p.Total)), 14, widgets.Body)
		ui.Spacer(c)
		last := max(0, (p.Total-1)/stats.PageSize*stats.PageSize)
		for _, v := range []struct {
			title  string
			offset int
		}{
			{"首页", 0}, {"prev", p.Query.Offset - stats.PageSize}, {"next", p.Query.Offset + stats.PageSize}, {"末页", last},
		} {
			at := max(0, min(last, v.offset))
			disabled := at == p.Query.Offset || d.Reading || p.Query != d.Query
			color := widgets.Ink
			if disabled {
				color = widgets.Dim
			}
			widgets.Action(c, v.title, func() { q := d.Query; q.Offset = at; d.FilterRequests(q) }).Disabled(disabled).Size(44, 34).Children(func() {
				if widgets.Icons[v.title] != nil {
					widgets.Icon(c, v.title, 19, color)
				} else {
					widgets.Label(c, v.title, 14, color)
				}
			})
		}
	})
}

// The plot scrolls away with the rows. Its successor, the column names,
// stays pinned even when a small window also has a second row of presets.
func (d *Explorer) requestRows(c *ui.Context, p *stats.Page, width float32) {
	headers := 0
	d.RequestList.Header = nil
	if d.Options.RequestChart != "" {
		headers = 2
		d.RequestList.Header = func(i int) bool { return i < 2 }
	} else {
		tableHeader(c, true)
	}
	count := len(p.Rows)
	if p.Query != d.Query {
		count = 0
	}
	chosen := d.Selected + headers
	d.RequestList.Selected = &chosen
	if count == 0 {
		d.RequestList.Selected = nil
	}
	d.RequestList.SelectionColor = widgets.Shade
	d.RequestList.SelectionTextColor = widgets.Ink
	list := ui.List(c.Key("请求结果"), &d.RequestList, headers+max(1, count), func(i int) {
		switch i - headers {
		case -2:
			ui.Column(c).FillWidth().Background(widgets.Paper).Children(func() { d.requestChart(c, width) })
		case -1:
			ui.Column(c).FillWidth().Background(widgets.Paper).Children(func() { tableHeader(c, true) })
		default:
			if count == 0 {
				msg := "没有符合条件的请求"
				if p.Query != d.Query {
					msg = "正在筛选请求…"
				}
				widgets.Empty(c, msg)
				return
			}
			d.requestRow(c, i-headers, p.Rows[i-headers], true)
		}
	}).FillWidth().Grow(1).Basis(0).MinHeight(0)
	if list.Changed() && chosen >= headers && chosen < headers+count {
		d.Selected = chosen - headers
	}
}

func (d *Explorer) LeaveRequest() {
	d.Inspected = nil
	row := d.Selected
	if d.Options.RequestChart != "" {
		row += 2
	}
	if row >= d.InspectFirst && row <= d.InspectLast {
		d.RequestList.ScrollTo(d.InspectFirst, ui.Start)
	} else {
		d.RequestList.ScrollIntoView(row)
	}
}

func SameRequest(a, b stats.Request) bool {
	return a.Route == b.Route && a.At.Equal(b.At) && a.Agent == b.Agent && a.Model == b.Model &&
		a.Provider == b.Provider && a.Source == b.Source && a.Attempt == b.Attempt && a.Session == b.Session
}

func (d *Explorer) canMoveInspector(delta int) bool {
	if d.Page == nil || d.Inspected == nil || d.Reading || d.Page.Query != d.Query {
		return false
	}
	i := d.Selected
	rows := d.Page.Rows
	return i >= 0 && i < len(rows) && i+delta >= 0 && i+delta < len(rows) && SameRequest(rows[i], *d.Inspected)
}

func (d *Explorer) MoveInspector(delta int) {
	if !d.canMoveInspector(delta) {
		return
	}
	d.Selected += delta
	d.Inspected = &d.Page.Rows[d.Selected]
}

func (d *Explorer) requestInspector(c *ui.Context, r stats.Request) {
	widgets.Row(c, 54).Gap(12).Children(func() {
		for i, v := range []string{"上一条", "下一条"} {
			delta := 2*i - 1
			widgets.Button(c, v, false, func() { d.MoveInspector(delta) }).Disabled(!d.canMoveInspector(delta)).Tooltip(v + "   " + []string{"←", "→"}[i])
		}
		ui.Spacer(c)
		if r.Session != "" {
			widgets.Button(c, "同一会话", false, func() { d.Host.Requests(stats.Query{Period: usage.All, Session: r.Session}) })
			widgets.Button(c, "阅读会话", false, func() { d.Host.OpenConversation(r.Session) })
		}
		if r.Route > 0 || r.Session != "" {
			widgets.Button(c, "上下文", true, func() { d.Host.OpenRequestContext(r) })
		}
	})
	widgets.Rule(c)
	widgets.ScrollPage(c, fmt.Sprintf("请求详情-%d-%d", d.Selected, d.Page.Query.Offset), func() {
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
					ui.Box(c).Size(16, 16).Background(widgets.Ink).Radius(2).Center().MarginRight(8).Children(func() { widgets.Label(c, "!", 12, widgets.Reverse).FontWeight(700) })
				} else if strings.HasSuffix(s, "成功") || s == "本地" {
					ui.Box(c).Size(16, 16).Border(1, color).Radius(8).Center().MarginRight(8).Children(func() { widgets.Icon(c, "ok", 12, color) })
				}
			}
			t := widgets.Label(c, widgets.Display(s), size, color).MinWidth(0).MarginRight(8)
			if active && i == 1 {
				t.FontWeight(700)
			}
			if i == 1 || i == 2 {
				t.Tooltip(widgets.Display(s))
			}
		})
	}
}

func tableHeader(c *ui.Context, wide bool) {
	cols := []string{"时间", "模型", "供应商", "耗时", "状态"}
	if wide {
		cols = []string{"时间", "模型", "供应商", "Tokens", "耗时", "状态"}
	}
	widgets.Row(c, 31).Children(func() { fields(c, wide, cols, widgets.Body, 13, false) })
	widgets.Rule(c)
}

func (d *Explorer) requestRow(c *ui.Context, i int, r stats.Request, wide bool) {
	height := widgets.Tokens.Sizes.LogRow
	if wide {
		height = 46
	}
	active := d.Section == "02-Requests" && i == d.Selected
	b := widgets.Action(c, fmt.Sprintf("请求 %d", i+1), func() {
		if d.Section == "01-Usage" {
			q := d.Base()
			q.Through = d.Options.Through
			d.Host.Navigate(core.Location{Section: "02-Requests", Tab: "请求", Query: q, RequestJump: true, Selected: i, Inspected: &r})
			return
		}
		d.Selected = i
		d.InspectFirst, d.InspectLast = d.RequestList.Visible()
		d.Inspected = &r
	}).FillWidth().Height(height - 1).Justify(ui.Start).Disabled(d.Page.Query != d.Query)
	color := widgets.Ink
	if active {
		b.Background(widgets.Shade)
	}
	b.Children(func() {
		stamp := r.At.Format("15:04:05")
		if d.Query.Period != usage.Today || d.Query.Pick.Active() {
			stamp = r.At.Format("01/02 15:04")
		}
		status := r.Status
		if r.Code > 0 {
			status = strconv.Itoa(r.Code)
			if wide {
				status += "   " + r.Status
			}
		}
		values := []string{stamp, r.Model, r.Provider, widgets.Seconds(r.Duration), status}
		if wide {
			values = []string{stamp, r.Model, r.Provider, widgets.Number(r.Input + r.Output + r.Read + r.Write), widgets.Seconds(r.Duration), status}
		}
		fields(c, wide, values, color, 14, active)
	})
	widgets.Rule(c)
}

func (d *Explorer) detail(c *ui.Context, r stats.Request) {
	widgets.Row(c, 41).Children(func() {
		widgets.Heading(c, "请求详情")
		ui.Spacer(c)
		widgets.Label(c, sourceName(r.Source), 14, widgets.Body)
		widgets.Action(c, "请求诊断", func() { d.inspectTiming(r) }).MarginLeft(12).Padding(7).Gap(6).Children(func() {
			widgets.Label(c, "诊断", 14, widgets.Ink).FontWeight(600)
			widgets.Icon(c, "next", 16, widgets.Body)
		})
	})
	code := strconv.Itoa(r.Code)
	if r.Code == 0 {
		code = "—"
	}
	ui.Box(c).FillWidth().Height(63).MarginTop(1).MarginBottom(4).Background(widgets.Sky).Clip().Children(func() {
		widgets.Echo(c, code, "", 11, 6, 40)
		widgets.Label(c, r.Status, 14, widgets.SkyInk).FontWeight(700).Absolute().Left(104).Bottom(18)
		ui.Box(c).Absolute().Right(10).Top(15).Size(66, 33).Draw(func(p *ui.Painter, b ui.Rect) {
			for i := 0; i < 3; i++ {
				col := ui.Hex("#FFFFFF")
				if i == 2 {
					col = widgets.SkyInk
				}
				x, y := b.X+float32(i)*22, b.Y
				var path ui.Path
				path.MoveTo(x, y).LineTo(x+6, y).LineTo(x+17, y+16).LineTo(x+6, y+32).LineTo(x, y+32).LineTo(x+11, y+16).Close()
				p.FillPath(&path, col)
			}
		})
	})
	widgets.KeyValue(c, "请求时间", r.At.Format(time.DateTime))
	if r.Kind != "" {
		widgets.KeyValue(c, "请求用途", purposeLabel(usage.PurposeOf(r.Kind)))
	}
	for _, target := range []struct{ name, value string }{{"模型", r.Model}, {"供应商", r.Provider}, {"Agent", r.Agent}} {
		if target.value == "" {
			widgets.KeyValue(c, target.name, "")
			continue
		}
		widgets.Action(c, "筛选"+target.name, func() {
			q := d.Query
			q.Offset = 0
			switch target.name {
			case "模型":
				q.Model = r.Model
			case "供应商":
				q.Provider = r.Provider
			case "Agent":
				q.Agent = r.Agent
			}
			d.FilterRequests(q)
		}).FillWidth().Height(36).Gap(8).Tooltip("筛选" + target.name + "   /   " + target.value).Children(func() {
			widgets.Label(c, target.name, 14, widgets.Body)
			widgets.Flex(widgets.Label(c, target.value, 14, widgets.Ink)).TextAlign(ui.End)
			widgets.Icon(c, "next", 14, widgets.Body)
		})
	}
	if r.Route != 0 {
		widgets.Action(c, "打开请求路由", func() { d.Host.OpenRoute(r) }).FillWidth().Height(36).Gap(10).Children(func() {
			widgets.Label(c, "请求路由", 14, widgets.Body)
			ui.Spacer(c)
			widgets.Label(c, "#"+strconv.FormatInt(r.Route, 10), 15, widgets.Ink)
			widgets.Icon(c, "next", 16, widgets.Ink)
		})
	}
	widgets.KeyValue(c, "首字 / 总耗时", widgets.Seconds(r.TTFT)+"   /   "+widgets.Seconds(r.Duration))
	widgets.Rule(c)
	widgets.Row(c, 43).Children(func() { widgets.Heading(c, "Token 明细") })
	widgets.KeyValue(c, "输入 / 输出", widgets.Number(r.Input)+"   /   "+widgets.Number(r.Output))
	if r.Reasoning > 0 {
		widgets.KeyValue(c, "其中推理", widgets.Number(r.Reasoning))
	}
	widgets.KeyValue(c, "缓存读取 / 写入", widgets.Number(r.Read)+"   /   "+widgets.Number(r.Write))
	cost := "暂无价格"
	if r.Source == usage.SourceProbe || r.Source == usage.SourceSearch || r.Source == usage.SourceMCP || r.Source == "rejected" {
		cost = "不计入统计"
	} else if r.Priced {
		cost = widgets.Money(r.Cost, r.Provider, 6)
	}
	widgets.KeyValue(c, "预估费用", cost)
	if r.Code == 429 {
		widgets.Label(c, "上游请求频率受限", 14, widgets.Body).MarginTop(8)
	}
	if r.Caller != "" {
		widgets.LinkRow(c, "同一网关密钥", "请求", func() { d.Host.Requests(stats.Query{Period: d.Query.Period, Caller: r.Caller}) })
	}
	if r.UpstreamKey != "" {
		widgets.LinkRow(c, "同一上游密钥", "请求", func() {
			d.Host.Requests(stats.Query{Period: d.Query.Period, Provider: r.Provider, UpstreamKey: r.UpstreamKey})
		})
	}
	if r.Provider != "" && r.Session == "" {
		widgets.Button(c, "同一供应商", false, func() { q := d.Base(); q.Provider = r.Provider; d.Host.Requests(q) })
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

func (d *Explorer) Drawer(c *ui.Context, h float32) {
	if d.Page == nil {
		return
	}
	ui.DialogBase(c, &d.ShowFilters, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, .31))
		panel.Absolute().Top(0).Right(0).Width(503).Height(h).Background(widgets.Paper).PaddingX(26).Font(widgets.Tokens.Font.En)
		widgets.Row(c, 54).Children(func() {
			widgets.Heading(c, "筛选请求")
			ui.Spacer(c)
			widgets.Action(c, "关闭", func() { d.ShowFilters = false }).Size(36, 36).Children(func() { widgets.Label(c, "×", 24, widgets.Ink) })
		})
		widgets.Rule(c)
		ui.Scroll(c).FillWidth().Grow(1).Basis(0).Children(func() {
			f, p := &d.Filters, d.Page
			var periodsList []string
			for _, k := range widgets.UsagePeriods {
				periodsList = append(periodsList, widgets.Periods[k])
			}
			if f.Extra.Period.Last() > 0 && f.Extra.Period != widgets.LastDay {
				periodsList = append(periodsList, widgets.PeriodName(f.Extra.Period))
			}
			if f.window != "" {
				periodsList = append(periodsList, f.window)
			}
			widgets.Choice(c, "时间范围", &f.Period, append(periodsList, CustomPeriod))
			if f.Period == CustomPeriod {
				f.Dates(c)
			}
			d.extraFilters(c, f, p)
			ui.Box(c).Height(24)
		})
		if d.Filters.issue != "" {
			widgets.Paragraph(c, d.Filters.issue)
		}
		widgets.Rule(c)
		widgets.Row(c, 68).Gap(10).Children(func() {
			widgets.Button(c, "清空条件", false, d.ResetRequestFilters)
			ui.Spacer(c)
			widgets.Button(c, "取消", false, func() { d.ShowFilters = false })
			widgets.Button(c, "查看请求", true, d.ApplyFilters)
		})
	})
}
