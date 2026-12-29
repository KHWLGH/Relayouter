package core

import (
	"slices"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func (d *Runtime) Base() stats.Query { return stats.Query{Period: d.Query.Period} }

func (d *Runtime) CountTokens(all, in, out int) int {
	if d.Options.WithCache {
		return all
	}
	return in + out
}

// Keep display names separate from IDs in the ledger and its filters.
// ClientAgents maps the name recorded by the gateway to its owner.
type usageClients struct {
	Names   map[string]string
	Icons   map[string]string
	Choices []widgets.NamedValue
	Counted map[string][]string
	Looks   map[string]settings.ClientLook
}

func ClientNames(set *settings.Settings) usageClients {
	v := usageClients{Names: map[string]string{}, Icons: map[string]string{}, Counted: map[string][]string{}, Looks: set.ClientLooks}
	for _, a := range agent.Clients() {
		if a.ID == "" || a.ID == "magpie" || v.Names[a.ID] != "" {
			continue
		}
		name := widgets.Fallback(a.Name, a.ID)
		v.Names[a.ID] = name
		v.Icons[a.ID] = a.Icon
		v.Choices = append(v.Choices, widgets.NamedValue{Value: a.ID, Name: name})
	}
	for client, look := range set.ClientLooks {
		if look.Icon != "" {
			v.Icons[client] = look.Icon
		}
		if v.Names[client] == "" {
			v.Names[client] = look.Name
		}
	}
	for client, as := range set.ClientAgents {
		v.Counted[as] = append(v.Counted[as], client)
	}
	for _, names := range v.Counted {
		slices.Sort(names)
	}
	return v
}
