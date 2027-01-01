package connections

import (
	"context"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// MyGo's drop target is the gap before a row. With no selection set, a
// drag moves one row. A drop after the last row uses len(items).
func moveRow[T any](items []T, from, before int) bool {
	if from < 0 || from >= len(items) || before < 0 || before > len(items) {
		return false
	}
	if before > from {
		before--
	}
	if from == before {
		return false
	}
	item := items[from]
	if before < from {
		copy(items[before+1:from+1], items[before:from])
	} else {
		copy(items[from:before], items[from+1:before+1])
	}
	items[before] = item
	return true
}

// Keep the slots of IDs that were not available in this editor. A WSL
// distribution or an upstream provider can come back on the next reload.
func mergeOrder(saved, current []string, reset bool) []string {
	listed := make(map[string]bool, len(current))
	for _, id := range current {
		listed[id] = true
	}
	var out []string
	for _, id := range saved {
		if !listed[id] {
			out = append(out, id)
		} else if !reset && len(current) > 0 {
			out = append(out, current[0])
			current = current[1:]
		}
	}
	if !reset {
		out = append(out, current...)
	}
	return out
}

func dragHandle(c *ui.Context, id string) {
	widgets.Tip(c, ui.Box(c).Label(i18n.T("拖动排序")+" "+id).Size(24, 38).Center().Cursor(ui.CursorGrab), "拖动排序").Children(func() {
		widgets.Icon(c, "grip", 17, widgets.Body)
	})
}

type agentOrder struct {
	source *AgentCatalog
	ids    []string
	hidden map[string]bool
	list   ui.ListState
	moved  bool
	reset  bool
}

func newAgentOrder(cat *AgentCatalog) *agentOrder {
	// Keep hidden rows in their original positions until the editor is
	// closed so that showing one again restores its place in the tray.
	ids, _ := settings.Arrange(settings.Settings{AgentOrder: cat.order}, cat.detected, func(id string) string { return id })
	edit := &agentOrder{source: cat, ids: ids, hidden: make(map[string]bool)}
	for _, id := range cat.hidden {
		edit.hidden[id] = true
	}
	edit.list.Key = func(i int) any { return edit.ids[i] }
	edit.list.KeepOffset = true
	edit.list.Reorder = func(rows []int, before int) {
		if len(rows) == 1 {
			edit.move(rows[0], before)
		}
	}
	return edit
}

func (e *agentOrder) move(from, before int) {
	if moveRow(e.ids, from, before) {
		e.moved, e.reset = true, false
	}
}

func setAgentHidden(s *settings.Settings, id string, hide bool) {
	remove := func(v string) bool { return v == id }
	s.AgentsHidden = slices.DeleteFunc(s.AgentsHidden, remove)
	s.AgentsShown = slices.DeleteFunc(s.AgentsShown, remove)
	if hide {
		s.AgentsHidden = append(s.AgentsHidden, id)
	} else {
		s.AgentsShown = append(s.AgentsShown, id)
	}
}

func (e *agentOrder) save(ctx context.Context) (string, error) {
	return "", settings.Edit(func(s *settings.Settings) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !slices.Equal(s.AgentOrder, e.source.order) || !slices.Equal(s.AgentsHidden, e.source.hidden) || !slices.Equal(s.AgentsShown, e.source.shown) {
			return core.ErrChanged
		}
		if e.moved || e.reset {
			s.AgentOrder = mergeOrder(s.AgentOrder, e.ids, e.reset)
		}
		for _, id := range e.ids {
			if e.hidden[id] != e.source.Agents[id].Hidden {
				setAgentHidden(s, id, e.hidden[id])
			}
		}
		return nil
	})
}

func (d *Manager) EditAgentOrder() {
	edit := newAgentOrder(d.Agents.Data)
	d.Host.PromptSheet(&core.Sheet{
		Title: "排序与显示", Body: edit.view, Apply: edit.save,
		Success: func(string) {
			d.agentMenu.Revealed = ""
			d.Tell("已更新 Agent 列表和托盘")
		},
	})
}

func (e *agentOrder) view(c *ui.Context) {
	widgets.Row(c, 42).Gap(8).Children(func() {
		widgets.Flex(widgets.Label(c, "托盘首页显示前 3 个可切换模型的 Agent", 13, widgets.Body))
		widgets.Button(c, "恢复默认顺序", false, func() {
			e.ids = slices.Clone(e.source.detected)
			e.reset, e.moved = true, false
			e.list.ScrollTo(0, ui.Start)
		}).Disabled(e.reset || !e.moved && len(e.source.order) == 0)
	})
	widgets.Rule(c)
	var home []string
	for _, id := range e.ids {
		if !e.hidden[id] && len(e.source.Agents[id].Options) > 0 {
			home = append(home, id)
			if len(home) == 3 {
				break
			}
		}
	}
	_, height := c.Size()
	ui.List(c.Key("Agent 排序"), &e.list, len(e.ids), func(i int) {
		id := e.ids[i]
		a := e.source.Agents[id]
		widgets.Row(c.Key(id), 53).Gap(8).PaddingX(3).Children(func() {
			dragHandle(c, id)
			widgets.Brand(c, id, a.Icon, 24)
			widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
				name := widgets.MagpieCaption(a.Name)
				widgets.RawTip(c, widgets.RawLabel(c, name, 14, widgets.Ink).FontWeight(600).TruncateMiddle(), name)
				widgets.Row(c, 17).Gap(8).Children(func() {
					status, model := a.connectionStatus(), a.modelLabel()
					widgets.Tip(c, widgets.Label(c, status, 12, widgets.Body).MaxWidthPercent(48), status)
					widgets.Tip(c, widgets.Flex(widgets.Label(c, model, 12, widgets.Body)).TruncateMiddle(), model)
				})
			})
			switch {
			case e.hidden[id]:
				widgets.Label(c, "已隐藏", 13, widgets.Body)
			case slices.Contains(home, id):
				widgets.Icon(c, "tray", 15, widgets.Body)
				widgets.Label(c, "托盘首页", 13, widgets.Ink)
			case len(a.Options) > 0:
				widgets.Label(c, "全部 Agent", 13, widgets.Body)
			}
			widgets.Tip(c, widgets.IconAction(c, "up", "移到首位 "+id, func() {
				e.move(i, 0)
				e.list.ScrollTo(0, ui.Start)
			}).Disabled(i == 0), "移到首位")
			if e.hidden[id] {
				widgets.Tip(c, widgets.IconAction(c, "mask", "显示 Agent "+id, func() { e.hidden[id] = false }), "在列表和托盘中显示")
			} else {
				widgets.Tip(c, widgets.IconAction(c, "reveal", "隐藏 Agent "+id, func() { e.hidden[id] = true }), "从托盘隐藏，移到 Agent 列表末尾")
			}
		})
		widgets.Rule(c)
	}).PaddingRight(widgets.ScrollGutter).FillWidth().Height(min(float32(len(e.ids))*54, max(108, height-225)))
}
