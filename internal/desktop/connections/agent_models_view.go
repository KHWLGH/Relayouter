package connections

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

var agentListModes = []widgets.NamedValue{{Name: "全部"}, {Name: "已显示", Value: "shown"}, {Name: "排序", Value: "order"}}
var agentListSources = []widgets.NamedValue{{Name: "按供应商"}, {Name: "按厂商", Value: "maker"}}
var foldedModelIcon = widgets.Symbol("M9 5 16 12 9 19")

type agentModelView struct {
	*agentModelList
	d     *Manager
	width float32
	busy  bool
}

// Mutate a private copy only. Host.Change refreshes this page on either
// result; a failed write never changes the checkboxes or the saved order.
func (v agentModelView) change(edit func(*agentModelList)) {
	if v.busy {
		return
	}
	l := v.agentModelList
	next := &agentModelList{
		id: l.id, client: l.client, path: l.path, original: l.original, only: l.only,
		models: slices.Clone(l.models), order: slices.Clone(l.order), selected: l.selected,
	}
	edit(next)
	ctx := v.d.Ctx
	v.d.Host.Change("已更新模型列表", func() error { _, err := next.save(ctx); return err })
}

func (v agentModelView) selectRows(indices []int, on bool) {
	v.change(func(next *agentModelList) {
		for _, idx := range indices {
			next.selectModel(&next.models[idx], on)
		}
	})
}

func (v agentModelView) setting(current func(*agentModelList) bool, set func(string, bool) error) {
	l, ctx := v.agentModelList, v.d.Ctx
	v.d.Host.Change("已更新模型列表", func() error {
		live, err := l.live(ctx)
		if err != nil {
			return err
		}
		if current(live) != current(l) {
			return core.ErrChanged
		}
		return set(l.id, !current(l))
	})
}

func (v agentModelView) settingsMenu(menu *ui.Menu) {
	menu.MaxWidth(350)
	if v.only && menu.Item(i18n.T("自动加入在供应商中勾选的模型")).Checked(v.joins).Chosen() {
		v.setting(func(l *agentModelList) bool { return l.joins }, provider.SetPicksJoin)
	}
	if v.own && menu.Item(i18n.T("显示自带模型")).Checked(!v.ownHidden).Chosen() {
		v.setting(func(l *agentModelList) bool { return l.ownHidden }, provider.SetOwnModelsHidden)
	}
	if v.id == "claude" && menu.Item(i18n.T("显示自带模型系列")).Checked(!v.tiersHidden).Chosen() {
		v.setting(func(l *agentModelList) bool { return l.tiersHidden }, provider.SetPickerTiersHidden)
	}
}

