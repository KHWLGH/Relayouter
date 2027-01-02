package connections

import (
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func (a AgentInfo) modelTier(o agent.Option) widgets.ModelTier {
	return widgets.ModelTier{Agent: widgets.MagpieCaption(widgets.Fallback(a.Name, o.FastFor)), Scope: o.FastFor,
		Fast: o.Fast, Ultra: o.Ultra, UltraOK: o.UltraOK, Own: o.OwnFast, Extra: o.FastExtra}
}

// Match Magpie's speedNow. Removing an Agent override can leave the model
// accelerated by its own preference or Codex's service tier.
func (a AgentInfo) speedCaption(o agent.Option) string {
	tier, source := "", ""
	if o.Fast {
		tier, source = "priority", "Agent 设置"
		if o.Ultra {
			tier = "ultrafast"
		}
	} else if own := a.modelTiers[o.Ref]; own == "priority" || own == "ultrafast" {
		tier, source = own, "模型设置"
	}
	if a.listID == "codex" {
		switch {
		case a.codexTier == "ultrafast" && o.UltraOK && tier != "ultrafast":
			tier, source = "ultrafast", "Codex 服务等级"
		case tier == "" && (a.codexTier == "priority" || a.codexTier == "ultrafast"):
			tier, source = "priority", "Codex 服务等级"
		case tier == "" && a.codexTier == "":
			return i18n.T("跟随 Codex 请求")
		}
	}
	if tier == "" {
		return i18n.T("常规速度")
	}
	label := "快速"
	if tier == "ultrafast" {
		label = "极速"
	}
	return i18n.T(label) + " · " + i18n.T(source)
}

// SaveModelTier changes just this Agent's gateway preference. The option may
// belong to a different model than the one currently selected for the field.
func (a AgentInfo) SaveModelTier(f widgets.Item, option agent.Option, tier string) error {
	if option.FastFor == "" || option.Ref == "" || agentGroup(&option) ||
		(tier != "" && tier != "priority" && (tier != "ultrafast" || !option.UltraOK)) {
		return core.ErrChanged
	}
	same := func(o agent.Option) bool { return o.Equal(&option) }
	if !slices.ContainsFunc(a.Options[f.ID], same) {
		return core.ErrChanged
	}
	live, err := a.liveAgent()
	if err != nil {
		return err
	}
	values, err := a.checkedValues(live)
	if err != nil {
		return err
	}
	field := live.Field(f.ID)
	if field == nil || field.Wire || field.CLI || values[f.ID] != f.Note ||
		!slices.ContainsFunc(agentPicks(live, *field, values), same) {
		return core.ErrChanged
	}
	// As in Magpie's SetFastTier, validate the resolved model before writing.
	// Resolve may consult settings and must stay outside the Edit lock.
	if tier != "" {
		p, id, ok := provider.Resolve(option.Ref)
		if !ok || p.ID+"/"+id != option.Ref || !provider.CanFast(p, id) || tier == "ultrafast" && !provider.CanUltra(p, id) {
			return core.ErrChanged
		}
	}
	return editModelTier(option, tier)
}

// Compare both bits and merge under one settings lock. This also preserves
// choices for other models, including ones that are no longer listed.
func editModelTier(o agent.Option, tier string) error {
	key := strings.ToLower(o.FastFor)
	err := settings.Edit(func(s *settings.Settings) error {
		// Magpie omits Ultra when no signed-in account currently offers
		// it. The user must still be able to switch acceleration off.
		checkUltra := tier != "" || o.UltraOK
		if slices.Contains(s.FastPicks[key], o.Ref) != o.Fast ||
			checkUltra && slices.Contains(s.UltraPicks[key], o.Ref) != o.Ultra {
			return core.ErrChanged
		}
		set := func(picks *map[string][]string, enabled bool) {
			ids := (*picks)[key]
			if enabled == slices.Contains(ids, o.Ref) {
				return
			}
			if enabled {
				if *picks == nil {
					*picks = make(map[string][]string)
				}
				(*picks)[key] = append(ids, o.Ref)
				return
			}
			ids = slices.DeleteFunc(ids, func(id string) bool { return id == o.Ref })
			if len(ids) == 0 {
				delete(*picks, key)
			} else {
				(*picks)[key] = ids
			}
		}
		set(&s.FastPicks, tier != "")
		set(&s.UltraPicks, tier == "ultrafast")
		return nil
	})
	if err == nil {
		provider.Changed()
	}
	return err
}
