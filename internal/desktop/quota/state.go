package quota

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type Host interface {
	core.DialogHost
	ApplyUnits(u *widgets.DisplayUnits)
	Change(message string, apply func() error)
	ChangeAfter(message string, apply func() error, after func())
	ChooseLogin()
	EditSpendLimit(id, key, period string, tokens bool)
	OpenSettings(group string)
	OpenProvider(id string)
	Requests(q stats.Query)
	SavePreferences()
	SaveTray(key string, old, value any)
	QuotaChanged()
	SelectTab(tab string)
	Visit(section, sub string)
}

type Dashboard struct {
	*core.Runtime
	Host        Host
	QuotaScroll ui.ScrollState
	TrayPrefs   TrayPreferences
	Quotas      []provider.SubscriptionQuota
	quotaRefresh
	AccountAPI                     magpieapi.Client
	QuotaDisplay                   allowance.QuotaPresentation
	QuotaReadAt                    time.Time
	Budgets                        core.Dataset[[]SpendCap]
	checkinAuto                    map[string]bool
	QuotaHistory                   core.Dataset[QuotaArchive]
	QuotaJump                      string
	focusOverviewQuota             bool
	quotaAwaitingLedger            bool
	TableExpanded                  map[string]bool
	TableAll                       bool
	showOffCheckins                bool
	offCheckins                    []provider.SubscriptionQuota
	quotaExcluded, quotaExcludedBy []string
	checking                       bool
	checkProgress                  string
	checkResults                   []checkinResult
	resetSince                     map[quotaAccount]time.Time
	warmAccounts                   map[string][]string
	capTargets                     map[string]allowance.CapTarget
	warmed                         map[quotaAccount]time.Time
	QuotaQuery                     string
	FocusQuotaSearch               bool
	ShowHiddenCards                bool
	QuotaSort                      string
	quotaDesc                      bool
	CardLine                       map[string]string
	CardCycle                      map[string]int64
	ZoomCurve                      string
}

func (d *Dashboard) QuotaUpdated() time.Time { return d.QuotaReadAt }
