package allowance

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type quotaPool struct {
	name, family, pool, Unit, mode, plan string
	period                               int64
}

// A refusal and an estimated count can be two names for the same model
// window. Only unify them if no account reports the two side by side.
type modelWindow struct {
	models, family, pool string
	period               int64
}

func modelScope(w provider.QuotaWindow) modelWindow {
	if w.Text || w.Period <= 0 || len(w.ForModels) == 0 {
		return modelWindow{}
	}
	models := make([]string, len(w.ForModels))
	for i, name := range w.ForModels {
		models[i] = strings.ToLower(name)
	}
	slices.Sort(models)
	return modelWindow{strings.Join(slices.Compact(models), "\x00"), w.Family, w.Pool, w.Period}
}

type windowNames struct {
	first, counted, last  string
	account               int
	several, clash, share bool
}

func poolNames(rows []QuotaRow) map[modelWindow]windowNames {
	names := make(map[modelWindow]windowNames)
	for i, row := range rows {
		if row.Quota.Off || row.Quota.Error != "" {
			continue
		}
		for _, w := range row.Quota.Windows {
			k := modelScope(w)
			if k.models == "" {
				continue
			}
			p, exists := names[k]
			if !exists {
				p.first = w.Name
			} else if i == p.account && w.Name != p.last {
				p.clash = true
			}
			p.last, p.account = w.Name, i
			p.several = p.several || p.first != w.Name
			if w.Limit > 0 && p.counted == "" {
				p.counted = w.Name
			}
			if w.Limit <= 0 && w.Balance == nil && !w.Unlimited {
				p.share = true
			}
			names[k] = p
		}
	}
	return names
}

func poolOf(q provider.SubscriptionQuota, w provider.QuotaWindow) quotaPool {
	k := quotaPool{name: w.Name, family: w.Family, pool: w.Pool, Unit: w.Unit, period: w.Period}
	switch {
	case w.Unlimited:
		k.mode = "unlimited"
	case w.Limit > 0:
		k.mode = "count"
	case w.Balance != nil:
		k.mode = "balance"
	default:
		k.mode, k.plan = "percent", q.Plan
	}
	return k
}

type quotaTotal struct {
	Key                       quotaPool
	samples, stale, held, off int
	amount, limit             float64
	reset, expires            time.Time
	Expiring                  float64
	missing                   int
}

// A percentage is comparable within a plan. A measured amount can be
// added across plans, using the sum of their limits as its denominator.
func (t *quotaTotal) add(w provider.QuotaWindow, now time.Time) {
	if w.ModelsOff {
		t.off++
		return
	}
	if w.NotReadSince != nil || w.ResetsAt != nil && !w.ResetsAt.After(now) {
		t.stale++
		return
	}
	t.samples++
	if w.ResetsAt != nil && (t.reset.IsZero() || w.ResetsAt.Before(t.reset)) {
		t.reset = *w.ResetsAt
	}
	if (t.Key.mode == "balance" || t.Key.mode == "count") && w.RunsOut > 0 && w.RunsOutAt != nil && w.RunsOutAt.After(now) && !w.RunsOutAt.After(now.Add(7*24*time.Hour)) {
		t.Expiring += w.RunsOut
		if t.expires.IsZero() || w.RunsOutAt.Before(t.expires) {
			t.expires = *w.RunsOutAt
		}
	}
	if t.Key.mode == "balance" {
		t.amount += *w.Balance
		return
	}
	if t.Key.mode == "unlimited" {
		return
	}
	amount, limit := min(100, max(0, w.Used)), 100.
	if t.Key.mode == "count" {
		amount, limit = max(0, w.Amount), w.Limit
	}
	if w.HeldBy != "" {
		amount = limit
		t.held++
	}
	t.amount += amount
	t.limit += limit
}

func (k quotaPool) acrossPlans() quotaPool {
	k.plan = ""
	return k
}

