package connections

import (
	"cmp"
	"context"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type agentModel struct {
	widgets.Item
	provider, icon, maker, makerIcon string
	window                           int
	released, runBy, runIcon         string
	server, remoteRoute              bool
	version                          catalog.Family
	// Kept entries are allowed but excluded by this agent's family filter.
	// Remember its original pick even if a global hide or filter masks it.
	kept, prior, selected, locked, inUse bool
	scope                                string
	names                                []string
}

func (m agentModel) shown() bool { return m.selected && !m.locked }
func (m agentModel) fixed() bool { return m.locked || m.inUse && m.selected }

type modelSection struct {
	id, name, icon        string
	rank                  int
	indices               []int
	on, editable, checked int
}

type omittedProvider struct {
	id, name, icon, reason, models string
}

type agentModelList struct {
	agentListSnapshot
	id, client, path     string
	joined, native       bool
	only, own, ownHidden bool
	menuLimit            int
	models               []agentModel
	selected             int
	order                []int
	moved, reset         bool

	query, mode, by, section string
	focusRow, confirm        string
	confirmUntil             time.Time
	focusSearch              bool
	filtered                 []int
	groups                   []modelSection
	all                      modelSection
	omitted                  []omittedProvider
	groupRows                []int
	folded, held             map[string]bool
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
	id := strings.ToLower(strings.TrimSpace(a.listID))
	snapshot := agentListAt(cfg, id)
	list := &agentModelList{by: widgets.AgentModelGrouping(), id: id, client: a.ID, path: a.path, agentListSnapshot: snapshot, only: snapshot.original.Only,
		joined: a.joined, native: a.native, ownHidden: provider.OwnModelsLeftOut(id), folded: map[string]bool{}}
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
		m.window = e.Context
		m.kept, m.prior, m.locked = i >= n, !off(e.ID), global[e.ID]
		m.selected = m.prior && !m.kept
		if m.kept {
			m.names = e.Names()
		}
		owner := ""
		m.scope = e.Group
		if e.Group == "" {
			m.provider, m.icon = e.Provider.ID, e.Provider.Icon
			m.scope = m.provider
			if e.Provider.Account != nil {
				owner = e.Provider.Account.Agent
			}
			if p := provider.Preset(e.Provider.Preset); p != nil {
				m.server = p.Kind == provider.KindLocal || p.Kind == provider.KindRemote
			}
			m.remoteRoute = e.RemoteGroup()
			if icon := e.LocalServer(); icon != "" && e.Provider.IsRemoteMagpie() {
				m.runBy, m.runIcon = cmp.Or(e.ByShown, e.By, icon), icon
			}
			if !m.remoteRoute {
				m.released = e.ReleaseDate()
				m.makerIcon = agent.ModelIcon(e.Model)
				if m.makerIcon == "" {
					m.makerIcon = agent.ModelIcon(e.Name)
				}
				m.maker = modelMakerName(m.makerIcon)
				if m.maker != "" && !m.server && len(list.original.Order) == 0 {
					m.version = modelVersion(m.Name, e.Model)
				}
			}
		}
		for _, v := range values {
			if modelInUse(v, e.ID, e.Model, owner, id) {
				m.inUse = true
				break
			}
		}
	}
	list.omitted = omittedProviders(id, list.models)
	list.filter()
	list.rows.KeepOffset = true
	return list, ctx.Err()
}

