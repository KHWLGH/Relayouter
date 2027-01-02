package connections

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

var agentListModes = []widgets.NamedValue{{Name: "全部"}, {Name: "已显示", Value: "shown"}, {Name: "排序", Value: "order"}}
var agentListSources = []widgets.NamedValue{{Name: "按供应商"}, {Name: "按厂商", Value: "maker"}}
var agentListChoices = slices.Concat(agentListModes, agentListSources)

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
		id: l.id, client: l.client, path: l.path, agentListSnapshot: l.agentListSnapshot, only: l.only,
		joined: l.joined, native: l.native,
		models: slices.Clone(l.models), order: slices.Clone(l.order), selected: l.selected,
	}
	edit(next)
	ctx := v.d.Ctx
	v.d.Host.Change("已更新模型列表", func() error { _, err := next.save(ctx); return err })
}

func (v agentModelView) selectRows(indices []int, on bool) {
	v.confirm = ""
	if v.mode == "shown" && !on {
		if v.held == nil {
			v.held = map[string]bool{}
		}
		for _, i := range indices {
			if !v.models[i].fixed() {
				v.held[v.models[i].ID] = true
			}
		}
	}

	v.change(func(next *agentModelList) {
		for _, idx := range indices {
			next.selectModel(&next.models[idx], on)
		}
	})
}

func (v agentModelView) setting(refresh bool, change func(*settings.Settings)) {
	l, ctx := v.agentModelList, v.d.Ctx
	v.d.Host.Change("已更新模型列表", func() error {
		live, err := l.live(ctx)
		if err != nil {
			return err
		}
		if live.ownHidden != l.ownHidden {
			return core.ErrChanged
		}
		return l.editSettings(ctx, refresh, change)
	})
}

const autoJoinLabel = "自动加入在供应商中勾选的模型"

func (v agentModelView) toggleJoin() {
	v.setting(false, func(s *settings.Settings) {
		s.PicksJoin = setListFlag(s.PicksJoin, v.id, !v.joins)
	})
}

func (v agentModelView) settingsMenu(menu *ui.Menu, showJoin bool) {
	menu.MaxWidth(350)
	if showJoin && menu.Item(i18n.T(autoJoinLabel)).Checked(v.joins).Chosen() {
		v.toggleJoin()
	}
	if v.own && menu.Item(i18n.T("显示自带模型")).Checked(!v.ownHidden).Chosen() {
		v.setting(true, func(s *settings.Settings) {
			s.OwnModelsHidden = setListFlag(s.OwnModelsHidden, v.id, !v.ownHidden)
			s.OwnModelsShown = setListFlag(s.OwnModelsShown, v.id, v.id == "codex" && v.ownHidden)
		})
	}
	if v.id == "claude" && menu.Item(i18n.T("显示自带模型系列")).Checked(!v.tiersHidden).Chosen() {
		v.setting(true, func(s *settings.Settings) {
			s.PickerTiersHidden = setListFlag(s.PickerTiersHidden, v.id, !v.tiersHidden)
		})
	}
}

