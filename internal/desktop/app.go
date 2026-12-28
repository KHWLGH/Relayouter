package desktop

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/fx"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

// The Windows screen module and WindowOptions both use DIPs. Apply the
// available space once, even when the desktop is scaled to 150% or 200%.
const defaultWidth, defaultHeight = 900, 600

const minWidth, minHeight = 660, 460

func initialWindow(work mygo.Rectangle) mygo.WindowOptions {
	width, height := defaultWidth, defaultHeight
	if work.Width > 0 && work.Height > 0 {
		width = min(width, work.Width*90/100)
		height = min(height, work.Height*90/100)
	}
	return mygo.WindowOptions{
		Title: "Relayouter", Width: width, Height: height,
		MinWidth: min(minWidth, width), MinHeight: min(minHeight, height),
		TitleBarStyle: mygo.TitleBarHidden, HideWindowButtons: true, TitleBarHeight: widgets.CaptionHeight,
	}
}

func Run() {
	widgets.LoadDesign()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d := newDesktop()
	d.Ctx, d.originalCache = ctx, os.Getenv("XDG_CACHE_HOME")
	d.Section, d.Tab, d.Query = "01-Usage", "概览", stats.Query{Period: usage.Today}
	mygo.App.WhenReady(func() {
		d.loadPreferences()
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
		opts := initialWindow(work)
		if d.savedWidth >= minWidth && d.savedHeight >= minHeight && work.Width > 0 && work.Height > 0 {
			opts.Width = min(d.savedWidth, work.Width)
			opts.Height = min(d.savedHeight, work.Height)
		}
		opts.BackgroundColor, opts.Content = d.paperColor(), ui.View(d.view)
		d.Win = mygo.NewWindow(opts)
		d.Win.OnMaximize(d.Win.Invalidate)
		d.Win.OnUnmaximize(d.Win.Invalidate)
		d.Win.OnClose(func(*mygo.CloseEvent) {
			if d.Win.IsMinimized() || d.Win.IsMaximized() || d.Win.IsFullScreen() {
				return
			}
			w, h := d.Win.Size()
			if w >= minWidth && h >= minHeight && (w != opts.Width || h != opts.Height) {
				d.savedWidth, d.savedHeight = w, h
				d.SavePreferences()
			}
		})
		d.Win.OnClosed(cancel)
		d.Foreground = d.Win.IsFocused()
		d.Win.OnFocus(d.resumeMonitor)
		d.Win.OnBlur(d.pauseMonitor)
		d.startRefresh(false)
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
	cancel()
	if d.Running != nil {
		<-d.Running.Done
	}
	if d.workerDone != nil {
		<-d.workerDone
	}
	if d.Index != nil {
		d.Index.Close()
	}
}

func (d *desktop) Requests(q stats.Query) {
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
			d.Win.Invalidate()
		}
	}()
}
