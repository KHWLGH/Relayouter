package connections

import (
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Load each agent's exclusion rule once on the provider worker. Keep the
// global rule separate, since it is edited from the gateway page.
type agentFilters map[string]func(string) bool

func agentModelFilters(cfg *settings.Settings) agentFilters {
	filters := agentFilters{}
	for id := range cfg.HiddenModels {
		if id != "" && id != provider.EveryAgent {
			filters[id] = provider.PicksOff(id)
		}
	}
	for id := range cfg.PickedModels {
		if id != "" && id != provider.EveryAgent {
			filters[id] = provider.PicksOff(id)
		}
	}
	return filters
}

func (f agentFilters) hiddenBy(p ProviderInfo) map[string][]string {
	if len(f) == 0 {
		return nil
	}
	result := map[string][]string{}
	for _, m := range p.AllModels {
		ref := p.ID + "/" + m.ID
		for id, off := range f {
			if off(ref) {
				result[m.ID] = append(result[m.ID], id)
			}
		}
		slices.Sort(result[m.ID])
	}
	return result
}

func (e modelEditor) modelVisibilityHint(id string) string {
	p := e.draft.view
	ref := p.ID + "/" + id
	var hint string
	if p.listing == "only" {
		hint += "\n" + i18n.T("仅通过路由组使用")
	}
	if p.globalHidden[ref] {
		hint += "\n" + i18n.T("全局隐藏")
	}
	groups := p.keptBy[ref]
	if p.listing == "grouped" && e.Manager != nil && e.Providers.Data != nil {
		cat := e.Providers.Data
		groups = slices.Clone(groups)
		for _, group := range cat.memberGroups[ref] {
			g, ok := cat.Groups[strings.TrimPrefix(group, provider.GroupPrefix)]
			if !ok || g.Disabled || g.Hidden {
				continue
			}
			name := g.Name
			if name == "" {
				name = g.ID
			}
			if !slices.Contains(groups, name) {
				groups = append(groups, name)
			}
		}
	}
	if len(groups) > 0 {
		hint += "\n" + i18n.T("隐藏已入组的模型") + "  " + strings.Join(groups, ", ")
	}
	if agents := p.hiddenBy[id]; len(agents) > 0 {
		hint += "\n" + i18n.T("以下 Agent 已隐藏此模型") + "  " + strings.Join(agents, ", ")
	}
	return hint
}
