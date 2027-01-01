package connections

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type globalAgentModel struct {
	widgets.Item
	provider, icon, usedBy string
	hidden                 bool
}

type globalAgentModels struct {
	models    []globalAgentModel
	hidden    int
	restore   bool
	query     string
	focus     bool
	selected  map[string]bool
	filtered  []int
	available int
	rows      ui.ListState
}

// Match Magpie gui.usedBy: a catalog ID, a client-specific prefix on
// that ID or the agent's own bare account model. Keep only the first
// matching agent's name. Agent field values never go to the UI.
func (m *globalAgentModel) protect(a *agent.Agent, values map[string]string, owner, model string) {
	if m.usedBy != "" || m.hidden {
		return
	}
	for _, v := range values {
		if v == "" {
			continue
		}
		prefix, matches := strings.CutSuffix(v, m.ID)
		if matches && (prefix == "" || strings.HasSuffix(prefix, "/")) || v == model && owner != "" && owner == a.ListsFor() {
			m.usedBy = widgets.Fallback(a.Name, a.ID)
			return
		}
	}
}

type detectAgents func() ([]*agent.Agent, error)

func readGlobalAgentModels(ctx context.Context, detect detectAgents) (*globalAgentModels, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	defer filememo.Hold()()
	defer provider.Hold()()
	if err := provider.FileError(); err != nil {
		return nil, err
	}
	cfg, err := settings.RefChecked()
	if err != nil {
		return nil, err
	}
	detected, err := detect()
	if err != nil {
		return nil, errors.New("部分 Agent 尚未完成检测，暂时无法确认在用模型。请稍后重新打开。")
	}
	values := make([]map[string]string, len(detected))
	for i, a := range detected {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		values[i] = a.Values()
	}
	off := provider.AgentsOff()
	list := &globalAgentModels{selected: make(map[string]bool)}
	seen := make(map[string]bool)
	for _, e := range provider.Served() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if e.Group != "" || e.Provider == nil || e.ID == "" || seen[e.ID] || provider.IsGroupRef(e.ID) || strings.HasPrefix(e.ID, provider.AutoPrefix) {
			continue
		}
		seen[e.ID] = true
		m := globalAgentModel{Item: catalogItem(e), provider: e.Provider.ID, icon: e.Provider.Icon, hidden: off[e.ID]}
		m.Name = widgets.Fallback(e.Shown(cfg), m.Name)
		owner := ""
		if e.Provider.Account != nil {
			owner = e.Provider.Account.Agent
		}
		for i, a := range detected {
			m.protect(a, values[i], owner, e.Model)
		}
		if m.hidden {
			list.hidden++
		}
		list.models = append(list.models, m)
	}
	list.restore = list.hidden != 0 && list.hidden == len(list.models)
	return list, ctx.Err()
}

func (l *globalAgentModels) filter() {
	l.filtered = l.filtered[:0]
	l.available = 0
	for i, m := range l.models {
		if m.hidden == l.restore && widgets.Matches(l.query, m.Name, m.ID, m.Note, m.usedBy) {
			l.filtered = append(l.filtered, i)
			if m.usedBy == "" {
				l.available++
			}
		}
	}
	l.rows.ScrollTo(0, ui.Start)
}

func (l *globalAgentModels) choose(m globalAgentModel, on bool) {
	if m.usedBy != "" || m.hidden != l.restore {
		return
	}
	if on {
		l.selected[m.ID] = true
	} else {
		delete(l.selected, m.ID)
	}
}

func (l *globalAgentModels) save(ctx context.Context, detect detectAgents) (string, error) {
	if len(l.selected) == 0 {
		return "", errors.New("请先选择模型")
	}
	latest, err := readGlobalAgentModels(ctx, detect)
	if err != nil {
		return "", err
	}
	if !slices.Equal(latest.models, l.models) {
		return "", core.ErrChanged
	}
	ids := make([]string, 0, len(l.selected))
	for _, m := range latest.models {
		if l.selected[m.ID] && m.hidden == l.restore && m.usedBy == "" {
			ids = append(ids, m.ID)
		}
	}
	if len(ids) != len(l.selected) {
		return "", core.ErrChanged
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// One batch per action. Preserve other agents' picks and off-catalog IDs.
	return "", provider.SetAgentsOff(ids, !l.restore)
}

func (d *Manager) EditGlobalAgentModels() {
	const title = "全局模型显隐"
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		list, err := readGlobalAgentModels(ctx, agent.DetectedKnown)
		if err != nil {
			return nil, err
		}
		return list.sheet(agent.DetectedKnown), nil
	})
}

