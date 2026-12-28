package allowance

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func CardID(q provider.SubscriptionQuota) string {
	return stats.SessionID("quota", strings.Join([]string{provider.QuotaHideKey(q), q.From, q.Kind}, "\x00"))
}

func MergeQuotaRefresh(old, fresh []provider.SubscriptionQuota, one *provider.SubscriptionQuota, timedOut bool) []provider.SubscriptionQuota {
	if len(old) == 0 {
		return fresh
	}
	// A balance-only reading can return as an error without a balance.
	// The hide key then changes, but the provider's account ID stays stable.
	byAccount := func(q provider.SubscriptionQuota) string {
		return strings.Join([]string{provider.QuotaCardID(q), q.From, q.Kind}, "\x00")
	}
	previous := make(map[string]int, len(old))
	byReading := make(map[string]int, len(old))
	for i, q := range old {
		key := byAccount(q)
		// Only use the account as a fallback for an unambiguous card.
		if _, exists := previous[key]; exists {
			previous[key] = -1
		} else {
			previous[key] = i
		}
		byReading[CardID(q)] = i
	}
	matched := make([]bool, len(old))
	out := slices.Clone(fresh)
	for i, q := range out {
		key := byAccount(q)
		idx, ok := byReading[CardID(q)]
		if !ok {
			idx, ok = previous[key]
		}
		if !ok || idx < 0 || matched[idx] {
			continue
		}
		matched[idx] = true
		prev := old[idx]
		if q.Error != "" && q.Balance == "" && len(q.Windows) == 0 && (prev.Balance != "" || len(prev.Windows) > 0) {
			prev.ReadError = q.Error
			if prev.AsOf == nil {
				prev.AsOf = prev.ReadAt
			}
			prev.Actions = nil
			out[i] = prev
		} else if q.From == "" && q.Error == "" && q.ReadError == "" && len(q.Actions) == 0 && len(prev.Actions) > 0 &&
			(one != nil && key == byAccount(*one) || q.ReadAt != nil && prev.ReadAt != nil && q.ReadAt.Equal(*prev.ReadAt)) {
			out[i].Actions = prev.Actions
		}
	}
	// A partial reply cannot establish that a previously visible account
	// was removed. Only a complete inventory can drop an unmatched card.
	if one != nil || timedOut {
		for i, q := range old {
			if matched[i] {
				continue
			}
			if one == nil || byAccount(q) == byAccount(*one) {
				q.ReadError = "该账号没有返回新读数，显示上次记录"
				q.Actions = nil
				if q.AsOf == nil {
					q.AsOf = q.ReadAt
				}
			}
			out = append(out, q)
		}
	}
	return out
}

func WindowReading(w provider.QuotaWindow, used bool, now time.Time) (string, float64) {
	switch {
	case w.Unlimited:
		return "不限量", -1
	case w.NotReadSince != nil || w.ResetsAt != nil && !w.ResetsAt.After(now):
		return "重置后待读取", -1
	case w.Text:
		return w.Display, -1
	case w.Balance != nil:
		return cmp.Or(w.BalanceText, fmt.Sprintf("%g %s", *w.Balance, w.Unit)), -1
	}
	value := w.Used
	if !used {
		value = 100 - value
	}
	value = max(0, min(100, value))
	return fmt.Sprintf("%.1f%%", value), value
}

// A plan and its key balance can arrive as two cards. Keep the raw
// readings independent for refresh, check-in and historical estimates.
type QuotaPresentation struct {
	Cards    []provider.SubscriptionQuota
	Balance  map[string]provider.SubscriptionQuota
	Shared   map[string]int
	Accounts map[string]*provider.SubscriptionQuota
}

func PrepareQuotaCards(raw []provider.SubscriptionQuota) QuotaPresentation {
	type source struct{ provider, remote string }
	cards, more := provider.FoldShared(raw)
	layout := QuotaPresentation{
		Balance: map[string]provider.SubscriptionQuota{}, Shared: map[string]int{},
		Accounts: make(map[string]*provider.SubscriptionQuota, len(raw)),
	}
	// Resolve names from the first original card, even for combined balances.
	for i := range raw {
		id := stats.AccountID(raw[i].Provider, raw[i].User)
		if layout.Accounts[id] == nil {
			layout.Accounts[id] = &raw[i]
		}
	}
	plans := map[source]int{}
	balances := map[source][]int{}
	for i, q := range cards {
		origin := source{q.Provider, q.From}
		switch {
		case len(q.Windows) > 0 && q.Balance == "" && q.Error == "":
			plans[origin]++
		case q.Balance != "" && len(q.Windows) == 0 && q.Plan == "":
			balances[origin] = append(balances[origin], i)
		}
	}
	paired := make([]bool, len(cards))
	for _, q := range cards {
		if len(q.Windows) == 0 || q.Balance != "" || q.Error != "" {
			continue
		}
		origin := source{q.Provider, q.From}
		choices := balances[origin]
		match := -1
		for _, i := range choices {
			b := cards[i]
			if paired[i] || b.Error != "" || b.ReadError != "" || b.AsOf != nil {
				continue
			}
			if q.Key != "" && b.Key != "" {
				if q.Key == b.Key {
					match = i
					break
				}
				continue
			}
			if match < 0 && (q.User != "" && q.User == b.User || q.User == "" && len(choices) == 1 && plans[origin] == 1) {
				match = i
			}
		}
		if match >= 0 {
			key := CardID(q)
			layout.Balance[key] = cards[match]
			if more[match] > 0 {
				layout.Shared[key] = more[match] + 1
			}
			paired[match] = true
		}
	}
	for i, q := range cards {
		if more[i] > 0 {
			layout.Shared[CardID(q)] = more[i] + 1
		}
		if !paired[i] {
			layout.Cards = append(layout.Cards, q)
		}
	}
	return layout
}

func VisibleWindows(q provider.SubscriptionQuota, now time.Time) []provider.QuotaWindow {
	windows := provider.PooledWindows(q.Windows)
	copied := false
	for i, w := range windows {
		// PooledWindows prefixes the display name. History and the charts
		// both use LineName, which adds that prefix itself.
		name := w.Name
		if w.Pool != "" && w.Model == "" {
			name = strings.TrimPrefix(name, w.Pool+" · ")
		}
		var expired time.Time
		if q.AsOf != nil && w.ResetsAt == nil && w.NotReadSince == nil && w.Balance == nil && !w.Text && !w.Unlimited {
			if span := w.Length(); span > 0 && now.Sub(*q.AsOf) >= span {
				expired = q.AsOf.Add(span)
			}
		}
		if name == w.Name && expired.IsZero() {
			continue
		}
		if !copied {
			windows = slices.Clone(windows)
			copied = true
		}
		windows[i].Name = name
		if !expired.IsZero() {
			windows[i].NotReadSince = &expired
		}
	}
	return windows
}
