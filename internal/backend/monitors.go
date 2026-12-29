package backend

import (
	"context"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/maskrec"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Events run on the producers' goroutines. A listener posts UI work and
// returns, including while the gateway is draining at shutdown.
type Events interface {
	AccessRestored()
	QuotaUpdatedInCache()
	QuotaAlert(provider.QuotaAlert)
	SignInAlert(provider.SignInAlert)
	CheckinAlert([]provider.CheckinAlert)
	TurnFinished(gateway.TurnEnd)
	MaskedValues(key int64, count int)
}

type Monitors struct {
	workers      sync.WaitGroup
	read, alerts chan struct{}
	previous     *settings.Settings
}

// StartMonitors installs gateway hooks before the first listener starts.
// The vendor clock, manual-only policy, window resets and notification
// marks are shared with Magpie through the provider package.
func StartMonitors(ctx context.Context, listener Events) *Monitors {
	m := &Monitors{read: make(chan struct{}, 1), alerts: make(chan struct{}, 1), previous: settings.Ref()}
	changed := make(chan struct{}, 1)
	masked := make(chan maskrec.Record, 128)
	provider.OnSubscriptionUsage(func() { wake(changed) })
	gateway.TurnDone = listener.TurnFinished
	gateway.OnMasked = func(r maskrec.Record) {
		if !settings.Ref().MaskAlert || ctx.Err() != nil {
			return
		}
		// Never wait for notification I/O on the request path. Fresh
		// needs only the key and placeholders, not the request body.
		select {
		case masked <- maskrec.Record{Key: r.Key, Values: r.Values}:
		default:
		}
	}
	m.workers.Go(func() { provider.KeepQuotasRead(ctx, m.read) })
	m.workers.Go(func() { provider.WatchQuotas(ctx, m.alerts, listener.QuotaAlert) })
	m.workers.Go(func() { provider.WatchSignIns(ctx, listener.SignInAlert) })
	m.workers.Go(func() { provider.WatchCheckins(ctx, listener.CheckinAlert) })
	m.workers.Go(func() {
		provider.KeepTimedOffWoken(ctx, func() {
			agent.SyncCatalogSoon()
			listener.AccessRestored()
		})
	})
	m.workers.Go(func() { watchMasks(ctx, masked, listener.MaskedValues) })
	m.workers.Go(func() {
		defer provider.OnSubscriptionUsage(nil)
		for {
			select {
			case <-ctx.Done():
				return
			case <-changed:
				listener.QuotaUpdatedInCache()
			}
		}
	})
	return m
}

func wake(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

// SettingsChanged runs on the window thread, including after another
// Magpie process edited the settings while this window was in the tray.
func (m *Monitors) SettingsChanged(s *settings.Settings) {
	was := m.previous
	m.previous = s
	reads := s.QuotaReads != was.QuotaReads || s.ClaudeReads != was.ClaudeReads
	if reads || s.QuotaEvery != was.QuotaEvery {
		wake(m.read)
	}
	if reads || s.UsageAlert != was.UsageAlert || s.BalanceAlert != was.BalanceAlert || s.ResetReminder != was.ResetReminder {
		wake(m.alerts)
	}
}

func (m *Monitors) Wait() { m.workers.Wait() }

// Bundle new values in one notice per burst. Magpie keeps the first
// occurrence of each placeholder across launches.
func watchMasks(ctx context.Context, records <-chan maskrec.Record, notify func(int64, int)) {
	var pending <-chan time.Time
	var last time.Time
	var key int64
	seen := map[string]bool{}
	for {
		select {
		case <-ctx.Done():
			return
		case r := <-records:
			for _, v := range maskrec.Fresh(r) {
				seen[v.Placeholder] = true
				key = max(key, r.Key)
			}
			if len(seen) > 0 && pending == nil {
				pending = time.After(max(3*time.Second, time.Until(last.Add(time.Minute))))
			}
		case <-pending:
			if settings.Ref().MaskAlert {
				notify(key, len(seen))
				last = time.Now()
			}
			pending, key = nil, 0
			clear(seen)
		}
	}
}
