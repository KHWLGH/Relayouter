package connections

import (
	"maps"
	"slices"
	"sync/atomic"

	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Only the controls and the two directories see this projection. Keep
// the stale-write checks, recents and settings bound to the real catalog.
type agentChoicePreview struct {
	base    *AgentCatalog
	display AgentCatalog
	failed  atomic.Bool
}

// PrepareAgentChoice stages a visual update on the UI thread and returns
// the write for the worker. A failed write retires it before the next
// frame, even when reading the real configuration takes a while.
func (d *Manager) PrepareAgentChoice(a AgentInfo, f widgets.Item, value string) func() error {
	save := func() error { return a.SaveChoice(f, value) }
	base := d.Agents.Data
	if base == nil || (!isEffort(f.ID) && !a.ModelField(f)) {
		return save
	}
	display, ok := base.Agents[a.ID]
	index := slices.IndexFunc(display.Fields, func(item widgets.Item) bool { return item.ID == f.ID })
	if !ok || index < 0 || display.Fields[index].Note != f.Note {
		return save
	}
	next := &agentChoicePreview{base: base, display: *base}
	next.display.Agents = maps.Clone(base.Agents)
	display.Fields = slices.Clone(display.Fields)
	display.Fields[index].Note = value
	next.display.Agents[a.ID] = display
	d.agentPreview = next
	return func() error {
		err := save()
		next.failed.Store(err != nil)
		return err
	}
}

func (d *Manager) DisplayAgents(catalog *AgentCatalog) *AgentCatalog {
	p := d.agentPreview
	if p == nil {
		return catalog
	}
	if p.base != catalog || p.failed.Load() || !d.Saving && !d.Agents.Busy {
		d.agentPreview = nil
		return catalog
	}
	return &p.display
}
