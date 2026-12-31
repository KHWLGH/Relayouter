package resources

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

var (
	subagentSessionList = func() []sessions.Session {
		return sessions.ForgottenOut(sessions.List(sessions.Limit))
	}
	subagentUsagePage    = usage.PageOfSessions
	subagentHistoryRoute = func(id int64, at time.Time) (gateway.Route, bool) {
		return gateway.HistoryRoute(id, at.In(gateway.HistoryZone()))
	}
	subagentCallSources = sessions.CallSources
	subagentReadCalls   = sessions.ReadCallSource
)

const subagentPageSize = 500

// Keep only display fields once the lookup is complete. A sheet must not
// hold on to the raw sessions, request metadata or account details.
type subagentRequest struct {
	at                                time.Time
	project                           subagentProject
	callDirectory                     bool
	client, requested, served, effort string
	provider, model, wire, upstream   string
	route                             int64
	group, decision                   string
	local, routeMatched               bool
}

func subagentRequestOf(row *usage.Row) subagentRequest {
	r := subagentRequest{at: row.Time, client: cmp.Or(row.Client, row.Agent), local: row.Source == "log",
		requested: row.Requested, served: row.Served, effort: row.Effort}
	if r.local {
		// Codex and OpenCode's local call records give the requested model
		// only. SessionProvider describes a configuration, not a route.
		if r.client == "codex" || r.client == "opencode" {
			r.requested = cmp.Or(row.Requested, row.Model)
			r.served = ""
		}
		return r
	}
	r.provider, r.model, r.wire, r.upstream, r.route = row.Provider, row.Model, row.Wire, row.Upstream, row.RouteID
	if r.provider == usage.UnknownProvider {
		r.provider = ""
	}
	return r
}

// Route numbers can recur after a restart. Match the exact call start and
// client too, and ignore any conflicting response or child identifiers.
func (r *subagentRequest) addRoute(row *usage.Row, trace *gateway.Route) {
	if r.route == 0 || trace.ID != r.route || !trace.Time.Equal(r.at) || trace.Agent != r.client ||
		!trace.Done || trace.Canceled || trace.Error != "" || trace.Status != row.Status ||
		trace.Client != "" || trace.ClientFwd != "" {
		return
	}
	conflict := func(a, b string) bool { return a != "" && b != "" && a != b }
	if conflict(trace.ResponseID, row.ResponseID) || conflict(trace.Model, row.Requested) || conflict(trace.Served, row.Served) ||
		trace.Sub != "" && trace.Sub != row.Subagent || trace.SubagentID != "" && trace.SubagentID != row.Subagent {
		return
	}
	// For Codex the ledger rewrites Session to the root after pairing.
	// The trace can still name the original, shared session header.
	if conflict(trace.Session, row.Session) {
		sameResponse := trace.ResponseID != "" && trace.ResponseID == row.ResponseID
		if r.client != "codex" || !sameResponse && trace.Session != row.NativeSession && trace.Session != row.Subagent {
			return
		}
	}
	r.routeMatched = true
	r.served = cmp.Or(r.served, trace.Served)
	r.requested = cmp.Or(r.requested, trace.Model)
	r.upstream = cmp.Or(r.upstream, trace.Upstream)
	if n := len(trace.Tries); n > 0 {
		last := &trace.Tries[n-1]
		if last.Done && !last.Earlier && last.Status == row.Status && last.Fail == "" && last.Error == "" &&
			!conflict(last.Model, r.model) && !conflict(last.Served, r.served) && !conflict(last.Wire, r.wire) {
			r.served = cmp.Or(r.served, last.Served)
			r.model = cmp.Or(r.model, last.Model)
			r.wire = cmp.Or(r.wire, last.Wire)
			r.effort = cmp.Or(r.effort, last.Effort)
			r.upstream = cmp.Or(r.upstream, last.Upstream)
		}
	}
	if g := trace.Group; g != nil {
		r.group = cmp.Or(g.Name, g.Ref, g.ID)
	} else if trace.Provider != usage.UnknownProvider {
		r.provider = cmp.Or(r.provider, trace.Provider)
	}
	if m := trace.Moved; m != nil && m.To != "" {
		r.decision = "改用 " + m.To
	}
	if p := trace.Subagent; p != nil && p.To != "" {
		switch {
		case !p.Moved():
			r.decision = strings.TrimPrefix(r.decision+"  跳过子 Agent 策略 "+p.To, "  ")
		case p.Lead:
			r.decision = "跟随主模型 " + p.To
		default:
			r.decision = "子 Agent 策略 " + p.To
		}
	}
}

type subagentCandidate struct {
	subagentRequest
	row *usage.Row // only needed for gateway route verification
}

