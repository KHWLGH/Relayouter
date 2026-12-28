package main

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
)

type namedValue struct{ value, name string }

var routes = []namedValue{
	{"", "智能"}, {provider.Ordered, "按顺序"}, {provider.Rotate, "轮询"},
	{provider.LeastUsed, "用量最少"}, {provider.Pace, "按剩余额度分配"},
	{provider.Weighted, "加权分配"}, {provider.FreeFirst, "优先免费"},
	{provider.Fastest, "优先速度"}, {provider.Drain, "用尽后切换"}, {provider.PaceDrain, "按额度用尽后切换"},
	{provider.Cheapest, "优先低价"}, {provider.SmallFirst, "优先小窗口"}, {provider.FreeExpiring, "优先即将到期的免费额度"},
	{provider.FreeCheapest, "优先免费和低价"}, {provider.Manual, "手动指定"},
}
var affinities = []namedValue{
	{"", "默认"}, {provider.AffinitySession, "同一会话"}, {provider.AffinityTurn, "同一轮次"},
	{provider.AffinityStrict, "严格保持"}, {provider.AffinityOff, "关闭"},
}

func nameOf(values []namedValue, id string) string {
	for _, v := range values {
		if v.value == id {
			return v.name
		}
	}
	return id
}
func routeLabel(id string) string { return nameOf(routes, id) }
func namedChoice(c *ui.Context, title string, value *string, values []namedValue) {
	current := nameOf(values, *value)
	var labels []string
	for _, v := range values {
		labels = append(labels, v.name)
	}
	if !slices.Contains(labels, current) {
		labels = append(labels, current)
	}
	label(c, title, 14, body).MarginTop(16).MarginBottom(8)
	ui.Select(c.Key(title), &current, labels).FillWidth().Height(44).Border(1, line).Background(soft).Radius(4).OnChange(func() {
		for _, v := range values {
			if v.name == current {
				*value = v.value
				return
			}
		}
		*value = current
	})
}

func (d *desktop) groupView(c *ui.Context, cat *providerCatalog) {
	if len(cat.groupItems) == 0 {
		empty(c, "创建路由组后，Agent 可以通过同一个模型 ID 使用多个上游。")
		button(c, "创建第一个路由组", true, func() { d.editGroup("") })
		return
	}
	d.split(c, &d.groupMenu, "路由组", cat.groupItems, nil, func(id string) {
		g := cat.groups[id]
		original, stored := cat.stored[id]
		busy := d.saving || d.providers.busy
		ref := g.Ref()
		assign := func() {
			if !g.Disabled {
				d.assignModel(c, ref)
			}
			if stored {
				pin := "置顶"
				if g.Pinned {
					pin = "取消置顶"
				}
				button(c, pin, false, func() {
					d.change("已"+pin+g.Name, func() error { return provider.PinGroup(id, !g.Pinned) })
				}).Disabled(busy)
			}
		}
		narrow := d.contentWidth < 735
		titleRow(c, fallback(g.Name, id), ref, func() {
			if !narrow {
				assign()
			}
			button(c, "编辑路由组", true, func() { d.editGroup(id) }).Disabled(busy)
			if stored {
				enabled := !g.Disabled
				ui.Switch(c.Key(id), &enabled).Label("启用路由组").Tooltip(switchText(enabled) + "路由组").Disabled(busy).OnChange(func() {
					d.change("已"+switchText(!g.Disabled)+g.Name, func() error { return provider.SwitchGroup(id, g.Disabled) })
				})
			}
		})
		rule(c)
		scrollPage(c, "group", func() {
			if narrow && (!g.Disabled || stored) {
				row(c, 50).Gap(10).Children(assign)
			}
			if stored {
				row(c, 60).Gap(10).Children(func() {
					label(c, "分配策略", 14, body)
					flex(selectValue(c, "分配策略", g.Routing, routes, func(value string) {
						next := original
						next.Routing = value
						if value == provider.Manual && next.Pick == "" {
							for _, member := range next.Members {
								if !next.IsOff(member) {
									next.Pick = member
									break
								}
							}
						}
						d.updateGroup(original, next, "已更新分配策略")
					})).Disabled(busy)
					label(c, "会话亲和性", 14, body)
					flex(selectValue(c, "会话亲和性", g.Affinity, affinities, func(value string) {
						next := original
						next.Affinity = value
						d.updateGroup(original, next, "已更新会话亲和性")
					})).Disabled(busy)
				})
				rule(c)
			} else {
				keyValue(c, "分配策略", routeLabel(g.Routing))
				keyValue(c, "会话亲和性", nameOf(affinities, g.Affinity))
			}
			if g.Note != "" {
				paragraph(c, g.Note)
			}
			if g.Auto {
				keyValue(c, "来源", "Magpie 自动发现")
			}
			row(c, 48).Gap(14).Children(func() {
				heading(c, "成员与优先级")
				ui.Spacer(c)
				if stored {
					memberPicker(c, cat, g.ID, g.Members, func(ref string) {
						next := original
						next.Members = append(slices.Clone(original.Members), ref)
						d.updateGroup(original, next, "已添加成员")
					}).Width(min(250, d.contentWidth-345)).MinWidth(0).Disabled(busy)
				}
			})
			rule(c)
			for i, m := range g.Members {
				row(c.Key(m), 42).Gap(6).Children(func() {
					label(c, fmt.Sprintf("%02d", i+1), 13, body).Font(tokens.Font.Mo)
					flex(label(c, m, 14, ink)).Tooltip(m)
					if stored && slices.Contains(original.Members, m) {
						d.memberControls(c, original, m)
						action(c, "移除成员 "+m, func() {
							d.confirm("移除成员", "从 "+fallback(g.Name, id)+" 移除 "+m+"。", "移除", func() error {
								next := original
								next.Members = slices.DeleteFunc(slices.Clone(original.Members), func(v string) bool { return v == m })
								_, err := saveGroup(original, next, true)
								return err
							})
						}).Size(25, 29).Tooltip("移除成员").Disabled(busy || len(original.Members) == 1 && len(original.Match) == 0).Children(func() { ui.Icon(c, closeIcon).Size(14, 14).TextColor(body) })
					} else {
						label(c, enabledText(!g.IsOff(m)), 14, body)
					}
				})
				rule(c)
			}
			if stored {
				d.groupRules(c, original, g.Members)
				linkRow(c, "删除路由组", id, func() {
					d.confirm("删除路由组", "移除 "+g.Name+"，Magpie 将调整引用此组的任务。", "删除", func() error {
						_, err := agent.DeleteGroup(id)
						return err
					})
				})
			}
		})
	})
}

