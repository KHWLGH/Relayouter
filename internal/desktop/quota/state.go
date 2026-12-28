package quota

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type Host interface {
	core.DialogHost
	ApplyUnits(u *widgets.DisplayUnits)
	Change(message string, apply func() error)
	ChangeAfter(message string, apply func() error, after func())
	ChooseLogin()
	Confirm(title, explanation, verb string, apply func() error)
	OpenSettings(group string)
	OpenProvider(id string)
	Requests(q stats.Query)
	SavePreferences()
	SelectTab(tab string)
	Visit(section, sub string)
}

type Dashboard struct {
	*core.Runtime
	Host        Host
	QuotaScroll ui.ScrollState
	Quotas      []provider.SubscriptionQuota
	quotaView
	QuotaLoading bool
}

func (d *Dashboard) QuotaUpdated() time.Time { return d.QuotaReadAt }
