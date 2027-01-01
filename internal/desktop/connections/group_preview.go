package connections

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// PlanRow includes account IDs, key labels and balances. The preview only
// needs the model, its position in the plan and an explanation.
type planLine struct{ title, note string }

// Assign temporary numbers once for both lists. The lookup stays in the
// reader and is discarded before the preview is handed to the UI.
type planSource struct{ provider, kind, id string }

func planLines(rows []gateway.PlanRow, skipped bool, g provider.Group, numbers map[planSource]int) []planLine {
	out := make([]planLine, 0, len(rows))
	for _, r := range rows {
		model := r.Provider + "/" + r.Model
		var reasons []string
		member, pinned := provider.MemberAccount(r.Member)
		if member != "" && member != model {
			reasons = append(reasons, "来自 "+member)
		}
		if r.Kind == "key" || r.Kind == "account" {
			label := "账号"
			if r.Kind == "key" {
				label = "密钥"
			}
			if r.ID != "" {
				source := planSource{r.Provider, r.Kind, r.ID}
				if numbers[source] == 0 {
					numbers[source] = len(numbers) + 1
				}
				label += fmt.Sprintf(" %d", numbers[source])
			}
			model += "（" + label + "）"
		}
		if pinned != "" {
			reasons = append(reasons, "已指定账号")
		}
		switch {
		case r.Fixed != "":
			reasons = append(reasons, "固定强度 "+r.Fixed)
		case g.GroupEffort(r.Member) != "":
			reasons = append(reasons, "子组强度 "+g.GroupEffort(r.Member))
		case len(g.MemberEffortMap(r.Member)) > 0:
			reasons = append(reasons, "强度映射 "+effortSummary(g.MemberEffortMap(r.Member)))
		}
		switch {
		case r.Paused:
			reasons = append(reasons, "被规则暂停")
		case r.RuleOnly:
			reasons = append(reasons, "仅供条件规则调用")
		case r.SignedOut:
			reasons = append(reasons, "账号未登录")
		case r.Capped > 0 || r.CapAmount > 0:
			reasons = append(reasons, "用量上限")
		case r.Unlisted || r.Barred:
			reasons = append(reasons, "未提供此模型")
		case r.Rest != nil:
			reasons = append(reasons, "冷却中")
		case skipped:
			reasons = append(reasons, "当前不可用")
		default:
			if r.Share > 0 {
				reasons = append(reasons, i18n.F("成员占比 %.1f%%", r.Share*100))
			}
			if r.Turn {
				reasons = append(reasons, "轮到此候选")
			}
			if r.Free {
				reasons = append(reasons, "免费")
			}
			if r.LateTTFT > 0 {
				reasons = append(reasons, i18n.F("首字 %.0f ms", r.LateTTFT))
			}
			if r.LateTPS > 0 {
				reasons = append(reasons, fmt.Sprintf("%.1f token/s", r.LateTPS))
			}
		}
		out = append(out, planLine{model, strings.Join(reasons, "，")})
	}
	return out
}

func showPlanRows(c *ui.Context, title string, lines []planLine) {
	groupRows(c, "搜索"+title, len(lines), func(i int) string { return lines[i].title + " " + lines[i].note }, func(i int) {
		line := lines[i]
		ui.Row(c.Key(title + fmt.Sprint(i))).FillWidth().PaddingY(8).Gap(10).AlignItems(ui.Center).Children(func() {
			widgets.Label(c, fmt.Sprintf("%02d", i+1), 13, widgets.Body).Font(widgets.Tokens.Font.Mo)
			widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
				widgets.Tip(c, widgets.Label(c, line.title, 14, widgets.Ink).FillWidth(), line.title)
				if line.note != "" {
					ui.Text(c, i18n.T(line.note)).FillWidth().FontSize(13).LineHeight(1.45).TextColor(widgets.Body)
				}
			})
		})
		widgets.Rule(c)
	})
}

type routePreview struct {
	plan, out, hits []planLine
	depends         string
	media, numbered bool
	lanes           *gateway.DynamicLanesSnapshot
	decision        gateway.Deciding
	moves           gateway.Moves
	failed          time.Time
}

