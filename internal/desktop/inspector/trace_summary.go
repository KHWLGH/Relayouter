package inspector

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Keep only presentation metadata. Upstream errors can contain request text,
// and candidates include account identifiers, balances and key labels.
type TraceRow struct {
	At                              time.Time
	ID                              int64
	Model, Origin, Provider, Status string
	group, groupID, strategy, rule  string
	decision                        *traceDecision
	reason, agent, effort           string
	archive                         string
	target, targetReason            string
	skippedSubagent                 string
	served, counted                 string
	swapped                         bool
	tries                           []attempt
	tokens                          int
	maskKey                         int64
	mask                            traceMaskCounts
	Millis, Ttft                    int64
	queued, retried, bytes          int64
	active, failed, canceled        bool
	rerouted, limited               bool
	quotaProvider                   string
}

type attempt struct {
	provider, model, status, reason string
	millis, queued, ttft, again     int64
	until                           time.Time
}

type TraceView struct {
	items                    []widgets.Item
	Rows                     map[string]*TraceRow
	totals                   gateway.Totals
	cut, Missing             bool
	Prompt                   RequestPrompt
	active, failed, rerouted int
	maskRoutes               int
	maskTotals               traceMaskCounts
}

// Replacements and warnings count places, while unread counts images.
// A single route can contribute to all three.
type traceMaskCounts struct {
	replaced, warned, unread int
}

func (m traceMaskCounts) tag() string {
	// The list has space for one outcome. Lead with anything left as sent.
	switch {
	case m.unread > 0:
		return "图片未识别"
	case m.warned > 0 && m.replaced == 0:
		return "仅提醒"
	case m.warned > 0:
		return "含提醒"
	case m.replaced > 0:
		return "已替换"
	default:
		return "脱敏记录"
	}
}

func (m traceMaskCounts) labels() []string {
	var labels []string
	if m.replaced > 0 {
		labels = append(labels, "替换 "+widgets.Number(m.replaced)+" 处")
	}
	if m.warned > 0 {
		labels = append(labels, "仅提醒 "+widgets.Number(m.warned)+" 处")
	}
	if m.unread > 0 {
		labels = append(labels, "图片未识别 "+widgets.Number(m.unread)+" 张")
	}
	return labels
}