// Select before looking up routes, but only compare evidence within the
// same client and project. Unlocated children cannot supersede one another.
func latestSubagentRequests(ctx context.Context, actors subagentActors, role string, rows []usage.Row, openCode bool) []subagentCandidate {
	type scope struct{ client, project, session, child string }
	type latest struct{ call, reply, route *subagentCandidate }
	groups := make(map[scope]*latest)
	keep := func(actor subagentActor, r subagentRequest, row *usage.Row) {
		key := scope{client: r.client, project: r.project.id}
		if key.project == "" {
			key.session, key.child = actor.session, actor.child
		}
		if groups[key] == nil {
			groups[key] = &latest{}
		}
		last := groups[key]
		candidate := subagentCandidate{r, row}
		if last.call == nil || r.at.After(last.call.at) {
			last.call = &candidate
		}
		if r.served != "" && (last.reply == nil || r.at.After(last.reply.at)) {
			last.reply = &candidate
		}
		if !r.local && (last.route == nil || r.at.After(last.route.at)) {
			last.route = &candidate
		}
	}
	for i := range rows {
		row := &rows[i]
		if !actors.matches(row, role) {
			continue
		}
		actor := subagentActorOf(row)
		r := subagentRequestOf(row)
		r.project = actors[actor].project
		keep(actor, r, row)
	}
	if openCode {
		actors.openCodeRequests(ctx, role, keep)
	}
	var out []subagentCandidate
	for _, last := range groups {
		out = append(out, *last.call)
		if last.reply != nil && last.reply != last.call {
			out = append(out, *last.reply)
		}
		if last.route != nil && last.route != last.call && last.route != last.reply {
			out = append(out, *last.route)
		}
	}
	return out
}

// OpenCode folds native calls into the top-level session. The exact child
// file (including the database's #session suffix) survives in Call.File,
// but not in usage.Row. Keep this evidence separate from gateway routes.
func (actors subagentActors) openCodeRequests(ctx context.Context, role string, keep func(subagentActor, subagentRequest, *usage.Row)) {
	byFile := make(map[string]subagentActor)
	for actor, id := range actors {
		if actor.client != "opencode" || id.file == "" {
			continue
		}
		if _, exists := byFile[id.file]; exists {
			byFile[id.file] = subagentActor{}
			continue
		}
		byFile[id.file] = actor
	}
	if len(byFile) == 0 || ctx.Err() != nil || !sessions.Reads("opencode") {
		return
	}
	since := usage.Week.Since(usage.Clock().In(usage.Zone("")))
	for _, source := range subagentCallSources() {
		if ctx.Err() != nil {
			break
		}
		actor := byFile[source.Path]
		id := actors[actor]
		if source.Agent != "opencode" || source.WSL != "" || id.role != role || source.Key != "opencode:"+id.root {
			continue
		}
		// A child can make many calls in one directory, then change it.
		var cwd string
		var project subagentProject
		for _, call := range subagentReadCalls(source) {
			if ctx.Err() != nil {
				return
			}
			if call.Agent != source.Agent || call.File != source.Path || call.Session != id.root ||
				call.Model == "" || call.Error != "" || call.ErrorText != "" || call.Compaction ||
				call.Time.Before(since) {
				continue
			}
			r := subagentRequest{client: call.Agent, at: call.Time, requested: call.Model,
				effort: call.Effort, local: true, project: id.project}
			if call.Cwd != "" {
				if cwd != call.Cwd {
					cwd, project = call.Cwd, subagentProjectAt(call.Cwd)
				}
				r.project = project
				r.callDirectory = true
			}
			keep(actor, r, nil)
		}
	}
}

type subagentReport struct {
	requests  []subagentRequest
	truncated bool
}

func readSubagentReport(ctx context.Context, role string, run *core.LocalGateway) (subagentReport, error) {
	var report subagentReport
	if role == "" || ctx.Err() != nil {
		return report, ctx.Err()
	}
	actors, err := indexSubagentRoles(ctx, subagentSessionList())
	if err != nil {
		return report, err
	}
	ids := make(map[string]bool)
	var openCode bool
	for actor, identity := range actors {
		if identity.role == role {
			ids[actor.session] = true
			openCode = openCode || identity.file != ""
		}
	}
	if len(ids) == 0 || ctx.Err() != nil {
		return report, ctx.Err()
	}
	// Narrow by session first, then check the actual client and child on
	// each row. A displayed Agent can be an alias for a different client.
	page, err := subagentUsagePage(ctx, usage.Week, usage.Filter{Computer: usage.ThisComputer}, 0, subagentPageSize,
		func(_, id string) bool { return ids[id] })
	if err != nil {
		return report, err
	}
	report.truncated = page.Total > len(page.Rows)
	var live []gateway.Route
	for _, candidate := range latestSubagentRequests(ctx, actors, role, page.Rows, openCode) {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		r, row := candidate.subagentRequest, candidate.row
		if r.route != 0 {
			if run != nil && run.Server != nil && live == nil {
				live = run.Server.Trace(ctx, 0, 0).Routes
			}
			i := slices.IndexFunc(live, func(route gateway.Route) bool { return route.ID == r.route && route.Time.Equal(r.at) })
			if i >= 0 {
				r.addRoute(row, &live[i])
			} else if ctx.Err() != nil {
				return report, ctx.Err()
			} else if route, ok := subagentHistoryRoute(r.route, r.at); ok {
				r.addRoute(row, &route)
			}
		}
		report.requests = append(report.requests, r)
	}
	slices.SortFunc(report.requests, func(a, b subagentRequest) int {
		return cmp.Or(b.at.Compare(a.at), strings.Compare(a.client, b.client), strings.Compare(a.project.id, b.project.id),
			cmp.Compare(b.route, a.route), strings.Compare(a.requested, b.requested), strings.Compare(a.served, b.served))
	})
	return report, ctx.Err()
}