func (v agentModelView) view(c *ui.Context) {
	l := v.agentModelList
	order, narrow := l.mode == "order", v.width < 420
	joinInline := l.only && v.width >= 610+max(0, widgets.LabelWidth(c, autoJoinLabel)-180)
	rail := !order && v.width >= 580 && (len(l.groups) > 2 || l.section != "")
	if !rail && l.section != "" {
		l.section = ""
		l.filter()
	}
	if l.confirm != "" && !c.Now().Before(l.confirmUntil) {
		l.confirm = ""
	}
	mode := func(available float32) {
		change := func(s string) {
			l.mode, l.section, l.held, l.focusRow = s, "", nil, ""
			l.filter()
		}
		if widgets.FitsChoices(c, agentListModes, available) {
			widgets.ChoiceBar(c, "列表视图", l.mode, agentListModes, false, change)
		} else {
			widgets.SelectValue(c, "列表视图", l.mode, agentListModes, change).Width(min(135, available))
		}
	}
	count := func() {
		text := i18n.F("显示 %d / %d", l.selected, len(l.models))
		widgets.RawTip(c, widgets.RawLabel(c, text, 12, widgets.Body).TruncateMiddle(), text)
	}
	widgets.Row(c, 38).Gap(5).Children(func() {
		reset := func() { l.held = nil; l.filter() }
		hint := "搜索名称、ID、供应商或路由组"
		if narrow {
			hint = "搜索模型"
		}
		visibilityField(c, "搜索模型列表", "清除列表搜索", hint, &l.query, &l.focusSearch, reset)
		settings := l.only && !joinInline || l.own || l.id == "claude"
		available := v.width - 154
		if order {
			mode(available)
			return
		}
		if settings && !narrow {
			available -= 34
		}
		change := func(s string) {
			l.by, l.section, l.held = s, "", nil
			if err := widgets.SetAgentModelGrouping(s); err != nil {
				v.d.ReportError(err)
			}
			l.filter()
		}
		if narrow {
			mode(available - 34)
			options := func(menu *ui.Menu) {
				for _, o := range agentListSources {
					if menu.Item(i18n.T(o.Name)).Checked(o.Value == l.by).Chosen() {
						change(o.Value)
					}
				}
				if settings {
					menu.Separator()
					v.settingsMenu(menu, l.only)
				}
			}
			widgets.MoreMenu(c, "模型列表设置", options).Disabled(v.busy)
			return
		}
		mode(available - 127)
		widgets.PaneDivider(c).MarginY(10)
		if widgets.FitsChoices(c, agentListChoices, available-25) {
			widgets.ChoiceBar(c, "模型分组", l.by, agentListSources, false, change)
		} else {
			widgets.SelectValue(c, "模型分组", l.by, agentListSources, change).Width(min(116, v.width*.36))
		}
		if settings {
			widgets.MoreMenu(c, "模型列表设置", func(menu *ui.Menu) { v.settingsMenu(menu, l.only && !joinInline) }).Disabled(v.busy)
		}
	})
	if l.menuLimit > 0 && l.selected > l.menuLimit {
		text := i18n.F("客户端菜单最多显示 %d 个模型，请将常用模型排在前面。", l.menuLimit)
		widgets.RawTip(c, widgets.RawLabel(c, text, 12, widgets.Body).MarginY(3), text)
	}
	widgets.Rule(c)
	if order {
		v.list(c, l.filtered, v.width, true, false)
	} else {
		widgets.Flex(ui.Row(c)).FillWidth().MinHeight(0).AlignItems(ui.Stretch).Gap(8).Children(func() {
			w := v.width
			if rail {
				left := min(v.width*.30, 196)
				w -= left + 17
				ui.Column(c).Width(left).Children(func() {
					widgets.List(c.Key("model-rail"), &l.rail, len(l.groups)+1, func(i int) {
						if i == 0 {
							v.sectionRow(c, l.all, true, true)
						} else {
							v.sectionRow(c, l.groups[i-1], true, true)
						}
					})
				})
				widgets.PaneDivider(c).MarginY(0)
			}
			widgets.Flex(ui.Column(c)).MinWidth(0).Children(func() { v.list(c, l.groupRows, w, false, rail) })
		})
	}
	widgets.Rule(c)
	widgets.Row(c, 38).Gap(6).Children(func() {
		if order {
			widgets.Flex(widgets.Label(c, "拖动排序", 13, widgets.Body))
			if l.query == "" && v.width > 380 {
				widgets.RawLabel(c, "Alt + ↑ / ↓", 12, widgets.Body)
			}
			count()
			widgets.Quick(c, "refresh", "恢复默认模型顺序", func() {
				v.change(func(next *agentModelList) { next.reset = true })
			}).Disabled(v.busy || len(l.original.Order) == 0)
			return
		}
		const only = "只显示我勾选的模型"
		toggle := func() { v.change(func(next *agentModelList) { next.only = !next.only }) }
		on := l.only
		widgets.Switch(c.Key("only"), &on).Label(i18n.T("开关") + " " + i18n.T(only)).Disabled(v.busy).OnChange(toggle)
		label := widgets.Action(c, only, toggle).Disabled(v.busy).Height(32).Justify(ui.Start)
		if joinInline {
			label.Width(widgets.LabelWidth(c, only) + 8)
		} else {
			widgets.Flex(label)
		}
		widgets.Tip(c, label, "开启后，新增模型需要手动勾选才会显示。").Children(func() {
			widgets.Flex(widgets.Label(c, only, 13, widgets.Body)).TruncateMiddle()
		})
		if joinInline {
			joins := l.joins
			widgets.Switch(c.Key("join"), &joins).Label(i18n.T("开关") + " " + i18n.T(autoJoinLabel)).Disabled(v.busy).OnChange(v.toggleJoin)
			widgets.Tip(c, widgets.Flex(widgets.Action(c, autoJoinLabel, v.toggleJoin)).Disabled(v.busy).Height(32).Justify(ui.Start), autoJoinLabel).Children(func() {
				widgets.Flex(widgets.Label(c, autoJoinLabel, 13, widgets.Body)).TruncateMiddle()
			})
		}
		if narrow {
			widgets.RawLabel(c, fmt.Sprintf("%d/%d", l.selected, len(l.models)), 12, widgets.Body)
		} else if !rail {
			count()
		}
		for _, b := range []struct {
			title, hint, confirm string
			on                   bool
		}{{"全部隐藏", "取消选中搜索结果", "确认隐藏", false}, {"全部显示", "选中搜索结果", "确认显示", true}} {
			label := b.title
			if l.confirm == b.confirm {
				label = b.confirm
			}
			target := widgets.Button(c, label, l.confirm == b.confirm, func() { v.batch(c, l.filtered, b.on) }).PaddingX(6).MaxWidthPercent(25)
			widgets.Tip(c, target, b.hint).Disabled(v.busy || !v.canSelect(b.on))
		}
	})
}

