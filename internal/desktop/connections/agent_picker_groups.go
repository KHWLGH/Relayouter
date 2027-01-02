package connections

import (
	"errors"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func groupProblem(why string) string {
	switch why {
	case provider.WhyGroupOff:
		return "路由组已停用"
	case provider.WhyGroupUnticked:
		return "供应商未选用组内模型"
	case provider.WhyGroupTurnedOff:
		return "组内模型均已停用"
	case provider.WhyGroupNoServer:
		return "路由组暂无可用成员"
	case provider.WhyGroupNarrowed:
		return "超出当前 Agent 范围"
	case provider.WhyGroupNotPicked:
		return "当前 Agent 未选用"
	case provider.WhyGroupTakenOut:
		return "当前 Agent 已隐藏"
	default:
		return "当前 Agent 不支持此组"
	}
}

// As in Magpie's unservedIn, infer the field's exact prefix from a real
// gateway option. The synthetic rows stay out of the writable catalog.
func (a AgentInfo) missingGroups(f widgets.Item, inline bool) []widgets.ModelOption {
	if len(a.pickerGroups) == 0 {
		return nil
	}
	opts := a.Options[f.ID]
	prefix, gateway, groups := "", false, false
	seen := make(map[string]bool, len(opts))
	for i := range opts {
		o := &opts[i]
		seen[o.Ref], seen[o.Value] = true, true
		if o.Ref == "" || !strings.HasSuffix(o.Value, o.Ref) {
			continue
		}
		if !gateway || agentGroup(o) {
			prefix, gateway = strings.TrimSuffix(o.Value, o.Ref), true
		}
		groups = groups || agentGroup(o)
	}
	if !gateway || !groups && f.ID != "model" && (len(a.Fields) == 0 || a.Fields[0].ID != f.ID) {
		return nil
	}
	var rows []widgets.ModelOption
	for _, g := range a.pickerGroups {
		if seen[g.Ref] || seen[prefix+g.Ref] || g.Why == provider.WhyGroupKept {
			continue
		}
		o := agent.Option{Value: prefix + g.Ref, Ref: g.Ref, Label: widgets.Fallback(g.Name, g.Ref), Group: agent.RoutingGroups}
		row := a.modelOption(f, o, len(opts), inline)
		row.Disabled = !g.Pickable()
		row.Source = i18n.T(groupProblem(g.Why))
		if g.Pickable() {
			row.Info = i18n.T("恢复并使用此路由组")
		}
		rows = append(rows, row)
	}
	return rows
}

func (p *AgentPicker) Choice(a AgentInfo, f widgets.Item, i int) (AgentInfo, agent.Option, bool) {
	if i < 0 || i >= len(p.Rows) || p.Rows[i].Disabled {
		return a, agent.Option{}, false
	}
	row := p.Rows[i]
	options := a.Options[f.ID]
	if i < len(options) {
		o := options[i]
		return a, o, o.Value == row.Value && a.modelKey(o) == row.Key
	}
	if row.Group != widgets.ModelRoutes || row.Key == "" {
		return a, agent.Option{}, false
	}
	a.restoreGroup = row.Key
	return a, agent.Option{Value: row.Value, Ref: row.Key, Label: row.Name, Group: agent.RoutingGroups}, true
}

func (a AgentInfo) restoreAndPickGroup(f widgets.Item, value string) error {
	ref := a.restoreGroup
	if !slices.ContainsFunc(a.missingGroups(f, false), func(row widgets.ModelOption) bool {
		return !row.Disabled && row.Value == value && row.Key == ref
	}) || !slices.ContainsFunc(provider.UnservedGroups(a.listID), func(g provider.UnservedGroup) bool {
		return g.Ref == ref && g.Pickable()
	}) {
		return core.ErrChanged
	}
	undo, err := a.RestorePickerGroupWithUndo(ref)
	if err != nil {
		return err
	}
	// No cached option is valid after changing the Agent's list.
	live, err := a.checkedConnection()
	if err == nil {
		if field := live.Field(f.ID); field != nil {
			opts := agentPicks(live, *field, live.Values())
			for i := range opts {
				if opts[i].Ref == ref && opts[i].Value == value && agentGroup(&opts[i]) {
					a.restoreGroup = ""
					a.Options = map[string][]agent.Option{f.ID: opts}
					if err = saveAgentChoice(live, a, f, value); err == nil {
						return nil
					}
					break
				}
			}
		}
	}
	if err == nil {
		err = core.ErrChanged
	}
	if reverse := undo(); reverse != nil {
		return errors.Join(errors.New("路由组已恢复，但模型切换失败。请检查配置和模型列表。"), err, reverse)
	}
	return err
}
