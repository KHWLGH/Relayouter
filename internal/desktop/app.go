package desktop

import (
	"context"
	"errors"
	"log"
	"os"
	"time"

	"github.com/egoist/mygo"
	mygoview "github.com/egoist/mygo/relayouter-view"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/fx"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/assets"
	"github.com/yetone/magpie/relayouter/internal/appupdate"
	"github.com/yetone/magpie/relayouter/internal/backend"
	"github.com/yetone/magpie/relayouter/internal/datadir"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/preferences"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func Run() {
	mygo.App.SetName("Relayouter")
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	loadStartupLanguage()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d := newDesktop()
	d.Ctx = ctx
	d.start(nil, cancel)
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
	cancel()
	if d.Win == nil {
		d.waitAndCloseIndex()
		return
	}
	defer backend.Shutdown()
	d.Updates.Wait()
	d.updatedStart.Confirm()
	if d.gatewayDone != nil {
		<-d.gatewayDone
	}
	if d.monitors != nil {
		d.monitors.Wait()
	}
	d.waitAndCloseIndex()
}

func (d *desktop) start(chooser *mygo.Window, cancel context.CancelFunc) {
	notice, err := datadir.Start(true)
	var choice *datadir.ChoiceRequired
	if chooser == nil && errors.As(err, &choice) {
		mygo.App.WhenReady(func() {
			openFirstStorage(choice.State, func(window *mygo.Window) { d.start(window, cancel) })
		})
		return
	}
	if err != nil {
		mygo.App.WhenReady(func() {
			mygo.Dialog.Error(i18n.T("无法打开 Relayouter 数据目录"), i18n.T(err.Error()))
			mygo.App.Quit()
		})
		return
	}
	version := preferences.ClientVersion()
	var pending *appupdate.Previous
	var skipped string
	var recoveryErr error
	if appupdate.Feed != "" {
		var restart bool
		pending, restart, skipped, recoveryErr = appupdate.Start(version)
		if restart {
			// Relaunch closes the instance socket first. Starting the
			// restored EXE directly would forward to this dying instance.
			mygo.App.WhenReady(func() { mygo.App.Relaunch() })
			return
		}
	}
	backend.Initialize()
	appupdate.Configure(version)
	d.loadPreferences()
	d.applyNetwork()
	backend.AllowCodexRestart(d.allowCodexRestart)
	d.originalCache = os.Getenv("XDG_CACHE_HOME")
	d.updatedStart = pending
	gateway.WhileServing = append(gateway.WhileServing, d.KeepResourceSync)
	if !backgroundAutomation {
		gateway.WhileServing = append(gateway.WhileServing, preferences.RunAutoBackup)
	}
	attachServices := d.prepareServices()
	if chooser == nil {
		widgets.LoadDesign()
	}
	if err := preferences.RegisterPluginProtocol(); err != nil {
		log.Print(err)
	}
	d.Section, d.Tab, d.Query = "01-Usage", "概览", stats.Query{Period: usage.Today}
	mygo.App.OnSecondInstance(func([]string, string) { d.revealWindow() })
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { d.quitting = true })
	mygo.App.OnQuitCanceled(func() { d.quitting = false })
	mygo.App.WhenReady(func() {
		prefs := d.readDisplay()
		d.loadAppearance(prefs)
		if notice != "" {
			d.Tell(notice)
		}
		if skipped != "" {
			d.Updates.Options.Skipped = skipped
			d.SavePreferences()
			d.Tell(i18n.F("新版启动失败，已恢复到 %s", version))
		}
		if recoveryErr != nil {
			d.Tell(recoveryErr.Error())
		}
		stopAppearance := mygo.Theme.OnUpdated(d.applyAppearance)
		stopLanguage := mygo.App.OnLocaleChanged(func(string) {
			if d.Display != nil && d.Display.Lang == "system" && i18n.Lang() != i18n.Pick("system") {
				d.loadAppearance(d.Display)
			}
		})
		d.preferredPeriod = periodAt(d.Options.LastRange, time.Now().In(usage.Zone("")))
		d.Query.Period = d.preferredPeriod
		switch tab := d.Options.LastTab; tab {
		case "请求":
			d.Section, d.Tab = "02-Requests", tab
		case "额度", "会话", "上下文":
			d.Tab = tab
		}
		d.Live = true
		work := mygo.Screen.PrimaryDisplay().WorkArea
		opts := d.initialWindow(work)
		opts.Hidden = backgroundAutomation || chooser == nil && prefs.OpenInTray
		opts.AlwaysOnTop = prefs.OnTop
		opts.SkipTaskbar = backgroundAutomation
		opts.BackgroundColor, opts.Content = d.paperColor(), ui.View(d.view)
		d.Win = d.newMainWindow(opts)
		_ = d.Win.SetIcon(assets.Icon)
		if chooser != nil {
			// Closing the last MyGo window would quit the application.
			chooser.Close()
		}
		if !backgroundAutomation {
			d.installTray()
			d.StartUpdates()
		}
		d.loadTrayPreferences(prefs)
		if opts.Hidden && d.tray == nil && !backgroundAutomation {
			d.Win.Show()
		}
		d.Win.OnMaximize(d.Win.Invalidate)
		d.Win.OnUnmaximize(d.Win.Invalidate)
		d.Win.OnClose(func(e *mygo.CloseEvent) {
			if d.closeToTray() {
				e.PreventDefault()
				d.Win.Hide()
			} else if d.deferQuit() {
				e.PreventDefault()
				if !d.quitAfterSave {
					d.Win.Update(d.revealWindow)
					return
				}
			}
			if d.Win.IsMinimized() || d.Win.IsMaximized() || d.Win.IsFullScreen() {
				return
			}
			w, h := d.Win.Size()
			if w >= minWidth && h >= minHeight && (w != opts.Width || h != opts.Height) {
				d.savedWidth, d.savedHeight = w, h
				d.SavePreferences()
			}
		})
		d.Win.OnClosed(func() {
			stopAppearance()
			stopLanguage()
			cancel()
			d.Updates.Stop()
			d.ClosePluginPages()
			if d.trayTimer != nil {
				d.trayTimer.Stop()
			}
			if d.trayPanel != nil {
				d.trayPanel.Close()
			}
			if d.tray != nil {
				d.tray.Destroy()
				d.tray = nil
			}
		})
		d.Foreground = d.Win.IsFocused()
		d.Win.OnFocus(func() {
			d.refreshLoginItem()
			d.refreshDisplay(settings.RefWhole())
			d.resumeMonitor()
		})
		d.Win.OnBlur(d.pauseMonitor)
		hide := func() {
			d.HideKeyValues()
			d.SetTraceHidden(true)
			d.SetPluginVisibility(false)
		}
		show := func() {
			d.SetTraceHidden(false)
			d.SetPluginVisibility(true)
		}
		d.Win.OnHide(hide)
		d.Win.OnMinimize(hide)
		d.Win.OnShow(show)
		d.Win.OnRestore(show)
		attachServices()
	})
}

