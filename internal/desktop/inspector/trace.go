package inspector

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/datadir"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type monitor struct {
	Trace                    core.Dataset[TraceView]
	Live                     bool
	TraceDate                time.Time
	RouteID                  int64
	RouteContext             bool
	RouteMenu                core.Collection
	RouteFilter              string
	TracePaused, traceHidden bool
}

func (d *Inspector) OpenRoute(r stats.Request) {
	if r.Route <= 0 {
		return
	}
	fromContext := d.Section == "01-Usage" && d.Tab == "上下文"
	d.Host.Navigate(core.Location{Section: "02-Requests", Sub: "请求路由", Tab: "概览", Query: d.Query, RouteID: r.Route, RouteDate: r.At.In(gateway.HistoryZone()), RouteContext: fromContext})
}

func (d *Inspector) LoadTrace(force bool) {
	if d.Win == nil {
		return
	}
	if !force && d.Trace.Stop != nil {
		return
	}
	if d.Live {
		if d.TracePaused || d.traceHidden {
			return
		}
		d.stopTraceUpdates()
		if d.Running == nil && datadir.Independent() {
			d.Trace.Data = nil
			d.Trace.Issue = "请先启动当前目录的网关"
			return
		}
		d.Trace.Issue = ""
		ctx, stop := context.WithCancel(d.Ctx)
		d.Trace.Stop = stop
		d.Trace.Busy = true
		go d.followTrace(ctx, d.Running)
		return
	}
	core.DiscardData(&d.Trace)
	if d.TraceDate.IsZero() {
		d.TraceDate = time.Now().In(gateway.HistoryZone())
	}
	at, id, run := d.TraceDate, d.RouteID, d.Running
	if id != 0 {
		d.RouteMenu.Selected = RouteKey(id)
	}
	if d.RouteContext {
		core.LoadData(d.Runtime, &d.Trace, true, func(ctx context.Context) (*TraceView, error) {
			return ContextTrace(ctx, id, at, run)
		})
		return
	}
	core.LoadData(d.Runtime, &d.Trace, true, func(ctx context.Context) (*TraceView, error) {
		_, rows, cut := gateway.History(at.Format(time.DateOnly))
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		missing := false
		if id != 0 && !slices.ContainsFunc(rows, func(r gateway.Route) bool { return r.ID == id }) {
			if r, ok := routeByID(ctx, id, at, run); ok {
				rows = append(rows, r)
			} else {
				missing = true
			}
		}
		v := MergeTrace(nil, gateway.TraceState{Routes: rows})
		v.cut, v.Missing = cut, missing
		return v, ctx.Err()
	})
}

// A click on a context bar targets one precise request, including a
// request still resident in the gateway but not yet in the daily log.
func ContextTrace(ctx context.Context, id int64, at time.Time, run *core.LocalGateway) (*TraceView, error) {
	r, ok := routeByID(ctx, id, at, run)
	if !ok {
		return &TraceView{Missing: true}, ctx.Err()
	}
	return &TraceView{Rows: map[string]*TraceRow{RouteKey(id): traceSummary(&r)}, Prompt: promptFromRoute(r)}, ctx.Err()
}

