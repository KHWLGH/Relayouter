package ledger

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

const mcpTitle = "MCP 工具统计"

// OpenMCPStats starts a fresh server query without changing the request
// browser or inheriting its filters. Only a drill-down navigates away.
func (d *Explorer) OpenMCPStats(server string) {
	q := stats.Query{Period: usage.Week, Purpose: usage.PurposeOf(usage.KindMCP), MCPServer: mcpPick(server)}
	sheet := func(p *stats.Page) *core.Sheet {
		s := d.mcpSheet(p)
		s.Back = true
		body := s.FullBody
		s.FullBody = func(c *ui.Context) {
			widgets.FormSection(c, "近 7 天", "按服务名统计已记录的调用。直连服务的请求可能未经过网关。")
			body(c)
		}
		return s
	}
	if d.Page != nil && d.Page.Query == q {
		d.Host.PromptSheet(sheet(d.Page))
		return
	}
	idx := d.Index
	if idx == nil || d.Preview != nil {
		d.Tell("正在建立请求索引，请稍后再试")
		return
	}
	d.Host.Prepare(mcpTitle, func(ctx context.Context) (*core.Sheet, error) {
		p, err := idx.Read(ctx, q)
		if err != nil {
			return nil, err
		}
		return sheet(p), nil
	})
}

func mcpPick(name string) string {
	if name == "" {
		return stats.UnnamedMCP
	}
	return name
}

func mcpServerName(s string) string {
	if s == "" || s == stats.UnnamedMCP {
		return "magpie（默认）"
	}
	return s
}

func mcpToolName(s string) string {
	if s == "" || s == stats.UnnamedMCP {
		return "未命名工具"
	}
	return s
}

func mcpLabel(r stats.Request) string {
	return mcpToolName(r.Requested) + "  " + mcpServerName(r.MCPServer)
}

func (d *Explorer) mcpSummary(c *ui.Context, p *stats.Page) {
	info := i18n.F("%s 次调用  %s 次失败", widgets.Number(p.Total), widgets.Number(p.ToolFailures))
	open := func() { d.Host.PromptSheet(d.mcpSheet(p)) }
	widgets.Tip(c, widgets.Action(c, mcpTitle, open), "按服务器与工具查看\n"+info).Height(28).PaddingX(7).Gap(6).Background(widgets.Soft).Children(func() {
		widgets.Label(c, "工具统计", 13, widgets.Ink).FontWeight(650)
		widgets.Icon(c, "next", 14, widgets.Body)
	})
	if !d.Query.Pick.Active() && d.Query.Rank.By == "" {
		widgets.Tip(c, widgets.Label(c, info, 13, widgets.Ink).MinWidth(0), info)
	}
}

func (d *Explorer) mcpFilters(c *ui.Context, f *filterForm) {
	q := &f.Extra
	if q.MCPServer != "" {
		widgets.LinkRow(c, "移除服务器限制", mcpServerName(q.MCPServer), func() { q.MCPServer = "" })
	}
	if q.MCPTool != "" {
		widgets.LinkRow(c, "移除工具限制", mcpToolName(q.MCPTool), func() { q.MCPTool = "" })
	}
	widgets.LinkRow(c, mcpTitle, "按当前条件统计", func() {
		selected, ok := d.filterQuery(f)
		if !ok {
			return
		}
		selected = d.adjustedFilters(selected)
		if !selected.PicksMCP() {
			selected.Purpose = usage.PurposeOf(usage.KindMCP)
		}
		selected.MinTTFT, selected.MaxTPS = 0, 0
		page := d.Page
		if page != nil && selected == page.Query {
			d.ShowFilters = false
			d.Host.PromptSheet(d.mcpSheet(page))
			return
		}
		idx := d.Index
		if idx == nil || d.Preview != nil {
			f.issue = "正在建立请求索引，请稍后再试"
			return
		}
		d.ShowFilters = false
		d.Host.Prepare(mcpTitle, func(ctx context.Context) (*core.Sheet, error) {
			p, err := idx.Read(ctx, selected)
			if err != nil {
				return nil, err
			}
			return d.mcpSheet(p), nil
		})
	})
}

