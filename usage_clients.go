package main

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

// Keep display names separate from IDs in the ledger and its filters.
// ClientAgents maps the name recorded by the gateway to its owner.
type usageClients struct {
	names   map[string]string
	choices []namedValue
	counted map[string][]string
	looks   map[string]settings.ClientLook
}

func clientNames(set *settings.Settings) usageClients {
	v := usageClients{names: map[string]string{}, counted: map[string][]string{}, looks: set.ClientLooks}
	for _, a := range agent.Clients() {
		if a.ID == "" || a.ID == "magpie" || v.names[a.ID] != "" {
			continue
		}
		name := fallback(a.Name, a.ID)
		v.names[a.ID] = name
		v.choices = append(v.choices, namedValue{a.ID, name})
	}
	for client, look := range set.ClientLooks {
		if v.names[client] == "" {
			v.names[client] = look.Name
		}
	}
	for client, as := range set.ClientAgents {
		v.counted[as] = append(v.counted[as], client)
	}
	for _, names := range v.counted {
		slices.Sort(names)
	}
	return v
}

func (d *desktop) countAs(client, id string) {
	text := client + " 已恢复单独统计"
	if id != "" {
		text = client + " 已计入 " + fallback(d.clients.names[id], id)
	}
	d.changeAfter(text, func() error {
		return management.Call(d.ctx, "usage/arrange", nil, map[string]any{"count": map[string]string{"client": client, "as": id}}, nil)
	}, func() {
		if id != "" && d.query.Agent != "" {
			values := strings.Split(d.query.Agent, usage.PickSep)
			if pos := slices.Index(values, client); pos >= 0 {
				if slices.Contains(values, id) {
					values = slices.Delete(values, pos, pos+1)
				} else {
					values[pos] = id
				}
				d.query.Agent = strings.Join(values, usage.PickSep)
				d.query.Offset = 0
			}
		}
		d.invalidateUsage()
	})
}

func (d *desktop) renameClient(client string) {
	look := d.clients.looks[client]
	name := look.Name
	d.promptSheet(&sheet{title: "客户端显示名", submit: "保存名称", width: 420, body: func(c *ui.Context) {
		keyValue(c, "客户端", client)
		input(c, "显示名称", "留空恢复原名", &name)
	}, apply: func(ctx context.Context) (string, error) {
		return "", management.Call(ctx, "usage/arrange", nil, map[string]any{"look": map[string]string{"client": client, "name": name, "icon": look.Icon}}, nil)
	}, success: func(string) { d.tell("已更新客户端名称") }})
}

func (d *desktop) clientMenu(m *ui.Menu, id string) {
	if id == "" || strings.HasPrefix(strings.ToLower(id), "magpie") {
		return
	}
	for _, client := range d.clients.counted[id] {
		if m.Item("单独统计 " + client).Chosen() {
			d.countAs(client, "")
		}
	}
	if usage.IsAgent(id) || usage.IsAgent(strings.ToLower(id)) || usage.AgentOf(id) == "magpie" {
		return
	}
	if id != "other" && len(d.clients.choices) > 0 {
		m.Submenu("计入 Agent", func(menu *ui.Menu) {
			for _, it := range d.clients.choices {
				if menu.Item(it.name).ID(it.value).Chosen() {
					d.countAs(id, it.value)
				}
			}
		})
	}
	if m.Item("更改显示名称…").Chosen() {
		d.renameClient(id)
	}
}

// Magpie leaves the top five visible. Below one percent, fold a client
// after three idle days or beyond rank twenty. Preserve the display sort.
func (d *desktop) splitClients(groups []stats.Group, total int, now time.Time) (kept, folded []stats.Group) {
	if len(groups) < 7 || total <= 0 {
		return groups, nil
	}
	value := func(g stats.Group) int { return d.countTokens(g.Tokens, g.Input, g.Output) }
	ranked := groups
	byTokens := func(a, b stats.Group) int { return value(b) - value(a) }
	if !slices.IsSortedFunc(groups, byTokens) {
		ranked = slices.Clone(groups)
		slices.SortStableFunc(ranked, byTokens)
	}
	other := map[string]bool{}
	for i, g := range ranked {
		idle := !g.Last.IsZero() && now.Sub(g.Last) >= 72*time.Hour
		if i >= 5 && float64(value(g)) < .01*float64(total) && (i >= 20 || idle) {
			other[g.ID] = true
		}
	}
	if len(other) < 2 {
		return groups, nil
	}
	for _, g := range groups {
		if other[g.ID] {
			folded = append(folded, g)
		} else {
			kept = append(kept, g)
		}
	}
	return kept, folded
}

func (d *desktop) otherClients(c *ui.Context, groups []stats.Group, total int) {
	var calls, tokens int
	var cost float64
	for _, g := range groups {
		calls += g.Calls
		tokens += d.countTokens(g.Tokens, g.Input, g.Output)
		cost += g.Cost
	}
	rule(c)
	action(c, "其他客户端", func() {
		d.otherOpen = !d.otherOpen
		d.otherLimit = 0
	}).FillWidth().Height(60).Gap(12).Tooltip("每项占比低于 1%，且已闲置三天或排在前二十名之后").Children(func() {
		if d.otherOpen {
			ui.Icon(c, downIcon).Size(15, 15).TextColor(body)
		} else {
			icon(c, "next", 15, body)
		}
		heading(c, "其他")
		flex(label(c, number(len(groups))+" 个客户端 · "+number(calls)+" 次请求", 14, body))
		label(c, pct(float64(tokens)/float64(total)), 14, body)
		label(c, shortNum(tokens)+" Token", 15, ink).Width(128).TextAlign(ui.End)
		label(c, trendLabel("预估费用", cost), 15, ink).Width(100).TextAlign(ui.End)
	})
	if !d.otherOpen {
		return
	}
	limit := max(d.otherLimit, 100)
	for _, g := range groups[:min(limit, len(groups))] {
		rule(c)
		d.groupRow(c, "Agent", g, float64(d.countTokens(g.Tokens, g.Input, g.Output))/float64(total))
	}
	if len(groups) > limit {
		button(c, "更多客户端", false, func() { d.otherLimit = limit + 100 }).MarginY(10)
	}
}
