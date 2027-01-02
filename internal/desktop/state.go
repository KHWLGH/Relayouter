package desktop

import (
	"context"
	"time"

	"github.com/egoist/mygo"

	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/appupdate"
	"github.com/yetone/magpie/relayouter/internal/backend"
	"github.com/yetone/magpie/relayouter/internal/desktop/connections"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/history"
	"github.com/yetone/magpie/relayouter/internal/desktop/inspector"
	"github.com/yetone/magpie/relayouter/internal/desktop/ledger"
	"github.com/yetone/magpie/relayouter/internal/desktop/preferences"
	"github.com/yetone/magpie/relayouter/internal/desktop/quota"
	"github.com/yetone/magpie/relayouter/internal/desktop/resources"
	"github.com/yetone/magpie/relayouter/internal/desktop/tray"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type desktop struct {
	*core.Runtime
	connections.Manager
	history.Browser
	inspector.Inspector
	ledger.Explorer
	preferences.Editor
	quota.Dashboard
	resources.Library
	appearance                           appearance
	Dialog, loadingSheet                 *core.Sheet
	discard                              leaveAction
	quitAfterSave                        bool
	cancelSheet                          context.CancelFunc
	parents                              []sheetParent
	originalCache                        string
	updatedStart                         *appupdate.Previous
	cache                                *stats.Cache
	refreshPending                       bool
	indexTask                            *indexTask
	monitors                             *backend.Monitors
	noticeSlot                           int
	tray                                 *mygo.Tray
	viewWork                             viewWork
	prepareMainView                      func()
	trayPanel                            *mygo.Window
	trayToday                            core.Dataset[stats.Page]
	trayTimer                            *time.Timer
	trayNumber                           string
	trayTip                              string
	trayPage                             int
	trayModels                           tray.Switcher
	trayCopiedUntil                      time.Time
	quitting, quitOnClose, manualGateway bool
	allowCodexRestart                    bool
	network                              core.NetworkPrefs
	stopPrices                           context.CancelFunc
	openAtLogin                          bool
	gatewayDone                          chan struct{}
	checkingStop                         bool
	externalGateway                      bool
	zoomPercent                          int
	observed                             *stats.Watch
	refreshStage                         string
	cancelRefresh                        context.CancelFunc
	cancelMonitor                        context.CancelFunc
	lastScan                             time.Time
	autoScan                             bool
	commandState
	prefFile         string
	prefError        string
	recoveredFile    string
	savedWidth       int
	savedHeight      int
	preferTopNav     bool
	preferredPeriod  usage.Period
	analysisRevision int64
}

// Bind every controller to this window. Host calls route back through
// the shell, keeping sibling feature packages independent.
func newDesktop() *desktop {
	d := &desktop{Runtime: &core.Runtime{}, zoomPercent: 100}
	d.Manager = connections.Manager{Runtime: d.Runtime, Host: d}
	d.Browser = history.Browser{Runtime: d.Runtime, Host: d}
	d.Inspector = inspector.Inspector{Runtime: d.Runtime, Host: d}
	d.Explorer = ledger.Explorer{Runtime: d.Runtime, Host: d}
	d.Editor = preferences.Editor{Runtime: d.Runtime, Host: d}
	d.Dashboard = quota.Dashboard{Runtime: d.Runtime, Host: d}
	d.Library = resources.Library{Runtime: d.Runtime, Host: d}
	return d
}