// Keep the original filters and let normal request navigation remember
// the prior page, row and inspector for Back.
func (d *Explorer) mcpDrill(q stats.Query, failed bool) {
	q.Offset = 0
	if q.Source != usage.SourceMCP {
		q.Purpose = usage.PurposeOf(usage.KindMCP)
	}
	if failed {
		q.Outcome = "failed"
	}
	d.Host.PromptSheet(nil)
	d.Host.Requests(q)
}

func (d *Explorer) mcpDetail(c *ui.Context, r stats.Request) {
	q := d.Query
	q.MCPServer = mcpPick(r.MCPServer)
	widgets.LinkRow(c, "MCP 服务器", mcpServerName(r.MCPServer), func() {
		d.mcpDrill(q, false)
	})
	widgets.LinkRow(c, "MCP 工具", mcpToolName(r.Requested), func() {
		selected := q
		selected.MCPTool = mcpPick(r.Requested)
		d.mcpDrill(selected, false)
	})
}

func mcpChoices(tools []usage.ToolCalls, server bool) []widgets.NamedValue {
	label, name := "全部工具", mcpToolName
	if server {
		label, name = "全部服务器", mcpServerName
	}
	options := []widgets.NamedValue{{Name: label}}
	seen := make(map[string]bool)
	for _, t := range tools {
		value := t.Tool
		if server {
			value = t.Server
		}
		if !seen[value] {
			seen[value] = true
			options = append(options, widgets.NamedValue{Value: mcpPick(value), Name: name(value)})
		}
	}
	slices.SortFunc(options[1:], func(a, b widgets.NamedValue) int { return cmp.Compare(a.Name, b.Name) })
	return options
}

func mcpDaily(rate float64) string {
	if rate < .1 {
		return "<0.1"
	}
	if rate < 10 {
		return strconv.FormatFloat(rate, 'f', 1, 64)
	}
	return strconv.FormatFloat(rate, 'f', 0, 64)
}

func (d *Explorer) mcpSheet(p *stats.Page) *core.Sheet {
	servers, tools := mcpChoices(p.Tools, true), mcpChoices(p.Tools, false)
	q := p.Query
	// A locked filter must remain legible even with no calls on record.
	if q.MCPServer != "" {
		servers = []widgets.NamedValue{{Name: mcpServerName(q.MCPServer), Value: q.MCPServer}}
	}
	if q.MCPTool != "" {
		tools = []widgets.NamedValue{{Name: mcpToolName(q.MCPTool), Value: q.MCPTool}}
	}
	var list ui.ListState
	visible := make([]usage.ToolCalls, 0, len(p.Tools))
	var calls, failures int
	order := "调用"
	update := func() {
		calls, failures = 0, 0
		visible = visible[:0]
		for _, t := range p.Tools {
			if q.MCPServer != "" && q.MCPServer != mcpPick(t.Server) || q.MCPTool != "" && q.MCPTool != mcpPick(t.Tool) {
				continue
			}
			visible = append(visible, t)
			calls += t.Calls
			failures += t.Failed
		}
		switch order {
		case "最近调用":
			slices.SortStableFunc(visible, func(a, b usage.ToolCalls) int { return b.Last.Compare(a.Last) })
		case "失败":
			slices.SortStableFunc(visible, func(a, b usage.ToolCalls) int { return cmp.Compare(b.Failed, a.Failed) })
		}
		list.ScrollTo(0, ui.Start)
	}
	update()
	return &core.Sheet{Title: mcpTitle, Width: 552, FullBody: func(c *ui.Context) {
		narrow := d.ContentWidth > 0 && d.ContentWidth < 480
		widgets.Row(c, 50).Gap(8).Children(func() {
			widgets.Flex(widgets.SelectValue(c, "MCP 服务器", q.MCPServer, servers, func(id string) {
				q.MCPServer = id
				update()
			})).Disabled(p.Query.MCPServer != "")
			widgets.Flex(widgets.SelectValue(c, "MCP 工具", q.MCPTool, tools, func(id string) {
				q.MCPTool = id
				update()
			})).Disabled(p.Query.MCPTool != "")
		})
		info := i18n.F("%s 个工具  %s 次调用  %s 次失败", widgets.Number(len(visible)), widgets.Number(calls), widgets.Number(failures))
		widgets.Label(c, info, 13, widgets.Ink).MarginBottom(10)
		widgets.Row(c, 29).PaddingX(6).Gap(8).Background(widgets.Soft).Children(func() {
			widgets.Flex(widgets.Label(c, "工具 / 服务器", 12, widgets.Body))
			column := func(name string, width float32) {
				widgets.Action(c, "按"+name+"排序", func() {
					order = name
					update()
				}).Width(width).Height(28).Justify(ui.End).Gap(3).Children(func() {
					widgets.Label(c, name, 12, widgets.Body)
					if order == name {
						widgets.Label(c, "↓", 12, widgets.Ink)
					}
				})
			}
			column("调用", 64)
			if !narrow {
				widgets.Tip(c, widgets.Label(c, "日均", 12, widgets.Body).Width(56).TextAlign(ui.End), "从该工具首次调用算至区间结束或当前时间，至少按一天计")
				column("最近调用", 93)
			}
			column("失败", 55)
		})
		widgets.List(c.Key("MCP 工具列表"), &list, max(1, len(visible)), func(i int) {
			if len(visible) == 0 {
				widgets.Empty(c, "没有符合条件的 MCP 调用")
				return
			}
			d.mcpToolRow(c, q, visible[i], narrow)
		})
		widgets.Rule(c)
		widgets.Row(c, 54).Gap(9).Children(func() {
			widgets.IconButton(c, "export", "导出统计 CSV", false, func() {
				d.exportCSV(q, true)
			}).Disabled(d.Index == nil || d.exporting || d.Preview != nil || calls == 0)
			ui.Spacer(c)
			widgets.Button(c, "查看失败", false, func() { d.mcpDrill(q, true) }).Disabled(failures == 0)
			widgets.Button(c, "查看调用", true, func() { d.mcpDrill(q, false) }).Disabled(calls == 0)
		})
	}}
}

