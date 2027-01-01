package connections

import (
	"context"
	"fmt"
	"reflect"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type agentModel struct {
	widgets.Item
	provider, icon   string
	selected, locked bool
}

type agentModelList struct {
	id             string
	original       provider.ModelList
	only           bool
	models         []agentModel
	selected       int
	order, natural []int
	moved, reset   bool
	query          string
	focusSearch    bool
	filtered       []int
	rows           ui.ListState
}

func readAgentModels(ctx context.Context, id string) (*agentModelList, error) {
	if err := provider.FileError(); err != nil {
		return nil, err
	}
	if _, err := settings.LoadChecked(); err != nil {
		return nil, err
	}
	defer provider.Hold()()
	current := provider.ModelListOf(id)
	list := &agentModelList{id: id, original: current, only: current.Only}
	// ListedFor respects provider restrictions and family filters. Keep the
	// Agent's own pick intact under a global hide, even during a bulk edit.
	entries, _ := provider.ListedFor(id)
	off, global := provider.PicksOff(id), provider.AgentsOff()
	list.models = make([]agentModel, len(entries))
	list.order = make([]int, len(entries))
	for i, e := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		list.order[i] = i
		list.models[i] = agentModel{
			Item:     catalogItem(e),
			selected: !off(e.ID), locked: global[e.ID],
		}
		if e.Group == "" {
			list.models[i].provider, list.models[i].icon = e.Provider.ID, e.Provider.Icon
		}
		if list.models[i].selected && !list.models[i].locked {
			list.selected++
		}
	}
	if len(current.Order) == 0 {
		list.natural = slices.Clone(list.order)
	} else {
		// CatalogOf has the default order. Keep only indices into ListedFor
		// so a reset cannot expose a provider withheld from this Agent.
		position := make(map[string]int, len(entries))
		for i, m := range list.models {
			position[m.ID] = i
		}
		list.natural = make([]int, 0, len(entries))
		for _, entry := range provider.CatalogOf(id) {
			if i, ok := position[entry.ID]; ok {
				list.natural = append(list.natural, i)
				delete(position, entry.ID)
			}
		}
		if len(list.natural) != len(list.order) {
			return nil, core.ErrChanged
		}
	}
	list.rows.Key = func(i int) any { return list.models[list.filtered[i]].ID }
	list.rows.KeepOffset = true
	list.filter()
	return list, nil
}

func (l *agentModelList) filter() {
	l.filtered = l.filtered[:0]
	for _, i := range l.order {
		m := &l.models[i]
		if widgets.Matches(l.query, m.Name, m.ID, m.Note) {
			l.filtered = append(l.filtered, i)
		}
	}
	l.rows.ScrollTo(0, ui.Start)
}

func (l *agentModelList) move(from, before int) {
	if moveRow(l.order, from, before) {
		l.moved, l.reset = true, false
		if l.query == "" {
			copy(l.filtered, l.order)
		} else {
			l.filter()
		}
	}
}

func (l *agentModelList) selectModel(m *agentModel, on bool) {
	if m.locked || m.selected == on {
		return
	}
	m.selected = on
	if on {
		l.selected++
	} else {
		l.selected--
	}
}

func (l *agentModelList) selectMatching(on bool) {
	for _, i := range l.filtered {
		l.selectModel(&l.models[i], on)
	}
}

func (l *agentModelList) save(ctx context.Context) (string, error) {
	now, err := readAgentModels(ctx, l.id)
	if err != nil {
		return "", err
	}
	if !reflect.DeepEqual(now.original, l.original) || len(now.models) != len(l.models) {
		return "", core.ErrChanged
	}
	var ids []string
	listed := make(map[string]bool, len(l.models))
	for i, m := range l.models {
		if live := now.models[i]; live.ID != m.ID || live.locked != m.locked {
			return "", core.ErrChanged
		}
		listed[m.ID] = true
		if m.selected == l.only {
			ids = append(ids, m.ID)
		}
	}
	// As in Magpie's SetPickedModels and SetHiddenModels, an unavailable
	// model keeps its previous pick when staying in the same mode.
	if l.only == l.original.Only {
		saved := l.original.Hidden
		if l.only {
			saved = l.original.Picked
		}
		for _, savedID := range saved {
			if id := provider.PublicRef(savedID); !listed[id] {
				ids = append(ids, id)
			}
		}
	}
	next := l.original
	if l.moved || l.reset {
		order := make([]string, len(l.order))
		for i, pos := range l.order {
			order[i] = l.models[pos].ID
		}
		saved := slices.Clone(l.original.Order)
		for i := range saved {
			saved[i] = provider.PublicRef(saved[i])
		}
		next.Order = mergeOrder(saved, order, l.reset)
	}
	next.Only, next.Picked, next.Hidden = l.only, nil, nil
	if l.only {
		next.Picked = ids
	} else {
		next.Hidden = ids
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// Publish ordering and picks together. Agents that own a model file
	// receive one catalog change and never see an intermediate order.
	_, err = provider.SetModelLists(map[string]provider.ModelList{l.id: next})
	return "", err
}

func (d *Manager) editAgentModels(a AgentInfo) {
	title := widgets.MagpieCaption(a.Name) + " 的模型列表"
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		list, err := readAgentModels(ctx, a.listID)
		if err != nil {
			return nil, err
		}
		return &core.Sheet{Title: title, Body: list.view, Apply: list.save}, nil
	})
}

