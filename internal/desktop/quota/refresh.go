package quota

import (
	"context"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Only the window thread owns the queue. Scheduled cache reads never add
// work. Explicit account checks go first, including checks after a reset.
type quotaRefresh struct {
	QuotaLoading bool
	epoch        uint64
	active       *provider.SubscriptionQuota
	activeAll    bool
	pending      []*provider.SubscriptionQuota
	queuedAll    bool
	cachePending bool
	timedOut     bool
	retry        *provider.SubscriptionQuota
}

func sameAccount(a, b *provider.SubscriptionQuota) bool {
	return a != nil && b != nil && a.Provider == b.Provider && a.From == b.From && strings.EqualFold(a.User, b.User)
}

func (r *quotaRefresh) queued(q *provider.SubscriptionQuota) bool {
	for _, pending := range r.pending {
		if sameAccount(pending, q) {
			return true
		}
	}
	return false
}

func (d *Dashboard) enqueue(one *provider.SubscriptionQuota) {
	if one == nil {
		d.queuedAll = !d.activeAll
		return
	}
	if d.queued(one) {
		return
	}
	// A reset can finish while an older refresh is still in progress.
	// That read cannot verify how many reset credits remain.
	if !d.AwaitingReset(*one) && d.RefreshStatus(one) != "" {
		return
	}
	d.pending = append(d.pending, one)
}

func (r *quotaRefresh) RefreshStatus(q *provider.SubscriptionQuota) string {
	if r.activeAll || sameAccount(r.active, q) {
		return "正在刷新…"
	}
	if r.queuedAll || r.queued(q) {
		return "等待刷新"
	}
	return ""
}

func (d *Dashboard) InvalidateQuota() {
	core.DiscardData(&d.Budgets)
	core.DiscardData(&d.QuotaHistory)
	d.Quotas = nil
	d.capTargets = nil
	d.NoProviders = false
	d.QuotaDisplay = allowance.QuotaPresentation{}
	d.QuotaReadAt = time.Time{}
	d.offCheckins = nil
	d.quotaRefresh = quotaRefresh{epoch: d.epoch + 1, QuotaLoading: d.QuotaLoading}
}

func (d *Dashboard) ReadQuota(force bool) {
	stale := force || time.Since(d.QuotaReadAt) >= 30*time.Second
	d.loadQuotaHistory(force || stale && !d.QuotaHistory.Busy)
	d.readBudgets(force || stale && !d.Budgets.Busy)
	if stale {
		d.FetchQuota(false, nil)
	}
}

// Upstream reports when background readings land. An explicit refresh
// already collects the cache after asking the provider. A cache-only read
// may predate that notification, so allow one coalesced follow-up.
func (d *Dashboard) RefreshQuotaCache() {
	if d.QuotaLoading || d.checking {
		d.cachePending = !d.activeAll && d.active == nil
		return
	}
	d.FetchQuota(false, nil)
}

func (d *Dashboard) FetchQuota(ask bool, one *provider.SubscriptionQuota) {
	if d.QuotaLoading || d.checking {
		if ask {
			d.enqueue(one)
		}
		return
	}
	if d.Win == nil || d.Ctx.Err() != nil {
		return
	}
	d.QuotaLoading = true
	d.cachePending = false
	d.active, d.activeAll = one, ask && one == nil
	old, epoch := d.Quotas, d.epoch
	go func() {
		ctx, cancel := context.WithTimeout(d.Ctx, 45*time.Second)
		defer cancel()
		snapshot := allowance.Load(ctx, old, ask, one)
		if d.Ctx.Err() != nil {
			return
		}
		units := widgets.ReadUnits(&snapshot.Settings)
		clients := core.ClientNames(&snapshot.Settings)
		d.Win.Update(func() {
			d.QuotaLoading = false
			d.active, d.activeAll = nil, false
			defer d.DrainQuotaRefresh()
			if epoch != d.epoch {
				if d.Section == "01-Usage" && (d.Tab == "额度" || d.Tab == "概览") || d.Section == "02-Requests" && d.Sub == "" {
					d.ReadQuota(true)
				} else if len(d.TrayPrefs.Picks) > 0 {
					d.FetchQuota(false, nil)
				}
				return
			}
			d.Host.ApplyUnits(units)
			d.Clients = clients
			d.applyQuota(snapshot)
			d.Host.QuotaChanged()
			if ask {
				d.finishRefresh(one, snapshot.TimedOut)
			}
		})
	}()
}

func (d *Dashboard) finishRefresh(one *provider.SubscriptionQuota, timedOut bool) {
	if timedOut {
		d.timedOut, d.retry = true, one
	} else if one == nil || sameAccount(one, d.retry) {
		d.timedOut, d.retry = false, nil
	}
	// Refresh shared history and caps only once at the end of the queue.
	d.QuotaHistory.Stale, d.Budgets.Stale = true, true
	if len(d.pending) == 0 && !d.queuedAll {
		d.loadQuotaHistory(true)
		d.readBudgets(true)
	}
}

func (d *Dashboard) applyQuota(snapshot *allowance.Snapshot) {
	d.QuotaReadAt = snapshot.ReadAt
	d.ProviderIcons = snapshot.ProviderIcons
	d.NoProviders = snapshot.NoProviders
	d.warmAccounts = snapshot.WarmAccounts
	d.capTargets = snapshot.CapTargets
	d.Quotas, d.QuotaDisplay = snapshot.Cards, snapshot.Display
	d.ReconcileResets(snapshot.Cards)
	if !d.Options.QuotaModeChosen {
		d.Options.QuotaTable = len(snapshot.Display.Cards) >= 2
	}
	d.offCheckins = snapshot.OffCheckins
	d.checkinAuto = snapshot.Automatic
	d.quotaExcluded, d.quotaExcludedBy = snapshot.Settings.CheckinAllOff, snapshot.Settings.CheckinAllOffBy
	d.InheritLayout(&snapshot.Settings)
}

func (d *Dashboard) DrainQuotaRefresh() {
	if d.QuotaLoading || d.checking {
		return
	}
	if len(d.pending) > 0 {
		q := d.pending[0]
		d.pending[0] = nil
		d.pending = d.pending[1:]
		d.FetchQuota(true, q)
	} else if d.queuedAll {
		d.queuedAll = false
		d.FetchQuota(true, nil)
	} else if d.cachePending {
		d.FetchQuota(false, nil)
	}
}