func (d *Library) traceSubagentRole(role string) {
	const title = "角色模型追踪"
	run := d.Running
	current := subagentProjectAt(d.projectFilter).id
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		report, err := readSubagentReport(ctx, role, run)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, errors.New("暂时无法读取本机请求记录，请稍后重试")
		}
		projects, labels := report.projectOptions(current)
		filter := ""
		return &core.Sheet{Title: title, Back: true, Body: func(c *ui.Context) {
			widgets.KeyValue(c, "已保存角色", bundleText(role))
			if len(report.requests) > 0 {
				widgets.Row(c, 38).Gap(6).Children(func() {
					widgets.Flex(widgets.PickValue(c, "按项目筛选", "项目", labels[filter], filter, projects, func(id string) {
						filter = id
					}))
					if filter != "" {
						widgets.Quick(c, "close", "清除项目筛选", func() { filter = "" })
					}
				})
			}
			widgets.Paragraph(c, fmt.Sprintf("按角色名精确匹配本机最近 %d 个会话的近 7 天记录。按工作目录区分项目，同名目录用短码区分。", sessions.Limit))
			if report.truncated {
				widgets.Paragraph(c, fmt.Sprintf("候选会话的请求记录仅核对最近 %d 条。", subagentPageSize))
			}
			if len(report.requests) == 0 {
				widgets.Empty(c, "暂无可确认的同名角色请求")
			}
			if labels[unknownSubagentProject] != "" && (filter == "" || filter == unknownSubagentProject) {
				widgets.Paragraph(c, "目录缺失、无效或冲突的记录列为「未知项目」。")
			}
			for _, r := range report.requests {
				id := r.project.filterID()
				if filter == "" || filter == id {
					r.show(c, labels[id])
				}
			}
			if len(report.requests) > 0 {
				widgets.Paragraph(c, "各项目按客户端分别显示最近的成功请求、明确回复模型和网关记录。工作目录无法确认当时加载的角色配置和版本。")
			}
			widgets.Paragraph(c, "Codex 需明确的角色和子线程身份，Claude Code 需会话及子 Agent 标识，OpenCode 需带角色的子会话。回复未提供模型时标为未知。")
		}}, nil
	})
}

func (r subagentRequest) show(c *ui.Context, project string) {
	source := "网关请求记录"
	if r.local {
		source = "本地会话"
	} else if r.routeMatched {
		source = "网关请求（路由已核对）"
	}
	widgets.Row(c, 42).Gap(8).Children(func() {
		widgets.Flex(widgets.Heading(c, r.client))
		widgets.Label(c, r.at.Local().Format("01-02 15:04:05"), 13, widgets.Body).Shrink(0)
	})
	widgets.Rule(c)
	directory := "会话目录"
	if r.project.id == "" {
		directory = "项目"
	} else if r.callDirectory {
		directory = "调用目录"
	}
	widgets.KeyValue(c, directory, project)
	widgets.KeyValue(c, "请求来源", source)
	field := func(key, value string) {
		if value != "" {
			widgets.KeyValue(c, key, bundleText(value))
		}
	}
	field("请求模型", cmp.Or(r.requested, "未知"))
	field("实际回复模型", cmp.Or(r.served, "未知"))
	field("推理强度", r.effort)
	if r.local {
		widgets.KeyValue(c, "网关路由", "无关联记录")
		return
	}
	if r.route != 0 {
		widgets.KeyValue(c, "路由编号", fmt.Sprint(r.route))
	} else if r.provider == "" && r.model == "" && r.wire == "" && r.upstream == "" {
		widgets.KeyValue(c, "网关路由", "未知")
	}
	field("路由组", r.group)
	field("路由决策", r.decision)
	field("供应商", r.provider)
	field("路由目标模型", r.model)
	field("上游请求模型", r.wire)
	field("上游供应商", r.upstream)
}
