package connections

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type groupOp uint8

const (
	removeGroups groupOp = iota
	discoveryChange
	singleSourceChange
	sourceChange
)

type groupChange struct {
	op  groupOp
	ids []string
	on  bool
}

type groupImpact struct {
	gone, blocked, sources []planLine
	clients, keys          int
	unknown, lastAuto      bool
}

// Estimate from the currently resolved members. Magpie recalculates the full
// catalog on save, including newly admitted sources that are not members yet.
func (change groupChange) disappears(g provider.Group, single bool) bool {
	if change.op == removeGroups {
		return slices.Contains(change.ids, g.ID)
	}
	if !g.Auto {
		return false
	}
	switch change.op {
	case discoveryChange:
		return !change.on
	case singleSourceChange:
		return !change.on && len(g.Members) < 2
	case sourceChange:
		left := 0
		for _, ref := range g.Members {
			pid, _, _ := strings.Cut(ref, "/")
			if !slices.Contains(change.ids, pid) {
				left++
			}
		}
		return left == 0 || !single && left < 2
	}
	return false
}

func readGroupImpact(ctx context.Context, v *groupRoster, change groupChange) (groupImpact, error) {
	var out groupImpact
	if err := ctx.Err(); err != nil {
		return out, err
	}
	defer filememo.Hold()()
	defer provider.Hold()()
	if change.op == sourceChange {
		for _, p := range v.sources {
			skip := slices.Contains(change.ids, p.Value)
			if skip != slices.Contains(v.skip, p.Value) {
				action := "重新纳入"
				if skip {
					action = "排除"
				}
				out.sources = append(out.sources, planLine{p.Name, action + " " + p.Value})
			}
		}
	}
	gone := map[string]bool{}
	names := map[string]string{}
	live := v.visible()
	var auto, removed int
	for _, g := range live {
		if g.Auto {
			auto++
		}
		if !change.disappears(g, v.single) {
			continue
		}
		if g.Auto {
			removed++
		}
		gone[g.ID] = true
		for _, id := range g.Former {
			names[id] = g.ID
		}
		if g.ListedAs != "" {
			names[g.ListedAs] = g.ID
		}
		note := "自定义"
		if g.Auto {
			note = "自动发现"
		}
		out.gone = append(out.gone, planLine{widgets.Fallback(g.Name, g.ID), note + "组 " + v.refs[g.ID]})
	}
	out.lastAuto = change.op == removeGroups && removed > 0 && removed == auto
	if change.op == removeGroups && (len(gone) != len(change.ids) || len(gone) == 0) {
		return out, core.ErrChanged
	}
	if len(gone) == 0 {
		return out, nil
	}
	for _, g := range live {
		names[g.ID] = g.ID
	}
	target := func(ref string) string {
		if ref == "" {
			return ""
		}
		model := provider.CanonicalRef(provider.ThroughSelf(ref))
		if !strings.HasPrefix(model, provider.GroupPrefix) {
			return ""
		}
		model, _ = provider.MemberEffort(strings.TrimSuffix(model, "[1m]"))
		id, ok := provider.GroupIDOf(model)
		if ok && gone[names[id]] {
			return names[id]
		}
		return ""
	}
	affected := func(ref string) bool { return target(ref) != "" }
	block := func(title, id string) {
		if id != "" {
			out.blocked = append(out.blocked, planLine{title, "使用 " + v.refs[id]})
		}
	}
	check := func(title, ref string) { block(title, target(ref)) }
	for _, g := range live {
		if gone[g.ID] || g.Auto {
			continue
		}
		label := widgets.Fallback(g.Name, g.ID)
		for _, ref := range g.Members {
			check(label+" 的成员", ref)
		}
		for _, ref := range g.Classifiers() {
			check(label+" 的分类器", ref)
		}
	}
	s, err := settings.LoadChecked()
	if err != nil {
		return out, errors.New("无法检查模型设置中的路由组引用")
	}
	// Match FallbackGroup's syntax, including public auto/ names. Check the
	// two stored lists independently, not the inherited Fallbacks(p) list.
	checkFallbacks := func(title string, refs []string) {
		seen := make(map[string]bool)
		for _, ref := range refs {
			name, ok := provider.GroupIDOf(ref)
			if id := names[name]; ok && gone[id] && !seen[id] {
				seen[id] = true
				block(title, id)
			}
		}
	}
	checkFallbacks("全局备用模型", s.Fallback)
	for _, p := range provider.All() {
		if !p.Forgot && !p.Hidden && len(p.Fallback) > 0 {
			checkFallbacks(widgets.Fallback(p.Shown(), p.ID)+" 的备用模型", p.Fallback)
		}
	}
	check("图像识别", s.Vision)
	check("翻译", s.Translate)
	check("图像生成", s.ImageGen)
	check("视频生成", s.VideoGen)
	check("语音转文字", s.SpeechToText)
	check("文字转语音", s.TextToSpeech)
	check("路由组草拟", s.GroupDraft)
	if !s.MaskingOff && (s.Redact || s.RedactPersonal || len(s.RedactWords) > 0) {
		check("脱敏转发", s.RedactRouteTo)
	}
	for _, job := range []struct{ client, title, ref string }{
		{"codex", "Codex 会话标题", s.CodexTitles}, {"codex", "Codex 会话描述", s.CodexDescriptions},
		{"codex", "Codex 输入预测", s.CodexPredictions}, {"codex", "Codex 提示建议", s.CodexSuggestions},
		{"codex", "Codex 小模型", s.CodexSmallModel}, {"codex", "Codex 自动审核", s.CodexAutoReview},
		{"codex", "Codex 图像", s.CodexImages}, {"codex", "Codex 子代理", s.CodexSubagentModel},
		{"codex", "Codex 上下文压缩", s.CodexCompactModel}, {"agy", "Antigravity CLI 子代理", s.AgySubagentModel},
		{"claude-desktop", "Claude Desktop 子代理", s.DesktopSubagentModel}, {"dsh", "DeepSeek Harness 上下文压缩", s.DshCompactModel},
	} {
		if job.ref != "" && (provider.AgentHere == nil || provider.AgentHere(job.client)) {
			check(job.title, job.ref)
		}
	}
	keys, err := access.List()
	if err != nil {
		return out, errors.New("无法检查网关密钥的模型范围与别名")
	}
	for _, k := range keys {
		used := slices.ContainsFunc(k.Models, affected)
		for _, ref := range k.Aliases {
			if affected(ref) {
				used = true
				break
			}
		}
		if used {
			out.keys++
		}
	}
	clients, err := agent.DetectedKnown()
	out.unknown = err != nil
	for _, a := range clients {
		if slices.ContainsFunc(a.Models(), affected) {
			out.clients++
		}
	}
	return out, ctx.Err()
}