func (d *Inspector) contextTracePage(c *ui.Context, v *TraceView) {
	key := RouteKey(d.RouteID)
	r := v.Rows[key]
	if r == nil || v.Missing {
		widgets.Empty(c, "所选请求 #"+key+" 的路由已不在历史中")
		widgets.Button(c, "查看当日其他路由", false, func() {
			d.Host.Navigate(core.Location{Section: "02-Requests", Sub: "请求路由", Tab: "概览", Query: d.Query, RouteDate: d.TraceDate})
		})
		return
	}
	widgets.ScrollPage(c, "请求上下文 "+key, func() {
		widgets.TitleRow(c, widgets.Display(r.Model), r.At.In(widgets.DisplayZone()).Format(time.DateTime)+"   /   #"+key, func() {
			widgets.Label(c, r.Status, 14, widgets.Body)
			widgets.Button(c, "关联请求", false, func() { d.Host.Requests(stats.Query{Period: usage.All, Route: r.ID}) })
			widgets.Button(c, "当日路由", false, func() {
				d.Host.Navigate(core.Location{Section: "02-Requests", Sub: "请求路由", Tab: "概览", Query: d.Query, RouteID: r.ID, RouteDate: r.At.In(gateway.HistoryZone())})
			})
		})
		widgets.Row(c, 48).Gap(9).Children(func() {
			widgets.Flex(widgets.Label(c, widgets.Fallback(r.Origin, "客户端")+"  →  "+widgets.Fallback(r.group, "网关")+"  →  "+widgets.Fallback(r.Provider, "上游"), 14, widgets.Ink))
			widgets.Label(c, "首字 "+widgets.Seconds(r.Ttft)+"，总耗时 "+widgets.Seconds(r.Millis), 13, widgets.Body)
		})
		d.traceMaskLink(c, r)
		d.traceModel(c, r)
		if r.reason != "" {
			widgets.KeyValue(c, "失败原因", r.reason)
		}
		if v.Prompt.Prompt != nil {
			d.promptWindow(c, v.Prompt, nil)
		} else {
			widgets.Empty(c, "这次请求没有保留提示词构成")
		}
		d.traceAttempts(c, r)
	})
}

func (d *Inspector) TracePage(c *ui.Context, v *TraceView) {
	if d.RouteContext {
		d.contextTracePage(c, v)
		return
	}
	d.traceToolbar(c, v)
	widgets.Rule(c)
	if d.Live && d.RouteID != 0 && v.Rows[RouteKey(d.RouteID)] == nil {
		widgets.LinkRow(c, "返回最新请求", "所选路由 #"+RouteKey(d.RouteID)+" 已移出实时列表", d.followNewest)
		if !d.TraceDate.IsZero() {
			widgets.Button(c, "在历史中查找", false, func() {
				d.OpenRoute(stats.Request{Route: d.RouteID, At: d.TraceDate})
			})
		}
		return
	}
	if v.Missing {
		widgets.Empty(c, "所选请求 #"+RouteKey(d.RouteID)+" 的路由已不在历史中")
		widgets.Button(c, "查看当日其他路由", false, func() {
			d.SetTraceMode(false)
		})
		return
	}
	if len(v.items) == 0 {
		widgets.EmptyScene(c, widgets.Platform, "当前没有路由记录")
		return
	}
	d.SplitFiltered(c, &d.RouteMenu, "路由记录", func(q string) []widgets.Item {
		return v.filtered(d.RouteFilter, q)
	}, func(id string) {
		r := v.Rows[id]
		d.RouteID = r.ID
		if d.Live {
			d.TraceDate = r.At.In(gateway.HistoryZone())
		}
	}, func(id string) {
		r := v.Rows[id]
		if r == nil {
			widgets.LinkRow(c, "清除筛选", "没有匹配的路由", d.ClearTraceSearch)
			return
		}
		widgets.ScrollPage(c, "trace-"+id, func() {
			widgets.TitleRow(c, widgets.Display(r.Model), r.At.In(widgets.DisplayZone()).Format(time.DateTime)+"    /    #"+id, func() { widgets.Label(c, r.Status, 15, widgets.Ink).FontWeight(650) })
			d.traceMaskLink(c, r)
			d.traceModel(c, r)
			widgets.Row(c, 84).Gap(8).Children(func() {
				for i, title := range []string{widgets.Fallback(r.Origin, "客户端"), "网关", widgets.Fallback(r.Provider, "等待上游")} {
					if i != 0 {
						widgets.Icon(c, "next", 18, widgets.Body)
					}
					bg, col := widgets.Soft, widgets.Ink
					if i == 1 {
						bg, col = widgets.Ink, widgets.Reverse
					}
					widgets.Flex(ui.Column(c)).Height(59).PaddingX(5).Gap(4).Background(bg).Radius(4).Center().Children(func() {
						ui.Row(c).FillWidth().Center().Gap(6).Children(func() {
							if i == 0 && r.agent != "" {
								widgets.Brand(c, r.agent, d.Clients.Icons[r.agent], 17)
							}
							if i == 2 && r.Provider != "" {
								widgets.Brand(c, r.Provider, d.ProviderIcons[r.Provider], 17)
							}
							widgets.Tip(c, widgets.Label(c, title, 14, col).MinWidth(0).FontWeight(600), title)
						})
						if i == 2 && r.served != "" && !r.swapped {
							widgets.Tip(c, widgets.Label(c, r.served, 12, widgets.Body).FillWidth().TextAlign(ui.Center), "上游返回模型 "+r.served)
						}
					})
				}
			})
			d.traceActions(c, r)
			widgets.Rule(c)
			if !r.active {
				widgets.LinkRow(c, "请求与响应", "HTTP 头、正文与归档", func() {
					d.openCall(callRef{route: r.ID, archive: r.archive, at: r.At})
				})
			}
			if r.reason != "" {
				widgets.KeyValue(c, "失败原因", r.reason)
			}
			if r.effort != "" {
				widgets.KeyValue(c, "推理强度", r.effort)
			}
			if r.group != "" {
				widgets.KeyValue(c, "路由组", r.group+"   /   "+r.strategy)
			}
			if r.rule != "" {
				widgets.KeyValue(c, "匹配规则", r.rule)
			}
			if detail := r.decision; detail != nil {
				widgets.LinkRow(c, "选模依据", detail.summary, func() {
					d.Host.PromptSheet(r.decisionSheet())
				})
			}
			widgets.KeyValue(c, "首字 / 总耗时", widgets.Seconds(r.Ttft)+"   /   "+widgets.Seconds(r.Millis))
			if r.queued > 0 || r.retried > 0 {
				widgets.KeyValue(c, "排队 / 重试", widgets.Seconds(r.queued)+"   /   "+widgets.Seconds(r.retried))
			}
			if r.active && r.bytes > 0 {
				widgets.KeyValue(c, "已接收", widgets.ShortNum(int(r.bytes))+" B")
			} else {
				widgets.KeyValue(c, "Token", widgets.Number(r.tokens))
			}
			d.traceAttempts(c, r)
		})
	})
}

