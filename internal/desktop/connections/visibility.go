package connections

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

var foldedModelIcon = widgets.Symbol("M9 5 16 12 9 19")

// Magpie's model logos identify makers, not necessarily the provider
// serving the request. Keep the labels in sync with modelorder.js.
func modelMakerName(icon string) string {
	switch strings.TrimSuffix(icon, "-color") {
	case "openai":
		return "OpenAI"
	case "claude", "anthropic":
		return "Anthropic"
	case "gemini", "google":
		return "Google"
	case "deepseek":
		return "DeepSeek"
	case "xai":
		return "xAI"
	case "kimi":
		return "Moonshot AI"
	case "zhipu":
		return "Zhipu"
	case "qwen":
		return "Qwen"
	case "mistral":
		return "Mistral"
	case "minimax":
		return "MiniMax"
	case "mimocode":
		return "Xiaomi"
	case "stepfun":
		return "StepFun"
	}
	return ""
}

func visibilityField(c *ui.Context, title, clear, hint string, query *string, focus *bool, reset func()) {
	field := widgets.Flex(widgets.SearchField(c, title, query, hint)).Label(i18n.T(title))
	field.OnChange(reset)
	if *focus || c.Shortcut(ui.Cmd, ui.KeyF) {
		*focus = false
		field.Focus()
	}
	if *query != "" {
		close := func() { *query = ""; *focus = true; reset() }
		field.OnShortcut(0, ui.KeyEscape, close)
		widgets.Quick(c, "close", clear, close)
	}
}

func modelMatches(query string, values ...string) bool {
	for word := range strings.FieldsSeq(query) {
		if !widgets.Matches(word, values...) {
			return false
		}
	}
	return true
}

type visibilitySearch struct {
	agentPanel, focus       bool
	widePicker, focusPicker bool
	agent, query, by        string
	jump                    bool
}

func (d *Manager) OpenAgentModels(id, query string) {
	d.visibility = visibilitySearch{agent: id, query: query, jump: true, by: d.visibility.by}
	d.OpenAgentTab(id, "模型列表")
}

func (d *Manager) OpenGatewayModels(query string) {
	d.visibility = visibilitySearch{query: query, jump: true, by: d.visibility.by}
	d.Host.Visit("Gateway", "模型列表")
}

// Headless renderers have no window for the worker's update callback.
// Interactive pages always read on a worker, and only when opened.
func loadVisibility[T any](d *Manager, data *core.Dataset[T], read func(context.Context) (*T, error)) {
	if d.Win != nil {
		core.LoadData(d.Runtime, data, true, read)
	} else if d.Ctx != nil {
		result, err := read(d.Ctx)
		data.Data, data.Issue = result, core.ErrorText(err)
	}
}

func (d *Manager) agentModelPanel(c *ui.Context, a AgentInfo, width float32) {
	panel := widgets.Flex(ui.Column(c.Key(a.ID))).FillWidth().MinHeight(0)
	type state struct {
		source *AgentCatalog
		data   core.Dataset[agentModelList]
		last   *agentModelList
	}
	v := ui.Local(panel, "agent-list", func() state { return state{} })
	if v.source != d.Agents.Data {
		v.source = d.Agents.Data
		loadVisibility(d, &v.data, func(ctx context.Context) (*agentModelList, error) { return readAgentModelsFor(ctx, a) })
	}
	panel.Children(func() {
		core.ShowData(d.Host.Reload, c, &v.data, func(c *ui.Context, l *agentModelList) {
			if v.last == nil && d.visibility.by != "" {
				l.by = d.visibility.by
				l.rebuild()
			}
			if old := v.last; old != nil && old != l && old.client == l.client {
				l.query, l.mode, l.by, l.section = old.query, old.mode, old.by, old.section
				l.folded, l.rows, l.rail, l.held = old.folded, old.rows, old.rail, old.held
				l.focusRow = old.focusRow
				l.rebuild()
			}
			v.last = l
			if d.visibility.jump && d.visibility.agent == a.ID {
				l.query, l.section, l.mode = d.visibility.query, "", ""
				d.visibility.jump = false
				l.filter()
			}
			if d.visibility.focus {
				d.visibility.focus = false
				l.focusSearch = true
			}
			agentModelView{l, d, width, d.Saving || d.Agents.Busy || v.data.Busy || v.data.Issue != ""}.view(c)
		})
	})
}

func (d *Manager) gatewayModelPanel(c *ui.Context, g *GatewayView) {
	panel := widgets.Flex(ui.Column(c)).FillWidth().MinHeight(0)
	type state struct {
		source *GatewayView
		data   core.Dataset[globalAgentModels]
		last   *globalAgentModels
	}
	v := ui.Local(panel, "gateway-list", func() state { return state{} })
	if v.source != g {
		v.source = g
		loadVisibility(d, &v.data, func(ctx context.Context) (*globalAgentModels, error) {
			return readGlobalAgentModels(ctx, agent.DetectedKnown)
		})
	}
	panel.Children(func() {
		core.ShowData(d.Host.Reload, c, &v.data, func(c *ui.Context, l *globalAgentModels) {
			if old := v.last; old != nil && old != l {
				l.query, l.mode, l.rows, l.folded, l.exact = old.query, old.mode, old.rows, old.folded, old.exact
				l.rebuild()
			}
			v.last = l
			if d.visibility.jump && d.visibility.agent == "" {
				l.query, l.mode = d.visibility.query, ""
				l.exact = l.query != ""
				d.visibility.jump = false
				l.filter()
			}
			if d.visibility.focus {
				d.visibility.focus = false
				l.focus = true
			}
			gatewayModelView{l, d, agent.DetectedKnown, d.Saving || d.Gate.Busy || v.data.Busy || v.data.Issue != ""}.view(c)
		})
	})
}
