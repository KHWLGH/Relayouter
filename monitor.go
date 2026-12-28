package main

import (
	"context"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

var refreshChoices = []namedValue{
	{"0", "关闭"}, {"5", "5 秒"}, {"10", "10 秒"}, {"30", "30 秒"},
	{"60", "1 分钟"}, {"300", "5 分钟"}, {"900", "15 分钟"}, {"1800", "30 分钟"},
}

func (d *desktop) refreshInterval() time.Duration {
	for _, v := range refreshChoices {
		if v.value == d.options.RefreshEvery {
			n, _ := strconv.Atoi(v.value)
			return time.Duration(n) * time.Second
		}
	}
	return 5 * time.Second
}

func (d *desktop) setRefreshEvery(id string) {
	d.options.RefreshEvery = id
	d.savePreferences()
	d.startMonitor(false)
}

func (d *desktop) refreshMenu(m *ui.Menu) {
	m.Item("自动刷新间隔").Disabled(true)
	for _, v := range refreshChoices {
		if m.Item(v.name).Radio(v.value == fallback(d.options.RefreshEvery, "5")).Chosen() {
			d.setRefreshEvery(v.value)
		}
	}
}

func (d *desktop) refreshControls(c *ui.Context) {
	tip, name := "刷新当前页", "刷新当前页"
	busy := d.refreshing
	var updated time.Time
	switch d.usageTab() {
	case "额度":
		name, tip = "刷新额度", "向所有供应商重新查询额度"
		busy, updated = d.quotaLoading, d.quotaReadAt
	case "会话":
		busy, updated = d.activity.busy, d.activityChecked
	case "上下文":
		busy = d.contextDetail.busy || d.contextReport.busy || d.tuning.busy
		if !d.focus.active() && d.contextReport.data != nil && d.contextReport.issue == "" {
			updated = d.contextChecked
		}
	default:
		if d.usageTab() == "概览" {
			tip = "刷新用量和所有账号的额度"
			busy = busy || d.quotaLoading
		}
		if d.page != nil {
			updated = d.page.Updated
		}
	}
	tip += "   F5"
	if !updated.IsZero() {
		tip += "\n上次更新 " + updated.Local().Format("01/02 15:04:05")
	}
	if busy {
		tip = "正在刷新…\n" + tip
	}
	action(c, name, d.reload).Size(28, 26).Tooltip(tip).PopoverMenu(d.refreshMenu).Children(func() {
		color := body
		if busy {
			color = dim
		}
		icon(c, "refresh", 15, color)
	})
	choice := nameOf(refreshChoices, fallback(d.options.RefreshEvery, "5"))
	ui.ButtonBase(c.Key("用量刷新间隔")).Label("用量刷新间隔").Height(26).PaddingX(4).Gap(4).Cursor(ui.CursorPointer).Tooltip("更改自动刷新间隔").PopoverMenuButton(d.refreshMenu).Children(func() {
		label(c, choice, 13, body)
		ui.Icon(c, downIcon).Size(12, 12).TextColor(body)
	})
	ui.Box(c).Size(1, 13).Background(line).MarginX(9)
}

type usageMonitor struct {
	foreground    bool
	observed      *stats.Watch
	refreshStage  string
	cancelRefresh context.CancelFunc
	cancelMonitor context.CancelFunc
	lastScan      time.Time
}

func (d *desktop) stopMonitor() {
	if d.cancelMonitor != nil {
		d.cancelMonitor()
		d.cancelMonitor = nil
	}
}

func (d *desktop) pauseMonitor() {
	d.foreground = false
	d.stopMonitor()
}

func (d *desktop) resumeMonitor() {
	d.foreground = true
	d.startMonitor(true)
}

func (d *desktop) watchingContext() bool {
	return d.section == "01-Usage" && d.tab == "上下文" && !d.focus.active()
}

// Only touch metadata while the window is active. Avoid waking the renderer
// on an idle poll. A cancelled monitor can never start another writer.
func (d *desktop) startMonitor(immediate bool) {
	d.stopMonitor()
	interval := d.refreshInterval()
	if !d.foreground || d.refreshing || d.win == nil || d.ctx.Err() != nil || interval == 0 {
		return
	}
	observed := d.observed
	if observed == nil && d.page == nil {
		return
	}
	ctx, stop := context.WithCancel(d.ctx)
	d.cancelMonitor = stop
	page, last, paused := d.page, d.lastScan, d.refreshError != ""
	checkContext := d.watchingContext()
	go func() {
		delay := interval
		if immediate {
			delay = 0
		}
		timer := time.NewTimer(delay)
		defer timer.Stop()
		lastMinute := time.Now().Truncate(time.Minute)
		sessionCheck := time.Now().Add(activityInterval)
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-timer.C:
				changed, invalid := false, false
				if observed != nil {
					changed, invalid = observed.Check(now)
				} else if page != nil {
					invalid = !page.Current()
				}
				// A full inventory also discovers an older session being
				// resumed or a newly created directory outside the hot set.
				due := now.Sub(last) >= 5*time.Minute
				if invalid || !paused && (due || changed) {
					d.win.Update(func() {
						if ctx.Err() != nil {
							return
						}
						if invalid {
							if d.options.LastRange != "" {
								active := d.query.Period == d.preferredPeriod
								d.preferredPeriod = periodAt(d.options.LastRange, now.In(usage.Zone("")))
								if active {
									d.query.Period = d.preferredPeriod
								}
							}
							d.invalidateUsage()
						} else {
							d.startRefresh(false)
						}
					})
					return
				}
				minute := now.Truncate(time.Minute)
				checkPage := minute != lastMinute || delay == 0
				checkActivity := !now.Before(sessionCheck) || delay == 0
				if checkActivity {
					sessionCheck = now.Add(activityInterval)
				}
				if checkPage || checkActivity || checkContext {
					lastMinute = minute
					delay = interval
					d.win.Update(func() {
						if ctx.Err() != nil {
							return
						}
						if checkActivity && d.section == "01-Usage" && d.tab == "会话" && !d.activity.busy {
							d.loadActivity(false)
						}
						if checkContext && d.watchingContext() {
							d.loadContext(false)
						}
						if !checkPage {
							return
						}
						if d.query.Period.Last() > 0 && !d.reading {
							d.read()
						}
						if d.section == "01-Usage" && (d.tab == "额度" || d.tab == "概览") {
							d.readQuota(false)
						}
					})
				}
				timer.Reset(interval)
			}
		}
	}()
}

func (d *desktop) cancelIndex() {
	if d.cancelRefresh == nil {
		return
	}
	d.refreshPending = false
	d.refreshStage = "正在取消更新…"
	d.cancelRefresh()
	d.cancelRefresh = nil
}
