package inspector

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type Host interface {
	core.DialogHost
	Arrive(to core.Location)
	Back(forward bool)
	ChangeAfter(message string, apply func() error, after func())
	Navigate(to core.Location)
	OpenConversation(id string)
	OpenProvider(id string)
	OpenProviderQuota(id string)
	OpenRouteGroup(id string)
	FindSetting(group, query string)
	RefreshInterval() time.Duration
	Reload()
	Requests(q stats.Query)
	SavePreferences()
	SessionHashes(hash string) string
	SessionHashesFor(agent, id string) string
	Visit(section, sub string)
}

type Inspector struct {
	*core.Runtime
	Host          Host
	ContextScroll ui.ScrollState
	contextAnalysis
	monitor
	privacyLog
}
