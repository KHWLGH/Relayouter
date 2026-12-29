package connections

import (
	"context"
	"fmt"
	"reflect"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type agentModel struct {
	widgets.Item
	selected, locked bool
}

type agentModelList struct {
	id       string
	original provider.ModelList
	only     bool
	models   []agentModel
	query    string
	filtered []int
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
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		source := "路由组"
		if e.Group == "" {
			source = e.Provider.Shown()
		}
		list.models = append(list.models, agentModel{
			Item:     widgets.Item{ID: e.ID, Name: widgets.Fallback(e.Name, e.ID), Note: source},
			selected: !off(e.ID), locked: global[e.ID],
		})
	}
	list.filter()
	return list, nil
}

func (l *agentModelList) filter() {
	l.filtered = l.filtered[:0]
	for i, m := range l.models {
		if widgets.Matches(l.query, m.Name, m.ID, m.Note) {
			l.filtered = append(l.filtered, i)
		}
	}
}

func (l *agentModelList) selectMatching(on bool) {
	for _, i := range l.filtered {
		if !l.models[i].locked {
			l.models[i].selected = on
		}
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
	for i, m := range l.models {
		if live := now.models[i]; live.ID != m.ID || live.locked != m.locked {
			return "", core.ErrChanged
		}
		if m.selected == l.only {
			ids = append(ids, m.ID)
		}
	}
	// The single-mode setters keep preferences for temporarily absent
	// providers. Switching mode and changing picks must be one disk write.
	if l.only == l.original.Only {
		if l.only {
			return "", provider.SetPickedModels(l.id, ids)
		}
		return "", provider.SetHiddenModels(l.id, ids)
	}
	next := l.original
	next.Only, next.Picked, next.Hidden = l.only, nil, nil
	if l.only {
		next.Picked = ids
	} else {
		next.Hidden = ids
	}
	_, err = provider.SetModelLists(map[string]provider.ModelList{l.id: next})
	return "", err
}

func (d *Manager) editAgentModels(a AgentInfo) {
	title := "模型列表   /   " + a.Name
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		list, err := readAgentModels(ctx, a.listID)
		if err != nil {
			return nil, err
		}
		return &core.Sheet{Title: title, Body: list.view, Apply: list.save}, nil
	})
}

func (l *agentModelList) view(c *ui.Context) {
	widgets.SwitchRow(c, "自动显示新增的网关模型", !l.only, false, func(on bool) { l.only = !on })
	widgets.Row(c, 54).Gap(7).Children(func() {
		search := widgets.Flex(widgets.SearchField(c, "搜索模型列表", &l.query, "搜索名称、ID、供应商或路由组")).Label("搜索模型列表")
		search.OnChange(l.filter)
		if c.Shortcut(ui.Cmd, ui.KeyF) {
			search.Focus()
		}
		if l.query != "" {
			widgets.Quick(c, "close", "清除列表搜索", func() { l.query = ""; l.filter() })
		}
		widgets.Button(c, "全选", false, func() { l.selectMatching(true) }).Tooltip("选中搜索结果").Disabled(len(l.filtered) == 0)
		widgets.Button(c, "全不选", false, func() { l.selectMatching(false) }).Tooltip("取消选中搜索结果").Disabled(len(l.filtered) == 0)
	})
	selected := 0
	for i := range l.models {
		if l.models[i].selected && !l.models[i].locked {
			selected++
		}
	}
	widgets.Row(c, 32).Gap(8).Children(func() {
		widgets.Label(c, fmt.Sprintf("显示 %d / %d", selected, len(l.models)), 13, widgets.Ink).FontWeight(600)
		ui.Spacer(c)
		widgets.Label(c, "隐藏后仍可按模型 ID 请求", 13, widgets.Body)
	})
	widgets.Rule(c)
	if len(l.filtered) == 0 {
		widgets.Empty(c, "没有匹配的网关模型")
		return
	}
	_, height := c.Size()
	ui.List(c.Key(l.query), nil, len(l.filtered), func(i int) {
		m := &l.models[l.filtered[i]]
		widgets.Row(c.Key(m.ID), 49).Gap(8).PaddingX(6).Children(func() {
			on := m.selected && !m.locked
			ui.Checkbox(c.Key("选中"), &on, "").Label("列出 " + m.ID).Disabled(m.locked).OnChange(func() { m.selected = on })
			widgets.Flex(widgets.Action(c, "切换列表模型 "+m.ID, func() {
				m.selected = !m.selected
			})).Height(45).Gap(10).Disabled(m.locked).Tooltip(m.ID).Children(func() {
				widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
					widgets.Label(c, m.Name, 14, widgets.Ink).FontWeight(600)
					widgets.Label(c, m.ID, 12, widgets.Body)
				})
				source := m.Note
				if m.locked {
					source = "已对所有 Agent 隐藏"
				}
				widgets.Label(c, source, 13, widgets.Body).MaxWidth(153).Tooltip(source)
			})
		})
		widgets.Rule(c)
	}).FillWidth().Height(min(float32(len(l.filtered))*50, max(100, height-300)))
}
