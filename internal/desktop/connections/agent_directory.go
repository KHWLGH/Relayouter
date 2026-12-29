package connections

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (a AgentInfo) status() string {
	s := "未接入"
	switch {
	case a.Connected:
		s = "已接入"
	case a.through != "":
		s = "经 " + a.through + " 接入"
	case a.failover:
		s = "仅账号故障转移"
	}
	if a.Hidden {
		s += " · 已隐藏"
	}
	return s
}

// Primary can be an effort picker in the tray. A configured model must
// come from a model field, even if a later catalog stopped offering it.
func (a AgentInfo) configuredModel() (widgets.Item, *agent.Option) {
	var fallback widgets.Item
	for _, f := range a.Fields {
		if f.ID == "model" {
			return f, a.selectedOption(f)
		}
		if f.Note == "" || fallback.ID != "" {
			continue
		}
		switch f.ID {
		case "opus", "sonnet", "haiku", "fable":
			fallback = f
		default:
			if o := a.selectedOption(f); o != nil && o.Ref != "" && a.listID != "codex" {
				fallback = f
			}
		}
	}
	return fallback, a.selectedOption(fallback)
}

func (a AgentInfo) selectedOption(f widgets.Item) *agent.Option {
	options := a.Options[f.ID]
	for i := range options {
		if options[i].Value == f.Note {
			return &options[i]
		}
	}
	return nil
}

func (a AgentInfo) modelLabel() string {
	f, o := a.configuredModel()
	if f.ID == "" {
		return "在 Agent 内设置"
	}
	value := strings.TrimPrefix(f.Note, "magpie/")
	if o != nil && o.Label != "" {
		value = o.Label
	}
	if f.ID != "model" {
		value = f.Name + " · " + value
	}
	return widgets.Fallback(value, "使用默认模型")
}

var agentSearchPunctuation = strings.NewReplacer(" ", "", "-", "", ".", "", "_", "")

func agentSearchKey(s string) string {
	return agentSearchPunctuation.Replace(strings.ToLower(s))
}

func (catalog *AgentCatalog) matches(query string) []widgets.Item {
	words := strings.Fields(query)
	if len(words) == 0 {
		return catalog.Items
	}
	for i := range words {
		words[i] = agentSearchKey(words[i])
	}
	var rows []widgets.Item
	for _, item := range catalog.Items {
		a := catalog.Agents[item.ID]
		key := agentSearchKey(strings.Join([]string{item.Name, item.ID, item.Note, a.status(), a.modelLabel()}, "\n"))
		match := true
		for _, word := range words {
			if !strings.Contains(key, word) {
				match = false
				break
			}
		}
		if match {
			rows = append(rows, item)
		}
	}
	return rows
}

func (d *Manager) agentDirectory(c *ui.Context, catalog *AgentCatalog) string {
	menu := &d.agentMenu
	selected := ""
	width := d.ContentWidth - d.DetailWidth() - 24
	ui.Column(c).Width(width).PaddingY(8).Gap(7).Children(func() {
		field := widgets.SearchField(c, "搜索本机 Agent", &menu.Search, "搜索 Agent 或模型").Label("搜索本机 Agent")
		if menu.FocusSearch {
			menu.FocusSearch = false
			field.Focus()
		}
		field.OnChange(func() {
			menu.Revealed = ""
			menu.Lists.ScrollTo(0, ui.Start)
		})
		items := catalog.matches(menu.Search)
		connected := 0
		if len(items) > 0 {
			selected = items[0].ID
		}
		for i, item := range items {
			if catalog.Agents[item.ID].Connected {
				connected++
			}
			if menu.Selected == item.ID {
				selected = item.ID
				if menu.Revealed != selected {
					menu.Lists.ScrollIntoView(i)
					menu.Revealed = selected
				}
			}
		}
		ui.List(c.Key(menu.Search), &menu.Lists, len(items), func(i int) {
			a := catalog.Agents[items[i].ID]
			a.Icon = widgets.Fallback(d.Clients.Icons[a.ID], a.Icon)
			row := widgets.Action(c, "选择 "+a.ID, func() { menu.Selected = a.ID })
			agentDirectoryRow(c, row, a, a.ID == selected)
		}).Grow(1).Basis(0).MinHeight(0).FillWidth()
		widgets.Label(c, fmt.Sprintf("已接入 %d / %d", connected, len(items)), 12, widgets.Body)
	})
	return selected
}

func agentDirectoryRow(c *ui.Context, row ui.Element, a AgentInfo, active bool) {
	ink, muted := widgets.Ink, widgets.Body
	if active {
		row.Background(ink)
		ink, muted = widgets.Reverse, widgets.Reverse.Alpha(.78)
	}
	state, model := a.status(), a.modelLabel()
	if a.Hidden {
		state = "已隐藏"
	}
	widgets.Tip(c, row, a.Name+" · "+a.status()+"\n"+model).FillWidth().Height(55).PaddingX(5).Radius(8).Children(func() {
		widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
			widgets.Row(c, 23).Gap(3).Children(func() {
				widgets.Brand(c, a.ID, a.Icon, 19)
				widgets.Flex(widgets.Label(c, a.Name, 13, ink)).FontWeight(650)
				widgets.Label(c, state, 11, muted).MaxWidth(44)
			})
			widgets.Label(c, model, 12, muted)
		})
	})
	ui.Box(c).Height(3)
}