func memberPicker(c *ui.Context, cat *providerCatalog, id string, members []string, add func(string)) ui.Element {
	skip := map[string]bool{provider.GroupPrefix + id: true}
	for _, ref := range members {
		skip[ref] = true
	}
	var choices []string
	for _, group := range cat.groupItems {
		ref := provider.GroupPrefix + group.id
		if !skip[ref] {
			choices = append(choices, ref)
		}
	}
	for _, e := range cat.items {
		p := cat.sources[e.id]
		for _, model := range p.models {
			ref := p.id + "/" + model.id
			if !skip[ref] {
				choices = append(choices, ref)
			}
		}
	}
	var picked string
	return ui.Combobox(c.Key("member"), &picked, choices).Label("添加路由成员").Placeholder("＋ 搜索模型或路由组").Height(33).FontSize(14).Background(soft).Border(1, line).Radius(4).OnChange(func() {
		if slices.Contains(choices, picked) {
			add(picked)
		}
	})
}

func (d *desktop) memberControls(c *ui.Context, g provider.Group, member string) {
	busy := d.saving || d.providers.busy
	if g.Routing == provider.Manual {
		if member == g.Picked() {
			label(c, "当前指定", 14, ink).FontWeight(650)
		} else {
			button(c, "指定", false, func() {
				d.change("已指定 "+member, func() error { return provider.PickGroup(g.ID, member) })
			}).Disabled(busy)
		}
		return
	}
	if g.Routing == provider.Weighted {
		weight := fmt.Sprintf("%g", g.MemberWeight(member))
		button(c, "权重 "+weight, false, func() {
			d.editText("调整权重", member, weight, false, func(value string) error {
				w, err := provider.ParseWeight(value)
				if err != nil {
					return err
				}
				next := g
				next.SetMemberWeight(member, w)
				_, err = saveGroup(g, next, true)
				return err
			})
		}).Disabled(busy)
	}
	i := slices.Index(g.Members, member)
	for _, step := range []int{-1, 1} {
		title, arrow := "上移", "↑"
		if step == 1 {
			title, arrow = "下移", "↓"
		}
		j := i + step
		action(c, title+" "+member, func() {
			next := g
			next.Members = slices.Clone(g.Members)
			next.Members[i], next.Members[j] = next.Members[j], next.Members[i]
			d.updateGroup(g, next, "已调整成员顺序")
		}).Size(28, 30).Tooltip(title).Disabled(busy || j < 0 || j >= len(g.Members)).Children(func() {
			colour := ink
			if j < 0 || j >= len(g.Members) {
				colour = dim
			}
			label(c, arrow, 16, colour)
		})
	}
	on := !g.IsOff(member)
	ui.Switch(c.Key(member), &on).Label("启用成员 " + member).Disabled(busy).OnChange(func() {
		next := g
		next.Off = slices.Clone(g.Off)
		if g.IsOff(member) {
			next.Off = slices.DeleteFunc(next.Off, func(s string) bool { return s == member })
		} else {
			next.Off = append(next.Off, member)
		}
		d.updateGroup(g, next, "已更新成员状态")
	})
}

