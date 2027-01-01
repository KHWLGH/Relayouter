package allowance

import (
	"context"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

type Snapshot struct {
	ReadAt        time.Time
	ProviderIcons map[string]string
	NoProviders   bool
	WarmAccounts  map[string][]string
	CapTargets    map[string]CapTarget
	Cards         []provider.SubscriptionQuota
	Display       QuotaPresentation
	Settings      settings.Settings
	OffCheckins   []provider.SubscriptionQuota
	Automatic     map[string]bool
	TimedOut      bool
}

// The cache path never asks a vendor for new readings. A single-account
// request also skips plugin discovery, which may query other accounts.
func Load(ctx context.Context, previous []provider.SubscriptionQuota, ask bool, one *provider.SubscriptionQuota) *Snapshot {
	if one != nil {
		provider.RefreshUsage(ctx, one.Provider, one.User)
	} else if ask {
		provider.ReadAllCards(ctx)
	}
	now := time.Now()
	providers := provider.All()
	cards := withEstimates(provider.CachedCards(now), providers, now)
	if ask && one == nil && ctx.Err() == nil {
		attachActions(cards, provider.SubscriptionUsage(provider.KeptOnly(ctx)))
	}
	timedOut := ctx.Err() == context.DeadlineExceeded
	cards = MergeQuotaRefresh(previous, cards, one, timedOut)
	cards = provider.InProviderOrder(provider.WithCheckins(cards))
	cards = provider.WithWindowStarts(cards, now)
	cards = provider.WithWindowPeriods(cards)
	cards = provider.WithHeldWindows(cards, now)
	cards = provider.WithModelsOff(cards)
	cards = provider.WithAccountsOff(cards)
	cards = provider.WithCappedList(provider.WithModelScope(cards))
	if ask {
		provider.FlushQuotaHistory()
	}
	result := &Snapshot{
		ReadAt: now, Cards: cards, Display: PrepareQuotaCards(cards),
		ProviderIcons: make(map[string]string, len(providers)),
		NoProviders:   len(providers) == 0 && len(cards) == 0 && provider.FileError() == nil,
		WarmAccounts:  make(map[string][]string),
		CapTargets:    capTargets(cards, providers),
		Settings:      settings.Load(), OffCheckins: provider.OffCheckins(),
		Automatic: make(map[string]bool), TimedOut: timedOut,
	}
	// Most API providers have no allowance card. Preserve their icon IDs
	// for the request list without retaining credentials on the UI thread.
	for _, p := range providers {
		if !p.Forgot && !p.Hidden && p.Icon != "" {
			result.ProviderIcons[p.ID] = p.Icon
		}
	}
	for _, q := range cards {
		if q.From == "" && q.User != "" && (q.Provider == "codex" || q.Provider == "claude") {
			if _, read := result.WarmAccounts[q.Provider]; !read {
				result.WarmAccounts[q.Provider] = nil
				for _, login := range provider.Logins(q.Provider) {
					if login.User != "" && login.Lapsed == "" {
						result.WarmAccounts[q.Provider] = append(result.WarmAccounts[q.Provider], login.User)
					}
				}
			}
		}
		if q.Checkins {
			result.Automatic[q.CheckinBy] = vendorAuto(q.CheckinBy, &result.Settings)
		}
	}
	return result
}

// The persisted peer view omits action buttons. Restore only those returned
// by a local subscription for the matching account.
func attachActions(cards, subscriptions []provider.SubscriptionQuota) {
	for _, sub := range subscriptions {
		if len(sub.Actions) == 0 || sub.From != "" {
			continue
		}
		for i, q := range cards {
			if q.From == "" && q.Provider == sub.Provider && strings.EqualFold(q.User, sub.User) {
				cards[i].Actions = sub.Actions
			}
		}
	}
}

func vendorAuto(by string, s *settings.Settings) bool {
	if id, ok := strings.CutPrefix(by, "plugin:"); ok {
		return provider.PluginCheckinOn(*s, id)
	}
	if id, ok := strings.CutPrefix(by, "relay:"); ok {
		return provider.RelayCheckinOn(*s, id)
	}
	switch by {
	case "trae":
		return s.TraeCheckin
	case "minimax":
		return s.MiniMaxCheckin
	case "qoder":
		return s.QoderCheckin
	case "", "workbuddy":
		return s.WorkBuddyCheckin
	}
	return false
}
