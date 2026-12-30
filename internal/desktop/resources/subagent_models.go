package resources

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type subagentModel struct {
	id, name, source, brand, icon string
	window                        string
	efforts                       []string
}

type subagentModels struct {
	options []subagentModel
	byID    map[string]subagentModel
	gateway string
}

func readSubagentModels() subagentModels {
	defer provider.Hold()()
	return subagentChoices(provider.CodexSubagentPicks(), provider.CodexSubagentModel(), settings.Ref())
}

func subagentChoices(entries []provider.Entry, gateway string, set *settings.Settings) subagentModels {
	list := subagentModels{byID: make(map[string]subagentModel), gateway: gateway}
	add := func(m subagentModel) {
		if _, ok := list.byID[m.id]; !ok {
			list.byID[m.id] = m
			list.options = append(list.options, m)
		}
	}
	add(subagentModel{name: "由 Agent 选择", source: "清除指定的模型"})
	for _, entry := range entries {
		m := subagentModel{id: entry.ID, name: cmp.Or(entry.Shown(set), entry.ID), efforts: entry.Efforts, window: widgets.ContextWindow(entry.Context)}
		if entry.Group != "" || strings.HasPrefix(entry.ID, provider.GroupPrefix) {
			m.source = "路由组"
		} else if p := entry.Provider; p != nil {
			m.source, m.brand, m.icon = cmp.Or(p.Shown(), p.ID), p.ID, p.Icon
		}
		add(m)
	}
	for _, id := range []string{"sonnet", "opus", "haiku", "fable", "inherit"} {
		add(subagentModel{id: id, name: id, source: "Claude Code", brand: "claude"})
	}
	return list
}

// Older imports can still have the model in their YAML header.
func subagentModelID(s library.Subagent) string {
	if s.Model == "" {
		s.TakeFrontModel()
	}
	return strings.TrimSpace(s.Model)
}

func includesAgent(ids []string, kind string) bool {
	return slices.ContainsFunc(ids, func(id string) bool {
		return id == kind || strings.HasPrefix(id, kind+"@")
	})
}

func hasCodex(ids []string) bool { return includesAgent(ids, "codex") }

func subagentProjectAgents(saved *library.Library, s library.Subagent) []string {
	var ids []string
	for _, p := range saved.Projects {
		ids = append(ids, p.Subagents[s.Name]...)
		if s.Bundle != "" {
			ids = append(ids, p.Plugins[s.Bundle]...)
		}
	}
	return ids
}

func claudeModelID(id string) bool {
	return agent.ClaudeTier(id) || id == "inherit" || strings.HasPrefix(id, "claude-")
}

func (models subagentModels) codexModel(id string) subagentModel {
	if id == "" || claudeModelID(id) {
		id = models.gateway
	}
	return models.byID[id]
}

func (models subagentModels) checkEffort(name, id, effort string) error {
	m := models.codexModel(id)
	if effort != "" && len(m.efforts) > 0 && !slices.Contains(m.efforts, effort) {
		return fmt.Errorf("%s 的模型 %s 不支持 %s，请选择默认或 %s", name, m.name, effort, strings.Join(m.efforts, "、"))
	}
	return nil
}

// An existing definition can also reach Codex via the assignment panel,
// without ever passing through the subagent editor.
func (lib *ResourceLibrary) checkSubagentAssignment(names, ids []string) error {
	if !hasCodex(ids) {
		return nil
	}
	data, err := lib.current()
	if err != nil {
		return err
	}
	saved, err := decodeLibrary(data)
	if err != nil {
		return err
	}
	models := readSubagentModels()
	for _, s := range saved.Subagents {
		if slices.Contains(names, s.Name) {
			if err := models.checkEffort(s.Name, subagentModelID(*s), s.Effort); err != nil {
				return err
			}
		}
	}
	return nil
}

func (m subagentModel) mark(c *ui.Context) {
	switch {
	case m.brand != "":
		widgets.Brand(c, m.brand, m.icon, 21)
	case strings.HasPrefix(m.id, provider.GroupPrefix):
		widgets.Icon(c, "路由组", 20, widgets.Body)
	default:
		widgets.Icon(c, "model", 20, widgets.Body)
	}
}

