package ledger

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func (d *Explorer) countAs(client, id string) {
	text := client + " 已恢复单独统计"
	if id != "" {
		text = client + " 已计入 " + widgets.Fallback(d.Clients.Names[id], id)
	}
	d.Host.ChangeAfter(text, func() error {
		return magpieapi.Local.Call(d.Ctx, "usage/arrange", nil, map[string]any{"count": map[string]string{"client": client, "as": id}}, nil)
	}, func() {
		if id != "" && d.Query.Agent != "" {
			values := strings.Split(d.Query.Agent, usage.PickSep)
			if pos := slices.Index(values, client); pos >= 0 {
				if slices.Contains(values, id) {
					values = slices.Delete(values, pos, pos+1)
				} else {
					values[pos] = id
				}
				d.Query.Agent = strings.Join(values, usage.PickSep)
				d.Query.Offset = 0
			}
		}
		d.Host.InvalidateUsage()
	})
}

func (d *Explorer) renameClient(client string) {
	look := d.Clients.Looks[client]
	name := look.Name
	d.Host.PromptSheet(&core.Sheet{Title: "客户端显示名", Submit: "保存名称", Width: 420, Body: func(c *ui.Context) {
		widgets.KeyValue(c, "客户端", client)
		widgets.Input(c, "显示名称", "留空恢复原名", &name)
	}, Apply: func(ctx context.Context) (string, error) {
		return "", magpieapi.Local.Call(ctx, "usage/arrange", nil, map[string]any{"look": map[string]string{"client": client, "name": name, "icon": look.Icon}}, nil)
	}, Success: func(string) { d.Tell("已更新客户端名称") }})
}

func (d *Explorer) clientMenu(m *ui.Menu, id string) {
	if id == "" || strings.HasPrefix(strings.ToLower(id), "magpie") {
		return
	}
	for _, client := range d.Clients.Counted[id] {
		if m.Item("单独统计 " + client).Chosen() {
			d.countAs(client, "")
		}
	}
	if usage.IsAgent(id) || usage.IsAgent(strings.ToLower(id)) || usage.AgentOf(id) == "magpie" {
		return
	}
	if id != "other" && len(d.Clients.Choices) > 0 {
		m.Submenu("计入 Agent", func(menu *ui.Menu) {
			for _, it := range d.Clients.Choices {
				if menu.Item(it.Name).ID(it.Value).Chosen() {
					d.countAs(id, it.Value)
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
func (d *Explorer) SplitClients(groups []stats.Group, total int, now time.Time) (kept, folded []stats.Group) {
	if len(groups) < 7 || total <= 0 {
		return groups, nil
	}
	value := func(g stats.Group) int { return d.CountTokens(g.Tokens, g.Input, g.Output) }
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

func (d *Explorer) otherClients(c *ui.Context, groups []stats.Group, total int) {
	var calls, tokens int
	var cost float64
	for _, g := range groups {
		calls += g.Calls
		tokens += d.CountTokens(g.Tokens, g.Input, g.Output)
		cost += g.Cost
	}
	widgets.Rule(c)
	widgets.Tip(c, widgets.TextAction(c, "其他客户端", func() {
		d.otherOpen = !d.otherOpen
		d.otherLimit = 0
	}).FillWidth().Height(60).Gap(12), "每项占比低于 1%，且已闲置三天或排在前二十名之后").Children(func() {
		if d.otherOpen {
			ui.Icon(c, widgets.DownIcon).Size(15, 15).TextColor(widgets.Body)
		} else {
			widgets.Icon(c, "next", 15, widgets.Body)
		}
		widgets.Heading(c, "其他")
		widgets.Flex(widgets.Label(c, widgets.Number(len(groups))+" 个客户端，"+widgets.Number(calls)+" 次请求", 14, widgets.Body))
		widgets.Label(c, widgets.Pct(float64(tokens)/float64(total)), 14, widgets.Body)
		widgets.Label(c, widgets.ShortNum(tokens)+" Token", 15, widgets.Ink).Width(128).TextAlign(ui.End)
		widgets.Label(c, widgets.TrendLabel("预估费用", cost), 15, widgets.Ink).Width(100).TextAlign(ui.End)
	})
	if !d.otherOpen {
		return
	}
	limit := max(d.otherLimit, 100)
	for _, g := range groups[:min(limit, len(groups))] {
		widgets.Rule(c)
		d.groupRow(c, "Agent", g, float64(d.CountTokens(g.Tokens, g.Input, g.Output))/float64(total))
	}
	if len(groups) > limit {
		widgets.Button(c, "更多客户端", false, func() { d.otherLimit = limit + 100 }).MarginY(10)
	}
}
