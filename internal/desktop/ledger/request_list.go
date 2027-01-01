package ledger

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func requestCost(r stats.Request) string {
	switch r.Source {
	case usage.SourceProbe, usage.SourceSearch, usage.SourceMCP, "rejected":
		return "不计入统计"
	}
	if !r.Priced {
		return "暂无价格"
	}
	return widgets.Money(r.Cost, r.Provider, 6)
}

func (d *Explorer) requestStatus(c *ui.Context, r stats.Request) {
	label := r.Status
	if r.Code > 0 {
		label = strings.TrimSpace(strconv.Itoa(r.Code) + "  " + label)
	}
	bad := r.Code >= 400 || r.FailedTry || strings.HasSuffix(label, "失败") || strings.HasSuffix(label, "拒绝") || strings.HasSuffix(label, "限流")
	if bad {
		ui.Box(c).Size(14, 14).Background(widgets.Ink).Radius(4).Center().MarginRight(5).Children(func() {
			widgets.Label(c, "!", 11, widgets.Reverse).FontWeight(700)
		})
	}
	widgets.Tip(c, widgets.Label(c, widgets.Display(label), 13, widgets.Ink).MinWidth(0), label)
}

func (d *Explorer) tableHeader(c *ui.Context) {
	widgets.Row(c, 26).Children(func() { d.requestCells(c, nil, false) })
	widgets.Rule(c)
}

// Header and virtual rows use the same column widths. Keep time and
// outcome readable even with long model names, large counts or a date.
func (d *Explorer) requestCells(c *ui.Context, request *stats.Request, selected bool) {
	color, size := widgets.Ink, float32(13)
	if request == nil {
		color, size = widgets.Body, 12
	}
	cell := func(value string, width float32, right bool) ui.Element {
		t := widgets.Tip(c, widgets.Label(c, value, size, color).MinWidth(0), value)
		if width == 0 {
			widgets.Flex(t)
		} else {
			t.Width(width).Shrink(0)
		}
		if right {
			t.TextAlign(ui.End)
		}
		return t
	}
	date := d.Query.Period != usage.Today || d.Query.Pick.Active()
	clockWidth := float32(68)
	if date {
		clockWidth = 83
	}
	stamp, model, provider := "时间", "模型", "供应商"
	mcp := d.Query.PicksMCP()
	tool, server := "工具", "服务器"
	tokens, first, duration, cost := "Tokens", "首字", "耗时", "费用"
	speed := "Token/s"
	showSpeed := !mcp && d.ContentWidth >= 560
	identity := func(label, id, icon string, width float32) {
		if request == nil || id == "" {
			cell(label, width, false)
			return
		}
		ui.Row(c).Width(width).Shrink(0).AlignItems(ui.Center).Gap(5).Children(func() {
			widgets.Brand(c, id, icon, 16)
			cell(label, 0, false)
		})
	}
	if request != nil {
		r := request
		stamp = r.At.In(widgets.DisplayZone()).Format("15:04:05")
		if date {
			stamp = r.At.In(widgets.DisplayZone()).Format("01/02 15:04")
		}
		model, provider = widgets.Display(r.Model), widgets.Display(r.Provider)
		tokens = widgets.Number(r.Input + r.Output + r.Read + r.Write)
		if mcp {
			tool, server = mcpToolName(r.Requested), mcpServerName(r.MCPServer)
		} else if r.Source == usage.SourceMCP {
			model, tokens = "MCP "+mcpLabel(*r), "—"
		}
		duration = widgets.Seconds(r.Duration)
		if showSpeed {
			switch {
			case r.TPS > 0:
				speed = fmt.Sprintf("%.1f", r.TPS)
			case r.FloorTPS > 0:
				speed = fmt.Sprintf("≥%.1f", r.FloorTPS)
			default:
				speed = "—"
			}
		}
		if d.ContentWidth >= 810 {
			first = widgets.Seconds(r.TTFT)
		}
		if d.ContentWidth >= 700 {
			cost = requestCost(*r)
		}
	}
	ui.Row(c).Fill().AlignItems(ui.Center).Gap(7).PaddingX(4).Children(func() {
		cell(stamp, clockWidth, false)
		var name ui.Element
		if mcp {
			name = cell(tool, 0, false).Grow(1.3)
			cell(server, 0, false)
			if d.ContentWidth >= 700 {
				cell(model, 0, false)
			}
		} else {
			name = cell(model, 0, false)
		}
		if selected {
			name.FontWeight(650)
		}
		if d.ContentWidth >= 930 {
			label, id := "Agent", ""
			if request != nil {
				id = request.Agent
				label = widgets.Fallback(d.Clients.Names[id], widgets.Display(id))
			}
			identity(label, id, d.Clients.Icons[id], min(152, d.ContentWidth*.13))
		}
		id := ""
		if request != nil {
			id = request.Provider
		}
		if !mcp || d.ContentWidth >= 810 {
			identity(provider, id, d.ProviderIcons[id], min(148, d.ContentWidth*.14))
		}
		if !mcp {
			cell(tokens, min(96, d.ContentWidth*.13), true)
			if d.ContentWidth >= 810 {
				cell(first, 60, true)
			}
			if showSpeed {
				cell(speed, 62, true)
			}
		}
		cell(duration, 62, true)
		if !mcp && d.ContentWidth >= 700 {
			cell(cost, 78, true)
		}
		ui.Row(c).Width(84).AlignItems(ui.Center).Justify(ui.End).Children(func() {
			if request == nil {
				widgets.Label(c, "状态", size, color)
				return
			}
			d.requestStatus(c, *request)
		})
	})
}

