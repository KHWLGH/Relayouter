package connections

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type AgentCatalog struct {
	Items     []widgets.Item
	Agents    map[string]AgentInfo
	Quick     []string
	supported []string
	detected  []string
	order     []string
	hidden    []string
	shown     []string
	tools     agentTools
}

type AgentInfo struct {
	ID, Name, Icon string
	Connected      bool
	native, joined bool
	Hidden         bool
	path, listID   string
	through        string
	failover       bool
	noNames        bool
	extraFields    []widgets.Item
	listsModels    bool
	preferences    agentPreferences
	Fields         []widgets.Item
	Choices        map[string][]widgets.NamedValue
	Options        map[string][]agent.Option
	pickerNotes    []pickerNote
	pickerGroups   []provider.UnservedGroup
	restoreGroup   string
	modelTiers     map[string]string
	codexTier      string
	providerNotes  [][]pickerNote
	modelLoads     map[string]any
	customFields   map[string]bool
	typedModel     string
}

func (a AgentInfo) advancedNames(telemetry bool) []string {
	names := []string{"请求脱敏"}
	if m := a.maintenance(); m.task != nil {
		names = append(names, m.name)
	}
	if telemetry {
		names = append(names, "停用厂商遥测")
	}
	if !a.noNames && (a.listsModels || len(a.Options) != 0) {
		names = append(names, "模型名称格式")
	}
	switch a.listID {
	case "codex":
		names = append(names, "Codex 服务等级", "多 Agent V1", "自动审核模型", "主页建议模型", "轻量替代模型", "会话标题模型", "会话描述模型", "输入预测模型")
	case "claude":
		names = append(names, "主会话提示缓存", "子 Agent 提示缓存", "提交共同署名")
	}
	return names
}

func (a AgentInfo) SearchFields() (quick, advanced []widgets.Item) {
	quick, advanced = a.SettingsFields()
	return quick, append(advanced, a.extraFields...)
}

func RescanAgents(ctx context.Context) (*AgentCatalog, error) {
	agent.Rescan()
	return ReadAgents(ctx)
}

