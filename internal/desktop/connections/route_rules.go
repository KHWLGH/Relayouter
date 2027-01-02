package connections

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func ruleSummary(r provider.Rule) string {
	conditions := r.Conditions()
	for i, s := range conditions {
		switch s {
		case "images":
			conditions[i] = "带图片"
		case "compacting":
			conditions[i] = "压缩上下文"
		case "reasoning":
			conditions[i] = "开启推理"
		default:
			for _, v := range []widgets.NamedValue{{Value: "tokens ≥ ", Name: "Token ≥ "}, {Value: "effort ≥ ", Name: "推理 ≥ "}, {Value: "time ", Name: "时段 "}, {Value: "folder ", Name: "目录 "}, {Value: "not folder ", Name: "排除目录 "}, {Value: "intent ", Name: "意图 "}} {
				if rest, ok := strings.CutPrefix(s, v.Value); ok {
					conditions[i] = v.Name + rest
					break
				}
			}
		}
	}
	return strings.Join(conditions, "，")
}

func (d *Manager) groupRules(c *ui.Context, g provider.Group, members []string) {
	busy := d.Providers.Busy || d.Saving
	widgets.Row(c, 49).Children(func() {
		widgets.Heading(c, "条件路由")
		ui.Spacer(c)
		widgets.Button(c, "＋ 添加规则", false, func() { d.EditRule(g, members, len(g.Rules)) }).Disabled(busy || len(members) == 0)
	})
	widgets.Rule(c)
	ruleRows(c, g.Rules, busy, func(i int) { d.EditRule(g, members, i) }, func(rules []provider.Rule, removed string) {
		next := g
		next.Rules = rules
		if removed == "" {
			d.updateGroup(g, next, "已调整规则顺序")
			return
		}
		d.Host.Confirm("删除规则", removed, "删除", func() error {
			_, err := saveGroup(g, next, true)
			return err
		})
	})
}

// Reuse the same ordered rule list for the saved group and its edit buffer.
// Only the caller knows whether the change needs to be persisted.
func ruleRows(c *ui.Context, rules []provider.Rule, busy bool, edit func(int), change func([]provider.Rule, string)) {
	for i, r := range rules {
		summary := ruleSummary(r)
		target := strings.Join(r.Uses(), " → ")
		if r.Pause {
			target = "暂停 " + target
		}
		if r.UseEffort != "" {
			target += "   /   " + r.UseEffort
		}
		widgets.Row(c.Key(i), 54).Gap(6).Children(func() {
			widgets.Tip(c, widgets.Flex(widgets.TextAction(c, fmt.Sprintf("编辑规则 %d", i+1), func() { edit(i) })).Height(50).Disabled(busy), summary+"   →   "+target).Children(func() {
				widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
					widgets.Label(c, summary, 14, widgets.Ink).FontWeight(600)
					widgets.Label(c, target, 13, widgets.Body)
				})
				widgets.Icon(c, "next", 15, widgets.Body)
			})
			if len(rules) > 1 {
				for _, step := range []int{-1, 1} {
					j := i + step
					title, arrow := "上移规则", "↑"
					if step > 0 {
						title, arrow = "下移规则", "↓"
					}
					widgets.Tip(c, widgets.Action(c, fmt.Sprintf("%s %d", title, i+1), func() {
						next := slices.Clone(rules)
						next[i], next[j] = next[j], next[i]
						change(next, "")
					}), title).Size(27, 30).Disabled(busy || j < 0 || j >= len(rules)).Children(func() { widgets.Label(c, arrow, 15, widgets.Body) })
				}
			}
			widgets.Tip(c, widgets.Action(c, fmt.Sprintf("删除规则 %d", i+1), func() {
				change(slices.Delete(slices.Clone(rules), i, i+1), summary+"  →  "+target)
			}), "删除规则").Size(25, 30).Disabled(busy).Children(func() { ui.Icon(c, widgets.CloseIcon).Size(14, 14).TextColor(widgets.Body) })
		})
		widgets.Rule(c)
	}
}

// Edit a copy. Conditions supplied by newer versions of Magpie, including
// Where and After, stay on the original rule when the common fields change.
type ruleDraft struct {
	rule                                   provider.Rule
	tokens, agents, folders, exceptFolders string
	timed                                  bool
	window                                 provider.TimeWindow
	after                                  string
	cacheReads                             bool
}

