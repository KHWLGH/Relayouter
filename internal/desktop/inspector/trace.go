package inspector

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type monitor struct {
	Trace        core.Dataset[TraceView]
	Live         bool
	TraceDate    time.Time
	RouteID      int64
	RouteContext bool
	RouteMenu    core.Collection
}

// Retain the presentation fields, not request text or the per-account
// candidate and balance data in a complete gateway.Route.
type TraceRow struct {
	At                              time.Time
	ID                              int64
	Model, Origin, Provider, Status string
	group, groupID, strategy, rule  string
	tries                           []attempt
	tokens, masked                  int
	Millis, Ttft                    int64
}

type attempt struct {
	provider, model, status string
	millis, queued, ttft    int64
}

type TraceView struct {
	items        []widgets.Item
	Rows         map[string]*TraceRow
	totals       gateway.Totals
	cut, Missing bool
	Prompt       RequestPrompt
}

func traceStatus(code int, done, canceled bool) string {
	switch {
	case canceled:
		return "已取消"
	case !done:
		return "进行中"
	case code > 0:
		return fmt.Sprintf("HTTP %d", code)
	default:
		return "已结束"
	}
}

func traceSummary(r *gateway.Route) *TraceRow {
	row := &TraceRow{At: r.Time, ID: r.ID, Model: r.Model, Origin: widgets.Fallback(r.CallerKeyName, r.Agent), Provider: r.Provider,
		Status: traceStatus(r.Status, r.Done, r.Canceled), tokens: r.Tokens, Millis: r.Millis, Ttft: r.TTFT}
	if g := r.Group; g != nil {
		row.group = widgets.Fallback(g.Name, g.ID)
		row.groupID = g.ID
		row.strategy = widgets.RouteLabel(g.Routing)
	}
	if v := r.Rule; v != nil {
		row.rule = fmt.Sprintf("规则 %d    /    %s", v.N, widgets.Display(v.Use))
	}
	if m := r.Masked; m != nil {
		row.masked = m.N
	}
	for _, t := range r.Tries {
		var name string
		for _, list := range [][]gateway.Weighed{r.Order, r.Left} {
			if i := slices.IndexFunc(list, func(w gateway.Weighed) bool { return w.ID == t.ID }); i >= 0 {
				name = list[i].Provider
				break
			}
		}
		status := traceStatus(t.Status, t.Done, false)
		if t.Passed {
			status += " · 转交"
		}
		row.tries = append(row.tries, attempt{provider: name, model: widgets.Fallback(t.Served, widgets.Fallback(t.Wire, t.Model)), status: status, millis: t.Millis, queued: t.Queued, ttft: t.TTFT})
	}
	return row
}

func RouteKey(id int64) string { return strconv.FormatInt(id, 10) }