func readRoutePreview(g provider.Group, saved bool) routePreview {
	plan := gateway.PlanGroup(g)
	numbers := map[planSource]int{}
	v := routePreview{plan: planLines(plan.Rows, false, g, numbers), out: planLines(plan.Out, true, g, numbers), depends: plan.Depends, media: plan.Media, numbered: len(numbers) > 0}
	for _, h := range provider.PatternHits(g) {
		note := fmt.Sprintf("匹配 %d 个模型", h.Models)
		if h.Meant != "" {
			note += "，建议改为 " + h.Meant
		}
		v.hits = append(v.hits, planLine{h.Pattern, note})
	}
	// Lane snapshots are cached by live group ID. A draft must never
	// replace the live snapshot or present old stats as its own.
	if saved {
		v.lanes = gateway.DynamicLanesOf(g)
		now := time.Now()
		v.decision, _ = gateway.GroupDeciding(g.ID, now)
		v.moves, _ = gateway.GroupMoves(g.ID, now)
		if cs := g.Classifiers(); len(cs) > 0 {
			if _, at, ok := gateway.GroupClassifierFailure(g.ID, gateway.ClassifiersKey(cs)); ok {
				v.failed = at
			}
		}
	}
	return v
}

func (d *Manager) previewGroup(proposed provider.Group, originalID string, saved bool) {
	d.Host.Prepare("路由预览", func(ctx context.Context) (*core.Sheet, error) {
		defer provider.Hold()()
		if saved {
			stored, err := provider.StoredGroups()
			if err != nil {
				return nil, err
			}
			if !reflect.DeepEqual(groupByID(stored, originalID), proposed) {
				return nil, core.ErrChanged
			}
			if proposed.Template != "" {
				proposed = groupEditSeed(proposed, groupByID(provider.Groups(), originalID))
			}
		}
		clean, err := provider.CheckGroup(proposed)
		if err != nil {
			return nil, err
		}
		g := provider.AsRead(clean)
		v := readRoutePreview(g, saved)
		status := "未保存草稿"
		if saved {
			status = "已保存"
		}
		return &core.Sheet{Title: "路由预览", Back: true, Body: func(c *ui.Context) {
			widgets.DetailHeader(c, "路由组", widgets.Fallback(g.Name, g.ID), g.Ref()+"（"+widgets.RouteLabel(g.Routing)+"）", status)
			widgets.SheetLink(c, "用近期请求试算", "不调用模型", func() { d.replayGroup(g, originalID) })
			v.body(c, g)
		}}, ctx.Err()
	})
}

func (v routePreview) body(c *ui.Context, g provider.Group) {
	if g.Classifier != "" {
		widgets.KeyValue(c, "首选分类模型", g.Classifier)
		if !v.failed.IsZero() {
			providerHint(c, "最近一次分类失败于 "+v.failed.Local().Format("01-02 15:04")+"，请检查模型与后备顺序。")
		}
	}
	if s := v.lanes; s != nil {
		widgets.FormSection(c, "模型分层", i18n.F("目标为「%s」，最低档位为「%s」。根据 %s 的本地估算，列出各档排名第一的模型。", widgets.NameOf(widgets.DynamicGoals, s.Goal), widgets.NameOf(widgets.DynamicTiers, s.Floor), s.At.Local().Format("15:04:05")))
		for i, m := range []*gateway.DynamicLaneLeader{s.Fast, s.Workhorse, s.Frontier} {
			tier := widgets.DynamicTiers[i+1].Name
			if m == nil {
				widgets.KeyValue(c, tier, "暂无模型")
				continue
			}
			text := m.Model
			if m.Resting {
				text += "（冷却中）"
			}
			widgets.KeyValue(c, i18n.F("%s（%d 个）", i18n.T(tier), m.Count), text)
		}
	}
	if v.decision.Turns > 0 || v.moves.Turns > 0 {
		widgets.FormSection(c, "最近 7 天", "")
		if a := v.decision; a.Turns > 0 {
			widgets.KeyValue(c, fmt.Sprintf("分类等待（%d 轮）", a.Turns), fmt.Sprintf("中位数 %d ms，P95 为 %d ms", a.Median, a.P95))
		}
		if a := v.moves; a.Turns > 0 {
			widgets.KeyValue(c, "轮内切换", fmt.Sprintf("升档 %d 轮，降档 %d 轮", a.Up, a.Down))
		}
	}
	if len(v.hits) > 0 {
		widgets.FormSection(c, "匹配范围", "各模式分别统计，可能包含同一个模型。")
		showPlanRows(c, "匹配模式", v.hits)
	}
	hint := "按当前状态预估尝试顺序，不发送请求、不推进轮询。"
	switch v.depends {
	case "dynamic":
		hint = "这里只列出候选。实际选择取决于当轮任务、会话和模型状态。"
	case "manual":
		hint = "请求使用手动指定的成员。"
	case "fit":
		hint = "实际顺序还取决于请求需要的上下文长度。"
	case "plugin":
		hint = "预览不调用插件。以下按成员列表排列，实际顺序由插件决定。"
	}
	if v.media {
		hint += " 当前按非对话请求估算。"
	}
	if v.numbered {
		hint += " 账号和密钥编号仅用于本次预览。"
	}
	widgets.FormSection(c, fmt.Sprintf("候选（%d 个）", len(v.plan)), hint)
	if len(v.plan) == 0 {
		providerHint(c, "没有常规候选，请检查成员、排除项和可用账号。")
	}
	showPlanRows(c, "候选", v.plan)
	if len(v.out) > 0 {
		widgets.FormSection(c, fmt.Sprintf("未纳入常规候选（%d 个）", len(v.out)), "")
		showPlanRows(c, "排除原因", v.out)
	}
}