// These sources have no selectable rows. Keep them separate from models so
// implicit or explicit picks never include them. In particular, a source
// restricted to other clients never contributes any of its model names.
func omittedProviders(id string, models []agentModel) []omittedProvider {
	shown := map[string]bool{}
	for _, m := range models {
		shown[m.provider] = true
	}
	barred := provider.BarredFor(id)
	grouped := map[string][]string{}
	for _, e := range provider.UnlistedFor(id) {
		if e.Provider == nil || shown[e.Provider.ID] || slices.Contains(barred, e.Provider.ID) {
			continue
		}
		pid := e.Provider.ID
		grouped[pid] = append(grouped[pid], e.ID, e.Name, e.Model)
	}
	var out []omittedProvider
	for _, p := range provider.All() {
		if p.Hidden || p.Forgot || shown[p.ID] {
			continue
		}
		o := omittedProvider{id: p.ID, name: p.Shown(), icon: p.Icon}
		switch {
		case p.Off:
			o.reason = "已停用"
		case p.ServesNone():
			o.reason = "仅看用量"
		case slices.Contains(barred, p.ID):
			o.reason = "尚未授权"
		case len(grouped[p.ID]) > 0:
			o.reason, o.models = "仅通过路由组", strings.Join(grouped[p.ID], "\n")
		default:
			continue
		}
		out = append(out, o)
	}
	return out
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
	l.confirm = ""
	l.rebuild()
	l.rows.ScrollTo(0, ui.Start)
	l.rail.ScrollTo(0, ui.Start)
}

// Stable section keys keep servers and similarly named makers distinct.
// The order here only affects browsing, never a client's saved model order.
func (m agentModel) section(by string) modelSection {
	switch {
	case m.provider == "":
		return modelSection{id: "routes", name: "路由组"}
	case m.remoteRoute:
		return modelSection{id: "routes/" + m.provider, name: i18n.T("路由组") + " · " + m.Note, icon: m.icon, rank: 1}
	case m.runBy != "":
		return modelSection{id: "server/" + m.provider + "/" + m.runBy, name: m.runBy + " · " + m.Note, icon: m.runIcon, rank: 3}
	case by == "maker" && !m.server:
		return modelSection{id: "m/" + m.maker, name: cmp.Or(m.maker, "其他"), icon: m.makerIcon, rank: 4 + modelMakerRank(m.makerIcon)}
	default:
		return modelSection{id: "p/" + m.provider, name: m.Note, icon: m.icon, rank: 2}
	}
}

