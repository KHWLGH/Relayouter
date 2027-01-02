package connections

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/masking"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

var affinities = []widgets.NamedValue{
	{Value: "", Name: "默认"}, {Value: provider.AffinitySession, Name: "同一会话"}, {Value: provider.AffinityTurn, Name: "同一轮次"},
	{Value: provider.AffinityStrict, Name: "严格保持"}, {Value: provider.AffinityOff, Name: "关闭"},
}

var groupRedactions = []widgets.NamedValue{
	{Value: provider.RedactFollow, Name: "跟随供应商"},
	{Value: provider.RedactOn, Name: "强制脱敏"},
	{Value: provider.RedactOff, Name: "跳过脱敏"},
}

func groupRedactionHint(mode string) string {
	switch mode {
	case provider.RedactOn:
		return "覆盖供应商的跳过设置。全局关闭且 Agent 和密钥跟随时仍发原文。"
	case provider.RedactOff:
		return "全组允许原文时优先直发。嵌套组的强制脱敏优先于跳过。"
	default:
		return "全部可用成员都允许原文时才跳过，否则按 Agent、密钥和全局设置处理。"
	}
}

func readGroupRedaction(ctx context.Context, g provider.Group) (*string, error) {
	defer provider.Hold()()
	s := settings.RefWhole()
	if s == nil || provider.FileError() != nil {
		return nil, core.ErrChanged
	}
	current, members, ok := provider.FindGroup(g.Ref())
	if !ok || current.ID != g.ID || current.Redact != g.Redact ||
		!slices.Equal(current.Members, g.Members) || !slices.Equal(current.Off, g.Off) {
		return nil, core.ErrChanged
	}
	// The gateway checks every resolved member, including nested groups
	// and multiple paths to the same model, before consulting the caller.
	status := "全局默认关闭"
	switch {
	case len(members) == 0:
		status = "暂无可用成员"
	case !slices.ContainsFunc(members, func(m provider.Member) bool { return !m.Unmasked() }):
		status = "全组允许原文"
	case masking.WantedIn(s):
		status = "全局默认开启"
	}
	return &status, ctx.Err()
}

func (d *Manager) groupRedaction(c *ui.Context, cat *ProviderCatalog, g provider.Group) {
	panel := ui.Column(c.Key(cat)).FillWidth().Shrink(0)
	data := ui.Local(panel, g.ID, func() core.Dataset[string] { return core.Dataset[string]{} })
	panel.OnUnmount(func() { core.DiscardData(data) })
	if !g.Disabled && !data.Busy && data.Data == nil && data.Issue == "" && d.Win != nil {
		core.LoadData(d.Runtime, data, false, func(ctx context.Context) (*string, error) {
			return readGroupRedaction(ctx, g)
		})
	}
	panel.Children(func() {
		mode := widgets.NameOf(groupRedactions, widgets.Fallback(g.Redact, provider.RedactFollow))
		if data.Issue != "" || d.Providers.Issue != "" {
			mode += "，状态未知，请刷新"
		} else if data.Data != nil {
			mode += "，" + *data.Data
		}
		widgets.KeyValue(c, "请求脱敏", mode)
		providerHint(c, groupRedactionHint(g.Redact))
	})
}

func (d *Manager) OpenRouteGroup(id string) {
	d.GroupMenu = core.Collection{Selected: id}
	d.Host.Visit("03-Providers", "路由组")
}

