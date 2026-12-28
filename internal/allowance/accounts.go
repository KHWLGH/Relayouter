package allowance

import (
	"cmp"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func WindowColumn(w provider.QuotaWindow) string {
	if w.Period <= 0 {
		w.Period = int64(w.Length() / time.Second)
	}
	switch {
	case w.Period >= 28*86400 && w.Period <= 31*86400:
		return "月度"
	case w.Period > 0 && w.Period%86400 == 0:
		return fmt.Sprintf("%d 天", w.Period/86400)
	case w.Period > 0 && w.Period%3600 == 0:
		return fmt.Sprintf("%d 小时", w.Period/3600)
	case w.Period > 0 && w.Period%60 == 0:
		return fmt.Sprintf("%d 分钟", w.Period/60)
	}
	return w.Name
}

// Pick columns by how many distinct accounts report the span. Keep
// every pool in that span and put less common windows in a final cell.
func QuotaColumns(cards []provider.SubscriptionQuota, limit int) []string {
	count := map[string]int{}
	duration := map[string]int64{}
	var names []string
	for _, q := range cards {
		if q.Error != "" {
			continue
		}
		seen := map[string]bool{}
		for _, w := range q.Windows {
			k := WindowColumn(w)
			if k == "" || w.ModelsOff || seen[k] {
				continue
			}
			if count[k] == 0 {
				names = append(names, k)
			}
			seen[k] = true
			count[k]++
			duration[k] = cmp.Or(w.Period, int64(w.Length()/time.Second))
		}
	}
	slices.SortStableFunc(names, func(a, b string) int {
		if (duration[a] == 0) != (duration[b] == 0) {
			return cmp.Compare(duration[b], duration[a])
		}
		return count[b] - count[a]
	})
	extra := len(names) > limit
	if extra {
		names = names[:limit-1]
	}
	slices.SortStableFunc(names, func(a, b string) int {
		if duration[a] == 0 || duration[b] == 0 {
			return cmp.Compare(duration[b], duration[a])
		}
		return cmp.Compare(duration[a], duration[b])
	})
	if extra {
		names = append(names, "其他")
	}
	return names
}

type QuotaCell struct {
	Windows []provider.QuotaWindow
	Share   float64
	Samples int
	Unread  int
}

type QuotaRow struct {
	Quota   provider.SubscriptionQuota
	Account string
	Cells   []QuotaCell
}

var balanceNumber = regexp.MustCompile(`^([^0-9-]*)(-?[0-9][0-9,]*(?:\.[0-9]+)?)([^0-9]*)$`)

var abbreviatedBalance = regexp.MustCompile(`(?i)^\s*(?:[kmb](?:\s|$)|[万亿])`)

// The input is already folded by provider.FoldShared. Only show a sum
// when every account reports one amount in the same unit.
func BalanceSum(accounts []QuotaRow) string {
	var total float64
	var prefix, suffix string
	type workspace struct{ provider, source, pool string }
	type reading struct {
		amount float64
		at     time.Time
	}
	pools := make(map[workspace]reading)
	n := 0
	for _, row := range accounts {
		q := row.Quota
		if q.Off {
			continue
		}
		if q.Balance == "" || q.MaybeShared || q.Error != "" || q.ReadError != "" || q.AsOf != nil || len(q.BalanceParts) > 0 || strings.ContainsAny(q.Balance, "%％") {
			return ""
		}
		parts := balanceNumber.FindStringSubmatch(q.Balance)
		if parts == nil || abbreviatedBalance.MatchString(parts[3]) || n > 0 && (parts[1] != prefix || parts[3] != suffix) {
			return ""
		}
		prefix, suffix = parts[1], parts[3]
		if trend := q.BalanceTrend; trend != nil && trend.Currency != "" && strings.TrimSpace(prefix) != trend.Currency {
			return ""
		}
		amount, err := strconv.ParseFloat(strings.ReplaceAll(parts[2], ",", ""), 64)
		if err != nil {
			return ""
		}
		n++
		if q.CreditsPool == "" {
			total += amount
			continue
		}
		// Team seats share one wallet but have separate rate limits.
		var at time.Time
		if q.ReadAt != nil {
			at = *q.ReadAt
		}
		key := workspace{q.Provider, q.From, q.CreditsPool}
		if prev, exists := pools[key]; !exists || at.After(prev.at) {
			pools[key] = reading{amount, at}
		}
	}
	for _, r := range pools {
		total += r.amount
	}
	if n < 2 || math.IsInf(total, 0) {
		return ""
	}
	digits := strconv.FormatFloat(math.Abs(total), 'f', 2, 64)
	whole, fraction, _ := strings.Cut(digits, ".")
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "," + whole[i:]
	}
	if total < 0 {
		whole = "-" + whole
	}
	if math.Abs(total) >= 100 {
		fraction = strings.TrimRight(fraction, "0")
	}
	if fraction != "" {
		whole += "." + fraction
	}
	return prefix + whole + suffix
}

func QuotaGroupID(q provider.SubscriptionQuota) string {
	return stats.SessionID("quota-source", q.Provider+"\x00"+q.From)
}

// Some model-specific pools only appear after the first charge. A compatible
// account on the same plan with no figure is unknown, never 0% or 100%.
func QuotaUnread(rows []QuotaRow, column int, name string) int {
	models := map[string]bool{}
	plans := map[string]bool{}
	for _, row := range rows {
		if row.Quota.Off || row.Quota.Error != "" {
			continue
		}
		for _, w := range row.Cells[column].Windows {
			for _, model := range w.ForModels {
				models[strings.ToLower(model)] = true
				plans[row.Quota.Plan] = true
			}
		}
	}
	count := 0
	for _, row := range rows {
		q, cell := row.Quota, row.Cells[column]
		if q.Off || q.Error != "" || cell.Share >= 0 {
			continue
		}
		if slices.ContainsFunc(cell.Windows, func(w provider.QuotaWindow) bool { return !w.Text && (w.Unlimited || w.Balance != nil) }) {
			continue
		}
		if slices.ContainsFunc(q.Windows, func(w provider.QuotaWindow) bool { return w.ModelsOff && WindowColumn(w) == name }) {
			continue
		}
		silent := len(q.Windows) == 0 && q.Balance == ""
		if !silent && len(cell.Windows) == 0 && !plans[q.Plan] {
			continue
		}
		if len(models) == 0 || len(q.Models) == 0 || slices.ContainsFunc(q.Models, func(m string) bool { return models[strings.ToLower(m)] }) {
			count++
		}
	}
	return count
}