func (v agentModelView) canSelect(on bool) bool {
	g := v.all
	if v.query == "" && v.section != "" {
		for _, group := range v.groups {
			if group.id == v.section {
				g = group
				break
			}
		}
	}
	return on && g.checked < g.editable || !on && g.checked > 0
}

// Like Magpie, require a second click for the whole list. A change of
// search, group, view or selection cancels that first click.
func (v agentModelView) batch(c *ui.Context, rows []int, on bool) {
	confirm := "确认隐藏"
	if on {
		confirm = "确认显示"
	}
	if v.confirm != confirm || !c.Now().Before(v.confirmUntil) {
		v.confirm, v.confirmUntil = confirm, c.Now().Add(5*time.Second)
		c.After(5 * time.Second)
		return
	}
	v.selectRows(rows, on)
}

func (v agentModelView) sectionRow(c *ui.Context, g modelSection, rail, check bool) {
	l := v.agentModelList
	height := float32(30)
	if v.width < 420 {
		height = 26
	}
	row := widgets.Row(c.Key(g.id), height).Gap(5).PaddingRight(4)
	if rail && g.id == l.section && l.query == "" {
		row.Background(widgets.SelectedFill)
	} else if !rail {
		row.Background(widgets.Soft)
	}
	row.Children(func() {
		choose := func() {
			if rail {
				l.section, l.query, l.held = g.id, "", nil
				l.filter()
			} else {
				l.folded[g.id] = !l.folded[g.id]
				l.confirm = ""
				l.rebuild()
			}
		}
		var target ui.Element
		if !rail && l.query != "" {
			target = ui.Row(c).AlignItems(ui.Center)
		} else {
			target = widgets.Action(c, "模型分组 "+g.id, choose)
		}
		widgets.Flex(target).Gap(5).Height(height).PaddingX(5)
		target.Children(func() {
			if !rail && l.query == "" {
				if l.folded[g.id] {
					ui.Icon(c, foldedModelIcon).Size(13, 13).TextColor(widgets.Body)
				} else {
					ui.Icon(c, widgets.DownIcon).Size(13, 13).TextColor(widgets.Body)
				}
			}
			switch {
			case g.id == "":
				widgets.Icon(c, "model", 16, widgets.Body)
			case g.rank < 2:
				widgets.Icon(c, "路由组", 16, widgets.Body)
			case g.icon != "":
				widgets.Brand(c, g.id, g.icon, 16)
			}
			widgets.Tip(c, widgets.Flex(widgets.Label(c, g.name, 13, widgets.Ink)).FontWeight(600).TruncateMiddle(), g.name)
			if check {
				widgets.RawLabel(c, fmt.Sprintf("%d/%d", g.on, len(g.indices)), 12, widgets.Body)
			}
		})
		if check {
			state := ui.CheckOff
			if g.on == len(g.indices) {
				state = ui.CheckOn
			} else if g.on > 0 {
				state = ui.CheckMixed
			}
			name := i18n.T("选择分组") + " " + cmp.Or(g.id, i18n.T(g.name))
			ui.CheckboxState(c.Key("group-check"), &state, "").Label(name).
				Disabled(v.busy || g.editable == 0).OnChange(func() {
				on := g.checked != g.editable
				if g.id == "" {
					if l.section != "" {
						l.section = ""
						l.filter()
					}
					v.batch(c, g.indices, on)
				} else {
					v.selectRows(g.indices, on)
				}
			})
		}
	})
}

func (v agentModelView) omittedRow(c *ui.Context, o omittedProvider) {
	open := func() {
		if o.reason == "仅通过路由组" || o.reason == "仅看用量" {
			v.d.OpenProviderModel(o.id, "")
		} else {
			v.d.OpenProvider(o.id)
		}
	}
	widgets.TextAction(c, "查看供应商 "+o.id, open).FillWidth().Height(34).Gap(6).Children(func() {
		widgets.Brand(c, o.id, o.icon, 16)
		widgets.Flex(widgets.RawLabel(c, o.name, 13, widgets.Body)).TruncateMiddle()
		widgets.Label(c, o.reason, 12, widgets.Body).MaxWidthPercent(48)
		widgets.Icon(c, "next", 14, widgets.Body)
	})
}

