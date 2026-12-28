package connections

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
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
	return strings.Join(conditions, " · ")
}

func (d *Manager) groupRules(c *ui.Context, g provider.Group, members []string) {
	busy := d.Providers.Busy || d.Saving
	widgets.Row(c, 49).Children(func() {
		widgets.Heading(c, "条件路由")
		ui.Spacer(c)
		widgets.Button(c, "＋ 添加规则", false, func() { d.EditRule(g, members, len(g.Rules)) }).Disabled(busy || len(members) == 0)
	})
	widgets.Rule(c)
	for i, r := range g.Rules {
		summary := ruleSummary(r)
		target := strings.Join(r.Uses(), " → ")
		if r.Pause {
			target = "暂停 " + target
		}
		if r.UseEffort != "" {
			target += "   /   " + r.UseEffort
		}
		widgets.Row(c.Key(i), 54).Gap(6).Children(func() {
			widgets.Flex(widgets.Action(c, fmt.Sprintf("编辑规则 %d", i+1), func() { d.EditRule(g, members, i) })).Height(50).Disabled(busy).Tooltip(summary + "   →   " + target).Children(func() {
				widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
					widgets.Label(c, summary, 14, widgets.Ink).FontWeight(600)
					widgets.Label(c, target, 13, widgets.Body)
				})
				widgets.Icon(c, "next", 15, widgets.Body)
			})
			if len(g.Rules) > 1 {
				for _, step := range []int{-1, 1} {
					j := i + step
					title, arrow := "上移规则", "↑"
					if step > 0 {
						title, arrow = "下移规则", "↓"
					}
					widgets.Action(c, fmt.Sprintf("%s %d", title, i+1), func() {
						next := g
						next.Rules = slices.Clone(g.Rules)
						next.Rules[i], next.Rules[j] = next.Rules[j], next.Rules[i]
						d.updateGroup(g, next, "已调整规则顺序")
					}).Tooltip(title).Size(27, 30).Disabled(busy || j < 0 || j >= len(g.Rules)).Children(func() { widgets.Label(c, arrow, 15, widgets.Body) })
				}
			}
			widgets.Action(c, fmt.Sprintf("删除规则 %d", i+1), func() {
				d.Host.Confirm("删除规则", summary+"  →  "+target, "删除", func() error {
					next := g
					next.Rules = slices.Delete(slices.Clone(g.Rules), i, i+1)
					_, err := saveGroup(g, next, true)
					return err
				})
			}).Tooltip("删除规则").Size(25, 30).Disabled(busy).Children(func() { ui.Icon(c, widgets.CloseIcon).Size(14, 14).TextColor(widgets.Body) })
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
	days                                   string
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
		f.days = strings.Join(f.window.Days, ", ")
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
		window := f.window
		window.Days = widgets.SplitList(f.days)
		r.Time = &window
	}
	r.Tokens = 0
	if r.Pause {
		r.More = nil
		r.Images, r.Compact = false, false
		r.Effort, r.UseEffort, r.Intent = "", "", ""
	} else {
		if r.After != nil {
			return provider.Rule{}, errors.New("这条暂停规则有限量条件，请在路由组内编辑高级规则")
		}
		if v := strings.TrimSpace(f.tokens); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				return provider.Rule{}, errors.New("Token 门槛需为非负整数")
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
	title := "添加条件路由"
	r := provider.Rule{}
	if index < len(g.Rules) {
		title = "编辑条件路由"
		r = g.Rules[index]
	} else if len(members) > 0 {
		r.Use = members[0]
	}
	f := draftRule(r)
	rule := &f.rule
	d.Host.PromptSheet(&core.Sheet{Title: title, Submit: "保存规则", Body: func(c *ui.Context) {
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
		ui.Combobox(c.Key("使用成员"), &rule.Use, members).Label("使用成员").Height(36).FillWidth().MarginTop(10).Background(widgets.Soft).Border(1, widgets.Line).FontSize(14)
		if !rule.Pause {
			ui.Row(c).FillWidth().Gap(12).Children(func() {
				widgets.Flex(ui.Column(c)).Children(func() { widgets.Input(c, "Token 至少", "不限", &f.tokens) })
				widgets.Flex(ui.Column(c)).Children(func() { widgets.NamedChoice(c, "请求推理强度至少", &rule.Effort, effortLevels) })
			})
			widgets.Row(c, 48).Gap(24).Children(func() {
				ui.Checkbox(c.Key("图片"), &rule.Images, "带图片")
				ui.Checkbox(c.Key("压缩"), &rule.Compact, "压缩上下文")
			})
		}
		widgets.Input(c, "仅限 Agent", "例如 codex, claude · 留空匹配全部", &f.agents)
		widgets.Checked(c, "限定时段", &f.timed)
		if f.timed {
			ui.Row(c).FillWidth().Gap(10).Children(func() {
				widgets.Flex(ui.Column(c)).Children(func() { widgets.Input(c, "开始时间", "09:00", &f.window.From) })
				widgets.Flex(ui.Column(c)).Children(func() { widgets.Input(c, "结束时间", "18:00", &f.window.To) })
			})
			widgets.Input(c, "星期", "例如 mon, tue, wed · 留空匹配每天", &f.days)
			widgets.Input(c, "时区", "系统时区", &f.window.Zone)
		}
		widgets.Area(c, "项目目录   /   每行一个，留空匹配全部", &f.folders, 68)
		widgets.Area(c, "排除目录   /   每行一个", &f.exceptFolders, 68)
		if !rule.Pause {
			widgets.Input(c, "匹配意图", "由路由组的分类器判断", &rule.Intent)
			levels := append([]widgets.NamedValue{{Value: "", Name: "跟随请求"}}, effortLevels[2:]...)
			widgets.NamedChoice(c, "发送时的推理强度", &rule.UseEffort, levels)
			widgets.SectionLabel(c, "后备成员")
			for _, m := range members {
				if m == rule.Use {
					continue
				}
				on := slices.Contains(rule.More, m)
				ui.Checkbox(c.Key(m), &on, m).MarginTop(9).OnChange(func() {
					if on {
						rule.More = append(slices.Clone(rule.More), m)
					} else {
						rule.More = slices.DeleteFunc(slices.Clone(rule.More), func(v string) bool { return v == m })
					}
				})
			}
		}
		if len(rule.Where) > 0 || rule.After != nil {
			widgets.SectionLabel(c, "附加条件")
			for _, condition := range rule.Where {
				widgets.Paragraph(c, condition.Text())
			}
			if rule.After != nil {
				widgets.Paragraph(c, rule.After.Text())
			}
		}
	}, Apply: func(context.Context) (string, error) {
		value, err := f.value()
		if err != nil {
			return "", err
		}
		next := g
		next.Rules = slices.Clone(g.Rules)
		if index < len(next.Rules) {
			next.Rules[index] = value
		} else {
			next.Rules = append(next.Rules, value)
		}
		return saveGroup(g, next, true)
	}})
}
