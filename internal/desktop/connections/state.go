package connections

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type Host interface {
	core.DialogHost
	Change(message string, apply func() error)
	Confirm(title, explanation, verb string, apply func() error)
	EditText(title, field, value string, private bool, save func(string) error)
	FetchSection(force bool)
	InvalidateRelated()
	OpenAgentHistory(id string)
	Reload()
	Requests(q stats.Query)
	SelectTab(tab string)
	Toggle(c *ui.Context, title string, on bool, apply func() error)
	Visit(section, sub string)
}

type Manager struct {
	*core.Runtime
	Host           Host
	Agents         core.Dataset[AgentCatalog]
	Providers      core.Dataset[ProviderCatalog]
	Gate           core.Dataset[GatewayView]
	gatewayFailure string
	agentMenu      core.Collection
	keyMenu        core.Collection
	modelQuery     string
}
