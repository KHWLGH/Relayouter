package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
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
			for _, v := range []namedValue{{"tokens ≥ ", "Token ≥ "}, {"effort ≥ ", "推理 ≥ "}, {"time ", "时段 "}, {"folder ", "目录 "}, {"not folder ", "排除目录 "}, {"intent ", "意图 "}} {
				if rest, ok := strings.CutPrefix(s, v.value); ok {
					conditions[i] = v.name + rest
					break
				}
			}
		}
	}
	return strings.Join(conditions, " · ")
}

func (d *desktop) groupRules(c *ui.Context, g provider.Group, members []string) {
	busy := d.providers.busy || d.saving
	row(c, 49).Children(func() {
		heading(c, "条件路由")
		ui.Spacer(c)
		button(c, "＋ 添加规则", false, func() { d.editRule(g, members, len(g.Rules)) }).Disabled(busy || len(members) == 0)
	})
	rule(c)
	for i, r := range g.Rules {
		summary := ruleSummary(r)
		target := strings.Join(r.Uses(), " → ")
		if r.Pause {
			target = "暂停 " + target
		}
		if r.UseEffort != "" {
			target += "   /   " + r.UseEffort
		}
		row(c.Key(i), 54).Gap(6).Children(func() {
			flex(action(c, fmt.Sprintf("编辑规则 %d", i+1), func() { d.editRule(g, members, i) })).Height(50).Disabled(busy).Tooltip(summary + "   →   " + target).Children(func() {
				flex(ui.Column(c)).Gap(4).Children(func() {
					label(c, summary, 14, ink).FontWeight(600)
					label(c, target, 13, body)
				})
				icon(c, "next", 15, body)
			})
			if len(g.Rules) > 1 {
				for _, step := range []int{-1, 1} {
					j := i + step
					title, arrow := "上移规则", "↑"
					if step > 0 {
						title, arrow = "下移规则", "↓"
					}
					action(c, fmt.Sprintf("%s %d", title, i+1), func() {
						next := g
						next.Rules = slices.Clone(g.Rules)
						next.Rules[i], next.Rules[j] = next.Rules[j], next.Rules[i]
						d.updateGroup(g, next, "已调整规则顺序")
					}).Tooltip(title).Size(27, 30).Disabled(busy || j < 0 || j >= len(g.Rules)).Children(func() { label(c, arrow, 15, body) })
				}
			}
			action(c, fmt.Sprintf("删除规则 %d", i+1), func() {
				d.confirm("删除规则", summary+"  →  "+target, "删除", func() error {
					next := g
					next.Rules = slices.Delete(slices.Clone(g.Rules), i, i+1)
					_, err := saveGroup(g, next, true)
					return err
				})
			}).Tooltip("删除规则").Size(25, 30).Disabled(busy).Children(func() { ui.Icon(c, closeIcon).Size(14, 14).TextColor(body) })
		})
		rule(c)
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
	r.Agents = splitList(f.agents)
	r.Folders = ruleFolders(f.folders)
	r.ExceptFolders = ruleFolders(f.exceptFolders)
	r.Time = nil
	if f.timed {
		window := f.window
		window.Days = splitList(f.days)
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

var effortLevels = []namedValue{{"", "不限"}, {"on", "开启推理"}, {"low", "低"}, {"medium", "中"}, {"high", "高"}, {"xhigh", "极高"}, {"max", "最高"}}

func (d *desktop) editRule(g provider.Group, members []string, index int) {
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
	d.promptSheet(&sheet{title: title, submit: "保存规则", body: func(c *ui.Context) {
		row(c, 36).Gap(10).Children(func() {
			for _, pause := range []bool{false, true} {
				verb := "优先使用"
				if pause {
					verb = "暂停使用"
				}
				tabButton(c, verb, rule.Pause == pause, func() { rule.Pause = pause })
			}
			ui.Spacer(c)
			label(c, "满足所有条件时生效", 13, body)
		})
		ui.Combobox(c.Key("使用成员"), &rule.Use, members).Label("使用成员").Height(36).FillWidth().MarginTop(10).Background(soft).Border(1, line).FontSize(14)
		if !rule.Pause {
			ui.Row(c).FillWidth().Gap(12).Children(func() {
				flex(ui.Column(c)).Children(func() { input(c, "Token 至少", "不限", &f.tokens) })
				flex(ui.Column(c)).Children(func() { namedChoice(c, "请求推理强度至少", &rule.Effort, effortLevels) })
			})
			row(c, 48).Gap(24).Children(func() {
				ui.Checkbox(c.Key("图片"), &rule.Images, "带图片")
				ui.Checkbox(c.Key("压缩"), &rule.Compact, "压缩上下文")
			})
		}
		input(c, "仅限 Agent", "例如 codex, claude · 留空匹配全部", &f.agents)
		checked(c, "限定时段", &f.timed)
		if f.timed {
			ui.Row(c).FillWidth().Gap(10).Children(func() {
				flex(ui.Column(c)).Children(func() { input(c, "开始时间", "09:00", &f.window.From) })
				flex(ui.Column(c)).Children(func() { input(c, "结束时间", "18:00", &f.window.To) })
			})
			input(c, "星期", "例如 mon, tue, wed · 留空匹配每天", &f.days)
			input(c, "时区", "系统时区", &f.window.Zone)
		}
		area(c, "项目目录   /   每行一个，留空匹配全部", &f.folders, 68)
		area(c, "排除目录   /   每行一个", &f.exceptFolders, 68)
		if !rule.Pause {
			input(c, "匹配意图", "由路由组的分类器判断", &rule.Intent)
			levels := append([]namedValue{{"", "跟随请求"}}, effortLevels[2:]...)
			namedChoice(c, "发送时的推理强度", &rule.UseEffort, levels)
			sectionLabel(c, "后备成员")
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
			sectionLabel(c, "附加条件")
			for _, condition := range rule.Where {
				paragraph(c, condition.Text())
			}
			if rule.After != nil {
				paragraph(c, rule.After.Text())
			}
		}
	}, apply: func(context.Context) (string, error) {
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