func QuotaTotals(rows []QuotaRow, now time.Time) []quotaTotal {
	indices := map[quotaPool]int{}
	names := poolNames(rows)
	type scope struct {
		reported      map[int]bool
		models, plans map[string]bool
	}
	scopes := map[quotaPool]*scope{}
	var totals []quotaTotal
	reporting := 0
	for account, row := range rows {
		q := row.Quota
		if q.Off || q.Error != "" {
			continue
		}
		if len(q.Windows) > 0 || q.Balance != "" {
			reporting++
		}
		for _, w := range q.Windows {
			if w.Text {
				continue
			}
			if p := names[modelScope(w)]; p.several && !p.clash {
				w.Name = cmp.Or(p.counted, p.first)
				if p.share && w.Limit > 0 {
					w.Used = 100 * max(0, w.Amount) / w.Limit
					w.Amount, w.Limit = 0, 0
				}
			}
			k := poolOf(q, w)
			i, ok := indices[k]
			if !ok {
				i = len(totals)
				indices[k] = i
				totals = append(totals, quotaTotal{Key: k})
			}
			totals[i].add(w, now)
			if len(w.ForModels) > 0 {
				s := scopes[k]
				if s == nil {
					s = &scope{map[int]bool{}, map[string]bool{}, map[string]bool{}}
					scopes[k] = s
				}
				s.reported[account], s.plans[q.Plan] = true, true
				for _, model := range w.ForModels {
					s.models[strings.ToLower(model)] = true
				}
			}
		}
	}
	// Keep the other plans for a shared window too. An account's private
	// pool already has its own meter just below the summary.
	shared := make(map[quotaPool]bool)
	for _, t := range totals {
		if t.samples > 0 && t.samples+t.off >= 2 {
			shared[t.Key.acrossPlans()] = true
		}
	}
	totals = slices.DeleteFunc(totals, func(t quotaTotal) bool {
		return t.samples == 0 || !shared[t.Key.acrossPlans()] || t.Key.mode == "unlimited" && t.samples+t.off < reporting
	})
	for i := range totals {
		t := &totals[i]
		s := scopes[t.Key]
		for j, row := range rows {
			q := row.Quota
			if q.Off || q.Error != "" {
				continue
			}
			blank := len(q.Windows) == 0 && q.Balance == ""
			if blank && t.Key.mode == "percent" && q.Plan != "" && q.Plan != t.Key.plan {
				continue
			}
			if !blank && (s == nil || s.reported[j] || !s.plans[q.Plan]) {
				continue
			}
			if s == nil || len(q.Models) == 0 || slices.ContainsFunc(q.Models, func(m string) bool { return s.models[strings.ToLower(m)] }) {
				t.missing++
			}
		}
	}
	return totals
}

func (t quotaTotal) Display(used bool) (name, value, tip string, share float64) {
	w := provider.QuotaWindow{Name: t.Key.name, Pool: t.Key.pool, Unit: t.Key.Unit, Limit: t.limit, Amount: t.amount}
	name = i18n.T(w.LineName())
	if t.Key.plan != "" {
		name += "  " + t.Key.plan
	}
	share = -1
	switch t.Key.mode {
	case "unlimited":
		value = "不限量"
	case "balance":
		value = strings.TrimSpace(fmt.Sprintf("%g %s", math.Round(t.amount*100)/100, t.Key.Unit))
	default:
		w.Used = 100 * t.amount / t.limit
		value, share = WindowReading(w, used, time.Now())
	}
	value = i18n.T(value)
	tip = name + "  " + value
	switch t.Key.mode {
	case "percent":
		tip += i18n.F("\n同套餐 %d 个账号的平均值", t.samples)
	case "count":
		tip += i18n.F("\n%d 个账号合计 %s", t.samples, w.Count(!used))
	default:
		tip += i18n.F("\n%d 个启用账号", t.samples)
	}
	if t.stale+t.off > 0 {
		tip += i18n.F("\n%d 个读数过期，%d 个未启用相应模型", t.stale, t.off)
	}
	if t.missing > 0 {
		tip += i18n.F("\n另有 %d 个账号缺少该窗口的读数，已排除", t.missing)
	}
	if t.held > 0 {
		tip += i18n.F("\n%d 个账号受其他窗口限制，当前可用量为零", t.held)
	}
	if !t.reset.IsZero() {
		tip += "\n" + i18n.T("最早重置") + " " + t.reset.Local().Format("01/02 15:04")
	}
	if !t.expires.IsZero() {
		tip += "\n各账号只计最先到期的一批，最早到期 " + t.expires.Local().Format("01/02 15:04")
	}
	return
}
