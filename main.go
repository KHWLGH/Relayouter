package main

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"os"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

var management magpieapi.Client

type desktop struct {
	shell
	workspace
	usageMonitor
	usageUI
	ctx                     context.Context
	win                     *mygo.Window
	originalCache           string
	cache                   *stats.Cache
	refreshPending          bool
	workerDone              chan struct{}
	preview                 map[usage.Period]*stats.Page
	searchTimer             *time.Timer
	index                   *stats.Index
	page                    *stats.Page
	query                   stats.Query
	cancelRead              context.CancelFunc
	reading, refreshing     bool
	readError, refreshError string
	quotas                  []provider.SubscriptionQuota
	trendMetric             string

	section, tab         string
	compact, showFilters bool
	filters              filterForm
	keyChoices           dataset[[]namedValue]
	exporting            bool
	selected             int
	requestList          ui.ListState
	night                bool
}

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
		TitleBarStyle: mygo.TitleBarHidden, HideWindowButtons: true, TitleBarHeight: captionHeight,
	}
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == indexCommand {
		if err := indexWorker(len(os.Args) > 2 && os.Args[2] == "--force"); err != nil {
			os.Exit(1)
		}
		return
	}
	loadDesign()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d := &desktop{ctx: ctx, originalCache: os.Getenv("XDG_CACHE_HOME"), section: "01-Usage", tab: "概览", query: stats.Query{Period: usage.Today}}
	mygo.App.WhenReady(func() {
		d.loadPreferences()
		d.preferredPeriod = periodAt(d.options.LastRange, time.Now().In(usage.Zone("")))
		d.query.Period = d.preferredPeriod
		switch tab := d.options.LastTab; tab {
		case "请求":
			d.section, d.tab = "02-Requests", tab
		case "额度", "会话", "上下文":
			d.tab = tab
		}
		d.live = true
		work := mygo.Screen.PrimaryDisplay().WorkArea
		opts := initialWindow(work)
		if d.savedWidth >= minWidth && d.savedHeight >= minHeight && work.Width > 0 && work.Height > 0 {
			opts.Width = min(d.savedWidth, work.Width)
			opts.Height = min(d.savedHeight, work.Height)
		}
		opts.BackgroundColor, opts.Content = d.paperColor(), ui.View(d.view)
		d.win = mygo.NewWindow(opts)
		d.win.OnMaximize(d.win.Invalidate)
		d.win.OnUnmaximize(d.win.Invalidate)
		d.win.OnClose(func(*mygo.CloseEvent) {
			if d.win.IsMinimized() || d.win.IsMaximized() || d.win.IsFullScreen() {
				return
			}
			w, h := d.win.Size()
			if w >= minWidth && h >= minHeight && (w != opts.Width || h != opts.Height) {
				d.savedWidth, d.savedHeight = w, h
				d.savePreferences()
			}
		})
		d.win.OnClosed(cancel)
		d.foreground = d.win.IsFocused()
		d.win.OnFocus(d.resumeMonitor)
		d.win.OnBlur(d.pauseMonitor)
		d.startRefresh(false)
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
	cancel()
	if d.running != nil {
		<-d.running.done
	}
	if d.workerDone != nil {
		<-d.workerDone
	}
	if d.index != nil {
		d.index.Close()
	}
}

func (d *desktop) refresh() { d.startRefresh(true) }

func (d *desktop) invalidateUsage() {
	if d.cancelRead != nil {
		d.cancelRead()
	}
	d.observed = nil
	d.page = nil
	d.preview = nil
	d.picker = usagePicker{}
	d.inspected = nil
	d.lastRequests = location{}
	d.previous, d.next = nil, nil
	d.clearAnalysis()
	discardData(&d.books)
	d.resetBookNavigation()
	d.requestedSession = ""
	d.focusBookSearch = false
	d.linkedSession = nil
	d.clearReader()
	d.reading = false
	d.refresh()
	if d.section == "01-Usage" && d.index != nil {
		d.loadAnalysis(true)
	}
	if d.section == "Sessions" {
		d.fetchSection(true)
	}
}

func (d *desktop) startRefresh(force bool) {
	if d.refreshing {
		d.refreshPending = d.refreshPending || force
		return
	}
	d.refreshing = true
	d.stopMonitor()
	d.refreshStage = "正在核对本机用量索引…"
	d.refreshError = ""
	ctx, stop := context.WithCancel(d.ctx)
	d.cancelRefresh = stop
	done := make(chan struct{})
	d.workerDone = done
	idx, cache := d.index, d.cache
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
			units := readUnits(settings.Ref())
			d.win.Update(func() {
				d.applyUnits(units)
				d.cache = cache
				d.index = idx
				if idx == nil {
					d.finishRefresh("无法打开本机索引，点击重试")
				} else {
					d.read()
				}
				d.loadSection()
			})
			if err != nil {
				return
			}
		}
		var observed *stats.Watch
		err := runIndex(ctx, force, d.originalCache, func(event stats.Update) {
			if event.Watch != nil {
				observed = event.Watch
			}
			d.win.Update(func() {
				if d.refreshPending || ctx.Err() != nil {
					return
				}
				d.refreshStage = event.Stage
				p := event.Page
				if p == nil {
					return
				}
				if d.preview == nil {
					d.preview = make(map[usage.Period]*stats.Page)
				}
				d.preview[p.Query.Period] = p
				if d.query == p.Query {
					d.page = p
				}
			})
		})
		if d.ctx.Err() != nil {
			return
		}
		d.win.Update(func() {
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
	d.refreshing = false
	d.refreshError = issue
	if issue != "" && d.page != nil && d.preview[d.page.Query.Period] == d.page {
		d.page = nil
	}
	d.preview = nil
	if d.refreshPending {
		d.refreshPending = false
		d.refresh()
		return
	}
	if issue == "" {
		d.read()
	}
	d.startMonitor(issue != "")
}

func (d *desktop) read() {
	if d.searchTimer != nil {
		d.searchTimer.Stop()
		d.searchTimer = nil
	}
	if d.index == nil {
		return
	}
	if d.cancelRead != nil {
		d.cancelRead()
	}
	ctx, cancel := context.WithCancel(d.ctx)
	d.cancelRead = cancel
	d.reading = true
	d.readError = ""
	q := d.query
	idx := d.index
	go func() {
		p, err := idx.Read(ctx, q)
		if ctx.Err() != nil {
			return
		}
		d.win.Update(func() {
			if ctx.Err() != nil || d.query != q {
				return
			}
			d.reading = false
			if err != nil {
				d.page = nil
				if errors.Is(err, sql.ErrNoRows) {
					if provisional := d.preview[q.Period]; provisional != nil && provisional.Query == q {
						d.page = provisional
					} else if !d.refreshing && d.refreshError == "" {
						d.startRefresh(false)
					}
				} else {
					d.readError = "暂时无法读取统计，点击重试"
				}
				return
			}
			// Keep the selected request pinned when a refresh adds newer rows.
			selected := min(d.selectedOnRead, max(0, len(p.Rows)-1))
			d.selectedOnRead = 0
			current := d.inspected
			if current == nil && d.page != nil && d.page.Query == q && d.section == "02-Requests" && d.sub == "" && d.selected >= 0 && d.selected < len(d.page.Rows) {
				current = &d.page.Rows[d.selected]
			}
			if current != nil {
				for i, r := range p.Rows {
					if sameRequest(r, *current) {
						selected = i
						if d.inspected != nil {
							d.inspected = &p.Rows[i]
						}
						break
					}
				}
			}
			d.selected = selected
			d.page = p
			d.query = p.Query
			if len(p.Callers) > 0 {
				d.readKeyChoices(false)
			}
			d.refreshAnalysis(p.Revision)
			d.loadRequestPlot()
		})
	}()
}

func (d *desktop) base() stats.Query { return stats.Query{Period: d.query.Period} }

func (d *desktop) requests(q stats.Query) {
	d.navigate(location{section: "02-Requests", tab: "请求", query: q, requestJump: true})
}

func (d *desktop) selectTab(tab string) {
	if d.options.LastTab != tab {
		d.options.LastTab = tab
		d.savePreferences()
	}
	if d.section == "01-Usage" && d.tab == tab && !d.focus.active() {
		switch tab {
		case "概览":
			d.overviewScroll.Y = 0
		case "额度":
			d.quotaScroll.Y = 0
		case "会话":
			if d.activityListMode {
				d.sessionRows.ScrollTo(0, ui.Start)
			} else {
				d.sessionScroll.Y = 0
			}
		case "上下文":
			d.contextScroll.Y = 0
		}
		return
	}
	if tab == "请求" {
		if d.section == "02-Requests" && d.sub == "" {
			if d.inspected != nil {
				d.leaveRequest()
			}
			return
		}
		to := d.lastRequests
		if to.section == "" {
			to = location{section: "02-Requests", tab: "请求", query: d.base()}
		} else if to.query.Period != d.query.Period {
			to.query.Period = d.query.Period
			to.query.Offset, to.query.Since, to.query.Before = 0, 0, 0
			to.query.Pick = stats.Span{}
			to.query.Rank = stats.RankPick{}
			to.selected, to.firstRow, to.lastRow = 0, 0, 0
		}
		d.navigate(to)
		return
	}
	if tab == "上下文" && d.section == "01-Usage" && d.tab == tab {
		d.closeContextDetail()
		return
	}
	q := d.base()
	// A session or spending cap can open all-time requests without
	// changing the period the reader picked on the overview.
	if d.preferredPeriod.Known() {
		q.Period = d.preferredPeriod
	}
	d.navigate(location{section: "01-Usage", tab: tab, query: q})
}