func (d *Inspector) traceMaskLink(c *ui.Context, r *TraceRow) {
	if !r.hasMask() {
		return
	}
	// The key identifies the exact record. Keep the route for the heading
	// and for older traces that only recorded counts.
	target := core.MaskTarget{Key: r.maskKey, Route: max(0, r.ID)}
	link := widgets.Action(c, "脱敏记录", func() { d.openMaskTarget(target) })
	link.FillWidth().Shrink(0).Padding(7, 4).Gap(6).Disabled(target == (core.MaskTarget{})).Children(func() {
		widgets.Icon(c, "脱敏记录", 16, widgets.Body)
		widgets.Label(c, "脱敏记录", 13, widgets.Ink).Shrink(0)
		widgets.Flex(ui.Row(c)).Wrap().Justify(ui.End).Gap(9).Children(func() {
			for _, label := range r.mask.labels() {
				widgets.Label(c, label, 13, widgets.Body).Shrink(0)
			}
		})
		widgets.Icon(c, "next", 16, widgets.Body)
	})
}

func (d *Inspector) traceModel(c *ui.Context, r *TraceRow) {
	if r.target != "" {
		widgets.Row(c, 50).Gap(8).Children(func() {
			widgets.Icon(c, "switch", 16, widgets.Body)
			widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
				widgets.Tip(c, widgets.Label(c, "改用 "+r.target, 14, widgets.Ink).FontWeight(600), r.target)
				widgets.Tip(c, widgets.Label(c, r.targetReason, 13, widgets.Body), r.targetReason)
			})
			widgets.Quick(c, "copy", "复制目标模型", func() { d.CopyText(r.target) })
		})
	}
	if r.skippedSubagent != "" {
		widgets.KeyValue(c, "跳过子 Agent 模型", r.skippedSubagent)
	}
	if r.served != "" && (r.swapped || d.RouteContext) {
		label := "上游返回模型"
		if r.swapped {
			label = "上游改用模型"
		}
		widgets.KeyValue(c, label, r.served)
	}
	if r.counted != "" && r.counted != r.served {
		widgets.KeyValue(c, "计费模型", r.counted)
	}
}