func (g *modelSection) add(i int, m agentModel) {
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

func (l *agentModelList) rebuild() {
	l.filtered, l.groupRows = l.filtered[:0], l.groupRows[:0]
	l.groups = nil
	l.all = modelSection{name: "全部", indices: l.all.indices[:0]}
	l.selected = 0
	at := map[string]int{}
	for _, i := range l.order {
		m := l.models[i]
		if m.shown() {
			l.selected++
		}
		if l.mode != "" && !m.shown() && !(l.mode == "shown" && l.held[m.ID]) {
			continue
		}
		g := m.section(l.by)
		if !modelMatches(l.query, m.Name, m.ID, m.Note, m.maker, m.runBy, g.name) {
			continue
		}
		if l.mode == "order" {
			l.filtered = append(l.filtered, i)
			continue
		}
		pos, ok := at[g.id]
		if !ok {
			pos = len(l.groups)
			at[g.id] = pos
			l.groups = append(l.groups, g)
		}
		l.groups[pos].add(i, m)
		l.all.add(i, m)
	}
	if l.mode == "order" {
		return
	}
	if _, ok := at[l.section]; !ok && l.query == "" {
		l.section = ""
	}
	slices.SortStableFunc(l.groups, func(a, b modelSection) int { return a.rank - b.rank })
	// A long provider starts collapsed only when there are other providers
	// to browse. Never fold a current model away or hide search matches.
	providers := 0
	for _, g := range l.groups {
		if g.rank >= 2 {
			providers++
		}
	}
	for i, g := range l.groups {
		if _, set := l.folded[g.id]; !set && l.mode == "" && l.query == "" && providers > 1 && len(g.indices) > 8 {
			l.folded[g.id] = !slices.ContainsFunc(g.indices, func(i int) bool { return l.models[i].inUse })
		}
		if l.section != "" && l.section != g.id && l.query == "" {
			continue
		}
		if len(l.original.Order) == 0 && g.rank >= 2 {
			l.sortSection(g)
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
	if l.by == "" && l.mode == "" && (l.section == "" || l.query != "") {
		for i, o := range l.omitted {
			if modelMatches(l.query, o.name, o.id, o.reason, o.models) {
				l.groupRows = append(l.groupRows, -len(l.groups)-i-1)
			}
		}
	}
}

func (l *agentModelList) sortSection(g modelSection) {
	if g.id == "m/" {
		compare := modelNameOrder()
		slices.SortStableFunc(g.indices, func(a, b int) int { return compare(l.models[a].Name, l.models[b].Name) })
		return
	}
	slices.SortStableFunc(g.indices, func(a, b int) int {
		x, y := l.models[a], l.models[b]
		if date := cmp.Compare(y.released, x.released); date != 0 || g.rank < 4 {
			return date
		}
		return compareModelVersion(x.version, y.version)
	})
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
	if next.Visible != nil {
		names := slices.Clone(*next.Visible)
		for _, m := range l.models {
			if m.kept && m.selected && !slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, m.scope) }) {
				names = append(names, m.scope)
			}
		}
		if len(names) > len(*next.Visible) {
			// A source's ID may also name another provider's family or a
			// routing group. Use the same aliases and case folding as Shows.
			next.Visible = nil
			for _, m := range l.models {
				if !m.kept {
					continue
				}
				for _, name := range m.names {
					if slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, name) }) {
						widen[m.ID] = true
						break
					}
				}
				if !widen[m.ID] {
					next.Visible = &names
				}
			}
		}
	}
	var ids []string
	listed := make(map[string]bool, len(l.models))
	for _, m := range l.models {
		listed[m.ID] = true
		on := m.selected
		if m.locked || m.kept && !widen[m.ID] {
			on = m.prior
		} else if m.kept && m.inUse {
			on = true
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
	now, err := readAgentModelsFor(ctx, AgentInfo{ID: l.client, listID: l.id, path: l.path, joined: l.joined, native: l.native})
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(now.agentListSnapshot, l.agentListSnapshot) || len(now.models) != len(l.models) {
		return nil, core.ErrChanged
	}
	for i, m := range l.models {
		live := now.models[i]
		if live.ID != m.ID || live.kept != m.kept || live.scope != m.scope || live.locked != m.locked ||
			!slices.Equal(live.names, m.names) || live.inUse != m.inUse || live.fixed() && live.selected != m.selected {
			return nil, core.ErrChanged
		}
	}
	return now, ctx.Err()
}

func (l *agentModelList) save(ctx context.Context) (string, error) {
	return "", l.saveWithSnapshot(ctx, nil)
}

func (l *agentModelList) saveWithSnapshot(ctx context.Context, after *agentListSnapshot) error {
	if _, err := l.live(ctx); err != nil {
		return err
	}
	next := l.nextList()
	if err := ctx.Err(); err != nil {
		return err
	}
	return l.saveList(ctx, next, func(value provider.ModelList) error {
		slices.Sort(value.Picked)
		slices.Sort(value.Hidden)
		value.Picked = slices.Compact(value.Picked)
		value.Hidden = slices.Compact(value.Hidden)
		return l.writeList(ctx, value, after)
	})
}

// RestorePickerGroup only changes this agent's list. Rebuilding the list
// here excludes unavailable groups and ones this agent may no longer use.
func (a AgentInfo) RestorePickerGroup(ref string) error {
	_, err := a.RestorePickerGroupWithUndo(ref)
	return err
}

// The picker can still fail to save the model after restoring a group.
// Roll back only the list fields changed here, never a newer edit.
func (a AgentInfo) RestorePickerGroupWithUndo(ref string) (func() error, error) {
	if _, err := a.checkedConnection(); err != nil {
		return nil, err
	}
	ctx := context.Background()
	l, err := readAgentModelsFor(ctx, a)
	if err != nil {
		return nil, err
	}
	for i := range l.models {
		m := &l.models[i]
		if m.ID == ref && m.provider == "" && m.scope != "" && !m.locked && !m.shown() {
			l.selectModel(m, true)
			var after agentListSnapshot
			if err := l.saveWithSnapshot(ctx, &after); err != nil {
				return nil, err
			}
			old := l.original
			expected := &agentModelList{id: l.id, agentListSnapshot: after}
			return func() error {
				if _, err := a.checkedConnection(); err != nil {
					return err
				}
				return expected.writeList(ctx, old, nil)
			}, nil
		}
	}
	return nil, core.ErrChanged
}