func draftRule(r provider.Rule) ruleDraft {
	f := ruleDraft{
		rule: r, agents: strings.Join(r.Agents, ", "),
		folders: strings.Join(r.Folders, "\n"), exceptFolders: strings.Join(r.ExceptFolders, "\n"),
		timed: r.Time != nil, window: provider.TimeWindow{From: "09:00", To: "18:00"},
	}
	if r.Tokens > 0 {
		f.tokens = strconv.Itoa(r.Tokens)
	}
	if r.Time != nil {
		f.window = *r.Time
	}
	if r.After != nil {
		f.after = strconv.FormatInt(r.After.Tokens, 10)
		f.cacheReads = r.After.CacheReads
	}
	return f
}

func (f *ruleDraft) value() (provider.Rule, error) {
	r := f.rule
	r.Agents = widgets.SplitList(f.agents)
	r.Folders = ruleFolders(f.folders)
	r.ExceptFolders = ruleFolders(f.exceptFolders)
	r.Time = nil
	if f.timed {
		if strings.ContainsAny(f.window.From+f.window.To, "@-") {
			return r, errors.New("请分别填写开始和结束时间，例如 09:00")
		}
		window, err := provider.ParseTimeWindow(f.window.From + "-" + f.window.To)
		if err != nil {
			return r, errors.New("请用 24 小时制填写开始和结束时间，例如 09:00")
		}
		window.Days, window.Zone = f.window.Days, strings.TrimSpace(f.window.Zone)
		r.Time = window
	}
	for i, cond := range r.Where {
		if r.Pause && cond.Field != "agent" {
			return r, errors.New("暂停规则的附加条件仅支持 Agent，请移除其他条件")
		}
		if cond.Field != "subagent" && cond.Field != "refused" && strings.TrimSpace(cond.Value) == "" {
			return r, fmt.Errorf("请填写第 %d 条附加条件的值", i+1)
		}
	}
	r.After = nil
	r.Tokens = 0
	if r.Pause {
		if strings.TrimSpace(f.after) != "" {
			n, err := provider.ParseTokenCount(f.after)
			if err != nil {
				return r, errors.New("暂停用量需大于 0，例如 100m")
			}
			r.After = &provider.PauseAfter{Tokens: n, CacheReads: f.cacheReads}
		}
		r.More = nil
		r.Images, r.Compact = false, false
		r.Effort, r.UseEffort, r.Intent = "", "", ""
	} else {
		if v := strings.TrimSpace(f.tokens); v != "" {
			n, err := provider.ParseTokens(v)
			if err != nil {
				return provider.Rule{}, errors.New("请填写非负的 Token 数，例如 200k")
			}
			r.Tokens = n
		}
		r.SetUses(r.Uses())
	}
	if r.Use == "" {
		return provider.Rule{}, errors.New("请选择路由成员")
	}
	if len(r.Conditions()) == 0 {
		return provider.Rule{}, errors.New("请至少设置一个匹配条件")
	}
	return r, nil
}

// Commas are valid in Windows folder names.
func ruleFolders(raw string) []string {
	var paths []string
	for _, path := range strings.Split(raw, "\n") {
		if value := strings.TrimSpace(path); value != "" {
			paths = append(paths, value)
		}
	}
	return paths
}

var effortLevels = []widgets.NamedValue{{Value: "", Name: "不限"}, {Value: "on", Name: "开启推理"}, {Value: "low", Name: "低"}, {Value: "medium", Name: "中"}, {Value: "high", Name: "高"}, {Value: "xhigh", Name: "极高"}, {Value: "max", Name: "最高"}}

func (d *Manager) EditRule(g provider.Group, members []string, index int) {
	d.Host.PromptSheet(ruleSheet(g, members, index, nil))
}