func (d *Inspector) traceActions(c *ui.Context, r *TraceRow) {
	widgets.Row(c, 48).Gap(7).Children(func() {
		widgets.Button(c, "关联请求", true, func() { d.Host.Requests(stats.Query{Period: usage.All, Route: r.ID}) })
		widgets.Button(c, "上下文", false, func() { d.OpenRequestContext(stats.Request{Route: r.ID, At: r.At, Model: r.Model}) })
		compact := d.DetailWidth() < 412 || r.quotaProvider != "" && d.DetailWidth() < 465
		if r.groupID != "" && !d.DisabledPages.Groups {
			group := func() { d.Host.OpenRouteGroup(r.groupID) }
			if compact {
				widgets.Quick(c, "路由组", "路由组", group)
			} else {
				widgets.Button(c, "路由组", false, group)
			}
		}
		if r.Provider != "" {
			provider := func() { d.Host.OpenProvider(r.Provider) }
			if compact {
				widgets.Quick(c, "03-Providers", "供应商", provider)
			} else {
				widgets.Button(c, "供应商", false, provider)
			}
		}
		if r.quotaProvider != "" {
			widgets.Tip(c, widgets.IconAction(c, "额度", "查看受限供应商额度", func() { d.Host.OpenProviderQuota(r.quotaProvider) }), "查看额度 "+r.quotaProvider)
		}
	})
}

func (d *Inspector) traceAttempts(c *ui.Context, r *TraceRow) {
	if len(r.tries) > 0 {
		widgets.SectionLabel(c, "上游尝试")
	}
	for i, t := range r.tries {
		name := widgets.Fallback(t.model, r.Model)
		if t.provider != "" {
			name = t.provider + "   /   " + name
		}
		widgets.Row(c, 30).Gap(8).Children(func() {
			widgets.Label(c, widgets.Number(i+1), 13, widgets.Body).Font(widgets.Tokens.Font.Mo)
			widgets.Tip(c, widgets.Flex(widgets.Label(c, widgets.Display(name), 14, widgets.Ink)), name)
			widgets.Tip(c, widgets.Label(c, t.status, 13, widgets.Ink), t.status)
		})
		if t.reason != "" || t.again > 0 || !t.until.IsZero() {
			widgets.Row(c, 25).Gap(8).Children(func() {
				widgets.Tip(c, widgets.Flex(widgets.Label(c, t.reason, 13, widgets.Body)), t.reason)
				if t.again > 0 {
					widgets.Label(c, "等待重试 "+widgets.Seconds(t.again), 13, widgets.Body)
				}
				if !t.until.IsZero() {
					widgets.Tip(c, widgets.Label(c, "当时冷却至 "+t.until.In(widgets.DisplayZone()).Format("01/02 15:04"), 13, widgets.Body), t.until.In(widgets.DisplayZone()).Format(time.DateTime))
				}
			})
		}
		times := "排队 " + widgets.Seconds(t.queued) + "    首字 " + widgets.Seconds(t.ttft) + "    耗时 " + widgets.Seconds(t.millis)
		widgets.Row(c, 29).Children(func() { widgets.Tip(c, widgets.Flex(widgets.Label(c, times, 13, widgets.Body)), times) })
		widgets.Rule(c)
	}
}

func (d *Inspector) followNewest() {
	d.RouteID = 0
	d.RouteMenu.Selected, d.RouteMenu.Revealed = "", ""
	d.RouteMenu.Lists = ui.ListState{}
}

