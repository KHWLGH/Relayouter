package desktop

import (
	"context"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/history"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

const usageBatchWindow = 30 * time.Second

var refreshChoices = []widgets.NamedValue{
	{Value: "0", Name: "关闭"}, {Value: "5", Name: "5 秒"}, {Value: "10", Name: "10 秒"}, {Value: "30", Name: "30 秒"},
	{Value: "60", Name: "1 分钟"}, {Value: "300", Name: "5 分钟"}, {Value: "900", Name: "15 分钟"}, {Value: "1800", Name: "30 分钟"},
}

func (d *desktop) RefreshInterval() time.Duration {
	for _, v := range refreshChoices {
		if v.Value == d.Options.RefreshEvery {
			n, _ := strconv.Atoi(v.Value)
			return time.Duration(n) * time.Second
		}
	}
	return 5 * time.Second
}

func (d *desktop) setRefreshEvery(id string) {
	d.Options.RefreshEvery = id
	d.SavePreferences()
	d.startMonitor(false)
}

func (d *desktop) refreshMenu(m *ui.Menu) {
	m.Item(i18n.T("本机用量检查间隔")).Disabled(true)
	for _, v := range refreshChoices {
		if m.Item(refreshName(v.Name)).Radio(v.Value == widgets.Fallback(d.Options.RefreshEvery, "5")).Chosen() {
			d.setRefreshEvery(v.Value)
		}
	}
}

func (d *desktop) refreshHint() string {
	interval := d.RefreshInterval()
	if interval == 0 {
		return i18n.T("自动检查已关闭，仍可手动刷新本机用量。")
	}
	hint := i18n.T("窗口在前台时，按所选间隔检查本机用量。")
	if interval < usageBatchWindow {
		hint += "\n" + i18n.F("持续有新请求时，约每 %d 秒刷新一次。", int(usageBatchWindow/time.Second))
	}
	return hint
}

func refreshName(name string) string {
	if name == "关闭" && i18n.Lang() != "zh" {
		return i18n.T("关闭自动刷新")
	}
	return i18n.T(name)
}

func (d *desktop) refreshControls(c *ui.Context) {
	tip, name := "刷新当前页", "刷新当前页"
	busy := d.Refreshing
	var updated time.Time
	switch d.usageTab() {
	case "额度":
		name, tip = "刷新额度", "向所有供应商重新查询额度"
		busy, updated = d.QuotaLoading, d.QuotaReadAt
	case "会话":
		busy, updated = d.Activity.Busy, d.ActivityChecked
	case "上下文":
		busy = d.ContextDetail.Busy || d.ContextInputs.Busy || d.ContextReport.Busy || d.Tuning.Busy
		if !d.Focus.Active() && d.ContextReport.Data != nil && d.ContextReport.Issue == "" {
			updated = d.ContextChecked
		}
	default:
		if d.usageTab() == "概览" {
			tip = "刷新用量和所有账号的额度"
			busy = busy || d.QuotaLoading
		}
		if d.Page != nil {
			updated = d.Page.Updated
		}
	}
	tip = i18n.T(tip) + "   F5"
	if !updated.IsZero() {
		tip += "\n" + i18n.T("上次更新") + " " + updated.Local().Format("01/02 15:04:05")
	}
	if busy {
		tip = i18n.T("正在刷新…") + "\n" + tip
	}
	widgets.Tip(c, widgets.Action(c, name, d.Reload).Size(28, 26), tip).PopoverMenu(d.refreshMenu).Children(func() {
		color := widgets.Body
		if busy {
			color = widgets.Dim
		}
		widgets.Icon(c, "refresh", 15, color)
	})
	choice := widgets.NameOf(refreshChoices, widgets.Fallback(d.Options.RefreshEvery, "5"))
	widgets.RawTip(c, ui.ButtonBase(c.Key("用量刷新间隔")).Label(i18n.T("用量刷新间隔")).Height(26).PaddingX(4).Gap(4).Cursor(ui.CursorPointer), d.refreshHint()).PopoverMenuButton(d.refreshMenu).Children(func() {
		widgets.RawLabel(c, refreshName(choice), 13, widgets.Body)
		ui.Icon(c, widgets.DownIcon).Size(12, 12).TextColor(widgets.Body)
	})
	ui.Box(c).Size(1, 13).Background(widgets.Line).MarginX(9)
}

func (d *desktop) stopMonitor() {
	if d.cancelMonitor != nil {
		d.cancelMonitor()
		d.cancelMonitor = nil
	}
}

func (d *desktop) pauseMonitor() {
	d.Foreground = false
	d.stopMonitor()
	d.HideKeyValues()
	if d.Win != nil {
		d.Win.Invalidate()
	}
}

func (d *desktop) resumeMonitor() {
	d.Foreground = true
	if d.Win != nil {
		d.Win.Invalidate()
	}
	d.startMonitor(true)
}

func (d *desktop) watchingContext() bool {
	return d.Section == "01-Usage" && d.Tab == "上下文" && !d.Focus.Active()
}

// After the first automatic refresh, coalesce a burst until its tail
// settles or 30 seconds have elapsed since the previous publication.
// A moving deadline would starve an active gateway indefinitely.
type refreshBatch struct {
	until, changedAt time.Time
	pending          stats.SourceFile
}

func (b *refreshBatch) ready(now time.Time, current stats.SourceFile) bool {
	if current != b.pending {
		b.pending, b.changedAt = current, now
	}
	return current.Path != "" && (!now.Before(b.until) || now.Sub(b.changedAt) >= 10*time.Second)
}

// Only touch metadata while the window is active. Avoid waking the renderer
// on an idle poll. A cancelled monitor can never start another writer.
func (d *desktop) startMonitor(immediate bool) {
	d.stopMonitor()
	interval := d.RefreshInterval()
	if !d.Foreground || d.Refreshing || d.Win == nil || d.Ctx.Err() != nil || interval == 0 {
		return
	}
	observed := d.observed
	if observed == nil && d.Page == nil {
		return
	}
	ctx, stop := context.WithCancel(d.Ctx)
	d.cancelMonitor = stop
	page, last, paused := d.Page, d.lastScan, d.RefreshError != ""
	checkContext := d.watchingContext()
	checkLibrary := d.Section == "Library"
	var batch refreshBatch
	if d.autoScan && !immediate && interval < usageBatchWindow {
		batch.until = last.Add(usageBatchWindow)
	}
	go func() {
		delay := interval
		if immediate {
			delay = 0
		}
		timer := time.NewTimer(delay)
		defer timer.Stop()
		lastMinute := time.Now().Truncate(time.Minute)
		sessionCheck := time.Now().Add(history.ActivityInterval)
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-timer.C:
				changed, invalid := false, false
				if observed != nil {
					source, expired := observed.Change(now)
					changed, invalid = batch.ready(now, source), expired
				} else if page != nil {
					invalid = !page.Current()
				}
				// A full inventory also discovers an older session being
				// resumed or a newly created directory outside the hot set.
				due := now.Sub(last) >= 5*time.Minute
				if invalid || !paused && (due || changed) {
					d.Win.Update(func() {
						if ctx.Err() != nil {
							return
						}
						if invalid {
							d.InvalidateUsage()
						} else {
							d.startRefresh(false)
							d.autoScan = changed
						}
					})
					return
				}
				minute := now.Truncate(time.Minute)
				checkPage := minute != lastMinute || delay == 0
				checkActivity := !now.Before(sessionCheck) || delay == 0
				if checkActivity {
					sessionCheck = now.Add(history.ActivityInterval)
				}
				if checkPage || checkActivity || checkContext || checkLibrary {
					lastMinute = minute
					delay = interval
					d.Win.Update(func() {
						if ctx.Err() != nil {
							return
						}
						if checkActivity && d.Section == "01-Usage" && d.Tab == "会话" && !d.Activity.Busy {
							d.LoadActivity(false)
						}
						if checkContext && d.watchingContext() {
							d.LoadContext(false)
						}
						if checkLibrary && d.Dialog == nil {
							d.CheckResourceChanges()
						}
						if !checkPage {
							return
						}
						if d.Query.Period.Last() > 0 && !d.Reading {
							d.Read()
						}
						if d.Section == "01-Usage" && (d.Tab == "额度" || d.Tab == "概览") {
							d.ReadQuota(false)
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