func (l *globalAgentModels) sheet(detect detectAgents) *core.Sheet {
	s := &core.Sheet{Title: "全局模型显隐", Width: 574, Back: true, Dirty: func() bool { return len(l.selected) != 0 }, Validate: func() string {
		if len(l.selected) == 0 {
			return "请选择模型"
		}
		return ""
	}, Apply: func(ctx context.Context) (string, error) { return l.save(ctx, detect) }}
	mode := ""
	switchMode := func(next string) {
		if len(l.selected) != 0 {
			return
		}
		mode, l.restore = next, next == "restore"
		s.Submit, s.Saved = "隐藏所选", "已对所有 Agent 隐藏所选模型"
		if l.restore {
			s.Submit, s.Saved = "恢复所选", "已解除所选模型的全局隐藏"
		}
		l.filter()
	}
	if l.restore {
		mode = "restore"
	}
	switchMode(mode)
	options := []widgets.NamedValue{{Name: "隐藏模型"}, {Name: "恢复显示", Value: "restore"}}
	s.Body = func(c *ui.Context) {
		widgets.Row(c, 35).Gap(8).Children(func() {
			tabs := widgets.ChoiceBar(c, "全局操作", mode, options, len(l.selected) != 0, switchMode)
			if len(l.selected) != 0 {
				widgets.Tip(c, tabs, "清空选择后可以切换操作")
			}
			ui.Spacer(c)
			widgets.Label(c, fmt.Sprintf("已隐藏 %d", l.hidden), 13, widgets.Body)
		})
		if l.restore {
			providerHint(c, "解除全局隐藏后，各 Agent 仍按自己的模型列表和供应商授权显示。")
		} else {
			providerHint(c, "从所有 Agent 的模型列表中隐藏，保留按 ID 调用和路由组转发。正在使用的模型会保留。")
		}
		widgets.Row(c, 48).Gap(6).Children(func() {
			search := widgets.Flex(widgets.SearchField(c, "搜索全局模型", &l.query, "搜索模型、供应商或 Agent")).Label(i18n.T("搜索全局模型"))
			search.OnChange(l.filter)
			if l.focus || c.Shortcut(ui.Cmd, ui.KeyF) {
				l.focus = false
				search.Focus()
			}
			if l.query != "" {
				reset := func() { l.query = ""; l.filter(); l.focus = true }
				search.OnShortcut(0, ui.KeyEscape, reset)
				widgets.Quick(c, "close", "清除全局模型搜索", reset)
			}
		})
		widgets.Row(c, 37).Gap(6).Children(func() {
			widgets.Flex(widgets.Label(c, fmt.Sprintf("已选 %d 个，匹配 %d 个", len(l.selected), len(l.filtered)), 13, widgets.Ink)).FontWeight(600)
			widgets.Tip(c, widgets.Button(c, "全选结果", false, func() {
				for _, i := range l.filtered {
					l.choose(l.models[i], true)
				}
			}).Disabled(l.available == 0), fmt.Sprintf("选中匹配结果中可操作的 %d 个模型", l.available))
			widgets.Button(c, "清空", false, func() { clear(l.selected) }).Disabled(len(l.selected) == 0)
		})
		widgets.Rule(c)
		if len(l.filtered) == 0 {
			if l.query == "" && l.restore {
				widgets.Empty(c, "没有全局隐藏的模型")
			} else {
				widgets.Empty(c, "没有匹配的模型")
			}
			return
		}
		_, height := c.Size()
		ui.List(c.Key("全局模型"), &l.rows, len(l.filtered), func(i int) {
			l.row(c, l.models[l.filtered[i]])
		}).PaddingRight(widgets.ScrollGutter).FillWidth().Height(min(float32(len(l.filtered))*54, max(120, height-388)))
	}
	return s
}

func (l *globalAgentModels) row(c *ui.Context, m globalAgentModel) {
	locked := m.usedBy != ""
	widgets.Row(c.Key(m.ID), 53).Gap(7).PaddingX(2).Children(func() {
		on := l.selected[m.ID]
		ui.Checkbox(c.Key("选择"), &on, "").Disabled(locked).Label(i18n.T("选择全局模型") + " " + m.ID).OnChange(func() { l.choose(m, on) })
		hint := m.Name + "\n" + m.ID + "\n" + m.Note
		if locked {
			hint += "\n" + m.usedBy + " 正在使用"
		}
		widgets.Tip(c, widgets.Flex(widgets.TextAction(c, "切换全局模型 "+m.ID, func() { l.choose(m, !on) })).Height(48).Gap(7).Disabled(locked), hint).Children(func() {
			widgets.Brand(c, m.provider, m.icon, 21)
			widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
				widgets.RawLabel(c, m.Name, 14, widgets.Ink).FontWeight(600).TruncateMiddle()
				widgets.RawLabel(c, m.ID, 12, widgets.Body).TruncateMiddle()
			})
			label := m.Note
			if locked {
				label = widgets.MagpieCaption(m.usedBy) + " 在用"
			}
			widgets.Label(c, label, 13, widgets.Body).MaxWidthPercent(38).TruncateMiddle()
		})
	})
	widgets.Rule(c)
}
