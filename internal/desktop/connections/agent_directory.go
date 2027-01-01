package connections

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func (a AgentInfo) connectionStatus() string {
	s := "未接入"
	switch {
	case a.Connected:
		s = "已接入"
	case a.through != "":
		s = "经 " + widgets.MagpieCaption(a.through) + " 接入"
	case a.failover:
		s = "仅账号故障转移"
	}
	return s
}

func (a AgentInfo) status() string {
	if a.Hidden {
		return a.connectionStatus() + "（已隐藏）"
	}
	return a.connectionStatus()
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
		return i18n.T("在 Agent 内设置")
	}
	value := strings.TrimPrefix(f.Note, "magpie/")
	if o != nil && o.Label != "" {
		value = widgets.MagpieCaption(o.Label)
	}
	if f.ID != "model" {
		value = i18n.T(f.Name) + "  " + value
	}
	return widgets.Fallback(value, i18n.T("使用默认模型"))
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
		key := agentSearchKey(strings.Join([]string{item.Name, item.ID, item.Note, a.status(), i18n.T(a.status()), a.modelLabel(), a.configuredRoute()}, "\n"))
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
	items := catalog.matches(menu.Search)
	index, connected := 0, 0
	for i, item := range items {
		if catalog.Agents[item.ID].Connected {
			connected++
		}
		if menu.Selected == item.ID {
			index = i
		}
	}
	selected := ""
	if len(items) > 0 {
		selected = items[index].ID
		if menu.Revealed != selected {
			menu.Lists.ScrollIntoView(index)
			menu.Revealed = selected
		}
	}
	selectAgent := func(id string) {
		menu.Selected = id
		d.agentTarget = fieldTarget{}
	}
	ui.Column(c).Width(d.CollectionWidth()).PaddingY(8).Gap(7).Children(func() {
		reset := func() {
			menu.Revealed = ""
			menu.Lists.ScrollTo(0, ui.Start)
		}
		widgets.Row(c, 30).Gap(4).Children(func() {
			field := widgets.Flex(widgets.SearchField(c, "搜索本机 Agent", &menu.Search, "搜索 Agent 或模型")).Label(i18n.T("搜索本机 Agent"))
			widgets.Tip(c, field, "搜索名称、模型或路由  Ctrl F\n↑ ↓ 切换，Enter 确认，Esc 清除")
			if menu.FocusSearch {
				menu.FocusSearch = false
				field.Focus()
			}
			field.OnChange(reset)
			menu.SearchKeys(field, items, index, selectAgent)
			if menu.Search != "" {
				widgets.Quick(c, "close", "清除 Agent 搜索", menu.ClearSearch)
			}
		})
		widgets.List(c.Key(menu.Search), &menu.Lists, len(items), func(i int) {
			a := catalog.Agents[items[i].ID]
			a.Icon = widgets.Fallback(d.Clients.Icons[a.ID], a.Icon)
			row := widgets.Action(c, "选择 "+a.ID, func() { selectAgent(a.ID) })
			agentDirectoryRow(c, row, a, a.ID == selected, d.CollectionWidth())
		})
		widgets.Label(c, i18n.F("已接入 %d / %d", connected, len(items)), 12, widgets.Body)
		widgets.IconButton(c, "model", "全局模型显隐", false, d.EditGlobalAgentModels).FillWidth().Disabled(d.Saving || d.Agents.Busy)
	})
	return selected
}

func agentDirectoryRow(c *ui.Context, row ui.Element, a AgentInfo, active bool, width float32) {
	const height = 55
	if active {
		row.Background(widgets.Shade)
	}
	name, state, model := widgets.MagpieCaption(a.Name), a.connectionStatus(), a.modelLabel()
	switch {
	case a.Hidden:
		state = "已隐藏"
	case !a.Connected && a.through != "":
		state = "间接接入"
	case !a.Connected && a.failover:
		state = "故障转移"
	}
	// Give longer installation names the whole first line.
	nameWidth, _ := c.MeasureText(0, ui.Span{Text: name, Size: 13, Weight: 650, Font: widgets.Tokens.Font.En})
	statusWidth, _ := c.MeasureText(0, ui.Span{Text: i18n.T(state), Size: 11, Font: c.Theme().Font})
	statusBelow := nameWidth+statusWidth+19+6+12 > width
	tip := name + "\n" + i18n.T(a.status()) + "\n" + model
	if route := a.configuredRoute(); route != model {
		tip += "\n" + route
	}
	widgets.RawTip(c, row, tip).FillWidth().Height(height).PaddingLeft(7).PaddingRight(5).Children(func() {
		if active {
			widgets.SelectionMark(c, height)
		}
		widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
			widgets.Row(c, 21).Gap(3).Children(func() {
				widgets.Brand(c, a.ID, a.Icon, 19)
				widgets.Flex(widgets.RawLabel(c, name, 13, widgets.Ink)).FontWeight(650).TruncateMiddle()
				if !statusBelow {
					widgets.Label(c, state, 11, widgets.Body).Shrink(0)
				}
			})
			widgets.Row(c, 17).Gap(4).Children(func() {
				widgets.Flex(widgets.RawLabel(c, model, 12, widgets.Body)).TruncateMiddle()
				if statusBelow {
					widgets.Label(c, state, 11, widgets.Body).Shrink(0)
				}
			})
		})
	})
	ui.Box(c).Height(3)
}
