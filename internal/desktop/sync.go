package desktop

import (
	"context"
	"database/sql"
	"errors"
	"runtime"
	"time"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/backend"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/ledger"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/indexworker"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func (d *desktop) Refresh() { d.startRefresh(true) }

// The window can close before its queued startup callback installs d.Index.
// Keep the handle with the worker until shutdown, even if that callback is
// never delivered. Only the worker writes index, before closing done.
type indexTask struct {
	done  chan struct{}
	index *stats.Index
}

func (d *desktop) IndexWorkerDone() <-chan struct{} {
	if d.Refreshing && d.indexTask != nil {
		return d.indexTask.done
	}
	return nil
}

func (d *desktop) waitAndCloseIndex() {
	if task := d.indexTask; task != nil {
		<-task.done
		if task.index != nil {
			task.index.Close()
		}
		d.indexTask = nil
	}
}

func (d *desktop) UpdateFinished() {
	if d.refreshPending && !d.Refreshing {
		d.refreshPending = false
		d.Refresh()
	}
	d.Settings.Stale = true
}

// Provider-specific and shared model prices affect the same historical
// totals. Keep navigation, request selection and session filters intact.
func (d *desktop) RepriceUsage() {
	if d.CancelRead != nil {
		d.CancelRead()
	}
	d.Page, d.Preview, d.Reading = nil, nil, false
	d.InvalidateActivity()
	d.Budgets.Stale = true
	if d.Section == "01-Usage" {
		d.LoadAnalysis(true)
	}
	d.Refresh()
}

func (d *desktop) retryLedger() {
	if d.ReadError != "" && d.RefreshError == "" && d.Index != nil {
		d.Read()
		return
	}
	d.Refresh()
}

// A manual time-zone change and a day rollover both invalidate the ledger.
// Only a relative preset follows the new day. A drill-down keeps its dates.
func (d *desktop) refreshUsageClock(now time.Time) {
	s := settings.Ref()
	if widgets.DisplayZone() != s.Location() {
		d.ApplyUnits(widgets.ReadUnits(s))
	}
	if d.Options.LastRange != "" {
		active := d.Query.Period == d.preferredPeriod
		d.preferredPeriod = periodAt(d.Options.LastRange, now.In(usage.Zone("")))
		if active {
			d.Query.Period = d.preferredPeriod
		}
	}
}

// Drop all views derived from a scope, including the pinned request
// and session reader, before allowing a new read to replace them.
func (d *desktop) discardUsage() {
	d.refreshUsageClock(time.Now())
	if d.CancelRead != nil {
		d.CancelRead()
	}
	d.observed = nil
	d.Page = nil
	core.DiscardData(&d.trayToday)
	d.Preview = nil
	d.Picker = widgets.UsagePicker{}
	d.Inspected = nil
	d.LastRequests = core.Location{}
	d.Previous, d.Next = nil, nil
	d.clearAnalysis()
	core.DiscardData(&d.hits)
	d.hitTerm, d.hitBook = "", nil
	d.source, d.matches = commandSource{}, nil
	core.DiscardData(&d.Books)
	d.ResetBookNavigation()
	d.RequestedSession = ""
	d.FocusBookSearch = false
	d.LinkedSession = nil
	d.ClearReader()
	d.Reading = false
}

func (d *desktop) InvalidateUsage() {
	d.discardUsage()
	d.Refresh()
	if d.Section == "01-Usage" && d.Index != nil {
		d.LoadAnalysis(true)
	}
	if d.Section == "Sessions" {
		d.FetchSection(true)
	}
}

func (d *desktop) startRefresh(force bool) {
	if d.Updates.Installing {
		d.refreshPending = true
		return
	}
	if d.Refreshing {
		d.refreshPending = d.refreshPending || force
		return
	}
	d.runRefresh(force, nil)
}

func (d *desktop) runRefresh(force bool, startup chan<- func()) {
	d.Refreshing = true
	d.autoScan = false
	d.stopMonitor()
	d.refreshStage = "正在核对本机用量索引…"
	d.ReadError, d.RefreshError = "", ""
	ctx, stop := context.WithCancel(d.Ctx)
	d.cancelRefresh = stop
	task := &indexTask{done: make(chan struct{})}
	d.indexTask = task
	idx, cache := d.Index, d.cache
	worker := d.Updates.Worker
	go func() {
		defer close(task.done)
		defer func() { task.index = idx }()
		if startup != nil {
			defer close(startup)
		}
		post := func(fn func()) {
			update := func() {
				if d.Ctx.Err() == nil {
					fn()
				}
			}
			if startup == nil {
				d.Win.Update(update)
				return
			}
			// Before attach, d.Win may not exist yet. Use the application
			// lifetime here: canceling an import must still deliver its
			// completion and must not prevent the gateway from starting.
			select {
			case startup <- update:
			case <-d.Ctx.Done():
			}
		}
		if idx == nil {
			var err error
			if cache == nil {
				var opened stats.Cache
				opened, err = stats.Open()
				if err == nil {
					cache = &opened
				}
			}
			if startup != nil {
				// Resolve the profile and cache before loading plugins. The
				// gateway may start while the local index is still opening.
				services := startupServices{cache: cache, pluginErr: backend.LoadPlugins()}
				post(func() { d.startServices(services) })
			}
			if err == nil {
				idx, err = cache.Index()
			}
			units := widgets.ReadUnits(settings.Ref())
			post(func() {
				d.ApplyUnits(units)
				d.cache = cache
				d.Index = idx
				if idx == nil {
					d.finishRefresh(indexworker.FailureMessage(err, "无法打开本机索引，点击重试"))
				}
				d.Read()
				if d.viewWork.hidden {
					d.viewWork.section = true
				} else {
					d.loadSection()
				}
			})
			if err != nil {
				return
			}
		}
		var observed *stats.Watch
		err := indexworker.Refresh(ctx, force, d.originalCache, worker, func(event stats.Update) {
			if event.Watch != nil {
				observed = event.Watch
			}
			post(func() {
				if d.refreshPending || ctx.Err() != nil {
					return
				}
				d.refreshStage = event.Stage
				p := event.Page
				if p == nil {
					if d.Preview != nil {
						d.refreshStage = "临时预览，" + event.Stage
					}
					return
				}
				// The worker checked the scope before enqueueing. Preferences
				// or the local date may have changed while the first frame drew.
				if !p.Current() {
					return
				}
				if d.Preview == nil {
					d.Preview = make(map[usage.Period]*stats.Page)
				}
				d.Preview[p.Query.Period] = p
				if !d.viewWork.hidden && d.Query == p.Query {
					d.Page = p
				}
			})
		})
		if d.Ctx.Err() != nil {
			return
		}
		post(func() {
			if ctx.Err() != nil {
				d.finishRefresh("更新已取消，点击继续")
			} else if err != nil {
				d.finishRefresh(indexworker.FailureMessage(err, "账本更新失败，点击重试"))
			} else {
				// The initial catalog and ledger scans leave temporary buffers
				// in the gateway heap. A tray-only process may then be idle
				// for minutes before it allocates enough for another GC.
				if d.viewWork.hidden && d.lastScan.IsZero() {
					go runtime.GC()
				}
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
	d.readTrayToday()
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
		d.CancelRead = nil
	}
	if d.viewWork.hidden {
		// A tray refresh can publish a new revision while the main
		// window is idle. Read only the latest one on restore.
		d.viewWork.read = true
		d.Reading = false
		return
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
				d.readFailed(err)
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

func (d *desktop) readFailed(err error) {
	if errors.Is(err, sql.ErrNoRows) {
		// A missing snapshot may reflect revoked permissions. Never fall
		// back to a publication made under a previous scope.
		d.Page = nil
		p := d.Preview[d.Query.Period]
		if p != nil && p.Query == d.Query && p.Current() {
			d.Page = p
		} else if !d.Refreshing && d.RefreshError == "" {
			d.startRefresh(false)
		}
		return
	}
	if d.Page != nil && (d.Page.Query != d.Query || !d.Page.Current()) {
		d.Page = nil
	}
	d.ReadError = indexworker.FailureMessage(err, "暂时无法读取统计，点击重试")
}
