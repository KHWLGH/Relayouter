package connections

import (
	"context"
	"reflect"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type agentModel struct {
	widgets.Item
	provider, icon, maker, makerIcon string
	window                           string
	// Kept entries are allowed but excluded by this agent's family filter.
	// Remember its original pick even if a global hide or filter masks it.
	kept, prior, selected, locked, inUse bool
	scope                                string
}

func (m agentModel) shown() bool { return m.selected && !m.locked }
func (m agentModel) fixed() bool { return m.locked || m.inUse && m.selected }

type modelSection struct {
	id, name, icon        string
	indices               []int
	on, editable, checked int
}

type agentModelList struct {
	id, client, path                         string
	original                                 provider.ModelList
	only, own, ownHidden, joins, tiersHidden bool
	menuLimit                                int
	models                                   []agentModel
	selected                                 int
	order                                    []int
	moved, reset                             bool

	query, mode, by, section string
	focusSearch              bool
	filtered                 []int
	groups                   []modelSection
	groupRows                []int
	folded                   map[string]bool
	rows, rail               ui.ListState
}

func readAgentModels(ctx context.Context, id string) (*agentModelList, error) {
	return readAgentModelsFor(ctx, AgentInfo{listID: id})
}

func readAgentModelsFor(ctx context.Context, a AgentInfo) (*agentModelList, error) {
	defer filememo.Hold()()
	if err := provider.FileError(); err != nil {
		return nil, err
	}
	cfg, err := settings.RefChecked()
	if err != nil {
		return nil, err
	}
	defer provider.Hold()()
	id := a.listID
	current := provider.ModelListOf(id)
	list := &agentModelList{id: id, client: a.ID, path: a.path, original: current, only: current.Only,
		joins: provider.PicksJoin(id), ownHidden: provider.OwnModelsLeftOut(id),
		tiersHidden: provider.PickerTiersHidden(id), folded: map[string]bool{}}
	var values []map[string]string
	if a.ID != "" {
		live, err := a.liveAgent()
		if err != nil {
			return nil, err
		}
		vals := live.Values()
		list.own = list.ownHidden || live.OwnModels(vals)
		values = append(values, vals)
		// WSL twins and named profiles share the same ListsFor key.
		for _, peer := range agent.All() {
			if peer.ID != a.ID && peer.ListsFor() == id && peer.Detected() {
				values = append(values, peer.Values())
			}
		}
		switch a.ID {
		case "codex":
			list.menuLimit = 100
		case "antigravity":
			list.menuLimit = gateway.AntigravityMenuModels()
		case "infinitary":
			list.menuLimit = agent.InfinitaryMaxModels
		}
	}
	// ListedFor excludes providers barred by OnlyAgents from both results.
	entries, kept := provider.ListedFor(id)
	n := len(entries)
	entries = append(entries, kept...)
	off, global := provider.PicksOff(id), provider.AgentsOff()
	list.models = make([]agentModel, len(entries))
	list.order = make([]int, len(entries))
	for i, e := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		list.order[i] = i
		m := &list.models[i]
		m.Item = catalogItem(e)
		m.Name = widgets.Fallback(e.Shown(cfg), m.Name)
		m.window = widgets.ContextWindow(e.Context)
		m.kept, m.prior, m.locked = i >= n, !off(e.ID), global[e.ID]
		m.selected = m.prior && !m.kept
		owner := ""
		m.scope = e.Group
		if e.Group == "" {
			m.provider, m.icon = e.Provider.ID, e.Provider.Icon
			m.scope = m.provider
			if e.Provider.Account != nil {
				owner = e.Provider.Account.Agent
			}
			if !e.RemoteGroup() {
				m.makerIcon = agent.ModelIcon(e.Model)
				if m.makerIcon == "" {
					m.makerIcon = agent.ModelIcon(e.Name)
				}
				m.maker = modelMakerName(m.makerIcon)
			}
		}
		for _, v := range values {
			if modelInUse(v, e.ID, e.Model, owner, id) {
				m.inUse = true
				break
			}
		}
	}
	list.filter()
	list.rows.KeepOffset = true
	return list, ctx.Err()
}

func modelInUse(values map[string]string, ref, model, owner, listID string) bool {
	for _, v := range values {
		v = strings.TrimSuffix(v, "[1m]")
		if v != "" && (v == ref || strings.HasSuffix(v, "/"+ref) || owner != "" && owner == listID && v == model) {
			return true
		}
	}
	return false
}