// Only main-window reads can wait. The gateway, notifications and tray
// panel continue to consume their own updates while the window is hidden.
type viewWork struct {
	hidden  bool
	read    bool
	section bool
	quota   bool
}

func (d *desktop) resumeView() {
	work := d.viewWork
	d.viewWork = viewWork{}
	// The foreground monitor sleeps while hidden and can be disabled
	// entirely. Check even when no event requested a deferred read.
	if work.hidden && d.Page != nil && !d.Page.Current() {
		d.discardUsage()
		work.read = true
		if d.Index != nil && (d.Section == "01-Usage" || d.Section == "Sessions") {
			work.section = true
		}
	}
	if work.read {
		if d.Page != nil && d.Page.Query != d.Query {
			d.Page = nil
		}
		d.Read()
	}
	if work.quota && d.usesQuota() {
		d.RefreshQuotaCache()
	}
	if work.section {
		d.loadSection()
	}
}

func (d *desktop) newMainWindow(opts mygo.WindowOptions) *mygo.Window {
	if backgroundAutomation {
		// The inspector needs the main view even when drawing offscreen.
		return mygo.NewWindow(opts)
	}
	d.viewWork.hidden = opts.Hidden
	view := mygoview.New(opts.Content, opts.Hidden)
	view.OnRelease = func() {
		if d.Index != nil {
			d.Index.ReleaseHistoryCache()
		}
	}
	d.prepareMainView = view.Prepare
	opts.Content = view
	win := mygo.NewWindow(opts)
	hide := func() {
		d.viewWork.hidden = true
		view.Hide()
	}
	show := func() {
		if !win.IsVisible() || win.IsMinimized() {
			return
		}
		view.Show()
		d.resumeView()
	}
	win.OnHide(hide)
	win.OnMinimize(hide)
	win.OnRestore(show)
	win.OnClosed(view.Close)
	win.OnShow(show)
	return win
}