func (r *TraceRow) hasMask() bool {
	return r.maskKey > 0 || r.mask != (traceMaskCounts{})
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

var failureKinds = map[string]string{
	"credit": "余额不足", "quota": "额度已用尽", "rate": "上游限流", "auth": "上游认证失败",
	"verify": "账号需要验证", "restricted": "账号受限", "refused": "上游拒绝内容", "shape": "请求格式不兼容",
	"prompt": "上游拒绝提示词", "effort": "推理强度不兼容", "proxy": "代理连接失败", "offline": "本机网络离线",
	"unreached": "无法连接上游", "overflow": "超出上下文窗口", "room": "回复空间不足", "slow": "首字超时",
	"loop": "检测到重复输出", "cut": "上游流中断", "sight": "上游拒绝图片", "toolimages": "工具图片不兼容",
	"foreign": "会话与账号不匹配", "floor": "请求的回复长度过短", "local_capacity": "本机插件繁忙",
	"plugin_runtime": "插件运行时尚未就绪", "plugin_unsafe": "插件请求被拒绝", "canceled": "已取消", "update": "上游不支持配置更新",
}

// Keep the original model for request lookup. A replacement can itself
// name a routing group, before any provider or key is tried.
var modelReasons = map[string]string{
	"stand-in":            "原模型不可用，按 Agent 配置选择",
	"claude-tier":         "按 Claude Code 的模型分级选择",
	"classifier":          "Claude Code 自动模式跟随主模型",
	"codex-turn":          "Codex 辅助请求跟随最近一轮对话",
	"codex-follow":        "Codex 记忆请求跟随当前对话",
	"codex-small":         "按 Codex 辅助模型设置选择",
	"codex-compact":       "按 Codex 压缩模型设置选择",
	"codex-suggestions":   "按 Codex 建议模型设置选择",
	"t3-thread":           "跟随 T3 Code 会话模型",
	"privacy":             "按隐私设置选择模型",
	"desktop-tier":        "按 Claude 桌面版的模型分级选择",
	"desktop-search":      "网页搜索使用 Haiku 分级模型",
	"desktop-check":       "连接检查使用当前模型",
	"desktop-check-first": "连接检查使用首个可用模型",
	"desktop-title":       "标题请求跟随对话模型",
	"desktop-title-first": "标题请求使用首个可用模型",
	"desktop-gone":        "原模型不可用，跟随对话模型",
	"desktop-gone-first":  "原模型不可用，使用首个可用模型",
	"desktop-beside":      "使用当前供应商的同级模型",
	"desktop-aside":       "辅助请求跟随对话模型",
	"dsh-compact":         "按 DSH 压缩模型设置选择",
	"dsh-compact-rested":  "原供应商限流，换用同模型的其他供应商",
	"dsh-compact-fits":    "原供应商限流，换用可容纳上下文的压缩模型",
}

func skippedReason(reason string) string {
	switch reason {
	case "it is disabled in magpie":
		return "模型已停用"
	case "the gateway key may not use it":
		return "网关密钥无权使用"
	case "no ChatGPT account is on in magpie", "no ChatGPT account on in magpie serves it":
		return "没有可用的 ChatGPT 账号"
	case "its task was sealed by the ChatGPT backend that answered its lead, and only a ChatGPT account can open it":
		return "任务仅可由 ChatGPT 账号读取"
	default:
		return "当前无法使用"
	}
}

func failureLabel(kind string, status int) string {
	if name := failureKinds[kind]; name != "" {
		return name
	}
	switch status {
	case 400:
		return "请求参数错误"
	case 401:
		return "认证失败"
	case 403:
		return "访问被拒绝"
	case 404:
		return "未找到请求的资源"
	case 408, 504:
		return "请求超时"
	case 413:
		return "请求内容过大"
	case 429:
		return "请求受限"
	case 502:
		return "网关错误"
	case 503, 529:
		return "服务暂不可用"
	}
	if status >= 500 {
		return "服务端错误"
	}
	return "请求失败"
}

func traceSummary(r *gateway.Route) *TraceRow {
	canceled := r.Canceled || r.Done && usage.CanceledBy(r.Status, r.Error)
	row := &TraceRow{At: r.Time, ID: r.ID, Model: r.Model, Origin: widgets.Fallback(r.CallerKeyName, r.Agent), Provider: r.Provider,
		Status: traceStatus(r.Status, r.Done, canceled), tokens: r.Tokens, Millis: r.Millis, Ttft: r.TTFT,
		agent: r.Agent, effort: r.Effort, served: r.Served, counted: r.Counted, swapped: r.Swapped, archive: r.Archive,
		queued: r.Queued, retried: r.Retried, bytes: r.Bytes, active: !r.Done && !canceled,
		canceled: canceled, failed: r.Done && !canceled && (r.Status >= 400 || r.Error != ""), limited: r.Status == 429}
	if g := r.Group; g != nil {
		row.group = widgets.Fallback(g.Name, g.ID)
		row.groupID = g.ID
		row.strategy = widgets.RouteLabel(g.Routing)
	}
	row.decision = routeDecision(r)
	if v := r.Rule; v != nil && v.N > 0 {
		row.rule = i18n.F("规则 %d    /    %s", v.N, widgets.Display(v.Use))
	}
	if m := r.Moved; m != nil && m.To != "" {
		row.target = m.To
		row.targetReason = widgets.Fallback(modelReasons[m.Why], "按网关配置选择")
	}
	// The subagent choice runs last. A skipped choice leaves the earlier
	// decision in effect and must not count as a model change by itself.
	if p := r.Subagent; p != nil && p.To != "" {
		if p.Moved() {
			row.target, row.targetReason = p.To, "使用子 Agent 指定模型"
			if p.Lead {
				row.targetReason = "子 Agent 跟随主 Agent 的模型"
			}
		} else {
			row.skippedSubagent = p.To + "  " + skippedReason(p.Kept)
		}
	}
	if m := r.Masked; m != nil {
		row.maskKey = max(0, m.Key)
		row.mask = traceMaskCounts{replaced: max(0, m.N), warned: max(0, m.Warned), unread: max(0, m.Unread)}
	}
	if row.active {
		switch {
		case r.Phase == "redact":
			row.Status = "脱敏中"
		case r.Bytes > 0:
			row.Status = "传输中"
		case len(r.Tries) == 0:
			row.Status = "路由中"
		}
	}
	fail := r.Fail
	for i, t := range r.Tries {
		var name string
		for _, list := range [][]gateway.Weighed{r.Order, r.Left} {
			if j := slices.IndexFunc(list, func(w gateway.Weighed) bool { return w.ID == t.ID }); j >= 0 {
				name = list[j].Provider
				break
			}
		}
		a := attempt{provider: name, model: widgets.Fallback(t.Served, widgets.Fallback(t.Wire, t.Model)), status: traceStatus(t.Status, t.Done, t.Fail == "canceled"), millis: t.Millis, queued: t.Queued, ttft: t.TTFT}
		if t.Status == 429 {
			row.limited = true
		}
		if t.Status == 429 || t.Fail == "credit" || t.Fail == "quota" || t.Fail == "rate" {
			row.quotaProvider = widgets.Fallback(name, r.Provider)
		}
		if t.Done && (t.Fail != "" || t.Status >= 400 || t.Error != "") {
			a.reason = failureLabel(t.Fail, t.Status)
		}
		if t.Rest != nil {
			a.until = t.Rest.Until
		}
		// PassErrors returns the upstream failure directly to the caller.
		// Magpie counts a handoff only if a resting try has a successor.
		switch {
		case t.Passed:
			a.status += "，直返"
		case t.Gone:
			a.status += "，已取消重试"
		case i+1 < len(r.Tries):
			a.again = t.Again
			if t.Rest != nil {
				a.status += "，转交"
				row.rerouted = true
			} else {
				a.status += "，再试"
			}
		case t.Earlier:
			a.status += "，返回此前错误"
		}
		if i == len(r.Tries)-1 && fail == "" && !t.Earlier && r.Status == t.Status {
			fail = t.Fail
		}
		row.tries = append(row.tries, a)
	}
	if row.failed {
		row.reason = failureLabel(fail, r.Status)
		if r.Status == 429 || fail == "credit" || fail == "quota" || fail == "rate" {
			row.quotaProvider = widgets.Fallback(row.quotaProvider, r.Provider)
		}
		if r.Status < 400 {
			row.Status = "失败"
		}
	}
	return row
}

func RouteKey(id int64) string { return strconv.FormatInt(id, 10) }

// IDs is the entire resident set, while Routes may contain only a single
// stream update. Dropped IDs must disappear even when no new route arrived.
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
		if r.active {
			v.active++
		}
		if r.failed {
			v.failed++
		}
		if r.rerouted {
			v.rerouted++
		}
		name := widgets.Fallback(r.Model, widgets.Fallback(r.Provider, "请求 #"+key))
		stamp := r.At.In(widgets.DisplayZone()).Format("15:04:05")
		note := stamp + "   /   " + r.Status
		if r.hasMask() {
			v.maskRoutes++
			v.maskTotals.replaced += r.mask.replaced
			v.maskTotals.warned += r.mask.warned
			v.maskTotals.unread += r.mask.unread
			note = stamp + " " + strings.TrimPrefix(r.Status, "HTTP ") + " " + r.mask.tag()
		}
		v.items = append(v.items, widgets.Item{ID: key, Name: name, Note: note})
	}
	return v
}

