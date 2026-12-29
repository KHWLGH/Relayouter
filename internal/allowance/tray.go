package allowance

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// TrayID preserves pins saved by Magpie before API keys had fingerprints.
func TrayID(q provider.SubscriptionQuota, picks []string) string {
	id := provider.QuotaCardID(q)
	if old := provider.QuotaCardWas(q); old != "" && slices.Contains(picks, old) && !slices.Contains(picks, id) {
		return old
	}
	return id
}

// PickTrayCards works on already visible cards. A hidden account must not
// return through a pin, a legacy key alias or the active-account wildcard.
func PickTrayCards(cards []provider.SubscriptionQuota, picks []string) []provider.SubscriptionQuota {
	if len(picks) == 0 {
		return nil
	}
	byID := make(map[string]int, len(cards))
	for i, q := range cards {
		if q.From != "" {
			continue
		}
		id := TrayID(q, picks)
		if _, present := byID[id]; !present {
			byID[id] = i
		}
		active := q.Provider + "|*"
		at, ok := byID[active]
		if !ok || q.LastServedAt != nil && (cards[at].LastServedAt == nil || q.LastServedAt.After(*cards[at].LastServedAt)) {
			byID[active] = i
		}
	}
	var out []provider.SubscriptionQuota
	used := map[int]bool{}
	for _, id := range picks {
		if at, ok := byID[id]; ok && !used[at] {
			out = append(out, cards[at])
			used[at] = true
		}
	}
	return out
}

// Magpie's tray choices use the advertised span, distinct from the
// inferred period used for plotting. Unknown spans are stored by name.
func trayKind(w provider.QuotaWindow) string {
	if w.Span >= 28*24*time.Hour && w.Span <= 31*24*time.Hour {
		return "month"
	}
	hours := w.Span.Round(time.Hour) / time.Hour
	switch {
	case hours >= 24 && hours%24 == 0:
		return fmt.Sprintf("%dd", hours/24)
	case hours > 0:
		return fmt.Sprintf("%dh", hours)
	case w.Span > 0:
		return fmt.Sprintf("%dm", max(1, w.Span.Round(time.Minute)/time.Minute))
	default:
		return "name:" + strings.ToLower(strings.TrimSpace(w.Name))
	}
}

// TrayChoices returns a copy. Display rows and the provider cache share
// the original windows, including when only one provider gets a filter.
func TrayChoices(q provider.SubscriptionQuota) []provider.QuotaWindow {
	var regular, extra, models []provider.QuotaWindow
	for _, w := range q.Windows {
		if w.ModelsOff || w.Balance != nil || w.Text || w.Display != "" && w.Used == 0 && w.Limit == 0 {
			continue
		}
		switch {
		case w.Model != "":
			models = append(models, w)
		case w.Aside:
			extra = append(extra, w)
		default:
			regular = append(regular, w)
		}
	}
	if len(regular) == 0 {
		regular, extra = extra, nil
	}
	if len(regular) == 0 {
		regular, models = models, nil
		slices.SortStableFunc(regular, func(a, b provider.QuotaWindow) int { return cmp.Compare(b.Used, a.Used) })
	} else {
		slices.SortStableFunc(regular, func(a, b provider.QuotaWindow) int {
			if a.Span == 0 || b.Span == 0 {
				return 0
			}
			return cmp.Compare(a.Span, b.Span)
		})
	}
	count := make(map[string]int)
	for _, w := range regular {
		count[trayKind(w)]++
	}
	base := len(regular)
	choices := append(append(regular, extra...), models...)
	seen := make(map[string]bool)
	out := choices[:0]
	for i, w := range choices {
		kind := trayKind(w)
		w.TrayExtra = i >= base
		if (w.TrayExtra || count[kind] > 1) && !strings.HasPrefix(kind, "name:") {
			name := cmp.Or(w.Model, w.LineName())
			kind += ":" + strings.ToLower(strings.TrimSpace(name))
		}
		if !seen[kind] {
			seen[kind], w.TrayKind = true, kind
			out = append(out, w)
		}
	}
	return out
}

func TrayWindowIndex(w provider.QuotaWindow, kinds []string) int {
	if at := slices.Index(kinds, w.TrayKind); at >= 0 {
		return at
	}
	return slices.Index(kinds, "name:"+strings.ToLower(strings.TrimSpace(w.Name)))
}

func SelectTrayWindows(q provider.SubscriptionQuota, choices []provider.QuotaWindow, kinds []string) []provider.QuotaWindow {
	if len(choices) == 0 {
		return q.Windows
	}
	var selected []provider.QuotaWindow
	for _, w := range choices {
		if TrayWindowIndex(w, kinds) >= 0 {
			selected = append(selected, w)
		}
	}
	if len(selected) == 0 {
		if extra := slices.IndexFunc(choices, func(w provider.QuotaWindow) bool { return w.TrayExtra }); extra >= 0 {
			return choices[:extra]
		}
		return choices
	}
	return selected
}
