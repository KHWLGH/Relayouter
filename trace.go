package main

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type monitor struct {
	trace        dataset[traceView]
	live         bool
	traceDate    time.Time
	routeID      int64
	routeContext bool
	routeMenu    collection
}

// Retain the presentation fields, not request text or the per-account
// candidate and balance data in a complete gateway.Route.
type traceRow struct {
	at                              time.Time
	id                              int64
	model, origin, provider, status string
	group, groupID, strategy, rule  string
	tries                           []attempt
	tokens, masked                  int
	millis, ttft                    int64
}
type attempt struct {
	provider, model, status string
	millis, queued, ttft    int64
}
type traceView struct {
	items        []item
	rows         map[string]*traceRow
	totals       gateway.Totals
	cut, missing bool
	prompt       requestPrompt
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

func traceSummary(r *gateway.Route) *traceRow {
	row := &traceRow{at: r.Time, id: r.ID, model: r.Model, origin: fallback(r.CallerKeyName, r.Agent), provider: r.Provider,
		status: traceStatus(r.Status, r.Done, r.Canceled), tokens: r.Tokens, millis: r.Millis, ttft: r.TTFT}
	if g := r.Group; g != nil {
		row.group = fallback(g.Name, g.ID)
		row.groupID = g.ID
		row.strategy = routeLabel(g.Routing)
	}
	if v := r.Rule; v != nil {
		row.rule = fmt.Sprintf("规则 %d    /    %s", v.N, display(v.Use))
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
		row.tries = append(row.tries, attempt{provider: name, model: fallback(t.Served, fallback(t.Wire, t.Model)), status: status, millis: t.Millis, queued: t.Queued, ttft: t.TTFT})
	}
	return row
}

func routeKey(id int64) string { return strconv.FormatInt(id, 10) }

// IDs contains the complete resident set. An update can contain just the
// newest stream chunk, so merge it without losing unmodified requests.
func mergeTrace(previous *traceView, state gateway.TraceState) *traceView {
	v := &traceView{rows: make(map[string]*traceRow, len(state.IDs)), totals: state.Totals}
	ids := state.IDs
	if ids == nil {
		ids = make([]int64, len(state.Routes))
		for i := range state.Routes {
			ids[i] = state.Routes[i].ID
		}
	}
	for i := range state.Routes {
		r := &state.Routes[i]
		v.rows[routeKey(r.ID)] = traceSummary(r)
	}
	for i := len(ids) - 1; i >= 0; i-- {
		key := routeKey(ids[i])
		r := v.rows[key]
		if r == nil && previous != nil {
			r = previous.rows[key]
		}
		if r == nil {
			continue
		}
		v.rows[key] = r
		name := fallback(r.model, fallback(r.provider, "请求 #"+key))
		v.items = append(v.items, item{key, name, r.at.Local().Format("15:04:05") + "   /   " + r.status})
	}
	return v
}

func (d *desktop) openRoute(r stats.Request) {
	if r.Route <= 0 {
		return
	}
	fromContext := d.section == "01-Usage" && d.tab == "上下文"
	d.navigate(location{section: "02-Requests", sub: "请求路由", tab: "概览", query: d.query, routeID: r.Route, routeDate: r.At.In(gateway.HistoryZone()), routeContext: fromContext})
}

func (d *desktop) loadTrace(force bool) {
	if d.win == nil {
		return
	}
	if !force && d.trace.stop != nil {
		return
	}
	if d.trace.stop != nil {
		d.trace.stop()
	}
	d.trace = dataset[traceView]{}
	if d.live {
		ctx, stop := context.WithCancel(d.ctx)
		d.trace.stop = stop
		d.trace.busy = true
		go d.followTrace(ctx, d.running)
		return
	}
	if d.traceDate.IsZero() {
		d.traceDate = time.Now().In(gateway.HistoryZone())
	}
	at, id := d.traceDate, d.routeID
	if id != 0 {
		d.routeMenu = collection{selected: routeKey(id)}
	}
	if d.routeContext {
		run := d.running
		loadData(d, &d.trace, true, func(ctx context.Context) (*traceView, error) {
			return contextTrace(ctx, id, at, run)
		})
		return
	}
	loadData(d, &d.trace, true, func(ctx context.Context) (*traceView, error) {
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
		v := mergeTrace(nil, gateway.TraceState{Routes: rows})
		v.cut, v.missing = cut, missing
		return v, ctx.Err()
	})
}

// A click on a context bar targets one precise request, including a
// request still resident in the gateway but not yet in the daily log.
func contextTrace(ctx context.Context, id int64, at time.Time, run *localGateway) (*traceView, error) {
	r, ok := routeByID(ctx, id, at, run)
	if !ok {
		return &traceView{missing: true}, ctx.Err()
	}
	return &traceView{rows: map[string]*traceRow{routeKey(id): traceSummary(&r)}, prompt: promptFromRoute(r)}, ctx.Err()
}

func (d *desktop) contextTracePage(c *ui.Context, v *traceView) {
	key := routeKey(d.routeID)
	r := v.rows[key]
	if r == nil || v.missing {
		empty(c, "所选请求 #"+key+" 的路由已不在历史中")
		button(c, "查看当日其他路由", false, func() {
			d.navigate(location{section: "02-Requests", sub: "请求路由", tab: "概览", query: d.query, routeDate: d.traceDate})
		})
		return
	}
	scrollPage(c, "请求上下文 "+key, func() {
		titleRow(c, display(r.model), r.at.Local().Format(time.DateTime)+"   /   #"+key, func() {
			label(c, r.status, 14, body)
			button(c, "关联请求", false, func() { d.requests(stats.Query{Period: usage.All, Route: r.id}) })
			button(c, "当日路由", false, func() {
				d.navigate(location{section: "02-Requests", sub: "请求路由", tab: "概览", query: d.query, routeID: r.id, routeDate: r.at.In(gateway.HistoryZone())})
			})
		})
		row(c, 48).Gap(9).Children(func() {
			flex(label(c, fallback(r.origin, "客户端")+"  →  "+fallback(r.group, "Magpie")+"  →  "+fallback(r.provider, "上游"), 14, ink))
			label(c, "首字 "+seconds(r.ttft)+"   ·   总耗时 "+seconds(r.millis), 13, body)
		})
		if v.prompt.prompt != nil {
			d.promptWindow(c, v.prompt, nil)
		} else {
			empty(c, "这次请求没有保留提示词构成")
		}
		d.traceAttempts(c, r)
	})
}

func (d *desktop) followTrace(ctx context.Context, run *localGateway) {
	var previous *traceView
	var seq int64
	var wait time.Duration
	for ctx.Err() == nil {
		var state gateway.TraceState
		ok := true
		if run != nil {
			state = run.server.Trace(ctx, seq, wait)
		} else {
			state, ok = gateway.OwnerTrace(ctx, seq, wait)
		}
		if ctx.Err() != nil {
			return
		}
		if !ok {
			d.win.Update(func() {
				if ctx.Err() != nil {
					return
				}
				d.trace.busy = false
				d.trace.issue = "当前网关未提供实时路由，可切换到历史"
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
		view := mergeTrace(previous, state)
		previous, seq = view, state.Seq
		d.win.Update(func() {
			if ctx.Err() == nil {
				d.trace.data = view
				d.trace.busy = false
			}
		})
	}
}

func (d *desktop) tracePage(c *ui.Context, v *traceView) {
	if d.routeContext {
		d.contextTracePage(c, v)
		return
	}
	row(c, 43).Gap(18).Children(func() {
		if d.live {
			for _, m := range []struct {
				name string
				n    int
			}{{"请求", v.totals.Requests}, {"转交", v.totals.Rerouted}, {"错误", v.totals.Errors}} {
				label(c, m.name+"  "+number(m.n), 14, body)
			}
		} else {
			sign := ""
			if v.cut {
				sign = "最近 "
			}
			label(c, sign+number(len(v.items))+" 条历史路由", 14, body)
		}
	})
	rule(c)
	if v.missing {
		empty(c, "所选请求 #"+routeKey(d.routeID)+" 的路由已不在历史中")
		button(c, "查看当日其他路由", false, func() {
			d.routeID = 0
			d.routeMenu = collection{}
			d.loadTrace(true)
		})
		return
	}
	if len(v.items) == 0 {
		empty(c, "当前没有路由记录")
		return
	}
	d.split(c, &d.routeMenu, "路由记录", v.items, func(id string) { d.routeID = v.rows[id].id }, func(id string) {
		r := v.rows[id]
		if r == nil {
			return
		}
		scrollPage(c, "trace-"+id, func() {
			titleRow(c, display(r.model), r.at.Local().Format(time.DateTime)+"    /    #"+id, func() { label(c, r.status, 15, ink).FontWeight(650) })
			row(c, 84).Gap(8).Children(func() {
				for i, title := range []string{fallback(r.origin, "客户端"), "Magpie", fallback(r.provider, "等待上游")} {
					if i != 0 {
						icon(c, "next", 18, body)
					}
					bg, col := soft, ink
					if i == 1 {
						bg, col = ink, reverse
					}
					flex(ui.Column(c)).Height(59).Background(bg).Radius(4).Center().Children(func() {
						label(c, title, 14, col).FontWeight(600).Tooltip(title)
					})
				}
			})
			row(c, 52).Gap(8).Children(func() {
				button(c, "关联请求", true, func() { d.requests(stats.Query{Period: usage.All, Route: r.id}) })
				button(c, "上下文", false, func() { d.openRequestContext(stats.Request{Route: r.id, At: r.at, Model: r.model}) })
				if r.groupID != "" {
					button(c, "路由组", false, func() { d.groupMenu = collection{selected: r.groupID}; d.visit("03-Providers", "路由组") })
				}
				if r.provider != "" {
					button(c, "供应商", false, func() {
						d.providerMenu = collection{selected: r.provider}
						d.providerTab = ""
						d.visit("03-Providers", "")
					})
				}
				if r.masked > 0 {
					button(c, "脱敏记录", false, func() { d.openMask(r.id) })
				}
			})
			rule(c)
			if r.group != "" {
				keyValue(c, "路由组", r.group+"   /   "+r.strategy)
			}
			if r.rule != "" {
				keyValue(c, "匹配规则", r.rule)
			}
			keyValue(c, "首字 / 总耗时", seconds(r.ttft)+"   /   "+seconds(r.millis))
			keyValue(c, "Token", number(r.tokens))
			d.traceAttempts(c, r)
		})
	})
}

func (d *desktop) traceAttempts(c *ui.Context, r *traceRow) {
	if len(r.tries) > 0 {
		sectionLabel(c, "上游尝试")
	}
	for i, t := range r.tries {
		row(c, 61).Gap(12).Children(func() {
			label(c, number(i+1), 13, body).Font(tokens.Font.Mo)
			flex(ui.Column(c)).Gap(4).Children(func() {
				name := fallback(t.model, r.model)
				if t.provider != "" {
					name = t.provider + "   /   " + name
				}
				label(c, display(name), 14, ink).Tooltip(name)
				label(c, "排队 "+seconds(t.queued)+"    首字 "+seconds(t.ttft)+"    耗时 "+seconds(t.millis), 13, body)
			})
			label(c, t.status, 14, ink)
		})
		rule(c)
	}
}