func (v agentModelView) list(c *ui.Context, rows []int, width float32, order, rail bool) {
	l := v.agentModelList
	l.rows.Reorder = nil
	if len(rows) == 0 {
		widgets.Empty(c, "没有匹配的网关模型")
		return
	}
	l.rows.Key = func(i int) any {
		if rows[i] < -len(l.groups) {
			return "omitted:" + l.omitted[-rows[i]-len(l.groups)-1].id
		}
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
		if index < -len(l.groups) {
			v.omittedRow(c, l.omitted[-index-len(l.groups)-1])
			return
		}
		if index < 0 {
			v.sectionRow(c, l.groups[-index-1], false, !rail)
			return
		}
		m := l.models[index]
		height := float32(33)
		if v.width < 420 {
			height = 29
		}
		if order {
			height = 39
		}
		row := widgets.Row(c.Key(m.ID), height).Gap(6).PaddingRight(5)
		if !order && len(l.groups) > 1 && (l.section == "" || l.query != "") {
			row.PaddingLeft(13)
		}
		if reorder {
			row.Focusable().Label(m.ID)
			if l.focusRow == m.ID {
				row.Focus()
				l.focusRow = ""
			}
			row.OnShortcut(ui.Alt, ui.KeyUp, func() {
				if i > 0 {
					l.focusRow = m.ID
					l.rows.Reorder([]int{i}, i-1)
				}
			}).OnShortcut(ui.Alt, ui.KeyDown, func() {
				if i+1 < len(rows) {
					l.focusRow = m.ID
					l.rows.Reorder([]int{i}, i+2)
				}
			})
		}
		row.Children(func() {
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
			if m.window > 0 {
				tip += " · " + i18n.T("上下文") + " " + widgets.ContextWindow(m.window)
			}
			var item ui.Element
			if order {
				item = ui.Row(c).AlignItems(ui.Center)
			} else {
				item = widgets.Action(c, "切换列表模型 "+m.ID, func() {
					v.selectRows([]int{index}, !m.selected)
				}).Disabled(v.busy || m.fixed())
			}
			widgets.RawTip(c, widgets.Flex(item).Height(height-2).Gap(6), tip).Children(func() {
				if m.provider == "" || m.remoteRoute {
					widgets.Icon(c, "路由组", 16, widgets.Body)
				} else if l.by != "maker" && m.maker != "" {
					widgets.Brand(c, m.maker, m.makerIcon, 16)
				} else {
					widgets.Brand(c, m.provider, m.icon, 16)
				}
				col := widgets.Ink
				if !m.shown() {
					col = widgets.Body
				}
				title := widgets.RawLabel(c, name, 13, col).FontWeight(550).TruncateMiddle()
				if (order || l.by == "maker" && !m.server) && width >= 320 {
					widgets.Flex(title)
					widgets.Label(c, m.Note, 12, widgets.Body).MaxWidthPercent(32).TruncateMiddle()
				} else if width >= 500 && name != m.ID {
					title.Width(min(250, width*.34))
					widgets.Flex(widgets.RawLabel(c, m.ID, 12, widgets.Body)).TruncateMiddle()
				} else {
					widgets.Flex(title)
				}
			})
			switch {
			case m.locked:
				widgets.Tip(c, widgets.Button(c, "全局隐藏", false, func() { v.d.OpenGatewayModels(m.ID) }).PaddingX(5).Height(25).MaxWidthPercent(35), "前往网关模型列表")
			case m.inUse:
				widgets.Label(c, "正在使用", 12, widgets.Body).MaxWidthPercent(30)
			case m.kept:
				widgets.Tip(c, widgets.Label(c, "未列出", 12, widgets.Body), "勾选后将其加入当前 Agent 的显示范围")
			}
			if width >= 335 && m.window > 0 {
				widgets.RawLabel(c, widgets.ShortNum(m.window), 12, widgets.Body).Width(50).TextAlign(ui.End)
			}
			if order {
				widgets.Tip(c, widgets.IconAction(c, "up", "模型移到首位 "+m.ID, func() {
					v.change(func(next *agentModelList) { next.move(slices.Index(l.order, index), 0) })
					l.rows.ScrollTo(0, ui.Start)
				}).Disabled(v.busy || l.order[0] == index), "移到列表首位")
			}
		})
	})
}