func (d *desktop) RestartUpdated() {
	if d.Saving || d.GatewayBusy || d.Dialog != nil {
		d.Tell("请等当前操作完成后再重启")
		return
	}
	if d.Running != nil && d.Running.Server != nil && d.Running.Server.Busy().Any() {
		d.Tell("网关仍在处理请求或等待工具结果，请稍后重启")
		return
	}
	mygo.App.Relaunch()
}

// Inline changes and form submissions share one writer. A native file picker
// also marks its form busy, but has no save completion to wait for.
func (d *desktop) deferQuit() bool {
	if d.Saving {
		d.quitAfterSave = true
		return true
	}
	// An earlier provider can still have a failed save after the queue drains.
	if d.HasUnsavedModels() {
		d.discard = leaveApp
		return true
	}
	return d.confirmDiscard(leaveApp)
}

func (d *desktop) finishSave(err error) {
	d.Saving = false
	d.resumeQuit(err)
}

func (d *desktop) resumeQuit(err error) {
	if !d.quitAfterSave || err == nil && d.Saving {
		return
	}
	d.quitAfterSave = false
	if err != nil {
		d.revealWindow()
		return
	}
	// Recheck any parent draft after the submit callback restores its form.
	d.Win.Update(mygo.App.Quit)
}

func (d *desktop) Requests(q stats.Query) {
	q.Session = d.SessionHashes(q.Session)
	d.Navigate(core.Location{Section: "02-Requests", Tab: "请求", Query: q, RequestJump: true})
}

func (d *desktop) SelectTab(tab string) {
	if d.Options.LastTab != tab {
		d.Options.LastTab = tab
		d.SavePreferences()
	}
	if d.Section == "01-Usage" && d.Tab == tab && !d.Focus.Active() {
		switch tab {
		case "概览":
			d.OverviewScroll.Y = 0
		case "额度":
			d.QuotaScroll.Y = 0
		case "会话":
			if d.ActivityListMode {
				d.SessionRows.ScrollTo(0, ui.Start)
			} else {
				d.SessionScroll.Y = 0
			}
		case "上下文":
			d.ContextScroll.Y = 0
		}
		return
	}
	if tab == "请求" {
		if d.Section == "02-Requests" && d.Sub == "" {
			if d.Inspected != nil {
				d.LeaveRequest()
			}
			return
		}
		to := d.LastRequests
		if to.Section == "" {
			to = core.Location{Section: "02-Requests", Tab: "请求", Query: d.Base()}
		} else if to.Query.Period != d.Query.Period {
			to.Query.Period = d.Query.Period
			to.Query.Offset, to.Query.Since, to.Query.Before = 0, 0, 0
			to.Query.Pick = stats.Span{}
			to.Query.Rank = stats.RankPick{}
			to.Selected, to.FirstRow, to.LastRow = 0, 0, 0
		}
		d.Navigate(to)
		return
	}
	if tab == "上下文" && d.Section == "01-Usage" && d.Tab == tab {
		d.CloseContextDetail()
		return
	}
	q := d.Base()
	// A session or spending cap can open all-time requests without
	// changing the period the reader picked on the overview.
	if d.preferredPeriod.Known() {
		q.Period = d.preferredPeriod
	}
	d.Navigate(core.Location{Section: "01-Usage", Tab: tab, Query: q})
}

func (d *desktop) ApplyUnits(u *widgets.DisplayUnits) {
	if d.Display != nil {
		u.SetTrayCurrency(d.Display.TrayCurrency)
	}
	widgets.UsageUnits.Store(u)
	if u.Rate.CNYPerUSD == 0 || !u.Rate.Stale() || d.Win == nil {
		return
	}
	// Soon has already started the fetch. Redraw on a new observation
	// without waiting for the next quota refresh or changing newer settings.
	go func() {
		fx.Settle()
		if d.Ctx.Err() != nil || widgets.UsageUnits.Load() != u {
			return
		}
		updated := *u
		updated.Rate = fx.Soon()
		if updated.Rate.At.After(u.Rate.At) && widgets.UsageUnits.CompareAndSwap(u, &updated) {
			d.Win.Update(func() {
				if d.trayPanel != nil {
					d.trayPanel.Invalidate()
				}
			})
		}
	}()
}
