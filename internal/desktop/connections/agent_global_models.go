package connections

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type globalAgentModel struct {
	widgets.Item
	provider, icon, usedBy, group, model, window string
	hidden, grouped, unlisted                    bool
}

func (m globalAgentModel) writable() bool {
	return m.group == "" && m.usedBy == "" && (m.hidden || !m.unlisted)
}
func (m globalAgentModel) listed() bool { return !m.hidden && !m.unlisted }

type globalAgentModels struct {
	models      []globalAgentModel
	hidden      int
	restore     bool
	query, mode string
	focus       bool
	selected    map[string]bool
	filtered    []int
	rows        ui.ListState
}

// Match Magpie gui.usedBy. Read all fields, including subagent models,
// but never retain field values in the view or send them to search.
func (m *globalAgentModel) protect(a *agent.Agent, values map[string]string, owner, model string) {
	if m.usedBy == "" && !m.hidden && modelInUse(values, m.ID, model, owner, a.ListsFor()) {
		m.usedBy = widgets.Fallback(a.Name, a.ID)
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
	list := &globalAgentModels{}
	unlisted := map[string]bool{}
	for _, e := range provider.Unlisted() {
		unlisted[e.ID] = true
	}
	served := provider.Served()
	groups := map[string]bool{}
	for _, e := range served {
		if e.Group != "" {
			groups[provider.GroupPrefix+e.Group] = true
		}
	}
	members := provider.MemberGroups()
	seen := make(map[string]bool)
	for _, e := range served {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if e.Provider == nil || e.ID == "" || seen[e.ID] {
			continue
		}
		seen[e.ID] = true
		m := globalAgentModel{Item: catalogItem(e), window: widgets.ContextWindow(e.Context), group: e.Group}
		m.Name = widgets.Fallback(e.Shown(cfg), m.Name)
		owner := ""
		if e.Group == "" {
			if provider.IsGroupRef(e.ID) || strings.HasPrefix(e.ID, provider.AutoPrefix) {
				continue
			}
			m.provider, m.icon, m.model = e.Provider.ID, e.Provider.Icon, e.Model
			m.hidden, m.unlisted = off[e.ID], unlisted[e.ID]
			if e.Provider.Account != nil {
				owner = e.Provider.Account.Agent
			}
			if slices.ContainsFunc(members[e.ID], func(id string) bool { return groups[id] }) {
				m.grouped = true
			}
		} else if strings.HasPrefix(e.ID, provider.AutoPrefix) {
			m.Note = "自动路由组"
		}
		for i, a := range detected {
			m.protect(a, values[i], owner, e.Model)
		}
		if !m.listed() {
			list.hidden++
		}
		list.models = append(list.models, m)
	}
	list.rebuild()
	return list, ctx.Err()
}

func (l *globalAgentModels) filter() {
	l.rebuild()
	l.rows.ScrollTo(0, ui.Start)
}
func (l *globalAgentModels) rebuild() {
	l.filtered = l.filtered[:0]
	for i, m := range l.models {
		if (l.mode == "" || (l.mode == "shown") == m.listed()) && widgets.Matches(l.query, m.Name, m.ID, m.Note, m.usedBy, m.model, m.provider) {
			l.filtered = append(l.filtered, i)
		}
	}
}

// Only change the matching, editable IDs. The fresh read in save rejects a
// stale batch if another window changed picks, membership or active models.
func (l *globalAgentModels) batch(indices []int, restore, grouped bool) *globalAgentModels {
	next := &globalAgentModels{models: l.models, restore: restore, selected: map[string]bool{}}
	for _, i := range indices {
		m := l.models[i]
		if m.writable() && m.hidden == restore && (!grouped || m.grouped) {
			next.selected[m.ID] = true
		}
	}
	return next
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
		if l.selected[m.ID] && m.hidden == l.restore && m.writable() {
			ids = append(ids, m.ID)
		}
	}
	if len(ids) != len(l.selected) {
		return "", core.ErrChanged
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return "", provider.SetAgentsOff(ids, !l.restore)
}

func (d *Manager) EditGlobalAgentModels() { d.OpenGatewayModels("") }