var traceFilters = []widgets.NamedValue{
	{Name: "全部路由"}, {Value: "active", Name: "进行中"}, {Value: "error", Name: "失败"},
	{Value: "rerouted", Name: "转交"}, {Value: "masked", Name: "脱敏记录"},
	{Value: "limited", Name: "遇到 429"}, {Value: "retry", Name: "多次尝试"},
	{Value: "canceled", Name: "已取消"}, {Value: "success", Name: "已成功"},
	{Value: "model", Name: "模型替换"},
	{Value: "dynamic", Name: "动态路由"}, {Value: "classifier", Name: "分类异常"},
}

func (r *TraceRow) matches(filter string) bool {
	switch filter {
	case "active":
		return r.active
	case "error":
		return r.failed
	case "limited":
		return r.limited
	case "rerouted":
		return r.rerouted
	case "model":
		return r.target != "" || r.swapped
	case "dynamic":
		return r.decision != nil && r.decision.dynamic
	case "classifier":
		return r.decision != nil && r.decision.issue
	case "retry":
		return len(r.tries) > 1
	case "canceled":
		return r.canceled
	case "masked":
		return r.hasMask()
	case "success":
		return !r.active && !r.canceled && !r.failed
	default:
		return true
	}
}

func (r *TraceRow) contains(q string, item widgets.Item) bool {
	if strings.HasPrefix(q, "#") {
		return item.ID == strings.TrimPrefix(q, "#")
	}
	if widgets.Matches(q, item.ID, item.Name, item.Note, r.Status, r.agent, r.Origin, r.Provider, r.group, r.rule, r.strategy, r.reason, r.effort,
		r.target, r.targetReason, r.skippedSubagent, r.served, r.counted) {
		return true
	}
	if r.hasMask() && (widgets.Matches(q, "脱敏记录") || widgets.Matches(q, r.mask.labels()...)) {
		return true
	}
	if d := r.decision; d != nil && widgets.Matches(q, d.summary, d.by, d.picked, d.phase, d.up) {
		return true
	}
	for _, t := range r.tries {
		if widgets.Matches(q, t.provider, t.model, t.reason, t.status) {
			return true
		}
	}
	return false
}

func (v *TraceView) filtered(filter, query string) []widgets.Item {
	query = strings.TrimSpace(query)
	if filter == "" && query == "" {
		return v.items
	}
	var items []widgets.Item
	for _, item := range v.items {
		r := v.Rows[item.ID]
		if r.matches(filter) && (query == "" || r.contains(query, item)) {
			items = append(items, item)
		}
	}
	return items
}