func (l *agentModelList) view(c *ui.Context) {
	widgets.SheetSwitch(c, "自动显示新增的网关模型", !l.only, false, func(on bool) { l.only = !on })
	widgets.Rule(c)
	widgets.Row(c, 54).Gap(7).Children(func() {
		search := widgets.Flex(widgets.SearchField(c, "搜索模型列表", &l.query, "搜索名称、ID、供应商或路由组")).Label(i18n.T("搜索模型列表"))
		search.OnChange(l.filter)
		if l.focusSearch || c.Shortcut(ui.Cmd, ui.KeyF) {
			l.focusSearch = false
			search.Focus()
		}
		if l.query != "" {
			clear := func() {
				l.query = ""
				l.filter()
				l.focusSearch = true
			}
			search.OnShortcut(0, ui.KeyEscape, clear)
			widgets.Quick(c, "close", "清除列表搜索", clear)
		}
		widgets.Tip(c, widgets.Button(c, "全选", false, func() { l.selectMatching(true) }), "选中搜索结果").Disabled(len(l.filtered) == 0)
		widgets.Tip(c, widgets.Button(c, "全不选", false, func() { l.selectMatching(false) }), "取消选中搜索结果").Disabled(len(l.filtered) == 0)
	})
	widgets.Row(c, 32).Gap(8).Children(func() {
		widgets.Label(c, fmt.Sprintf("显示 %d / %d", l.selected, len(l.models)), 13, widgets.Ink).FontWeight(600)
		ui.Spacer(c)
		widgets.Label(c, "隐藏后仍可按模型 ID 请求", 13, widgets.Body)
		widgets.Quick(c, "refresh", "恢复默认模型顺序", func() {
			copy(l.order, l.natural)
			l.reset, l.moved = true, false
			l.filter()
		}).Disabled(l.reset || !l.moved && len(l.original.Order) == 0)
	})
	widgets.Rule(c)
	if len(l.filtered) == 0 {
		widgets.Empty(c, "没有匹配的网关模型")
		return
	}
	_, height := c.Size()
	l.rows.Reorder = nil
	if l.query == "" {
		l.rows.Reorder = func(rows []int, before int) {
			if len(rows) == 1 {
				l.move(rows[0], before)
			}
		}
	}
	ui.List(c.Key("网关模型顺序"), &l.rows, len(l.filtered), func(i int) {
		index := l.filtered[i]
		m := &l.models[index]
		widgets.Row(c.Key(m.ID), 49).Gap(6).PaddingX(3).Children(func() {
			if l.query == "" {
				dragHandle(c, m.ID)
			}
			on := m.selected && !m.locked
			ui.Checkbox(c.Key("选中"), &on, "").Label(i18n.T("列出") + " " + m.ID).Disabled(m.locked).OnChange(func() { l.selectModel(m, on) })
			name := widgets.MagpieCaption(m.Name)
			tip := name
			if name != m.ID {
				tip += "\n" + m.ID
			}
			widgets.Tip(c, widgets.Flex(widgets.TextAction(c, "切换列表模型 "+m.ID, func() {
				l.selectModel(m, !m.selected)
			})).Height(45).Gap(7).Disabled(m.locked), tip).Children(func() {
				if m.provider != "" {
					widgets.Brand(c, m.provider, m.icon, 21)
				} else {
					widgets.Icon(c, "路由组", 19, widgets.Body)
				}
				widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
					widgets.RawLabel(c, name, 14, widgets.Ink).FontWeight(600).TruncateMiddle()
					if name != m.ID {
						widgets.RawLabel(c, m.ID, 12, widgets.Body).TruncateMiddle()
					}
				})
				source := widgets.MagpieCaption(m.Note)
				hint := source
				if m.locked {
					source, hint = "全局隐藏", "已对所有 Agent 隐藏，可在 Agent 页的「全局模型显隐」中恢复"
				}
				widgets.Tip(c, widgets.Label(c, source, 13, widgets.Body).MaxWidthPercent(35).TruncateMiddle(), hint)
			})
			widgets.Tip(c, widgets.IconAction(c, "up", "模型移到首位 "+m.ID, func() {
				l.move(slices.Index(l.order, index), 0)
				l.rows.ScrollTo(0, ui.Start)
			}).Disabled(l.order[0] == index), "移到列表首位")
		})
		widgets.Rule(c)
	}).PaddingRight(widgets.ScrollGutter).FillWidth().Height(min(float32(len(l.filtered))*50, max(100, height-300)))
}