func (d *Manager) replayGroup(g provider.Group, id string) {
	d.Host.Prepare("用近期请求试算", func(ctx context.Context) (*core.Sheet, error) {
		routes, scope := gateway.RecentRequests(id)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		defer provider.Hold()()
		result := gateway.Replay(g, provider.MembersOf(g), routes)
		result.Scope = scope
		return replaySheet(g.Ref(), result), ctx.Err()
	})
}

func replaySheet(ref string, r gateway.ReplayResult) *core.Sheet {
	scope := "所有近期请求"
	if r.Scope == "group" {
		scope = "本组近期请求"
	}
	var lines []planLine
	for _, row := range r.Rows {
		target := "按策略分配"
		switch {
		case row.Paused:
			target = "全部暂停"
		case row.Unsure == "intent":
			target = "需实时判断意图"
		case row.Unsure == "folder":
			target = "缺少完整目录"
		case row.Unsure != "":
			target = "缺少消息内容"
		case row.Use != "":
			target = row.Use
		case r.FallbackTo != "":
			target = r.FallbackTo
		}
		note := i18n.F("%s  共 %d token", row.Time.Local().Format("01-02 15:04"), row.Tokens)
		if row.Rule > 0 && row.Unsure == "" && row.Use != "" {
			note += fmt.Sprintf("，命中规则 %d", row.Rule)
		}
		if row.Held {
			note += "，沿用本轮选择"
		}
		if row.Grown {
			note += "，上下文超限"
		}
		lines = append(lines, planLine{target, note})
	}
	return &core.Sheet{Title: "用近期请求试算", Back: true, Body: func(c *ui.Context) {
		widgets.DetailHeader(c, "路由组", ref, scope, fmt.Sprintf("%d 条", r.Requests))
		if r.Requests == 0 {
			widgets.Empty(c, "本地路由历史中暂无可试算的请求。")
			return
		}
		providerHint(c, "仅使用本地历史中的长度、规则等记录，最多 300 条。不会重发请求或调用分类模型。")
		widgets.KeyValue(c, "按策略分配", fmt.Sprint(r.Fallback))
		if r.Decided+r.Unsure > 0 {
			widgets.KeyValue(c, "待实时判断", fmt.Sprint(r.Decided+r.Unsure))
		}
		if r.Paused > 0 {
			widgets.KeyValue(c, "全部暂停", fmt.Sprint(r.Paused))
		}
		widgets.FormSection(c, "逐条结果", "从新到旧列出规则首选。实际请求还受额度、冷却和缓存影响。")
		showPlanRows(c, "试算结果", lines)
	}}
}