func (d *Explorer) inspectRow(i int, r stats.Request) {
	d.Selected = i
	d.InspectFirst, d.InspectLast = d.RequestList.Visible()
	d.Inspected = &r
}

func (d *Explorer) requestRow(c *ui.Context, i int, r stats.Request) {
	inList := d.Section == "02-Requests"
	active := inList && i == d.Selected
	b := widgets.Action(c, fmt.Sprintf("请求 %d", i+1), func() {
		if !inList {
			q := d.Base()
			q.Through = d.Options.Through
			d.Host.Navigate(core.Location{Section: "02-Requests", Tab: "请求", Query: q, RequestJump: true, Selected: i, Inspected: &r})
			return
		}
		if d.RequestPeek {
			d.Selected = i
			d.FocusRequestList = true
			return
		}
		d.inspectRow(i, r)
	}).FillWidth().Height(widgets.Tokens.Sizes.LogRow - 1).Justify(ui.Start).Disabled(d.Page.Query != d.Query)
	if active {
		b.Background(widgets.Shade)
	}
	if inList {
		b.PopoverMenu(func(m *ui.Menu) { d.rowMenu(m, i, r) })
	}
	b.Children(func() { d.requestCells(c, &r, active) })
	widgets.Rule(c)
}

func (d *Explorer) filterRow(kind string, r stats.Request) {
	q := d.Query
	q.Offset = 0
	switch kind {
	case "模型":
		q.Model = r.Model
	case "供应商":
		q.Provider = r.Provider
	case "Agent":
		q.Agent = r.Agent
	}
	d.FilterRequests(q)
}

