package desktop

import (
	"strings"

	"github.com/yetone/magpie/relayouter/internal/desktop/connections"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Keep room for each kind of result even when one provider lists hundreds
// of variants of the same model. Only the conversation titles already
// available to this window participate in quick lookup.
func (d *desktop) catalogCommands(src commandSource) []command {
	var out []command
	lookup := func(items []widgets.Item, title, icon string, open func(string)) {
		found := 0
		for _, item := range items {
			if !widgets.Matches(src.term, item.ID, item.Name) {
				continue
			}
			cmd := command{title: item.Name, note: title, icon: icon, run: func() { open(item.ID) }}
			switch icon {
			case "Agents":
				cmd.brand, cmd.mark = item.ID, src.agents.Agents[item.ID].Icon
			case "03-Providers":
				cmd.brand, cmd.mark = item.ID, src.providers.Sources[item.ID].Icon
			}
			out = append(out, cmd)
			found++
			if found == 4 {
				return
			}
		}
	}
	if src.agents != nil {
		lookup(src.agents.Items, "Agent", "Agents", d.OpenAgent)
	}
	if p := src.providers; p != nil {
		lookup(p.Items, "供应商", "03-Providers", d.OpenProvider)
		if !src.disabled.Groups {
			lookup(p.GroupItems, "路由组", "路由组", d.OpenRouteGroup)
		}
		remaining := 4
		for _, item := range p.Items {
			if remaining == 0 {
				break
			}
			for _, a := range d.FindAccounts(p.Sources[item.ID], src.term, remaining) {
				note := "账号  ·  " + item.Name
				if a.Note != "" {
					note += "  ·  " + a.Note
				}
				out = append(out, command{title: a.Name, note: note, icon: "额度", brand: item.ID, mark: p.Sources[item.ID].Icon, run: func() {
					d.OpenAccountDetails(item.ID, a.ID)
				}})
				remaining--
			}
		}
		out = append(out, d.modelCommands(src.term, p)...)
	}
	if src.book != nil {
		shown := 0
		for _, item := range src.book.Items {
			if !widgets.Matches(src.term, item.Name) {
				continue
			}
			s := src.book.ByID[item.ID]
			agent := widgets.Fallback(s.App, s.Agent)
			out = append(out, command{title: item.Name, note: item.Note, icon: "Sessions", brand: agent, mark: d.Clients.Icons[agent], run: func() { d.OpenConversation(item.ID) }})
			shown++
			if shown == 4 {
				break
			}
		}
	}
	return out
}

func (d *desktop) modelCommands(term string, catalog *connections.ProviderCatalog) []command {
	const limit = 6
	var exact, other []command
	prefix, tail, qualified := strings.Cut(term, "/")
	for _, item := range catalog.Items {
		query := term
		if qualified && (strings.EqualFold(item.ID, prefix) || strings.EqualFold(item.Name, prefix)) {
			query = tail
		}
		for _, model := range catalog.Sources[item.ID].AllModels {
			match := strings.EqualFold(query, model.ID) || strings.EqualFold(query, model.Name)
			if !match && (len(other) >= limit || !widgets.Matches(query, model.ID, model.Name, model.Note)) {
				continue
			}
			title := model.Name
			if title != model.ID {
				title += "  ·  " + model.ID
			}
			v := command{title: title, note: "模型  ·  " + item.Name, icon: "model", brand: item.ID, mark: catalog.Sources[item.ID].Icon, run: func() {
				d.OpenProviderModel(item.ID, model.ID)
			}}
			if match {
				exact = append(exact, v)
				if len(exact) == limit {
					return exact
				}
			} else {
				other = append(other, v)
			}
		}
	}
	return append(exact, other[:min(len(other), limit-len(exact))]...)
}
