package connections

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type globalAgentModel struct {
	widgets.Item
	provider, icon, usedBy, group, model string
	kind, title                          string
	efforts, members, sources            string
	window, output                       int
	images, video, audio                 bool
	hidden, grouped, unlisted            bool
}

func (m globalAgentModel) writable() bool {
	return m.kind == "" && m.group == "" && m.usedBy == "" && (m.hidden || !m.unlisted)
}
func (m globalAgentModel) listed() bool { return !m.hidden && !m.unlisted }

type globalAgentModels struct {
	original     []string
	agents       map[string]agentListSnapshot
	folded       map[string]bool
	sections     []gatewayModelSection
	display      []int
	models       []globalAgentModel
	hidden       int
	total, shown int
	kind         string
	kinds        []widgets.NamedValue
	copyIDs      []string
	restore      bool
	query, mode  string
	focus, exact bool
	selected     map[string]bool
	filtered     []int
	rows         ui.ListState
}

type gatewayModelSection struct {
	first, shown, size int
}

// Match Magpie gui.usedBy. Read all fields, including subagent models,
// but never retain field values in the view or send them to search.
func (m *globalAgentModel) protect(a *agent.Agent, values map[string]string, owner, model string) {
	if !m.hidden && modelInUse(values, m.ID, model, owner, a.ListsFor()) {
		name := widgets.Fallback(a.Name, a.ID)
		if m.usedBy == "" {
			m.usedBy = name
		} else if !slices.Contains(strings.Split(m.usedBy, " · "), name) {
			m.usedBy += " · " + name
		}
	}
}

func (m *globalAgentModel) describe(e provider.Entry) {
	if !e.Reasonless {
		m.efforts = strings.Join(e.Efforts, " / ")
	}
	m.window, m.output = e.Context, e.PublishedOutput()
	m.images = e.Images
	m.video, m.audio = slices.Contains(e.Inputs, "video"), slices.Contains(e.Inputs, "audio")
}

func (m *globalAgentModel) addMembers(members []provider.Member) {
	seen := map[string]bool{}
	var ids, sources []string
	for _, member := range members {
		ref := member.Provider.ID + "/" + member.Model
		if !seen[ref] {
			seen[ref] = true
			ids = append(ids, ref)
		}
		if !seen[member.Provider.ID] {
			seen[member.Provider.ID] = true
			sources = append(sources, member.Provider.Shown())
		}
	}
	m.members, m.sources = strings.Join(ids, "\n"), strings.Join(sources, " · ")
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
	list := &globalAgentModels{folded: map[string]bool{}, original: cfg.HiddenModels[provider.EveryAgent]}
	unlisted := map[string]bool{}
	for _, e := range provider.Unlisted() {
		unlisted[e.ID] = true
	}
	if len(unlisted) > 0 {
		// HideGrouped is evaluated per list. A member is selectable on
		// its own when a client cannot see the corresponding route.
		list.agents = map[string]agentListSnapshot{}
		for _, a := range detected {
			id := a.ListsFor()
			if _, seen := list.agents[id]; seen {
				continue
			}
			list.agents[id] = agentListAt(cfg, id)
			listed, _ := provider.ListedFor(id)
			for _, e := range listed {
				delete(unlisted, e.ID)
			}
		}
	}
	served := provider.Served()
	groups := map[string]bool{}
	for _, e := range served {
		if e.Group != "" {
			groups[provider.GroupPrefix+e.Group] = true
		}
	}
	members := provider.MemberGroups()
	findGroup := provider.GroupFinder()
	seen := make(map[string]bool)
	for _, e := range served {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if e.Provider == nil || e.ID == "" || seen[e.ID] {
			continue
		}
		seen[e.ID] = true
		m := globalAgentModel{Item: catalogItem(e), group: e.Group}
		m.Name = widgets.Fallback(e.Shown(cfg), m.Name)
		m.describe(e)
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
		} else {
			if strings.HasPrefix(e.ID, provider.AutoPrefix) {
				m.Note = "自动路由组"
			}
			if _, group, ok := findGroup(e.ID); ok {
				m.addMembers(group)
			}
		}
		for i, a := range detected {
			m.protect(a, values[i], owner, e.Model)
		}
		if !m.listed() {
			list.hidden++
		}
		list.models = append(list.models, m)
	}
	if err := list.addMedia(ctx); err != nil {
		return nil, err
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
	l.sections, l.display = l.sections[:0], l.display[:0]
	l.copyIDs = l.copyIDs[:0]
	seen := make(map[string]bool, len(l.models))
	for i, m := range l.models {
		if l.kind != "" && l.kind != m.modelKind() {
			continue
		}
		if l.mode != "" && (l.mode == "shown") != m.listed() {
			continue
		}
		// A jump from an Agent or provider should open the requested row
		// alone, even if a group contains it or a sibling ID shares its prefix.
		if l.exact && (l.query != m.ID || m.kind != "") || !l.exact && !modelMatches(l.query, m.Name, m.ID, m.Note, m.usedBy, m.model, m.provider, m.members, m.sources, i18n.T(m.title)) {
			continue
		}
		if !seen[m.ID] {
			l.copyIDs = append(l.copyIDs, m.ID)
			seen[m.ID] = true
		}
		if n := len(l.filtered); n == 0 || m.sectionKey() != l.models[l.filtered[n-1]].sectionKey() {
			l.sections = append(l.sections, gatewayModelSection{first: i})
			l.display = append(l.display, -len(l.sections))
		}
		g := &l.sections[len(l.sections)-1]
		g.size++
		if m.listed() {
			g.shown++
		}
		l.filtered = append(l.filtered, i)
		if !l.canFold(m) || !l.folded[m.sectionKey()] {
			l.display = append(l.display, i)
		}
	}
}

// Only change the matching, editable IDs. The fresh read in save rejects a
// stale batch if another window changed picks, membership or active models.
func (l *globalAgentModels) batch(indices []int, restore, grouped bool) *globalAgentModels {
	next := &globalAgentModels{models: l.models, original: l.original, agents: l.agents, restore: restore, selected: map[string]bool{}}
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
	if !slices.Equal(latest.models, l.models) || !slices.Equal(latest.original, l.original) || !reflect.DeepEqual(latest.agents, l.agents) {
		return "", core.ErrChanged
	}
	return "", l.writeGlobal(ctx)
}

func (l *globalAgentModels) writeGlobal(ctx context.Context) error {
	ids := slices.Clone(l.original)
	n := 0
	for _, m := range l.models {
		if l.selected[m.ID] && m.hidden == l.restore && m.writable() {
			n++
			if !l.restore {
				ids = append(ids, m.ID)
			}
		}
	}
	if n != len(l.selected) || n == 0 {
		return core.ErrChanged
	}
	if l.restore {
		ids = slices.DeleteFunc(ids, func(id string) bool { return l.selected[id] })
	}
	slices.Sort(ids)
	err := settings.Edit(func(s *settings.Settings) error {
		if !slices.Equal(s.HiddenModels[provider.EveryAgent], l.original) {
			return core.ErrChanged
		}
		for id, before := range l.agents {
			if !reflect.DeepEqual(agentListAt(s, id), before) {
				return core.ErrChanged
			}
		}
		putModelIDs(&s.HiddenModels, provider.EveryAgent, ids, len(ids) > 0)
		return ctx.Err()
	})
	if err == nil {
		catalog.Touched()
	}
	return err
}

func (d *Manager) EditGlobalAgentModels() { d.OpenGatewayModels("") }