func (d *Explorer) mcpToolRow(c *ui.Context, q stats.Query, t usage.ToolCalls, narrow bool) {
	q.MCPServer, q.MCPTool = mcpPick(t.Server), mcpPick(t.Tool)
	server, tool := mcpServerName(t.Server), mcpToolName(t.Tool)
	name := tool + "  " + server
	last := t.Last.In(widgets.DisplayZone())
	widgets.Row(c, 49).PaddingX(6).Gap(8).Children(func() {
		widgets.Flex(widgets.TextAction(c, "查看调用 "+name, func() { d.mcpDrill(q, false) })).Height(46).Gap(8).Children(func() {
			widgets.Flex(ui.Column(c)).Gap(2).Children(func() {
				widgets.Tip(c, widgets.Label(c, tool, 14, widgets.Ink).FontWeight(600), tool)
				widgets.Tip(c, widgets.Label(c, server, 12, widgets.Body), server)
			})
			widgets.Label(c, widgets.Number(t.Calls), 13, widgets.Ink).Width(64).TextAlign(ui.End)
			if !narrow {
				widgets.Label(c, mcpDaily(t.PerDay), 13, widgets.Body).Width(56).TextAlign(ui.End)
				widgets.Tip(c, widgets.Label(c, last.Format("01/02 15:04"), 13, widgets.Body).Width(93).TextAlign(ui.End), last.Format(time.DateTime))
			}
		})
		if t.Failed == 0 {
			widgets.Label(c, "0", 13, widgets.Dim).Width(55).TextAlign(ui.End)
			return
		}
		widgets.Tip(c, widgets.Action(c, "查看失败 "+name, func() { d.mcpDrill(q, true) }), "查看失败调用").Width(55).Height(29).Justify(ui.End).PaddingX(5).Background(widgets.Soft).Children(func() {
			widgets.Label(c, widgets.Number(t.Failed), 13, widgets.Ink).FontWeight(650).MinWidth(0)
		})
	})
	widgets.Rule(c)
}