func (d *Manager) reviewGroupChange(v *groupRoster, change groupChange) {
	d.Host.Prepare("预览影响", func(ctx context.Context) (*core.Sheet, error) {
		if err := v.verify(ctx); err != nil {
			return nil, err
		}
		return d.groupChangeSheet(ctx, v, change)
	})
}

func (d *Manager) reviewOneGroup(g, original provider.Group) {
	d.Host.Prepare("移除路由组", func(ctx context.Context) (*core.Sheet, error) {
		v, err := readGroupRoster(ctx)
		if err != nil {
			return nil, err
		}
		if !reflect.DeepEqual(groupByID(v.live, g.ID), g) || !reflect.DeepEqual(groupByID(v.stored, g.ID), original) {
			return nil, core.ErrChanged
		}
		return d.groupChangeSheet(ctx, v, groupChange{op: removeGroups, ids: []string{g.ID}})
	})
}

func (change groupChange) apply(ctx context.Context, v *groupRoster, before groupImpact) ([]agent.Move, error) {
	groupWriteMu.Lock()
	defer groupWriteMu.Unlock()
	if err := v.verify(ctx); err != nil {
		return nil, err
	}
	now, err := readGroupImpact(ctx, v, change)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(now, before) {
		return nil, core.ErrChanged
	}
	if len(now.blocked) > 0 {
		return nil, errors.New("请先解除路由组引用")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if change.op == removeGroups {
		return agent.DeleteGroups(change.ids)
	}
	return agent.Reseat(func() error {
		switch change.op {
		case discoveryChange:
			return provider.SetAutoGroups(change.on)
		case singleSourceChange:
			return provider.SetAutoGroupsOfOne(change.on)
		case sourceChange:
			return provider.SetAutoGroupSkip(change.ids)
		}
		return core.ErrChanged
	})
}

func (d *Manager) groupChangeSheet(ctx context.Context, v *groupRoster, change groupChange) (*core.Sheet, error) {
	impact, err := readGroupImpact(ctx, v, change)
	if err != nil {
		return nil, err
	}
	title, submit, detail := "调整自动发现", "确认调整", "按新的供应商范围重新发现路由组。"
	saved := "已更新自动发现设置"
	switch change.op {
	case removeGroups:
		title = "移除路由组"
		submit = fmt.Sprintf("移除 %d 组", len(change.ids))
		saved = fmt.Sprintf("已移除 %d 个路由组", len(change.ids))
		detail = "移除后，供应商、账号和原始模型会保留。"
		var own, auto bool
		for _, g := range v.live {
			if slices.Contains(change.ids, g.ID) {
				own = own || !g.Auto
				auto = auto || g.Auto
			}
		}
		if own {
			detail += "所选自定义组的配置和规则会被删除。"
		}
		if auto {
			detail += "所选自动组将不再参与自动发现。"
		}
	case discoveryChange:
		detail = "关闭自动发现。自定义组和已手动修改的组会保留。"
		if change.on {
			detail = "开启自动发现。已移除的自动组仍会排除，可在「已移除的自动组」恢复。"
		}
	case singleSourceChange:
		detail = "仅为有多个来源的同款模型创建自动组。"
		if change.on {
			detail = "只有一个供应商的模型也会创建自动组，客户端模型列表可能变长。"
		}
	}
	var moves []agent.Move
	return &core.Sheet{Title: title, Back: true, CommitsParent: true, Submit: submit, Width: 538, Validate: func() string {
		if len(impact.blocked) > 0 {
			return "请先解除引用"
		}
		return ""
	}, Body: func(c *ui.Context) {
		providerHint(c, detail)
		if impact.lastAuto {
			widgets.FormSection(c, "将同时关闭自动发现", "已选中全部自动组。移除后，新增模型也不会自动分组，除非重新开启。")
		}
		if len(impact.blocked) > 0 {
			widgets.FormSection(c, fmt.Sprintf("仍有 %d 处引用", len(impact.blocked)), "请在下列位置更换模型或移除引用，再重新预览。")
			showPlanRows(c, "引用", impact.blocked)
		}
		if len(impact.gone) > 0 {
			providerHint(c, "Magpie 会尝试为失去当前模型的 Agent 切换模型。其他直接使用这些组的客户端需要手动调整。")
			if impact.clients > 0 {
				widgets.KeyValue(c, "检测到引用的 Agent", fmt.Sprintf("%d 个", impact.clients))
			}
			if impact.unknown {
				providerHint(c, "部分 Agent 的使用情况尚未确认。")
			}
			if impact.keys > 0 {
				providerHint(c, fmt.Sprintf("有 %d 把网关密钥的模型范围或别名引用这些组，请在移除后检查。", impact.keys))
			}
		}
		if len(impact.sources) > 0 {
			widgets.FormSection(c, "供应商变更", "实际分组取决于重新发现时供应商提供的模型。")
			showPlanRows(c, "供应商变更", impact.sources)
		}
		if len(impact.gone) > 0 {
			label := "预计不再出现"
			if change.op == removeGroups {
				label = "将移除"
			}
			widgets.FormSection(c, i18n.F("%s %d 组", label, len(impact.gone)), "")
			showPlanRows(c, "受影响的组", impact.gone)
		}
	}, Apply: func(ctx context.Context) (string, error) {
		result, err := change.apply(ctx, v, impact)
		var used *provider.InUse
		if errors.As(err, &used) && len(used.Of) > 0 {
			u := used.Of[0]
			where := "模型任务"
			if len(u.Places) > 0 {
				where = u.Places[0].Label
			}
			return "", fmt.Errorf("「%s」仍在使用 %s，请先更换任务模型", where, widgets.Fallback(u.Name, u.ID))
		}
		moves = result
		return "", err
	}, Success: func(string) {
		if len(moves) == 0 {
			d.SavedNotice(saved)
			return
		}
		d.Host.PromptSheet(groupMoveSheet(saved, moves))
	}}, nil
}

func groupMoveSheet(saved string, moves []agent.Move) *core.Sheet {
	var failed, done []planLine
	for _, m := range moves {
		title := widgets.MagpieCaption(m.Agent) + " 的" + m.Field
		if m.Error != "" {
			failed = append(failed, planLine{title, "未切换，请检查客户端配置并重新选择模型"})
		} else {
			done = append(done, planLine{title, "已切换到 " + widgets.Fallback(m.To, "客户端默认模型")})
		}
	}
	return &core.Sheet{Title: "路由组已更新", Body: func(c *ui.Context) {
		widgets.DetailHeader(c, "路由组", saved, fmt.Sprintf("已切换 %d 项，需处理 %d 项", len(done), len(failed)), "")
		if len(failed) > 0 {
			widgets.FormSection(c, "需要手动处理", "路由组变更已保存，以下 Agent 仍在使用原来的模型。")
			showPlanRows(c, "需处理的 Agent", failed)
		}
		if len(done) > 0 {
			widgets.FormSection(c, "已切换模型", "")
			showPlanRows(c, "已切换的 Agent", done)
		}
	}}
}