// IDs contains the complete resident set. An update can contain just the
// newest stream chunk, so merge it without losing unmodified requests.
func MergeTrace(previous *TraceView, state gateway.TraceState) *TraceView {
	v := &TraceView{Rows: make(map[string]*TraceRow, len(state.IDs)), totals: state.Totals}
	ids := state.IDs
	if ids == nil {
		ids = make([]int64, len(state.Routes))
		for i := range state.Routes {
			ids[i] = state.Routes[i].ID
		}
	}
	for i := range state.Routes {
		r := &state.Routes[i]
		v.Rows[RouteKey(r.ID)] = traceSummary(r)
	}
	for i := len(ids) - 1; i >= 0; i-- {
		key := RouteKey(ids[i])
		r := v.Rows[key]
		if r == nil && previous != nil {
			r = previous.Rows[key]
		}
		if r == nil {
			continue
		}
		v.Rows[key] = r
		name := widgets.Fallback(r.Model, widgets.Fallback(r.Provider, "请求 #"+key))
		v.items = append(v.items, widgets.Item{ID: key, Name: name, Note: r.At.Local().Format("15:04:05") + "   /   " + r.Status})
	}
	return v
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
	if d.Trace.Stop != nil {
		d.Trace.Stop()
	}
	d.Trace = core.Dataset[TraceView]{}
	if d.Live {
		ctx, stop := context.WithCancel(d.Ctx)
		d.Trace.Stop = stop
		d.Trace.Busy = true
		go d.followTrace(ctx, d.Running)
		return
	}
	if d.TraceDate.IsZero() {
		d.TraceDate = time.Now().In(gateway.HistoryZone())
	}
	at, id := d.TraceDate, d.RouteID
	if id != 0 {
		d.RouteMenu = core.Collection{Selected: RouteKey(id)}
	}
	if d.RouteContext {
		run := d.Running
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
			if r, ok := gateway.HistoryRoute(id, at); ok {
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
		widgets.TitleRow(c, widgets.Display(r.Model), r.At.Local().Format(time.DateTime)+"   /   #"+key, func() {
			widgets.Label(c, r.Status, 14, widgets.Body)
			widgets.Button(c, "关联请求", false, func() { d.Host.Requests(stats.Query{Period: usage.All, Route: r.ID}) })
			widgets.Button(c, "当日路由", false, func() {
				d.Host.Navigate(core.Location{Section: "02-Requests", Sub: "请求路由", Tab: "概览", Query: d.Query, RouteID: r.ID, RouteDate: r.At.In(gateway.HistoryZone())})
			})
		})
		widgets.Row(c, 48).Gap(9).Children(func() {
			widgets.Flex(widgets.Label(c, widgets.Fallback(r.Origin, "客户端")+"  →  "+widgets.Fallback(r.group, "Magpie")+"  →  "+widgets.Fallback(r.Provider, "上游"), 14, widgets.Ink))
			widgets.Label(c, "首字 "+widgets.Seconds(r.Ttft)+"   ·   总耗时 "+widgets.Seconds(r.Millis), 13, widgets.Body)
		})
		if v.Prompt.Prompt != nil {
			d.promptWindow(c, v.Prompt, nil)
		} else {
			widgets.Empty(c, "这次请求没有保留提示词构成")
		}
		d.traceAttempts(c, r)
	})
}

func (d *Inspector) followTrace(ctx context.Context, run *core.LocalGateway) {
	var previous *TraceView
	var seq int64
	var wait time.Duration
	for ctx.Err() == nil {
		var state gateway.TraceState
		ok := true
		if run != nil {
			state = run.Server.Trace(ctx, seq, wait)
		} else {
			state, ok = gateway.OwnerTrace(ctx, seq, wait)
		}
		if ctx.Err() != nil {
			return
		}
		if !ok {
			d.Win.Update(func() {
				if ctx.Err() != nil {
					return
				}
				d.Trace.Busy = false
				d.Trace.Issue = "当前网关未提供实时路由，可切换到历史"
			})
			return
		}
		wait = 25 * time.Second
		if previous != nil && seq == state.Seq && len(state.Routes) == 0 {
			continue
		}
		if state.Seq < seq {
			previous = nil
		}
		view := MergeTrace(previous, state)
		previous, seq = view, state.Seq
		d.Win.Update(func() {
			if ctx.Err() == nil {
				d.Trace.Data = view
				d.Trace.Busy = false
			}
		})
	}
}