func (v agentModelView) view(c *ui.Context) {
	l := v.agentModelList
	wide := v.width >= 590
	if !wide && l.section != "" {
		l.section = ""
		l.filter()
	}
	widgets.Row(c, 40).Gap(5).Children(func() {
		visibilityField(c, "搜索模型列表", "清除列表搜索", "搜索名称、ID、供应商或路由组", &l.query, &l.focusSearch, l.filter)
		if l.mode != "order" {
			change := func(s string) { l.by = s; l.section = ""; l.filter() }
			if widgets.FitsChoices(c, agentListSources, v.width-226) {
				widgets.ChoiceBar(c, "模型分组", l.by, agentListSources, false, change)
			} else {
				widgets.SelectValue(c, "模型分组", l.by, agentListSources, change).MaxWidthPercent(38)
			}
		}
		if v.only || v.own || v.id == "claude" {
			widgets.MoreMenu(c, "模型列表设置", v.settingsMenu).Disabled(v.busy)
		}
	})
	widgets.Row(c, 35).Gap(6).Children(func() {
		change := func(s string) { l.mode = s; l.section = ""; l.filter() }
		if widgets.FitsChoices(c, agentListModes, v.width-112) {
			widgets.ChoiceBar(c, "列表视图", l.mode, agentListModes, false, change)
		} else {
			widgets.SelectValue(c, "列表视图", l.mode, agentListModes, change).MaxWidthPercent(49)
		}
		count := i18n.F("显示 %d / %d", l.selected, len(l.models))
		widgets.RawTip(c, widgets.Flex(widgets.RawLabel(c, count, 13, widgets.Body)).TextAlign(ui.End), count)
		if l.mode == "order" {
			widgets.Quick(c, "refresh", "恢复默认模型顺序", func() {
				v.change(func(next *agentModelList) { next.reset = true })
			}).Disabled(v.busy || len(l.original.Order) == 0)
		}
	})
	if l.menuLimit > 0 && l.selected > l.menuLimit {
		widgets.Paragraph(c, i18n.F("客户端菜单最多显示 %d 个模型，请将常用模型排在前面。", l.menuLimit))
	}
	widgets.Rule(c)
	if l.mode == "order" {
		v.list(c, l.filtered, true)
	} else {
		widgets.Flex(ui.Row(c)).FillWidth().MinHeight(0).AlignItems(ui.Stretch).Gap(10).Children(func() {
			if wide && len(l.groups) > 1 {
				ui.Column(c).Width(min(v.width*.31, 228)).Children(func() {
					widgets.List(c.Key("model-rail"), &l.rail, len(l.groups)+1, func(i int) {
						if i == 0 {
							v.sectionRow(c, modelSection{name: "全部"}, true)
						} else {
							v.sectionRow(c, l.groups[i-1], true)
						}
					})
				})
				widgets.PaneDivider(c)
			}
			widgets.Flex(ui.Column(c)).MinWidth(0).Children(func() { v.list(c, l.groupRows, false) })
		})
	}
	widgets.Rule(c)
	widgets.Row(c, 40).Gap(5).Children(func() {
		if l.mode == "order" {
			widgets.Label(c, "拖动排序", 13, widgets.Body)
			return
		}
		const only = "只显示我勾选的模型"
		toggle := func() { v.change(func(next *agentModelList) { next.only = !next.only }) }
		on := l.only
		widgets.Switch(c.Key("only"), &on).Label(i18n.T("开关") + " " + i18n.T(only)).Disabled(v.busy).OnChange(toggle)
		widgets.Tip(c, widgets.Flex(widgets.Action(c, only, toggle)).Disabled(v.busy).Height(32).Justify(ui.Start), "开启后，新增模型需要手动勾选才会显示。").Children(func() {
			widgets.Flex(widgets.Label(c, only, 13, widgets.Body)).TruncateMiddle()
		})
		for _, b := range []struct {
			title, hint string
			on          bool
		}{{"全选", "选中搜索结果", true}, {"全不选", "取消选中搜索结果", false}} {
			widgets.Tip(c, widgets.Button(c, b.title, false, func() { v.selectRows(l.filtered, b.on) }).PaddingX(6), b.hint).Disabled(v.busy || len(l.filtered) == 0)
		}
	})
}

func (v agentModelView) sectionRow(c *ui.Context, g modelSection, rail bool) {
	l := v.agentModelList
	widgets.Row(c.Key(g.id), 35).Gap(4).Children(func() {
		if g.id != "" {
			check := ui.CheckOff
			if g.on == len(g.indices) {
				check = ui.CheckOn
			} else if g.on > 0 {
				check = ui.CheckMixed
			}
			ui.CheckboxState(c.Key("group-check"), &check, "").Label(i18n.T("选择分组") + " " + g.id).
				Disabled(v.busy || g.editable == 0).OnChange(func() { v.selectRows(g.indices, g.checked != g.editable) })
		}
		choose := func() {
			if rail {
				l.section = g.id
				l.query = ""
				l.filter()
			} else {
				l.folded[g.id] = !l.folded[g.id]
				l.rebuild()
			}
		}
		target := widgets.Flex(widgets.Action(c, "模型分组 "+g.id, choose)).Gap(4).Height(30).PaddingX(5)
		if rail && g.id == l.section {
			target.Background(widgets.SelectedFill)
		}
		target.Children(func() {
			if !rail {
				if l.folded[g.id] && l.query == "" {
					ui.Icon(c, foldedModelIcon).Size(14, 14).TextColor(widgets.Body)
				} else {
					ui.Icon(c, widgets.DownIcon).Size(14, 14).TextColor(widgets.Body)
				}
			}
			if g.icon != "" {
				widgets.Brand(c, g.id, g.icon, 16)
			}
			widgets.Tip(c, widgets.Flex(widgets.Label(c, g.name, 13, widgets.Ink)).FontWeight(600).TruncateMiddle(), g.name)
			if g.id != "" {
				widgets.RawLabel(c, fmt.Sprintf("%d/%d", g.on, len(g.indices)), 12, widgets.Body)
			}
		})
	})
}

