package inspector

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Never retain the verdict itself. Intent, prior turns, raw replies and
// classifier errors can contain the user's message or upstream credentials.
type traceDecision struct {
	dynamic, issue, cached, kept    bool
	ms, warm, retries               int
	summary, phase, goal, floor, up string
	by, via, result, effort         string
	target, tier, picked            string
	top                             []traceScore
}

type traceScore struct {
	model, tier                                string
	total, quality, speed, cost, health, cache float64
}

func decisionLabel(values []widgets.NamedValue, id string) string {
	for _, v := range values {
		if id == v.Value {
			return v.Name
		}
	}
	return ""
}

func routeDecision(r *gateway.Route) *traceDecision {
	var v traceDecision
	if d := r.Dynamic; d != nil {
		v.dynamic = true
		v.phase = map[string]string{"main": "主对话", "offload_compact": "上下文压缩分流", "offload_side": "辅助请求分流", "offload_subagent": "子 Agent 分流", "within_turn": "沿用本轮选择", "outgrown": "上下文超限", "strict": "严格会话亲和"}[d.Phase]
		v.goal = decisionLabel(widgets.DynamicGoals, d.Goal)
		v.floor = decisionLabel(widgets.DynamicTiers, d.Floor)
		if d.TargetTier != "" {
			v.target = decisionLabel(widgets.DynamicTiers, d.TargetTier)
		}
		if d.PickedTier != "" {
			v.tier = decisionLabel(widgets.DynamicTiers, d.PickedTier)
		}
		v.picked, v.effort = d.PickedModel, d.PickedEffort
		v.summary = widgets.Fallback(v.phase, "动态路由")
		if v.tier != "" {
			v.summary += "（" + v.tier + "）"
		}
		if d.Escalated {
			v.up = widgets.Fallback(map[string]string{"loop": "检测到循环", "classifier": "分类模型建议", "retry": "失败重试", "outgrown": "上下文超限"}[d.EscalateWhy], "自动升档")
		}
		v.kept, v.warm = d.CacheKept, d.CacheTokens
		v.by, v.via, v.ms, v.cached = d.ClassifierBy, d.ClassifierVia, d.ClassifierMs, d.ClassifierCached
		v.issue = d.ClassifierError != ""
		if d.ClassifierFallback {
			v.result = "采用本地估算"
		} else if v.issue {
			v.result = "未取得分类结果"
		}
		for _, a := range d.Top[:min(3, len(d.Top))] {
			v.top = append(v.top, traceScore{a.Model, decisionLabel(widgets.DynamicTiers, a.Tier), a.Total, a.Quality, a.Speed, a.Cost, a.Health, a.Cache})
		}
	} else if r.Rule != nil && r.Rule.Classified != nil {
		x := r.Rule.Classified
		v.by, v.via, v.ms, v.cached = x.By, x.Via, x.Ms, x.Cached
		v.retries = len(x.Tried)
		v.effort = x.Effort
		v.issue = x.Error != "" || x.EffortError != "" || v.retries > 0
		switch {
		case x.Fallback == "previous":
			v.result = "沿用上一轮意图"
		case x.Error != "":
			v.result = "未取得分类结果"
		case x.EffortError != "":
			v.result = "推理强度按原请求执行"
		case x.Intent != "":
			v.result = "已识别意图"
		case len(x.Intents) > 0:
			v.result = "没有匹配意图"
		default:
			v.result = "按轮选择推理强度"
		}
		v.summary = v.result
	} else {
		return nil
	}
	v.via = map[string]string{"systemone": "决策接口", "chat": "聊天接口", "heuristic": "本地估算"}[v.via]
	if !slices.Contains(provider.MemberEfforts, v.effort) {
		v.effort = ""
	}
	return &v
}

func (r *TraceRow) decisionSheet() *core.Sheet {
	v := r.decision
	return &core.Sheet{Title: "选模依据", Back: true, Body: func(c *ui.Context) {
		widgets.DetailHeader(c, "路由组", widgets.Fallback(r.group, r.Model), v.summary, "#"+RouteKey(r.ID))
		show := func(title, value string) {
			if value != "" {
				widgets.KeyValue(c, title, value)
			}
		}
		if v.dynamic {
			show("目标", v.goal)
			show("主对话最低档位", v.floor)
			show("目标档位", v.target)
			show("选中档位", v.tier)
			show("升档原因", v.up)
			show("路由首选", v.picked)
			if v.kept {
				label := "保留缓存"
				if v.warm > 0 {
					label = "保留 " + widgets.Number(v.warm) + " 个缓存 Token"
				}
				show("选择依据", label)
			}
		}
		show("建议推理强度", v.effort)
		show("上游返回模型", r.served)
		if v.by != "" || v.via != "" || v.result != "" || v.ms > 0 || v.cached {
			widgets.FormSection(c, "分类过程", "")
			show("分类模型", v.by)
			show("调用方式", v.via)
			show("结果", v.result)
			if v.retries > 0 {
				show("此前未能回答", fmt.Sprintf("%d 个分类模型", v.retries))
			}
			if v.cached {
				show("分类缓存", "已命中")
			} else if v.ms > 0 {
				show("分类耗时", fmt.Sprintf("%d ms", v.ms))
			}
		}
		if len(v.top) > 0 {
			widgets.FormSection(c, "候选评分", "分数仅用于本次排序。额度、缓存和后续重试都可能影响实际选择。")
			hasCache := slices.ContainsFunc(v.top, func(s traceScore) bool { return s.cache != 0 })
			for _, s := range v.top {
				widgets.Row(c, 34).Gap(8).Children(func() {
					widgets.Label(c, s.tier, 13, widgets.Body)
					widgets.Tip(c, widgets.Flex(widgets.Label(c, s.model, 14, widgets.Ink)), s.model)
					widgets.Label(c, fmt.Sprintf("%.3f", s.total), 14, widgets.Ink).FontWeight(600)
				})
				widgets.Row(c, 44).Gap(4).MarginBottom(6).Children(func() {
					metric := func(name string, value float64) {
						widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
							widgets.Label(c, name, 12, widgets.Body)
							text := fmt.Sprintf("%.2f", value)
							widgets.Tip(c, widgets.Label(c, text, 13, widgets.Ink).FillWidth(), text)
						})
					}
					metric("质量", s.quality)
					metric("速度", s.speed)
					metric("成本", s.cost)
					metric("健康", s.health)
					if hasCache {
						metric("缓存", s.cache)
					}
				})
				widgets.Rule(c)
			}
		}
	}}
}