func (d *Inspector) TracePage(c *ui.Context, v *TraceView) {
	if d.RouteContext {
		d.contextTracePage(c, v)
		return
	}
	widgets.Row(c, 43).Gap(18).Children(func() {
		if d.Live {
			for _, m := range []struct {
				name string
				n    int
			}{{"请求", v.totals.Requests}, {"转交", v.totals.Rerouted}, {"错误", v.totals.Errors}} {
				widgets.Label(c, m.name+"  "+widgets.Number(m.n), 14, widgets.Body)
			}
		} else {
			sign := ""
			if v.cut {
				sign = "最近 "
			}
			widgets.Label(c, sign+widgets.Number(len(v.items))+" 条历史路由", 14, widgets.Body)
		}
	})
	widgets.Rule(c)
	if v.Missing {
		widgets.Empty(c, "所选请求 #"+RouteKey(d.RouteID)+" 的路由已不在历史中")
		widgets.Button(c, "查看当日其他路由", false, func() {
			d.RouteID = 0
			d.RouteMenu = core.Collection{}
			d.LoadTrace(true)
		})
		return
	}
	if len(v.items) == 0 {
		widgets.Empty(c, "当前没有路由记录")
		return
	}
	d.Split(c, &d.RouteMenu, "路由记录", v.items, func(id string) { d.RouteID = v.Rows[id].ID }, func(id string) {
		r := v.Rows[id]
		if r == nil {
			return
		}
		widgets.ScrollPage(c, "trace-"+id, func() {
			widgets.TitleRow(c, widgets.Display(r.Model), r.At.Local().Format(time.DateTime)+"    /    #"+id, func() { widgets.Label(c, r.Status, 15, widgets.Ink).FontWeight(650) })
			widgets.Row(c, 84).Gap(8).Children(func() {
				for i, title := range []string{widgets.Fallback(r.Origin, "客户端"), "Magpie", widgets.Fallback(r.Provider, "等待上游")} {
					if i != 0 {
						widgets.Icon(c, "next", 18, widgets.Body)
					}
					bg, col := widgets.Soft, widgets.Ink
					if i == 1 {
						bg, col = widgets.Ink, widgets.Reverse
					}
					widgets.Flex(ui.Column(c)).Height(59).Background(bg).Radius(4).Center().Children(func() {
						widgets.Label(c, title, 14, col).FontWeight(600).Tooltip(title)
					})
				}
			})
			widgets.Row(c, 52).Gap(8).Children(func() {
				widgets.Button(c, "关联请求", true, func() { d.Host.Requests(stats.Query{Period: usage.All, Route: r.ID}) })
				widgets.Button(c, "上下文", false, func() { d.OpenRequestContext(stats.Request{Route: r.ID, At: r.At, Model: r.Model}) })
				if r.groupID != "" {
					widgets.Button(c, "路由组", false, func() { d.GroupMenu = core.Collection{Selected: r.groupID}; d.Host.Visit("03-Providers", "路由组") })
				}
				if r.Provider != "" {
					widgets.Button(c, "供应商", false, func() {
						d.ProviderMenu = core.Collection{Selected: r.Provider}
						d.ProviderTab = ""
						d.Host.Visit("03-Providers", "")
					})
				}
				if r.masked > 0 {
					widgets.Button(c, "脱敏记录", false, func() { d.openMask(r.ID) })
				}
			})
			widgets.Rule(c)
			if r.group != "" {
				widgets.KeyValue(c, "路由组", r.group+"   /   "+r.strategy)
			}
			if r.rule != "" {
				widgets.KeyValue(c, "匹配规则", r.rule)
			}
			widgets.KeyValue(c, "首字 / 总耗时", widgets.Seconds(r.Ttft)+"   /   "+widgets.Seconds(r.Millis))
			widgets.KeyValue(c, "Token", widgets.Number(r.tokens))
			d.traceAttempts(c, r)
		})
	})
}

func (d *Inspector) traceAttempts(c *ui.Context, r *TraceRow) {
	if len(r.tries) > 0 {
		widgets.SectionLabel(c, "上游尝试")
	}
	for i, t := range r.tries {
		widgets.Row(c, 61).Gap(12).Children(func() {
			widgets.Label(c, widgets.Number(i+1), 13, widgets.Body).Font(widgets.Tokens.Font.Mo)
			widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
				name := widgets.Fallback(t.model, r.Model)
				if t.provider != "" {
					name = t.provider + "   /   " + name
				}
				widgets.Label(c, widgets.Display(name), 14, widgets.Ink).Tooltip(name)
				widgets.Label(c, "排队 "+widgets.Seconds(t.queued)+"    首字 "+widgets.Seconds(t.ttft)+"    耗时 "+widgets.Seconds(t.millis), 13, widgets.Body)
			})
			widgets.Label(c, t.status, 14, widgets.Ink)
		})
		widgets.Rule(c)
	}
}