func (d *Manager) groupView(c *ui.Context, cat *ProviderCatalog) {
	if len(cat.GroupItems) == 0 {
		widgets.Empty(c, "创建路由组后，Agent 可以通过同一个模型 ID 使用多个上游。")
		widgets.Row(c, 46).Gap(8).Justify(ui.Center).Children(func() {
			widgets.Button(c, "创建第一个路由组", true, func() { d.EditGroup("") })
			widgets.Button(c, "从模板新建", false, d.OpenGroupTemplates)
			widgets.Button(c, "智能新建", false, func() { d.openGroupDraft(cat, "") })
		})
		return
	}
	d.Split(c, &d.GroupMenu, "路由组", cat.GroupItems, nil, func(id string) {
		g := cat.Groups[id]
		original, stored := cat.Stored[id]
		follows := original.Template != ""
		busy := d.Saving || d.Providers.Busy
		ref := g.Ref()
		pinAction := func() {
			if stored {
				pin := "置顶"
				if g.Pinned {
					pin = "取消置顶"
				}
				widgets.Button(c, pin, false, func() {
					d.Host.Change("已"+pin+g.Name, func() error { return provider.PinGroup(id, !g.Pinned) })
				}).Disabled(busy)
			}
		}
		narrow := d.ContentWidth < 735
		widgets.RawTitleRow(c, widgets.Fallback(g.Name, id), ref, func() {
			if !narrow {
				pinAction()
			}
			widgets.Button(c, "编辑路由组", true, func() { d.EditGroup(id) }).Disabled(busy)
			d.groupIdentityMenu(c, g, original, busy)
			if stored {
				enabled := !g.Disabled
				widgets.Tip(c, widgets.Switch(c.Key(id), &enabled).Label(i18n.T("启用路由组")), widgets.SwitchText(enabled)+"路由组").Disabled(busy).OnChange(func() {
					d.Host.Change("已"+widgets.SwitchText(!g.Disabled)+g.Name, func() error { return provider.SwitchGroup(id, g.Disabled) })
				})
			}
		})
		widgets.Rule(c)
		widgets.ScrollPage(c, "group", func() {
			if narrow && stored {
				widgets.Row(c, 42).Gap(10).Children(pinAction)
			}
			widgets.Row(c, 46).Gap(8).Children(func() {
				widgets.Button(c, "从模板新建", false, d.OpenGroupTemplates).Disabled(busy)
				ui.Spacer(c)
				widgets.Button(c, "智能新建", false, func() { d.openGroupDraft(cat, "") }).Disabled(busy)
				if stored {
					widgets.Button(c, "智能编辑", false, func() { d.openGroupDraft(cat, id) }).Disabled(busy)
				}
			})
			widgets.Rule(c)
			if follows {
				widgets.LinkRow(c, "正在跟随模板", routeTemplates[original.Template].title, func() { d.EditGroup(id) })
			}
			if stored && !follows {
				widgets.Row(c, 74).Gap(12).Children(func() {
					widgets.Flex(ui.Column(c)).Gap(5).Children(func() {
						widgets.Label(c, "分配策略", 13, widgets.Body)
						widgets.SelectValue(c, "分配策略", g.Routing, widgets.GroupRoutes, func(value string) {
							if value == g.Routing {
								return
							}
							if value == provider.Dynamic || g.Routing == provider.Dynamic {
								d.editGroupStrategy(id, &value)
								return
							}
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
						}).FillWidth().Disabled(busy)
					})
					widgets.Flex(ui.Column(c)).Gap(5).Children(func() {
						widgets.Label(c, "会话亲和性", 13, widgets.Body)
						widgets.SelectValue(c, "会话亲和性", g.Affinity, affinities, func(value string) {
							next := original
							next.Affinity = value
							d.updateGroup(original, next, "已更新会话亲和性")
						}).FillWidth().Disabled(busy)
					})
				})
				widgets.Rule(c)
			} else {
				widgets.KeyValue(c, "分配策略", widgets.RouteLabel(g.Routing))
				widgets.KeyValue(c, "会话亲和性", widgets.NameOf(affinities, g.Affinity))
			}
			if stored {
				note := "查看候选与排除原因"
				if g.Routing == provider.Dynamic {
					note = "模型分层（" + widgets.NameOf(widgets.DynamicGoals, g.Dynamic.EffectiveGoal()) + "）"
				}
				widgets.LinkRow(c, "路由预览", note, func() { d.previewGroup(original, id, true) })
			}
			d.groupRedaction(c, cat, g)
			if g.Unlists {
				widgets.KeyValue(c, "模型列表", "只列出路由组，隐藏成员模型")
			}
			if g.Note != "" {
				widgets.Paragraph(c, g.Note)
			}
			if g.Auto {
				widgets.KeyValue(c, "来源", "自动发现")
			}
			widgets.Row(c, 48).Gap(14).Children(func() {
				widgets.Heading(c, "成员与优先级")
				ui.Spacer(c)
				if stored && !follows {
					memberPicker(c, cat, g.ID, g.Members, func(refs []string) {
						if d.Saving || d.Providers.Busy || d.Providers.Data != cat {
							return
						}
						next := original
						next.Members = append(slices.Clone(original.Members), refs...)
						d.updateGroup(original, next, "已添加成员")
					}).Width(min(250, d.ContentWidth-345)).MinWidth(0).Disabled(busy)
				}
			})
			widgets.Rule(c)
			if len(g.Matched) > 0 {
				providerHint(c, fmt.Sprintf("共 %d 个成员，其中 %d 个由模式自动匹配。可在高级设置中排除模型。", len(g.Members), len(g.Matched)))
			}
			groupRows(c, "搜索成员 "+id, len(g.Members), func(i int) string { return g.Members[i] }, func(i int) {
				m := g.Members[i]
				ui.Row(c.Key(m)).FillWidth().MinHeight(42).PaddingY(6).Shrink(0).AlignItems(ui.Center).Gap(6).Children(func() {
					widgets.Label(c, fmt.Sprintf("%02d", i+1), 13, widgets.Body).Font(widgets.Tokens.Font.Mo)
					widgets.Tip(c, widgets.Flex(ui.Text(c, m)).FontSize(14).TextColor(widgets.Ink).LineHeight(1.3), m)
					if stored && !follows && slices.Contains(original.Members, m) {
						d.memberControls(c, original, m)
						widgets.Tip(c, widgets.Action(c, "移除成员 "+m, func() {
							d.Host.Confirm("移除成员", "从 "+widgets.Fallback(g.Name, id)+" 移除 "+m+"。", "移除", func() error {
								next := original
								next.Members = slices.DeleteFunc(slices.Clone(original.Members), func(v string) bool { return v == m })
								_, err := saveGroup(original, next, true)
								return err
							})
						}).Size(25, 29), "移除成员").Disabled(busy || len(original.Members) == 1 && len(original.Match) == 0).Children(func() { ui.Icon(c, widgets.CloseIcon).Size(14, 14).TextColor(widgets.Body) })
					} else {
						widgets.Label(c, widgets.EnabledText(!g.IsOff(m)), 14, widgets.Body)
					}
				})
				widgets.Rule(c)
			})
			if stored {
				if (g.Routing == provider.Dynamic || g.Routing == provider.Manual) && len(original.Rules) > 0 {
					providerHint(c, "当前策略暂停条件规则，切换到其他策略后恢复。")
				}
				if follows {
					widgets.LinkRow(c, "成员与规则", fmt.Sprintf("编辑 %d 条规则", len(g.Rules)), func() { d.EditGroup(id) })
				} else {
					d.groupRules(c, original, g.Members)
				}
			}
			widgets.SheetLink(c, "移除路由组", id, func() { d.reviewOneGroup(g, original) }).Disabled(busy)
		})
	})
}

