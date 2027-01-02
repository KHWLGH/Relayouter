package connections

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Cache only the capabilities needed by the menu, never request headers
// or unmasked account names.
type modelProbeOptions struct {
	clients   map[string]string
	served    int
	disabled  bool
	decisions map[string]bool
}

func modelProbeOptionsFor(p *provider.Provider, available []catalog.Model) modelProbeOptions {
	out := modelProbeOptions{clients: p.TestClients(), disabled: p.ModelTest() != ""}
	if p.Decides() {
		for _, m := range available {
			if m.Decides || p.DecidesModel(m.ID) {
				if out.decisions == nil {
					out.decisions = map[string]bool{}
				}
				out.decisions[m.ID] = true
			}
		}
	}
	if p.Account == nil {
		return out
	}
	picks := p.TestPicks()
	for _, k := range picks {
		if !k.Off {
			out.served++
		}
	}
	if picks == nil && p.Account.User != "" {
		out.served = 1
	}
	if out.served == 1 && p.Account.Agent != "codex" {
		out.served = 0
	}
	return out
}

var modelProbeClients = []struct{ id, label string }{
	{provider.ClientCodex, "模拟 Codex 测试"},
	{provider.ClientClaudeCode, "模拟 Claude Code 测试"},
}

func (e modelEditor) probeMenu(menu *ui.Menu, id string) {
	p := e.draft.view
	if p.modelState == nil || id == "*" || p.media.skipChatTest(id) || e.draft.base.media.skipChatTest(id) {
		return
	}
	o := p.modelState.tests
	if o.disabled || o.decisions[id] || p.preferences[id].after.api == string(provider.DecideAPI) {
		return
	}
	busy := e.busy || p.away[id] || p.noAPI[id]
	for _, client := range modelProbeClients {
		why, available := o.clients[client.id]
		if !available {
			continue
		}
		item := menu.Item(i18n.T(client.label)).Disabled(busy || why != "")
		if why != "" {
			item.Tooltip(i18n.T("请先通过本机网关发送一次 Claude Code 请求"))
		}
		if item.Chosen() {
			e.testDraftAs(id, client.id)
		}
	}
	if o.served > 0 && e.creating == nil {
		item := menu.Item(i18n.T("核对实际回答模型")).Disabled(busy || e.pending() || !p.Allowed[id])
		if item.Chosen() {
			e.checkServed(id)
		}
	}
}

// WithModelAPIs is a copy used by one test only. An empty override is
// significant when a saved protocol has just been reset to Auto.
func (p ProviderInfo) probeTarget(live *provider.Provider, id string) *provider.Provider {
	if change, ok := p.preferences[id]; ok && change.after.api != change.before.api {
		next := live.WithModelAPIs(map[string]provider.Protocol{id: provider.Protocol(change.after.api)})
		return &next
	}
	return live
}