func (models subagentModels) choicesFor(current string, agents []string) []subagentModel {
	claude := includesAgent(agents, "claude")
	codex := hasCodex(agents)
	openCode := includesAgent(agents, "opencode")
	choices := models.options
	if claude || codex || openCode {
		// Keep a previously selected model visible when targets change.
		choices = slices.DeleteFunc(slices.Clone(choices), func(m subagentModel) bool {
			if m.id == "" || m.id == current {
				return false
			}
			if claudeModelID(m.id) {
				return !claude
			}
			return !codex && !(openCode && strings.Contains(m.id, "/"))
		})
	}
	if _, known := models.byID[current]; !known {
		choices = slices.Insert(slices.Clone(choices), 1, subagentModel{id: current, name: current, source: "当前自定义模型"})
	}
	return choices
}

func (models subagentModels) picker(current string, agents []string, pick func(string)) *core.Sheet {
	var query string
	choices := models.choicesFor(current, agents)
	shown := choices
	var list ui.ListState
	cursor := slices.IndexFunc(choices, func(m subagentModel) bool { return m.id == current })
	list.ScrollIntoView(cursor)
	filter := func() {
		words := strings.Fields(query)
		shown = nil
		for _, m := range choices {
			matches := true
			for _, word := range words {
				if !widgets.Matches(word, m.name, m.id, m.source, m.brand, m.window) {
					matches = false
					break
				}
			}
			if matches {
				shown = append(shown, m)
			}
		}
		cursor = 0
		list.ScrollTo(0, ui.Start)
	}
	focus := true
	return &core.Sheet{Back: true, Title: "选择子 Agent 模型", Body: func(c *ui.Context) {
		search := widgets.SearchField(c, "子 Agent 模型搜索", &query, "搜索模型、供应商或路由组").Label("搜索子 Agent 模型")
		if focus {
			focus = false
			search.Focus()
		}
		search.OnChange(filter).OnSubmit(func() {
			if cursor >= 0 && cursor < len(shown) {
				pick(shown[cursor].id)
			}
		})
		if len(shown) == 0 {
			widgets.Empty(c, "没有匹配的模型")
			return
		}
		if len(choices) == 1 {
			widgets.Paragraph(c, "当前没有可选模型。可在上一级手动输入模型 ID，或在 Agents 中配置模型列表。")
		}
		previous := cursor
		if search.OverlayShortcut(0, ui.KeyUp) {
			cursor--
		}
		if search.OverlayShortcut(0, ui.KeyDown) {
			cursor++
		}
		cursor = min(len(shown)-1, max(0, cursor))
		if previous != cursor {
			list.ScrollIntoView(cursor)
		}
		_, height := c.Size()
		visible := min(len(shown), max(3, int(height-214)/52))
		ui.List(c.Key("模型列表"), &list, len(shown), func(i int) {
			m := shown[i]
			note := m.source
			if m.id != m.name && m.id != "" {
				note = strings.TrimPrefix(note+" · "+m.id, " · ")
			}
			key := "选择模型 " + m.id
			if m.id == "" {
				key = m.name
			}
			b := widgets.Action(c, key, func() { pick(m.id) }).FillWidth().Height(52).PaddingX(10).Gap(10)
			if i == cursor {
				b.Background(widgets.SelectedFill)
			}
			b.Children(func() {
				m.mark(c)
				widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
					widgets.Tip(c, widgets.Label(c, m.name, 14, widgets.Ink).FontWeight(600), m.name)
					widgets.Tip(c, widgets.Label(c, note, 13, widgets.Body), note)
				})
				if m.window != "" {
					widgets.Label(c, m.window, 12, widgets.Body)
				}
				if current == m.id {
					widgets.Icon(c, "ok", 16, widgets.Ink)
				}
			})
		}).MarginTop(10).PaddingRight(widgets.ScrollGutter).FillWidth().Height(float32(visible) * 52)
	}}
}