func ReadAgents(ctx context.Context) (*AgentCatalog, error) {
	defer filememo.Hold()()
	defer provider.Hold()()
	out := &AgentCatalog{Agents: map[string]AgentInfo{}}
	all := agent.All()
	for _, a := range all {
		if !a.Nested {
			out.supported = append(out.supported, widgets.MagpieCaption(a.Name))
		}
	}
	current := settings.Ref()
	out.order, out.hidden, out.shown = slices.Clone(current.AgentOrder), slices.Clone(current.AgentsHidden), slices.Clone(current.AgentsShown)
	detected := agent.DetectedIn(all)
	for _, a := range detected {
		out.detected = append(out.detected, a.ID)
	}
	shown, hidden := settings.Arrange(*current, detected, func(a *agent.Agent) string { return a.ID })
	notes := make(map[string][]pickerNote)
	groups := make(map[string][]provider.UnservedGroup)
	var providerHintsByID []providerHints
	if len(detected) > 0 {
		providerHintsByID = readProviderHints(current)
	}
	loads := provider.ModelLoads(time.Now())
	for i, a := range append(shown, hidden...) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		info := AgentInfo{
			ID: a.ID, Name: a.Name, Icon: a.Icon, path: a.Path, listID: a.ListsFor(), Connected: a.Wired(), Hidden: i >= len(shown),
			native: a.Native != nil, joined: a.Joined != nil && a.Joined(),
			modelTiers: current.ModelTiers, codexTier: current.CodexServiceTier,
			noNames: a.NoNames, listsModels: a.ListsModels, modelLoads: loads,
			Choices: map[string][]widgets.NamedValue{}, Options: map[string][]agent.Option{},
		}
		if !info.Connected {
			if a.ThroughApp != nil {
				info.through = a.ThroughApp()
			}
			info.failover = a.FailingOver != nil && a.FailingOver()
		}
		info.preferences = readAgentPreferences(current, info.listID)
		if a.ID == "codex" {
			info.preferences.held = agent.CodexCompactKeysText(agent.CodexCompactHeld(""))
		}
		values := a.Values()
		for _, f := range a.Fields {
			if f.CLI || f.Wire || f.Get == nil {
				continue
			}
			if f.Own && f.Set != nil && f.Setting != nil && f.Setting.Type == "text" {
				name := pluginText(f.Setting.Labels, widgets.Fallback(f.Label, f.Key))
				info.extraFields = append(info.extraFields, widgets.Item{ID: f.Key, Name: widgets.MagpieCaption(name)})
			}
			if (f.Options == nil && f.Key != "model") || (f.Setting != nil && f.Setting.Type == "text") {
				continue
			}
			v := values[f.Key]
			picks := agentPicks(a, f, values)
			if f.Quiet && len(picks) == 0 && v == "" {
				continue
			}
			info.Choices[f.Key] = agentChoices(picks, agentOptionNames(info.listID, f))
			if quickField(f.Key, picks) {
				info.Options[f.Key] = picks
			}
			if acceptsTypedModel(f) && !provider.OwnModelsLeftOut(info.listID) {
				if info.customFields == nil {
					info.customFields = make(map[string]bool)
				}
				info.customFields[f.Key] = true
			}
			name := widgets.Fallback(agentFieldNames[strings.ToLower(f.Key)], widgets.Fallback(f.Label, f.Key))
			if f.Setting != nil {
				name = pluginText(f.Setting.Labels, name)
			}
			field := widgets.Item{ID: f.Key, Name: widgets.MagpieCaption(name), Note: v}
			info.Fields = append(info.Fields, field)
		}
		if info.listsModels || slices.ContainsFunc(info.Fields, func(f widgets.Item) bool { return f.ID == "model" }) {
			if _, ok := notes[info.listID]; !ok {
				groups[info.listID] = provider.UnservedGroups(info.listID)
				notes[info.listID] = readPickerNotes(info.listID, current, groups[info.listID])
			}
			info.pickerNotes = notes[info.listID]
			info.pickerGroups = groups[info.listID]
			barred := provider.BarredFor(info.listID)
			for _, h := range providerHintsByID {
				if !slices.Contains(barred, h.id) {
					info.providerNotes = append(info.providerNotes, h.notes)
				}
			}
		}
		// Index only names here. Values and setters stay on the advanced page.
		for _, name := range info.advancedNames(a.Telemetry != nil) {
			info.extraFields = append(info.extraFields, widgets.Item{Name: name})
		}
		note := info.status()
		if model, _ := info.configuredModel(); model.Note != "" {
			note += "  " + model.Note
		}
		out.Items = append(out.Items, widgets.Item{ID: a.ID, Name: a.Name, Note: note})
		out.Agents[a.ID] = info
		if !info.Hidden && info.Primary().ID != "" {
			out.Quick = append(out.Quick, a.ID)
		}
	}
	return out, nil
}

// Some agents expose tier-specific model fields instead of a single "model".
// A catalog reference also identifies model pickers supplied by plugins.
func quickField(key string, options []agent.Option) bool {
	if len(options) == 0 {
		return false
	}
	switch key {
	case "model", "effort", "reasoning_effort", "small", "subagent", "subagent_model", "subagent_effort", "compact_model", "advisor",
		"opus", "sonnet", "haiku", "fable", "opus_effort", "sonnet_effort", "haiku_effort", "fable_effort", "memories":
		return true
	}
	return slices.ContainsFunc(options, func(o agent.Option) bool { return o.Ref != "" || o.Direct != "" || o.Via })
}

func (a AgentInfo) QuickField(id string) (widgets.Item, bool) {
	for _, field := range a.Fields {
		if field.ID == id && a.hasPicker(id) {
			return field, true
		}
	}
	return widgets.Item{}, false
}

func (a AgentInfo) hasPicker(id string) bool {
	return len(a.Options[id]) > 0 || id == "model" && (a.customFields[id] || len(a.pickerNotes) > 0 || len(a.providerNotes) > 0)
}

func (a AgentInfo) Primary() widgets.Item {
	if field, ok := a.QuickField("model"); ok {
		return field
	}
	for _, field := range a.Fields {
		if len(a.Options[field.ID]) > 0 {
			return field
		}
	}
	return widgets.Item{}
}

