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
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func (d *Explorer) adjustedFilters(q stats.Query) stats.Query {
	if d.Query.Model != q.Model && d.Query.Answer == q.Answer {
		q.Answer = ""
	}
	if q.Purpose != d.Query.Purpose && q.Purpose != usage.PurposeOf(usage.KindMCP) {
		q.MCPServer, q.MCPTool = "", ""
		if q.Purpose != "" && q.Source == usage.SourceMCP {
			q.Source = ""
		}
	}
	if q.PicksMCP() {
		q.MinTTFT, q.MaxTPS = 0, 0
	}
	if q.Period != d.Query.Period || q.Since != d.Query.Since || q.Before != d.Query.Before {
		q.Pick = stats.Span{}
		q.Rank = stats.RankPick{}
	}
	return q
}

// A filter or page change replaces this result rather than adding an
// entry to the navigation stack for every control the user touched.
func (d *Explorer) FilterRequests(q stats.Query) {
	q = d.adjustedFilters(q)
	if d.RequestJump {
		d.keepManualFilters(q)
	}
	d.ShowFilters = false
	d.RequestPeek = false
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
		{prev.MCPServer, q.MCPServer, &last.Query.MCPServer},
		{prev.MCPTool, q.MCPTool, &last.Query.MCPTool},
		{prev.Computer, q.Computer, &last.Query.Computer},
		{prev.Label, q.Label, &last.Query.Label},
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
	if q.MinTTFT != prev.MinTTFT {
		last.Query.MinTTFT = q.MinTTFT
	}
	if q.MaxTPS != prev.MaxTPS {
		last.Query.MaxTPS = q.MaxTPS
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
	widgets.Row(c, 46).Gap(7).Children(func() {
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
				src = append(src, widgets.NamedValue{Value: "scoped", Name: "经网关"})
			}
		}
		source := d.Query.Source
		if d.Query.Through {
			source = "scoped"
		}
		widgets.SelectValue(c, "来源", source, src, func(value string) {
			q := d.Query
			if value != usage.SourceMCP && (value != "" || q.Source == usage.SourceMCP) {
				q.MCPServer, q.MCPTool = "", ""
				if q.Purpose == usage.PurposeOf(usage.KindMCP) && value != "" {
					q.Purpose = ""
				}
			}
			q.Source = value
			q.Through = false
			if value == "scoped" {
				q.Source = ""
				q.Through = true
			}
			q.Offset = 0
			d.FilterRequests(q)
		}).Width(103).MinWidth(0).Height(30)
		term := d.Query.Search
		search := widgets.Tip(c, widgets.Flex(widgets.SearchField(c, "search", &term, "搜索请求")).Grow(1.25).Label(i18n.T("搜索请求")), "搜索请求与应答模型、上游、供应商、Agent、推理强度、完整会话 ID 或 MCP 服务器与工具   Ctrl + F").OnChange(func() { d.SearchRequests(term) }).OnSubmit(d.Host.Read)
		if d.FocusLedgerSearch {
			d.FocusRequestList = false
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
			if p.Query != d.Query {
				widgets.Label(c, "正在查询…", 13, widgets.Body)
			} else if d.Query.PicksMCP() {
				d.mcpSummary(c, p)
			} else {
				v := p.Selection
				vendor := widgets.RankedVendor(d.Query.Provider, d.Query.Rank)
				widgets.Tip(c, widgets.Label(c, i18n.F("%s 次请求    /    %s Token    /    %s", widgets.Number(v.Calls), widgets.Number(v.Tokens), widgets.Money(v.Cost, vendor, 4)), 13, widgets.Ink), "当前筛选范围内的全部用量\n"+widgets.CostDetails(v.Cost, vendor)).MinWidth(0)
			}
			if d.Query.Pick.Active() || d.Query.Rank.By != "" {
				ui.Spacer(c)
				if d.Query.Rank.By != "" {
					title := d.rankTitle(d.Query.Rank)
					widgets.Tip(c, widgets.Action(c, "取消排行筛选", func() { d.PickRank(stats.RankPick{}) }).Height(29).PaddingX(8).Gap(6).Background(widgets.Shade), title).Children(func() {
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
				widgets.Tip(c, widgets.Flex(widgets.Label(c, description, 13, widgets.Body)).TextAlign(ui.End), description)
				widgets.Action(c, "清除附加条件", func() {
					q := d.Query
					if q.MCPServer != "" || q.MCPTool != "" {
						q.MCPServer, q.MCPTool, q.Offset = "", "", 0
						d.FilterRequests(q)
						return
					}
					d.FilterRequests(stats.Query{Period: q.Period, Outcome: q.Outcome, Search: q.Search, Source: q.Source, Through: q.Through, Model: q.Model, Provider: q.Provider, Agent: q.Agent})
				}).Padding(5).Children(func() { widgets.Label(c, "移除 ×", 13, widgets.Ink) })
			}
		})
	}
	widgets.Rule(c)
}

func (d *Explorer) GoToRequestPage() {
	q := d.Query
	if d.Page == nil || d.Page.Query != q || d.Reading || d.Page.Total <= stats.PageSize {
		return
	}
	pages := (d.Page.Total-1)/stats.PageSize + 1
	s := &core.Sheet{Title: "跳转到指定页", Submit: "跳转", Width: 360}
	var input string
	s.SubmitLocal = func() {
		if d.Page == nil || d.Reading || d.Query != q || d.Page.Query != q {
			s.Issue = "请求列表已更新，请重新选择页码"
			return
		}
		page, err := strconv.Atoi(strings.TrimSpace(input))
		if err != nil || page < 1 || page > pages {
			s.Issue = fmt.Sprintf("请输入 1 到 %d 之间的整数", pages)
			return
		}
		offset := (page - 1) * stats.PageSize
		if offset >= d.Page.Total {
			s.Issue = "记录数已变化，请重新选择页码"
			return
		}
		d.Host.PromptSheet(nil)
		if q.Offset != offset {
			q.Offset = offset
			d.FilterRequests(q)
		}
	}
	s.Body = func(c *ui.Context) {
		widgets.KeyValue(c, "当前页", fmt.Sprintf("%d / %d", q.Offset/stats.PageSize+1, pages))
		widgets.Input(c, "页码", fmt.Sprintf("1 – %d", pages), &input).AutoFocus().OnSubmit(s.SubmitLocal)
	}
	d.Host.PromptSheet(s)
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
	// Keep chart, filter and export actions reachable when translated
	// outcome tabs no longer fit on one line.
	q := d.Query
	q.Offset = 0
	collapse := false
	if i18n.Lang() != "zh" && width < 1040 {
		available := width - 82
		reserve := func(text string) {
			w, _ := c.MeasureText(0, ui.Span{Text: i18n.T(text), Size: 14, Font: c.Theme().Font, Weight: 650})
			available -= w + 18
		}
		for _, title := range []string{"趋势", "热力图", "筛选"} {
			reserve(title)
		}
		if !small {
			reserve("导出 CSV")
		}
		if !q.Overview() {
			reserve("重置")
		}
		for _, t := range outcomes {
			reserve(t.name)
		}
		collapse = available < 0
	}
	widgets.Row(c, 39).Gap(min(6, max(3, (width-510)/20))).Children(func() {
		var options []widgets.NamedValue
		for _, t := range outcomes {
			if d.Query.PicksMCP() && t.id != "" && t.id != "success" && t.id != "failed" && t.id != d.Query.Outcome {
				continue
			}
			if collapse {
				name := t.name
				if t.id == "canceled" {
					name = "已取消"
				}
				options = append(options, widgets.NamedValue{Name: name, Value: t.id})
				continue
			}
			b := widgets.TabControl(c, t.name, t.name, d.Query.Outcome == t.id, func() { q := d.Query; q.Outcome = t.id; q.Offset = 0; d.FilterRequests(q) })
			if small {
				b.PaddingX(4)
			}
		}
		if collapse {
			widgets.SelectValue(c, "请求状态", d.Query.Outcome, options, func(value string) {
				q := d.Query
				q.Outcome, q.Offset = value, 0
				d.FilterRequests(q)
			}).Width(138).MinWidth(86).Shrink(1)
		}
		ui.Spacer(c)
		if !q.Overview() {
			widgets.Action(c, "清空筛选", d.ResetRequestFilters).Padding(6).Children(func() { widgets.Label(c, "重置", 14, widgets.Body) })
		}
		for _, title := range []string{"趋势", "热力图"} {
			widgets.TabControl(c, "请求"+title, title, d.Options.RequestChart == title, func() { d.toggleRequestChart(title) })
		}
		widgets.Tip(c, widgets.Button(c, "筛选", !q.Overview(), d.OpenFilters), "更多筛选条件   F")
		title := "导出 CSV"
		if d.exporting {
			title = "导出中…"
		}
		disabled := d.Index == nil || d.exporting || d.Reading || d.Page.Total == 0 || d.Preview != nil || p.Query != d.Query
		if small {
			widgets.Tip(c, widgets.Action(c, title, d.exportRequests).Disabled(disabled).Size(34, 34), title).Children(func() {
				widgets.Icon(c, "export", 17, widgets.Body)
			})
		} else {
			widgets.Button(c, title, false, d.exportRequests).Disabled(disabled)
		}
	})
	d.requestRows(c, p, width)
	widgets.Rule(c)
	canPeek := d.peekAvailable()
	if d.RequestPeek && canPeek {
		d.peekBar(c, p.Rows[d.Selected])
		widgets.Rule(c)
	}
	widgets.Row(c, 37).Gap(5).Children(func() {
		start := p.Query.Offset
		if p.Total > 0 {
			start++
		}
		counter := fmt.Sprintf("%s – %s   /   %s", widgets.Number(start), widgets.Number(p.Query.Offset+len(p.Rows)), widgets.Number(p.Total))
		if p.Total > stats.PageSize {
			jump := widgets.Action(c, "跳转到指定页", d.GoToRequestPage).Height(28).Gap(4).Disabled(d.Reading || p.Query != d.Query)
			widgets.Tip(c, jump, "跳转到指定页   Ctrl + G").Children(func() {
				widgets.Label(c, counter, 14, widgets.Body)
				ui.Icon(c, widgets.DownIcon).Size(14, 14).TextColor(widgets.Body)
			})
		} else {
			widgets.Label(c, counter, 14, widgets.Body)
		}
		d.trafficStatus(c)
		widgets.Tip(c, widgets.Segment(c, "请求速览", "速览", d.RequestPeek, d.TogglePeek).Disabled(!canPeek), "速览所选请求   空格").KeepFocus()
		if width >= 590 {
			widgets.Label(c, "Space", 11, widgets.Body).Font(widgets.Tokens.Font.Mo).MarginRight(10)
		}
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
			widgets.Action(c, v.title, func() { q := d.Query; q.Offset = at; d.FilterRequests(q) }).Disabled(disabled).Size(37, 28).Children(func() {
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
		d.tableHeader(c)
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
	list := widgets.List(c.Key("请求结果"), &d.RequestList, headers+max(1, count), func(i int) {
		switch i - headers {
		case -2:
			ui.Column(c).FillWidth().Background(widgets.Paper).Children(func() { d.requestChart(c, width) })
		case -1:
			ui.Column(c).FillWidth().Background(widgets.Paper).Children(func() { d.tableHeader(c) })
		default:
			if count == 0 {
				if p.Query != d.Query {
					widgets.Empty(c, "正在筛选请求…")
					return
				}
				scene := widgets.Platform
				if d.Query.Search != "" {
					scene = widgets.WindblownPages
				}
				widgets.EmptyScene(c, scene, "没有符合条件的请求")
				return
			}
			d.requestRow(c, i-headers, p.Rows[i-headers])
		}
	})
	if d.FocusRequestList && !c.FocusTakesText() && d.RequestList.Focus(c) {
		d.FocusRequestList = false
	}
	if chosen >= headers && chosen < headers+count {
		if list.Changed() {
			d.Selected = chosen - headers
		}
		if list.Submitted() {
			d.inspectRow(chosen-headers, p.Rows[chosen-headers])
		}
	}
}

func (d *Explorer) LeaveRequest() {
	d.Inspected = nil
	d.FocusRequestList = true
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
	if a.Source == usage.SourceMCP && (a.MCPServer != b.MCPServer || a.Requested != b.Requested) {
		return false
	}
	return a.Route == b.Route && a.At.Equal(b.At) && a.Agent == b.Agent && a.Model == b.Model &&
		a.Provider == b.Provider && a.Source == b.Source && a.Attempt == b.Attempt && a.Session == b.Session && a.Computer == b.Computer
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

func (d *Explorer) canReadSession(r stats.Request) bool {
	return !d.DisabledPages.Sessions && !r.Remote && r.Session != ""
}

func (d *Explorer) requestInspector(c *ui.Context, r stats.Request) {
	widgets.Row(c, 43).Gap(8).Children(func() {
		for i, v := range []string{"上一条", "下一条"} {
			delta := 2*i - 1
			widgets.Tip(c, widgets.Button(c, v, false, func() { d.MoveInspector(delta) }).Disabled(!d.canMoveInspector(delta)), v+"   "+[]string{"←", "→"}[i])
		}
		ui.Spacer(c)
		if r.Session != "" {
			widgets.Button(c, "同一会话", false, func() {
				q := d.Query.TimeRange()
				q.Session = r.Session
				q.Computer = r.Computer
				d.Host.Requests(q)
			})
		}
		if d.canReadSession(r) {
			widgets.Button(c, "阅读会话", false, func() { d.Host.OpenConversation(r.Session) })
		}
		if !r.Remote && (r.Route > 0 || r.Session != "") {
			widgets.Button(c, "上下文", true, func() { d.Host.OpenRequestContext(r) })
		}
	})
	widgets.Rule(c)
	widgets.ScrollPage(c, fmt.Sprintf("请求详情-%d-%d", d.Selected, d.Page.Query.Offset), func() {
		d.detail(c, r)
	})
}

func hasLocalContent(r stats.Request) bool {
	return !r.Remote && (r.Session != "" || r.Agent == "agy" || r.Agent == "antigravity")
}

func (d *Explorer) detail(c *ui.Context, r stats.Request) {
	widgets.Row(c, 46).PaddingX(10).Gap(10).Background(widgets.Soft).Children(func() {
		widgets.Heading(c, "请求详情")
		d.requestStatus(c, r)
		widgets.Label(c, sourceName(r.Source), 13, widgets.Body)
		ui.Spacer(c)
		widgets.Tip(c, widgets.Label(c, r.At.In(widgets.DisplayZone()).Format(time.DateTime), 13, widgets.Body), "请求时间")
		widgets.Action(c, "请求诊断", func() { d.inspectTiming(r) }).Padding(7).Gap(4).Children(func() {
			widgets.Label(c, "诊断", 13, widgets.Ink).FontWeight(600)
			widgets.Icon(c, "next", 14, widgets.Body)
		})
	})
	if r.Source == usage.SourceMCP {
		d.mcpDetail(c, r)
	} else if r.Kind != "" {
		widgets.KeyValue(c, "请求用途", purposeLabel(usage.PurposeOf(r.Kind)))
	}
	for _, target := range []struct{ name, value string }{{"模型", r.Model}, {"供应商", r.Provider}, {"Agent", r.Agent}} {
		if target.value == "" {
			widgets.KeyValue(c, target.name, "")
			continue
		}
		widgets.Tip(c, widgets.TextAction(c, "筛选"+target.name, func() {
			d.filterRow(target.name, r)
		}).FillWidth().Height(31).Gap(8), i18n.F("筛选%s", i18n.T(target.name))+"   /   "+target.value).Children(func() {
			widgets.Label(c, target.name, 14, widgets.Body)
			ui.Spacer(c)
			switch target.name {
			case "Agent":
				widgets.Brand(c, r.Agent, d.Clients.Icons[r.Agent], 17)
			case "供应商":
				widgets.Brand(c, r.Provider, d.ProviderIcons[r.Provider], 17)
			}
			widgets.Label(c, target.value, 14, widgets.Ink).MinWidth(0).MaxWidthPercent(70)
			widgets.Icon(c, "next", 14, widgets.Body)
		})
	}
	d.requestOrigin(c, r)
	if r.Route != 0 && !r.Remote {
		widgets.TextAction(c, "打开请求路由", func() { d.Host.OpenRoute(r) }).FillWidth().Height(31).Gap(10).Children(func() {
			widgets.Label(c, "请求路由", 14, widgets.Body)
			ui.Spacer(c)
			widgets.Label(c, "#"+strconv.FormatInt(r.Route, 10), 15, widgets.Ink)
			widgets.Icon(c, "next", 16, widgets.Ink)
		})
	}
	if hasLocalContent(r) {
		widgets.LinkRow(c, "本次输入与输出", "从本机会话读取", func() { d.Host.OpenRequestContent(r) })
	}
	if r.Route != 0 && !r.Remote {
		widgets.LinkRow(c, "请求与响应", "HTTP 头、正文与归档", func() { d.Host.OpenRequestWire(r) })
	} else if r.Remote {
		widgets.KeyValue(c, "请求正文", "请在来源设备上查看")
	}
	if r.Source == usage.SourceMCP {
		widgets.KeyValue(c, "工具耗时", widgets.Seconds(r.Duration))
		widgets.KeyValue(c, "费用", requestCost(r))
	} else {
		d.requestTokens(c, r)
	}
	d.relatedRequests(c, r)
}

func (d *Explorer) requestTokens(c *ui.Context, r stats.Request) {
	widgets.KeyValue(c, "首字 / 总耗时", widgets.Seconds(r.TTFT)+"   /   "+widgets.Seconds(r.Duration))
	if r.TPS > 0 {
		widgets.KeyValue(c, "实测输出速度", fmt.Sprintf("%.1f Token/s", r.TPS))
	} else if r.FloorTPS > 0 {
		widgets.KeyValue(c, "估算输出速度下限", fmt.Sprintf("≥ %.1f Token/s", r.FloorTPS))
	}
	widgets.Rule(c)
	widgets.Row(c, 43).Children(func() {
		widgets.Heading(c, "Token 明细")
		if r.Session != "" {
			ui.Spacer(c)
			widgets.Action(c, "会话缓存诊断", func() { d.Host.OpenSessionCache(r.Session, r.Model) }).Height(32).Gap(4).PaddingX(6).Children(func() {
				widgets.Label(c, "缓存诊断", 13, widgets.Ink)
				widgets.Icon(c, "next", 14, widgets.Body)
			})
		}
	})
	widgets.KeyValue(c, "输入 / 输出", widgets.Number(r.Input)+"   /   "+widgets.Number(r.Output))
	if r.Reasoning > 0 {
		widgets.KeyValue(c, "其中推理", widgets.Number(r.Reasoning))
	}
	widgets.KeyValue(c, "缓存读取 / 写入", widgets.Number(r.Read)+"   /   "+widgets.Number(r.Write))
	widgets.KeyValue(c, "预估费用", requestCost(r))
	if r.Code == 429 {
		widgets.Label(c, "上游请求频率受限", 14, widgets.Body).MarginTop(8)
	}
}

func (d *Explorer) relatedRequests(c *ui.Context, r stats.Request) {
	if r.Caller != "" {
		name := d.groupName("网关密钥", stats.Group{ID: r.Caller})
		widgets.LinkRow(c, "同一网关密钥", name, func() {
			q := d.Query.TimeRange()
			q.Caller = r.Caller
			d.Host.Requests(q)
		})
	}
	if r.UpstreamKey != "" {
		widgets.LinkRow(c, "同一上游密钥", "请求", func() {
			q := d.Query.TimeRange()
			q.Provider, q.UpstreamKey = r.Provider, r.UpstreamKey
			d.Host.Requests(q)
		})
	}
	if r.Provider != "" && r.Session == "" {
		widgets.LinkRow(c, "同一供应商", "请求", func() {
			q := d.Query.TimeRange()
			q.Provider = r.Provider
			d.Host.Requests(q)
		})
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
		widgets.Scroll(c).Children(func() {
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