func (d *desktop) updateGroup(original, next provider.Group, message string) {
	d.change(message, func() error {
		_, err := saveGroup(original, next, true)
		return err
	})
}

func saveGroup(original, proposed provider.Group, stored bool) (string, error) {
	clean, err := provider.CheckGroup(proposed)
	if err != nil {
		return "", err
	}
	fresh, err := provider.StoredGroups()
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(fresh, func(hit provider.Group) bool { return hit.ID == clean.ID && !hit.Hidden })
	if stored != (i >= 0) || stored && !reflect.DeepEqual(fresh[i], original) {
		return "", errChanged
	}
	_, err = agent.SaveGroupPinnedSince(clean)
	return clean.ID, err
}

func (d *desktop) editGroup(id string) {
	cat := d.providers.data
	if cat == nil {
		return
	}
	original, stored := cat.stored[id]
	g := original
	title := "新建路由组"
	if id != "" {
		title = "编辑路由组"
		if !stored {
			g = cat.groups[id]
			g.Auto = false
		}
	}
	members := strings.Join(g.Members, "\n")
	data, _ := json.MarshalIndent(g.Rules, "", "  ")
	rules := string(data)
	if len(g.Rules) == 0 {
		rules = ""
	}
	showRules := false
	d.promptSheet(&sheet{title: title, body: func(c *ui.Context) {
		ui.Row(c).FillWidth().Gap(12).Children(func() {
			flex(ui.Column(c)).Children(func() { input(c, "名称", "路由组名称", &g.Name) })
			flex(ui.Column(c)).Children(func() {
				if id == "" {
					input(c, "路由组 ID", "留空时根据名称生成", &g.ID)
				} else {
					label(c, "路由组 ID", 14, body).MarginTop(14).MarginBottom(8)
					label(c, id, 15, ink).Tooltip(id)
				}
			})
		})
		ui.Row(c).FillWidth().Gap(12).Children(func() {
			flex(ui.Column(c)).Children(func() { namedChoice(c, "路由策略", &g.Routing, routes) })
			flex(ui.Column(c)).Children(func() { namedChoice(c, "会话亲和性", &g.Affinity, affinities) })
		})
		label(c, "添加成员", 14, body).MarginTop(14).MarginBottom(7)
		memberPicker(c, cat, id, splitList(members), func(ref string) {
			members = strings.Join(append(splitList(members), ref), "\n")
		}).FillWidth()
		area(c, "有序成员   /   每行一个模型或路由组 ID", &members, 106)
		if g.Routing == provider.Manual {
			choice(c, "指定成员", &g.Pick, splitList(members))
		}
		input(c, "备注", "选填", &g.Note)
		checked(c, fmt.Sprintf("编辑条件规则   ·   %d 条", len(g.Rules)), &showRules)
		if showRules {
			area(c, "Magpie 路由规则   /   JSON 数组", &rules, 168)
		}
	}, apply: func(context.Context) (string, error) {
		proposed := g
		proposed.Members = splitList(members)
		if showRules {
			proposed.Rules = nil
			if strings.TrimSpace(rules) != "" {
				dec := json.NewDecoder(strings.NewReader(rules))
				dec.DisallowUnknownFields()
				if !json.Valid([]byte(rules)) || dec.Decode(&proposed.Rules) != nil {
					return "", fmt.Errorf("请检查路由规则的 JSON 数组与字段名称")
				}
			}
		}
		if proposed.Routing == provider.Manual && proposed.Pick == "" && len(proposed.Members) > 0 {
			proposed.Pick = proposed.Members[0]
		}
		if proposed.Routing != provider.Manual {
			proposed.Pick = ""
		}
		return saveGroup(original, proposed, stored)
	}, success: func(id string) { d.groupMenu = collection{selected: id}; d.tell("已保存路由组") }})
}
