package ledger

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type Host interface {
	AccountName(id string) string
	ChangeAfter(message string, apply func() error, after func())
	ChoosePeriod(period usage.Period, id string)
	CurrentProviders() core.ProviderNames
	InvalidateActivity()
	InvalidateUsage()
	LoadAnalysis(force bool)
	Navigate(to core.Location)
	OpenConversation(id string)
	OpenRequestContext(r stats.Request)
	OpenRequestContent(r stats.Request)
	OpenRequestWire(r stats.Request)
	OpenSessionCache(hash, title string)
	OpenRoute(r stats.Request)
	Prepare(title string, read func(context.Context) (*core.Sheet, error))
	PricePicker(c *ui.Context, anchor ui.Element, counts func() map[string]int)
	PromptSheet(s *core.Sheet)
	QuotaStrip(c *ui.Context, width float32) float32
	QuotaUpdated() time.Time
	Read()
	Refresh()
	Requests(q stats.Query)
	SaveLayout()
	SavePreferences()
	Visit(section, sub string)
	WrapPeriodBar(width float32) bool
}

type Explorer struct {
	*core.Runtime
	Host              Host
	SearchTimer       *time.Timer
	TrendMetric       string
	ShowFilters       bool
	Filters           filterForm
	KeyChoices        core.Dataset[[]widgets.NamedValue]
	requestChoices    core.Dataset[requestChoices]
	exporting         bool
	Selected          int
	RequestPeek       bool
	FocusRequestList  bool
	RequestList       ui.ListState
	SelectedOnRead    int
	otherOpen         bool
	otherLimit        int
	FocusLedgerSearch bool
	LastRequests      core.Location
	RequestJump       bool
	Plot              core.Dataset[stats.RequestPlot]
	AlternatePlot     *stats.RequestPlot
	Ranking           PlotRanking
	PlotSpec          stats.PlotSpec
	plotYear          int
	Inspected         *stats.Request
	InspectFirst      int
	InspectLast       int
	OverviewScroll    ui.ScrollState
	ReduceMotion      bool
	rain              rainClock
	overviewLimit     map[string]int
	Rankings          map[string]overviewOrder
	OverviewJump      string
	TokenDetailsOpen  bool
	showHiddenAgents  bool
}
