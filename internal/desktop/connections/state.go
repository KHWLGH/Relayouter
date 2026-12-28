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
	OpenProviderQuota(id string)
	Showing(s *core.Sheet) bool
	Toggle(c *ui.Context, title string, on bool, apply func() error)
	StartGateway()
	StopGateway()
	Visit(section, sub string)
}

type Manager struct {
	*core.Runtime
	Host           Host
	Agents         core.Dataset[AgentCatalog]
	Providers      core.Dataset[ProviderCatalog]
	ProviderMenu   core.Collection
	GroupMenu      core.Collection
	ProviderTab    string
	Gate           core.Dataset[GatewayView]
	GatewayFailure string
	GatewayBusy    bool
	agentMenu      core.Collection
	keyMenu        core.Collection
	modelQuery     string
}