func (a AgentInfo) SaveChoice(field widgets.Item, value string) error {
	live, err := a.liveAgent()
	if err != nil {
		return err
	}
	if err := saveAgentChoice(live, a, field, value); err != nil {
		return err
	}
	if a.restoreGroup != "" {
		widgets.RememberModel(a.restoreGroup)
	} else if option := a.selectedOption(widgets.Item{ID: field.ID, Note: value}); option != nil && a.ModelField(field) {
		widgets.RememberModel(a.modelKey(*option))
	}
	return nil
}

func (a AgentInfo) liveAgent() (*agent.Agent, error) {
	live, err := agent.Find(a.ID)
	if err != nil {
		return nil, err
	}
	if live.ID != a.ID || live.Path != a.path || live.ListsFor() != a.listID || !live.Detected() ||
		a.joined != (live.Joined != nil && live.Joined()) || a.native != (live.Native != nil) {
		return nil, core.ErrChanged
	}
	return live, nil
}

func saveAgentChoice(updated *agent.Agent, a AgentInfo, f widgets.Item, value string) error {
	field := updated.Field(f.ID)
	if field == nil || field.CLI || field.Wire || field.Key != f.ID {
		return core.ErrChanged
	}
	cur, err := a.checkedValues(updated)
	if err != nil {
		return err
	}
	if cur[f.ID] != f.Note {
		return core.ErrChanged
	}
	if a.restoreGroup != "" {
		return a.restoreAndPickGroup(f, value)
	}
	if value != "" && a.typedModel == value && a.customFields[f.ID] && acceptsTypedModel(*field) {
		return pickTypedModel(updated, *field, value)
	}
	// Value is local to the Agent. The same spelling can start referring
	// to another catalog model or switch between direct and gateway use.
	old := a.selectedOption(widgets.Item{ID: f.ID, Note: value})
	if old == nil {
		if len(a.Options[f.ID]) != 0 {
			return core.ErrChanged
		}
		// Plain settings have no model metadata in the catalog.
		old = &agent.Option{}
	}
	for _, option := range agentPicks(updated, *field, cur) {
		if option.Value != value {
			continue
		}
		if option.Ref != old.Ref || option.Direct != old.Direct || option.Via != old.Via {
			return core.ErrChanged
		}
		return pickWithRecovery(updated, *field, option, cur)
	}
	return core.ErrChanged
}

// Share the upstream ordering with the Agents page. Keep the other IDs,
// including agents that are temporarily offline or on another machine.
func (a AgentInfo) moveFirst() error {
	return settings.Edit(func(s *settings.Settings) error {
		if a.Hidden != slices.Contains(s.AgentsHidden, a.ID) {
			return core.ErrChanged
		}
		remove := func(id string) bool { return id == a.ID }
		s.AgentOrder = append([]string{a.ID}, slices.DeleteFunc(s.AgentOrder, remove)...)
		if a.Hidden {
			setAgentHidden(s, a.ID, false)
		}
		return nil
	})
}

func agentChoices(options []agent.Option, names map[string]string) []widgets.NamedValue {
	out := make([]widgets.NamedValue, 0, len(options))
	labels := make(map[string]bool, len(options))
	for i, v := range options {
		name := widgets.MagpieCaption(widgets.Fallback(v.Label, widgets.Fallback(v.Value, "默认")))
		if translated := names[v.Value]; translated != "" {
			name = widgets.MagpieCaption(translated)
		}
		if v.Value == "" && v.Takes != "" {
			name = "默认（" + widgets.Fallback(names[v.Takes], v.Takes) + "）"
		}
		switch {
		case v.Group == agent.RoutingGroups:
			name = "路由组 / " + name
		case v.Group != "":
			name = widgets.MagpieCaption(v.Group) + " / " + name
		case v.Direct != "" && !v.Via:
			name = "直连 " + widgets.MagpieCaption(v.Direct) + " / " + name
		}
		if labels[name] {
			name += fmt.Sprintf("（%d）", i+1)
		}
		labels[name] = true
		out = append(out, widgets.NamedValue{Value: v.Value, Name: name})
	}
	return out
}