type memberPickerState struct {
	cat      *ProviderCatalog
	id, lang string
	members  []string
	rows     []widgets.ModelOption
}

func memberPicker(c *ui.Context, cat *ProviderCatalog, id string, members []string, add func([]string)) ui.Element {
	box := ui.Column(c.Key("member-picker")).MinWidth(0)
	cached := ui.Local(box, "candidates", func() memberPickerState { return memberPickerState{} })
	if cached.cat != cat || cached.id != id || cached.lang != i18n.Lang() || !slices.Equal(cached.members, members) {
		*cached = memberPickerState{cat, id, i18n.Lang(), slices.Clone(members), memberRows(cat, id, members)}
	}
	return box.Children(func() {
		widgets.PickModelRows(c.Key(cached.cat), "添加路由成员", "plus", "搜索模型或路由组", cached.rows, add).FillWidth().Disabled(len(cached.rows) == 0)
	})
}

// Member choices come from the provider's served models, including models
// hidden from client menus. Exclude ancestors before the user can make a
// loop. Magpie also validates the full graph on Save (including raw IDs).
func memberRows(cat *ProviderCatalog, id string, members []string) []widgets.ModelOption {
	skip := modelIDSet(members)
	parents := map[string][]string{}
	for _, item := range cat.GroupItems {
		g := cat.Groups[item.ID]
		for _, member := range g.Members {
			if child, ok := strings.CutPrefix(member, provider.GroupPrefix); ok {
				parents[child] = append(parents[child], item.ID)
			}
		}
	}
	blocked := map[string]bool{}
	var block func(string)
	block = func(group string) {
		if blocked[group] {
			return
		}
		blocked[group] = true
		for _, parent := range parents[group] {
			block(parent)
		}
	}
	block(id)
	var rows []widgets.ModelOption
	for _, item := range cat.GroupItems {
		g := cat.Groups[item.ID]
		ref := provider.GroupPrefix + item.ID
		if blocked[item.ID] || skip[ref] || skip[g.Ref()] {
			continue
		}
		rows = append(rows, widgets.ModelOption{Value: ref, Key: widgets.Fallback(g.Ref(), ref), Name: widgets.Fallback(item.Name, ref), Group: widgets.ModelRoutes, GroupName: i18n.T("路由组"), Source: ref, Badge: item.Note})
	}
	for _, item := range cat.Items {
		p := cat.Sources[item.ID]
		for _, m := range p.Models {
			ref := p.ID + "/" + m.ID
			if skip[ref] {
				continue
			}
			badge := modelBadge(p, m)
			if !p.Ready || p.off {
				badge = i18n.T("不可用")
			}
			rows = append(rows, widgets.ModelOption{Value: ref, Key: ref, Name: widgets.Fallback(m.Name, m.ID), Group: p.ID, GroupName: p.Name, Icon: p.Icon, Source: ref, Badge: badge, Info: p.modelNote(m), Keywords: p.catalogNames[m.ID]})
		}
	}
	return rows
}