func (d *Explorer) rowMenu(m *ui.Menu, i int, r stats.Request) {
	if m.Item(i18n.T("请求详情")).Chosen() {
		d.inspectRow(i, r)
	}
	if !r.Remote && r.Route > 0 && m.Item(i18n.T("打开请求路由")).Chosen() {
		d.Selected = i
		d.Host.OpenRoute(r)
	}
	if d.canReadSession(r) && m.Item(i18n.T("阅读会话")).Chosen() {
		d.Selected = i
		d.Host.OpenConversation(r.Session)
	}
	if !r.Remote && (r.Route > 0 || r.Session != "") && m.Item(i18n.T("查看上下文")).Chosen() {
		d.Selected = i
		d.Host.OpenRequestContext(r)
	}
	if hasLocalContent(r) && m.Item(i18n.T("本次输入与输出")).Chosen() {
		d.Selected = i
		d.Host.OpenRequestContent(r)
	}
	if !r.Remote && r.Route > 0 && m.Item(i18n.T("请求与响应")).Chosen() {
		d.Selected = i
		d.Host.OpenRequestWire(r)
	}
	if r.Computer != "" && m.Item(i18n.T("同一设备的请求")).Chosen() {
		q := d.Query.TimeRange()
		q.Computer = r.Computer
		d.Host.Requests(q)
	}
	m.Separator()
	for _, target := range []struct{ name, value string }{{"模型", r.Model}, {"供应商", r.Provider}, {"Agent", r.Agent}} {
		if target.value != "" && m.Item(i18n.F("筛选%s", i18n.T(target.name))+"  "+target.value).Chosen() {
			d.filterRow(target.name, r)
		}
	}
}

func (d *Explorer) peekAvailable() bool {
	return d.Page != nil && d.Page.Query == d.Query && d.Selected >= 0 && d.Selected < len(d.Page.Rows)
}

func (d *Explorer) TogglePeek() {
	if !d.peekAvailable() {
		return
	}
	d.RequestPeek = !d.RequestPeek
	d.FocusRequestList = true
	if d.RequestPeek {
		i := d.Selected
		if d.Options.RequestChart != "" {
			i += 2
		}
		d.RequestList.ScrollIntoView(i)
	}
}

func (d *Explorer) peekBar(c *ui.Context, r stats.Request) {
	ui.Column(c).FillWidth().Background(widgets.Soft).Padding(5, 10).Shrink(0).Children(func() {
		widgets.Row(c, 30).Gap(7).Children(func() {
			title := widgets.Display(r.Model)
			if r.Source == usage.SourceMCP {
				title = mcpLabel(r)
			}
			widgets.Tip(c, widgets.Flex(widgets.Heading(c, title)), title)
			if !r.Remote && r.Route > 0 {
				widgets.Button(c, "路由", false, func() { d.Host.OpenRoute(r) })
			}
			if d.canReadSession(r) {
				widgets.Button(c, "阅读会话", false, func() { d.Host.OpenConversation(r.Session) })
			}
			if !r.Remote && (r.Route > 0 || r.Session != "") {
				widgets.Button(c, "上下文", false, func() { d.Host.OpenRequestContext(r) }).Label(i18n.T("速览上下文"))
			}
			widgets.Tip(c, widgets.Button(c, "请求详情", true, func() { d.inspectRow(d.Selected, r) }), "打开请求详情   Enter")
		})
		// A short window with pinned periods and active filters needs
		// space for a selectable row even with the preview open.
		if d.ContentHeight < 400 && d.Host.WrapPeriodBar(d.ContentWidth) && !d.Query.Overview() {
			return
		}
		widgets.Row(c, 26).Gap(12).Children(func() {
			widgets.Tip(c, widgets.Flex(widgets.Label(c, widgets.Display(r.Agent), 13, widgets.Body)), r.Agent)
			if r.Source == usage.SourceMCP {
				widgets.Tip(c, widgets.Flex(widgets.Label(c, widgets.Display(r.Model), 13, widgets.Body)), r.Model)
				widgets.Label(c, "耗时  "+widgets.Seconds(r.Duration), 13, widgets.Ink)
				d.requestStatus(c, r)
				return
			}
			for _, field := range []struct{ label, value string }{
				{"首字", widgets.Seconds(r.TTFT)}, {"输入", widgets.ShortNum(r.Input)}, {"输出", widgets.ShortNum(r.Output)}, {"费用", requestCost(r)},
			} {
				widgets.Tip(c, widgets.Label(c, field.label+"  "+field.value, 13, widgets.Ink), field.value)
			}
		})
	})
}