func (l *agentModelList) filter() {
	l.rebuild()
	l.rows.ScrollTo(0, ui.Start)
	l.rail.ScrollTo(0, ui.Start)
}

func (l *agentModelList) rebuild() {
	l.filtered, l.groupRows = l.filtered[:0], l.groupRows[:0]
	l.groups = nil
	l.selected = 0
	at := map[string]int{}
	for _, i := range l.order {
		m := l.models[i]
		if m.shown() {
			l.selected++
		}
		if l.mode != "" && !m.shown() || !widgets.Matches(l.query, m.Name, m.ID, m.Note, m.maker) {
			continue
		}
		if l.mode == "order" {
			l.filtered = append(l.filtered, i)
			continue
		}
		id, name, icon := "p/"+m.provider, m.Note, m.icon
		if m.provider == "" {
			id = "routes"
		} else if l.by == "maker" && m.maker != "" {
			id, name, icon = "m/"+m.maker, m.maker, m.makerIcon
		}
		pos, ok := at[id]
		if !ok {
			pos = len(l.groups)
			at[id] = pos
			l.groups = append(l.groups, modelSection{id: id, name: name, icon: icon})
		}
		g := &l.groups[pos]
		g.indices = append(g.indices, i)
		if m.shown() {
			g.on++
		}
		if !m.fixed() {
			g.editable++
			if m.selected {
				g.checked++
			}
		}
	}
	if _, ok := at[l.section]; !ok && l.query == "" && l.mode != "order" {
		l.section = ""
	}
	for i, g := range l.groups {
		if l.section != "" && l.section != g.id && l.query == "" {
			continue
		}
		l.filtered = append(l.filtered, g.indices...)
		if len(l.groups) > 1 && (l.section == "" || l.query != "") {
			l.groupRows = append(l.groupRows, -i-1)
			if l.folded[g.id] && l.query == "" {
				continue
			}
		}
		l.groupRows = append(l.groupRows, g.indices...)
	}
}

func (l *agentModelList) move(from, before int) {
	if moveRow(l.order, from, before) {
		l.moved, l.reset = true, false
	}
}

func (l *agentModelList) selectModel(m *agentModel, on bool) {
	if m.fixed() || m.selected == on {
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

// Selecting one of the entries kept by the family filter widens the
// filter to its source, as Magpie's Widen does. Write the filter and the
// individual picks together so siblings never appear between two writes.
func (l *agentModelList) nextList() provider.ModelList {
	next := l.original
	widen := map[string]bool{}
	for _, m := range l.models {
		if m.kept && m.selected {
			widen[m.scope] = true
		}
	}
	if len(widen) > 0 && next.Visible != nil {
		names := slices.Clone(*next.Visible)
		remaining := false
		for _, m := range l.models {
			if !m.kept {
				continue
			}
			if !widen[m.scope] {
				remaining = true
				continue
			}
			if !slices.Contains(names, m.scope) {
				names = append(names, m.scope)
			}
		}
		if remaining {
			next.Visible = &names
		} else {
			next.Visible = nil
		}
	}
	var ids []string
	listed := make(map[string]bool, len(l.models))
	for _, m := range l.models {
		listed[m.ID] = true
		on := m.selected
		if m.locked || m.kept && !widen[m.scope] {
			on = m.prior
		}
		if on == l.only {
			ids = append(ids, m.ID)
		}
	}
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
	if l.moved || l.reset {
		order := make([]string, 0, len(l.order))
		for _, pos := range l.order {
			if !l.models[pos].kept {
				order = append(order, l.models[pos].ID)
			}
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
	return next
}

func (l *agentModelList) live(ctx context.Context) (*agentModelList, error) {
	now, err := readAgentModelsFor(ctx, AgentInfo{ID: l.client, listID: l.id, path: l.path})
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(now.original, l.original) || len(now.models) != len(l.models) {
		return nil, core.ErrChanged
	}
	for i, m := range l.models {
		live := now.models[i]
		if live.ID != m.ID || live.kept != m.kept || live.scope != m.scope || live.locked != m.locked ||
			live.inUse != m.inUse || live.fixed() && live.selected != m.selected {
			return nil, core.ErrChanged
		}
	}
	return now, ctx.Err()
}

func (l *agentModelList) save(ctx context.Context) (string, error) {
	if _, err := l.live(ctx); err != nil {
		return "", err
	}
	next := l.nextList()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return "", l.saveList(ctx, next, func(value provider.ModelList) error {
		_, err := provider.SetModelLists(map[string]provider.ModelList{l.id: value})
		return err
	})
}