func (v agentModelView) list(c *ui.Context, rows []int, order bool) {
	l := v.agentModelList
	l.rows.Reorder = nil
	if len(rows) == 0 {
		widgets.Empty(c, "没有匹配的网关模型")
		return
	}
	l.rows.Key = func(i int) any {
		if rows[i] < 0 {
			return "group:" + l.groups[-rows[i]-1].id
		}
		return l.models[rows[i]].ID
	}
	reorder := order && l.query == "" && !v.busy
	if reorder {
		l.rows.Reorder = func(indices []int, before int) {
			if len(indices) != 1 || indices[0] < 0 || indices[0] >= len(rows) || before < 0 || before > len(rows) {
				return
			}
			from := slices.Index(l.order, rows[indices[0]])
			to := len(l.order)
			if before < len(rows) {
				to = slices.Index(l.order, rows[before])
			}
			v.change(func(next *agentModelList) { next.move(from, to) })
		}
	}
	widgets.List(c.Key("model-list"), &l.rows, len(rows), func(i int) {
		index := rows[i]
		if index < 0 {
			v.sectionRow(c, l.groups[-index-1], false)
			return
		}
		m := l.models[index]
		widgets.Row(c.Key(m.ID), 47).Gap(5).Children(func() {
			if order {
				if reorder {
					dragHandle(c, m.ID)
				}
				widgets.RawLabel(c, widgets.Number(i+1), 12, widgets.Body)
			} else {
				on := m.shown()
				ui.Checkbox(c.Key("选中"), &on, "").Label(i18n.T("列出") + " " + m.ID).Disabled(v.busy || m.fixed()).OnChange(func() { v.selectRows([]int{index}, on) })
			}
			name := widgets.MagpieCaption(m.Name)
			tip := name + "\n" + m.ID + "\n" + widgets.MagpieCaption(m.Note)
			var item ui.Element
			if order {
				item = ui.Row(c).AlignItems(ui.Center)
			} else {
				item = widgets.Action(c, "切换列表模型 "+m.ID, func() {
					v.selectRows([]int{index}, !m.selected)
				}).Disabled(v.busy || m.fixed())
			}
			widgets.RawTip(c, widgets.Flex(item).Height(43).Gap(6), tip).Children(func() {
				if m.provider != "" {
					widgets.Brand(c, m.provider, m.icon, 20)
				} else {
					widgets.Icon(c, "路由组", 18, widgets.Body)
				}
				widgets.Flex(ui.Column(c)).Gap(2).Children(func() {
					widgets.RawLabel(c, name, 14, widgets.Ink).FontWeight(600).TruncateMiddle()
					if name != m.ID {
						widgets.RawLabel(c, m.ID, 12, widgets.Body).TruncateMiddle()
					}
				})
				if m.window != "" && v.width >= 460 {
					widgets.RawLabel(c, m.window, 12, widgets.Body)
				}
			})
			switch {
			case m.locked:
				widgets.Tip(c, widgets.Button(c, "全局隐藏", false, func() { v.d.OpenGatewayModels(m.ID) }).PaddingX(5).MaxWidthPercent(38), "前往网关模型列表")
			case m.inUse:
				widgets.Label(c, "正在使用", 12, widgets.Body).MaxWidthPercent(32)
			case m.kept:
				widgets.Tip(c, widgets.Label(c, "未列出", 12, widgets.Body), "勾选后将其加入当前 Agent 的显示范围")
			}
			if order {
				widgets.Tip(c, widgets.IconAction(c, "up", "模型移到首位 "+m.ID, func() {
					v.change(func(next *agentModelList) { next.move(slices.Index(l.order, index), 0) })
					l.rows.ScrollTo(0, ui.Start)
				}).Disabled(v.busy || l.order[0] == index), "移到列表首位")
			}
		})
		widgets.Rule(c)
	})
}
