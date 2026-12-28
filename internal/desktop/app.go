package desktop

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"os"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/fx"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/ledger"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/indexworker"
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

func (d *desktop) Refresh() { d.startRefresh(true) }

func (d *desktop) InvalidateUsage() {
	if d.CancelRead != nil {
		d.CancelRead()
	}
	d.observed = nil
	d.Page = nil
	d.Preview = nil
	d.Picker = widgets.UsagePicker{}
	d.Inspected = nil
	d.LastRequests = core.Location{}
	d.Previous, d.Next = nil, nil
	d.clearAnalysis()
	core.DiscardData(&d.Books)
	d.ResetBookNavigation()
	d.RequestedSession = ""
	d.FocusBookSearch = false
	d.LinkedSession = nil
	d.ClearReader()
	d.Reading = false
	d.Refresh()
	if d.Section == "01-Usage" && d.Index != nil {
		d.LoadAnalysis(true)
	}
	if d.Section == "Sessions" {
		d.FetchSection(true)
	}
}

func (d *desktop) startRefresh(force bool) {
	if d.Refreshing {
		d.refreshPending = d.refreshPending || force
		return
	}
	d.Refreshing = true
	d.stopMonitor()
	d.refreshStage = "正在核对本机用量索引…"
	d.RefreshError = ""
	ctx, stop := context.WithCancel(d.Ctx)
	d.cancelRefresh = stop
	done := make(chan struct{})
	d.workerDone = done
	idx, cache := d.Index, d.cache
	go func() {
		defer close(done)
		if idx == nil {
			var err error
			if cache == nil {
				var opened stats.Cache
				opened, err = stats.Open()
				if err == nil {
					cache = &opened
				}
			}
			if err == nil {
				idx, err = cache.Index()
			}
			units := widgets.ReadUnits(settings.Ref())
			d.Win.Update(func() {
				d.ApplyUnits(units)
				d.cache = cache
				d.Index = idx
				if idx == nil {
					d.finishRefresh("无法打开本机索引，点击重试")
				} else {
					d.Read()
				}
				d.loadSection()
			})
			if err != nil {
				return
			}
		}
		var observed *stats.Watch
		err := indexworker.Refresh(ctx, force, d.originalCache, func(event stats.Update) {
			if event.Watch != nil {
				observed = event.Watch
			}
			d.Win.Update(func() {
				if d.refreshPending || ctx.Err() != nil {
					return
				}
				d.refreshStage = event.Stage
				p := event.Page
				if p == nil {
					return
				}
				if d.Preview == nil {
					d.Preview = make(map[usage.Period]*stats.Page)
				}
				d.Preview[p.Query.Period] = p
				if d.Query == p.Query {
					d.Page = p
				}
			})
		})
		if d.Ctx.Err() != nil {
			return
		}
		d.Win.Update(func() {
			if ctx.Err() != nil {
				d.finishRefresh("更新已取消，点击继续")
			} else if err != nil {
				d.finishRefresh("账本更新失败，点击重试")
			} else {
				d.observed = observed
				d.lastScan = time.Now()
				d.finishRefresh("")
			}
		})
	}()
}

func (d *desktop) finishRefresh(issue string) {
	if d.cancelRefresh != nil {
		d.cancelRefresh()
		d.cancelRefresh = nil
	}
	d.Refreshing = false
	d.RefreshError = issue
	if issue != "" && d.Page != nil && d.Preview[d.Page.Query.Period] == d.Page {
		d.Page = nil
	}
	d.Preview = nil
	if d.refreshPending {
		d.refreshPending = false
		d.Refresh()
		return
	}
	if issue == "" {
		d.Read()
	}
	d.startMonitor(issue != "")
}

func (d *desktop) Read() {
	if d.SearchTimer != nil {
		d.SearchTimer.Stop()
		d.SearchTimer = nil
	}
	if d.Index == nil {
		return
	}
	if d.CancelRead != nil {
		d.CancelRead()
	}
	ctx, cancel := context.WithCancel(d.Ctx)
	d.CancelRead = cancel
	d.Reading = true
	d.ReadError = ""
	q := d.Query
	idx := d.Index
	go func() {
		p, err := idx.Read(ctx, q)
		if ctx.Err() != nil {
			return
		}
		d.Win.Update(func() {
			if ctx.Err() != nil || d.Query != q {
				return
			}
			d.Reading = false
			if err != nil {
				d.Page = nil
				if errors.Is(err, sql.ErrNoRows) {
					if provisional := d.Preview[q.Period]; provisional != nil && provisional.Query == q {
						d.Page = provisional
					} else if !d.Refreshing && d.RefreshError == "" {
						d.startRefresh(false)
					}
				} else {
					d.ReadError = "暂时无法读取统计，点击重试"
				}
				return
			}
			// Keep the selected request pinned when a refresh adds newer rows.
			selected := min(d.SelectedOnRead, max(0, len(p.Rows)-1))
			d.SelectedOnRead = 0
			current := d.Inspected
			if current == nil && d.Page != nil && d.Page.Query == q && d.Section == "02-Requests" && d.Sub == "" && d.Selected >= 0 && d.Selected < len(d.Page.Rows) {
				current = &d.Page.Rows[d.Selected]
			}
			if current != nil {
				for i, r := range p.Rows {
					if ledger.SameRequest(r, *current) {
						selected = i
						if d.Inspected != nil {
							d.Inspected = &p.Rows[i]
						}
						break
					}
				}
			}
			d.Selected = selected
			d.Page = p
			d.Query = p.Query
			if len(p.Callers) > 0 {
				d.ReadKeyChoices(false)
			}
			d.refreshAnalysis(p.Revision)
			d.LoadRequestPlot()
		})
	}()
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
