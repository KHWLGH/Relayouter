package connections

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type Host interface {
	core.DialogHost
	PluginActions(c *ui.Context, kind, id, name string)
	Change(message string, apply func() error)
	ChangeAfter(message string, apply func() error, after func())
	WriteProviderModels(apply func() error, done func(bool))
	Confirm(title, explanation, verb string, apply func() error)
	EditText(title, field, value string, private bool, save func(string) error)
	FetchSection(force bool)
	FetchQuota(ask bool, one *provider.SubscriptionQuota)
	InvalidateRelated()
	RepriceUsage()
	OpenHubClients()
	OpenAgentHistory(id string)
	OpenAgentResources(agentID, kind string)
	OpenRecentCalls()
	Reload()
	Requests(q stats.Query)
	OpenProviderQuota(id string)
	OpenQuotaAccount(id, user string)
	AccountVisibility(c *ui.Context)
	Showing(s *core.Sheet) bool
	Toggle(c *ui.Context, title string, on bool, apply func() error)
	StartGateway()
	StopGateway()
	Visit(section, sub string)
}

type Manager struct {
	*core.Runtime
	Host                      Host
	Agents                    core.Dataset[AgentCatalog]
	Providers                 core.Dataset[ProviderCatalog]
	ProviderMenu              core.Collection
	GroupMenu                 core.Collection
	ProviderTab               string
	modelsExpanded            bool
	Gate                      core.Dataset[GatewayView]
	GatewayFailure            string
	GatewayBusy               bool
	GatewayRetrying           bool
	agentMenu                 core.Collection
	requestedAgentTab         string
	agentPreview              *agentChoicePreview
	agentTarget               fieldTarget
	keyMenu                   core.Collection
	lastProviderSearch        string
	filteredCatalog           *ProviderCatalog
	filteredProviders         []widgets.Item
	detailProvider            string
	modelQuery, mediaQuery    string
	activeModels              *providerModelPanel
	modelQueue                []*providerModelPanel
	modelDefaults             map[string]modelDefault
	modelFailures             map[string]*modelFailure
	visibility                visibilitySearch
	accountQuery, accountJump string
	focusModels               bool
	activeKeys                *credentialList
	keyVisibility             uint64
}

// A blur and a focus can both occur between two rendered frames, especially
// when the user hides the window in the tray. Invalidate even pending reads.
func (d *Manager) HideKeyValues() {
	d.keyVisibility++
	if d.activeKeys != nil {
		d.activeKeys.hide()
	}
}

func (d *Manager) ConnectionShortcuts(c *ui.Context) {
	if c.Shortcut(ui.Cmd, ui.KeyN) && !d.Saving {
		switch d.Section {
		case "03-Providers":
			if d.Providers.Data == nil {
				return
			}
			if d.Sub == "路由组" {
				d.EditGroup("")
			} else {
				d.AddProvider()
			}
		case "Gateway":
			d.CreateKey()
		}
	}
	if !c.Shortcut(ui.Cmd, ui.KeyF) {
		return
	}
	switch d.Section {
	case "Agents":
		if d.visibility.agentPanel {
			d.visibility.focus = true
			return
		}
		if d.visibility.widePicker {
			d.visibility.focusPicker = true
			return
		}
		d.agentMenu.FocusSearch = true
	case "Gateway":
		if d.Sub == "模型列表" {
			d.visibility.focus = true
			return
		}
		if d.Sub != "网关密钥" {
			d.Host.Visit("Gateway", "网关密钥")
		}
		d.keyMenu.FocusSearch = true
	case "03-Providers":
		if d.Sub == "路由组" {
			d.GroupMenu.FocusSearch = true
			return
		}
		d.ProviderTab = "可用模型"
		d.focusModels = true
	}
}