func ruleSheet(g provider.Group, members []string, index int, stage func([]provider.Rule)) *core.Sheet {
	title := "添加条件路由"
	r := provider.Rule{}
	if index < len(g.Rules) {
		title = "编辑条件路由"
		r = g.Rules[index]
	} else if len(members) > 0 {
		r.Use = members[0]
	}
	f := draftRule(r)
	initial := f
	rule := &f.rule
	choices := widgets.Values(members)
	validate := func() string {
		value, err := f.value()
		if err == nil && stage == nil && value.Intent != "" && g.Classifier == "" {
			return "请在「编辑路由组 → 条件路由」中添加意图规则并选择分类模型"
		}
		return core.ErrorText(err)
	}
	var updated []provider.Rule
	s := &core.Sheet{Title: title, Submit: "保存规则", Saved: "已保存条件路由", Dirty: func() bool { return !reflect.DeepEqual(f, initial) }, Validate: validate, Body: func(c *ui.Context) {
		widgets.Row(c, 36).Gap(10).Children(func() {
			for _, pause := range []bool{false, true} {
				verb := "优先使用"
				if pause {
					verb = "暂停使用"
				}
				widgets.TabButton(c, verb, rule.Pause == pause, func() { rule.Pause = pause })
			}
			ui.Spacer(c)
			widgets.Label(c, "满足所有条件时生效", 13, widgets.Body)
		})
		widgets.PickModel(c, "使用成员", "model", rule.Use, rule.Use, choices, func(id string) {
			// Deduplicate only on the submitted copy. Changing the primary
			// and then changing it back must restore its exact backup order.
			rule.Use = id
		}).FillWidth().MarginTop(10)
		if rule.Use != "" && !slices.Contains(members, rule.Use) {
			providerHint(c, "当前成员不在列表中，请重新选择或检查自动匹配模式。")
		}
		if !rule.Pause {
			if f.after != "" {
				providerHint(c, "改为优先使用后，保存时会移除暂停用量门槛。")
			}
			ui.Row(c).FillWidth().Gap(12).Children(func() {
				widgets.Flex(ui.Column(c)).Children(func() { widgets.Input(c, "Token 至少", "不限，例如 200k", &f.tokens) })
				widgets.Flex(ui.Column(c)).Children(func() { widgets.NamedChoice(c, "请求推理强度至少", &rule.Effort, effortLevels) })
			})
			widgets.Row(c, 48).Gap(24).Children(func() {
				ui.Checkbox(c.Key("图片"), &rule.Images, i18n.T("带图片"))
				ui.Checkbox(c.Key("压缩"), &rule.Compact, i18n.T("压缩上下文"))
			})
		} else {
			widgets.Input(c, "用量达到后暂停", "可选，例如 100m", &f.after)
			if f.after != "" {
				widgets.Checked(c, "将缓存读取计入用量", &f.cacheReads)
				providerHint(c, "统计该供应商模型在时段内的所有请求。未限定时段时，从当天零点起算。")
			}
			if rule.Images || rule.Compact || f.tokens != "" || rule.Intent != "" || rule.Effort != "" || rule.UseEffort != "" || len(rule.More) > 0 {
				providerHint(c, "改为暂停后，保存时会移除请求内容、推理强度条件和后备成员。")
			}
		}
		widgets.Input(c, "仅限 Agent", "例如 codex, claude，留空匹配全部", &f.agents)
		widgets.SheetSwitch(c, "限定时段", f.timed, false, func(v bool) { f.timed = v })
		if f.timed {
			ui.Row(c).FillWidth().Gap(10).Children(func() {
				widgets.Flex(ui.Column(c)).Children(func() { widgets.Input(c, "开始时间", "09:00", &f.window.From) })
				widgets.Flex(ui.Column(c)).Children(func() { widgets.Input(c, "结束时间", "18:00", &f.window.To) })
			})
			f.weekdays(c)
			widgets.Input(c, "时区", "系统时区，例如 Asia/Shanghai", &f.window.Zone)
		}
		f.conditions(c)
		widgets.Area(c, "项目目录   /   每行一个，留空匹配全部", &f.folders, 68)
		widgets.Area(c, "排除目录   /   每行一个", &f.exceptFolders, 68)
		if !rule.Pause {
			widgets.Input(c, "匹配意图", "由路由组的分类器判断", &rule.Intent)
			levels := append([]widgets.NamedValue{{Value: "", Name: "跟随请求"}}, effortLevels[2:]...)
			widgets.NamedChoice(c, "发送时的推理强度", &rule.UseEffort, levels)
			orderedFallbacks(c, "后备成员", rule.Use, &rule.More, choices)
		}
	}, Apply: func(context.Context) (string, error) {
		value, err := f.value()
		if err != nil {
			return "", err
		}
		if value.Time != nil && !provider.ValidZone(value.Time.Zone) {
			return "", errors.New("无法识别时区，请填写 Asia/Shanghai 等时区名，或留空使用系统时区")
		}
		for i, cond := range value.Where {
			if _, err := provider.ParseCond(cond.Words()); err != nil {
				return "", fmt.Errorf("请检查第 %d 条附加条件的值和比较方式", i+1)
			}
		}
		next := g
		next.Rules = slices.Clone(g.Rules)
		if index < len(next.Rules) {
			next.Rules[index] = value
		} else {
			next.Rules = append(next.Rules, value)
		}
		if stage != nil {
			updated = next.Rules
			return "", nil
		}
		return saveGroup(g, next, true)
	}}
	if stage != nil {
		s.Submit, s.Back, s.Resume, s.Transient = "应用到草稿", true, true, true
		s.Success = func(string) { stage(updated) }
	}
	return s
}