func memberChoices(cat *ProviderCatalog, id string, members []string) []widgets.NamedValue {
	rows := memberRows(cat, id, members)
	opts := make([]widgets.NamedValue, len(rows))
	for i, r := range rows {
		opts[i] = widgets.NamedValue{Value: r.Value, Name: r.Value}
	}
	return opts
}

func (d *Manager) memberControls(c *ui.Context, g provider.Group, member string) {
	busy := d.Saving || d.Providers.Busy
	if g.Routing == provider.Manual {
		if member == g.Picked() {
			widgets.Label(c, "当前指定", 14, widgets.Ink).FontWeight(650)
		} else {
			widgets.Button(c, "指定", false, func() {
				d.Host.Change("已指定 "+member, func() error { return provider.PickGroup(g.ID, member) })
			}).Disabled(busy)
		}
		return
	}
	if g.Routing == provider.Weighted {
		weight := fmt.Sprintf("%g", g.MemberWeight(member))
		widgets.Button(c, "权重 "+weight, false, func() {
			d.Host.EditText("调整权重", member, weight, false, func(value string) error {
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
		widgets.Tip(c, widgets.Action(c, title+" "+member, func() {
			next := g
			next.Members = slices.Clone(g.Members)
			next.Members[i], next.Members[j] = next.Members[j], next.Members[i]
			d.updateGroup(g, next, "已调整成员顺序")
		}).Size(28, 30), title).Disabled(busy || j < 0 || j >= len(g.Members)).Children(func() {
			colour := widgets.Ink
			if j < 0 || j >= len(g.Members) {
				colour = widgets.Dim
			}
			widgets.Label(c, arrow, 16, colour)
		})
	}
	on := !g.IsOff(member)
	widgets.Switch(c.Key(member), &on).Label(i18n.T("启用成员") + " " + member).Disabled(busy).OnChange(func() {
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

func (d *Manager) updateGroup(original, next provider.Group, message string) {
	d.Host.Change(message, func() error {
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
		return "", core.ErrChanged
	}
	// CheckGroup normalizes Follow to its stored value (""). At the save
	// boundary that same empty string means to keep the previous override.
	if proposed.Redact == provider.RedactFollow {
		clean.Redact = provider.RedactFollow
	}
	_, err = agent.SaveGroupPinnedSince(clean)
	return clean.ID, err
}

func (d *Manager) EditGroup(id string) {
	d.editGroupStrategy(id, nil)
}

func (d *Manager) editGroupStrategy(id string, route *string) {
	d.openGroupEditor(id, route, "")
}

// Reuse the group editor for an addition from the provider page. It checks
// the original group on save and keeps template and privacy warnings intact.
func (d *Manager) modelGroupMenu(menu *ui.Menu, ref string) {
	cat := d.Providers.Data
	if cat == nil {
		return
	}
	if menu.Item(i18n.T("新建路由组")).Chosen() {
		d.openGroupEditor("", nil, ref)
	}
	listed := false
	for _, item := range cat.GroupItems {
		g, stored := cat.Stored[item.ID]
		if !stored || g.Hidden {
			continue
		}
		if !listed {
			menu.Separator()
			listed = true
		}
		// The engine also indexes members pinned to a reasoning level by
		// their plain model ID. Don't insert a second, unpinned copy.
		exists := slices.Contains(g.Members, ref) || slices.Contains(cat.memberGroups[ref], provider.GroupPrefix+item.ID)
		if menu.Item(widgets.Fallback(item.Name, item.ID)).Checked(exists).Disabled(exists).Chosen() {
			d.openGroupEditor(item.ID, nil, ref)
		}
	}
}

func (d *Manager) openGroupEditor(id string, route *string, member string) {
	cat := d.Providers.Data
	if cat == nil {
		return
	}
	// Headless previews have no window to deliver a prepared sheet to.
	if d.Runtime != nil && d.Win != nil {
		title := "编辑路由组"
		if id == "" {
			title = "新建路由组"
		}
		d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
			redact := false
			if id == "" {
				cfg, err := settings.RefChecked()
				if err != nil {
					return nil, err
				}
				redact = cfg.RedactNewGroups
			}
			return d.groupFormWithMember(cat, id, redact, nil, route, member), ctx.Err()
		})
		return
	}
	d.Host.PromptSheet(d.groupFormWithMember(cat, id, false, nil, route, member))
}

func (d *Manager) groupSheet(cat *ProviderCatalog, id string, redactNew bool) *core.Sheet {
	return d.groupForm(cat, id, redactNew, nil, nil)
}

func (d *Manager) groupForm(cat *ProviderCatalog, id string, redactNew bool, draft *groupDraftReply, route *string) *core.Sheet {
	return d.groupFormWithMember(cat, id, redactNew, draft, route, "")
}

func (d *Manager) groupFormWithMember(cat *ProviderCatalog, id string, redactNew bool, draft *groupDraftReply, route *string, member string) *core.Sheet {
	original, stored := cat.Stored[id]
	g := groupEditSeed(original, cat.Groups[id])
	title := "新建路由组"
	if id != "" {
		title = "编辑路由组"
		if !stored {
			g = cat.Groups[id]
			g.Auto = false
		}
		g.Redact = widgets.Fallback(g.Redact, provider.RedactFollow)
	} else if redactNew {
		g.Redact = provider.RedactOn
	}
	if draft != nil {
		title = "复核路由组草稿"
		g = draft.proposal(g)
	}
	e := newGroupEditor(g, cat)
	if member != "" {
		e.setMembers(append(slices.Clone(g.Members), member))
	}
	if route != nil {
		e.group.Routing = *route
	}
	if d.Runtime != nil && d.Win != nil {
		defer provider.Hold()()
		e.classifiers = classifierChoices(id)
		e.suggested = provider.SuggestedClassifier(id, e.group.Members...)
	} else {
		e.classifiers = memberChoices(cat, id, nil)
	}
	const labelWidth = 64
	var sheet *core.Sheet
	sheet = &core.Sheet{Title: title, Back: draft != nil, CommitsParent: draft != nil, Dirty: e.dirty, Validate: e.validate, Body: func(c *ui.Context) {
		g := &e.group
		if draft != nil {
			draft.review(c, original)
		}
		if original.Template != "" {
			providerHint(c, "此组正在跟随「"+routeTemplates[original.Template].title+"」。修改成员、规则、策略或分类模型并保存后，将停止自动跟随。")
		}
		ui.Row(c).FillWidth().Gap(12).Children(func() {
			widgets.Flex(ui.Column(c)).Children(func() { widgets.Input(c, "名称", "路由组名称", &g.Name).Height(34) })
			widgets.Flex(ui.Column(c)).Children(func() {
				field := widgets.Input(c, "路由组 ID", "留空时根据名称生成", &g.ID).Height(34)
				if id != "" {
					widgets.Tip(c, field.ReadOnly(true).TextColor(widgets.Body), id)
				}
			})
		})
		ui.Row(c).FillWidth().Gap(12).Children(func() {
			widgets.Flex(ui.Column(c)).Children(func() { widgets.NamedChoice(c, "路由策略", &g.Routing, widgets.GroupRoutes) })
			widgets.Flex(ui.Column(c)).Children(func() { widgets.NamedChoice(c, "会话亲和性", &g.Affinity, affinities) })
		})
		widgets.Row(c, 34).MarginTop(10).Gap(12).Children(func() {
			widgets.Label(c, "请求脱敏", 14, widgets.Body)
			ui.Spacer(c)
			current := widgets.Fallback(g.Redact, provider.RedactFollow)
			widgets.ChoiceBar(c, "请求脱敏", current, groupRedactions, false, func(value string) {
				g.Redact = value
			}).Description(i18n.T(widgets.NameOf(groupRedactions, current)))
		})
		providerHint(c, groupRedactionHint(g.Redact))
		if g.Routing == provider.Dynamic {
			e.dynamicSettings(c)
		}

		e.poolHint(c)
		e.members(c, labelWidth, func() { e.editEfforts(d, sheet) })
		widgets.Row(c, 34).MarginTop(12).Gap(12).Children(func() {
			widgets.Label(c, "备注", 14, widgets.Body).Width(labelWidth)
			widgets.Flex(providerInput(c, "备注", "选填", &g.Note))
		})
		e.rules(c, d)
		widgets.SheetSwitch(c, "只列出路由组，隐藏成员模型", g.Unlists, false, func(on bool) { g.Unlists = on })
		e.advanced(c)
		widgets.SheetLink(c, "预览草稿路由", "本地试算，不保存", func() {
			if proposed, err := e.proposal(); err == nil {
				d.previewGroup(proposed, id, false)
			}
		}).Disabled(e.validate() != "")
	}, Apply: func(context.Context) (string, error) {
		proposed, err := e.proposal()
		if err != nil {
			return "", err
		}
		return saveGroup(original, proposed, stored)
	}, Success: func(id string) { d.GroupMenu = core.Collection{Selected: id}; d.SavedNotice("已保存路由组") }}
	return sheet
}