func (d *Inspector) ClearTraceSearch() {
	d.RouteMenu.Search, d.RouteFilter = "", ""
	d.followNewest()
}

func (d *Inspector) traceToolbar(c *ui.Context, v *TraceView) {
	choose := func(id string) {
		d.RouteFilter = id
		d.followNewest()
	}
	widgets.Row(c, 43).Gap(4).Children(func() {
		t := v.totals
		total := i18n.F("累计 %s 次请求    转交 %s 次    错误 %s 次", widgets.Number(t.Requests), widgets.Number(t.Rerouted), widgets.Number(t.Errors))
		counts := []int{len(v.items), v.active, v.failed, v.rerouted}
		more := traceFilters[len(counts):]
		// Share the space with the secondary filter picker on narrow windows.
		picking := slices.ContainsFunc(more, func(item widgets.NamedValue) bool {
			return item.Value != "masked" && item.Value == d.RouteFilter
		})
		if !picking && (v.maskRoutes > 0 || d.RouteFilter == "masked") {
			counts = append(counts, v.maskRoutes)
			more = more[1:]
		}
		// Preserve the live controls when the translated tabs or counters
		// would push the pause action beyond the viewport.
		if d.ContentWidth < 780 {
			available := d.ContentWidth - 76
			if picking {
				available -= 80
			}
			width := func(text string) float32 {
				w, _ := c.MeasureText(0, ui.Span{Text: text, Size: 14, Font: c.Theme().Font, Weight: 650})
				return w + 20
			}
			if d.Live {
				available -= max(width(i18n.T("继续更新")), width(i18n.T("暂停更新")))
			}
			for i, n := range counts {
				label := traceFilters[i].Name
				if i == 0 {
					label = "全部"
				}
				available -= width(i18n.T(label) + " " + widgets.Number(n))
			}
			if available < 0 {
				counts, picking = nil, true
			}
		}
		for i, n := range counts {
			item := traceFilters[i]
			if i == 0 {
				item.Name = "全部"
				if v.cut {
					item.Name = "最近"
				}
			}
			label := i18n.T(item.Name) + " " + widgets.Number(n)
			tab := widgets.TabControl(c, "筛选路由 "+item.Name, label, d.RouteFilter == item.Value, func() { choose(item.Value) })
			if i == 0 && d.Live {
				widgets.Tip(c, tab, i18n.T("网关启动后")+" "+total)
			}
			if item.Value == "masked" {
				tip := i18n.F("已载入 %s 条路由，其中 %s 条有脱敏记录", widgets.Number(len(v.items)), widgets.Number(n))
				widgets.Tip(c, tab, strings.TrimSpace(tip+"\n"+strings.Join(v.maskTotals.labels(), "，")))
			}
		}
		if picking {
			widgets.SelectValue(c, "路由状态", d.RouteFilter, traceFilters, choose).MinWidth(0).Width(106)
		} else {
			widgets.MoreMenu(c, "其他路由状态", func(m *ui.Menu) {
				for _, item := range more {
					if m.Item(i18n.T(item.Name)).Chosen() {
						choose(item.Value)
					}
				}
			})
		}
		if d.Live && d.ContentWidth >= 785 {
			widgets.Tip(c, widgets.Flex(widgets.Label(c, total, 13, widgets.Body)).TextAlign(ui.End), total).MarginRight(8)
		} else {
			ui.Spacer(c)
		}
		if !d.Live {
			return
		}
		if d.RouteID != 0 {
			widgets.Quick(c, "up", "跟随最新路由", d.followNewest)
		}
		if d.TracePaused {
			widgets.Button(c, "继续更新", true, func() { d.SetTracePaused(false) })
		} else {
			widgets.Tip(c, widgets.Button(c, "暂停更新", false, func() { d.SetTracePaused(true) }), "暂停列表刷新，网关继续处理请求")
		}
	})
}
