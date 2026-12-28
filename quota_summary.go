package main

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
)

// A card may have other providers attached by the user. Keep those cards
// together when moving the group, but count only its own accounts.
type quotaPanel struct {
	cards    [][]provider.SubscriptionQuota
	accounts []quotaRow
}

func (d *desktop) quotaPanels(cards []provider.SubscriptionQuota) []quotaPanel {
	type origin struct{ provider, from string }
	index := make(map[origin]int)
	var panels []quotaPanel
	for _, card := range d.quotaGroups(cards) {
		q := card[0]
		key := origin{q.Provider, q.From}
		i, ok := index[key]
		if !ok || q.User == "" {
			i = len(panels)
			if q.User != "" {
				index[key] = i
			}
			panels = append(panels, quotaPanel{})
		}
		panels[i].cards = append(panels[i].cards, card)
		panels[i].accounts = append(panels[i].accounts, quotaRow{q: q})
	}
	return panels
}

type quotaPool struct {
	name, family, pool, unit, mode, plan string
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

func poolNames(rows []quotaRow) map[modelWindow]windowNames {
	names := make(map[modelWindow]windowNames)
	for i, row := range rows {
		if row.q.Off || row.q.Error != "" {
			continue
		}
		for _, w := range row.q.Windows {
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
	k := quotaPool{name: w.Name, family: w.Family, pool: w.Pool, unit: w.Unit, period: w.Period}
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
	key                       quotaPool
	samples, stale, held, off int
	amount, limit             float64
	reset, expires            time.Time
	expiring                  float64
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
	if (t.key.mode == "balance" || t.key.mode == "count") && w.RunsOut > 0 && w.RunsOutAt != nil && w.RunsOutAt.After(now) && !w.RunsOutAt.After(now.Add(7*24*time.Hour)) {
		t.expiring += w.RunsOut
		if t.expires.IsZero() || w.RunsOutAt.Before(t.expires) {
			t.expires = *w.RunsOutAt
		}
	}
	if t.key.mode == "balance" {
		t.amount += *w.Balance
		return
	}
	if t.key.mode == "unlimited" {
		return
	}
	amount, limit := min(100, max(0, w.Used)), 100.
	if t.key.mode == "count" {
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

func quotaTotals(rows []quotaRow, now time.Time) []quotaTotal {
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
		q := row.q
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
				w.Name = fallback(p.counted, p.first)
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
				totals = append(totals, quotaTotal{key: k})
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
			shared[t.key.acrossPlans()] = true
		}
	}
	totals = slices.DeleteFunc(totals, func(t quotaTotal) bool {
		return t.samples == 0 || !shared[t.key.acrossPlans()] || t.key.mode == "unlimited" && t.samples+t.off < reporting
	})
	for i := range totals {
		t := &totals[i]
		s := scopes[t.key]
		for j, row := range rows {
			q := row.q
			if q.Off || q.Error != "" {
				continue
			}
			blank := len(q.Windows) == 0 && q.Balance == ""
			if blank && t.key.mode == "percent" && q.Plan != "" && q.Plan != t.key.plan {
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

func (t quotaTotal) display(used bool) (name, value, tip string, share float64) {
	w := provider.QuotaWindow{Name: t.key.name, Pool: t.key.pool, Unit: t.key.unit, Limit: t.limit, Amount: t.amount}
	name = w.LineName()
	if t.key.plan != "" {
		name += " · " + t.key.plan
	}
	share = -1
	switch t.key.mode {
	case "unlimited":
		value = "不限量"
	case "balance":
		value = strings.TrimSpace(fmt.Sprintf("%g %s", math.Round(t.amount*100)/100, t.key.unit))
	default:
		w.Used = 100 * t.amount / t.limit
		value, share = windowReading(w, used, time.Now())
	}
	tip = name + "   ·   " + value
	switch t.key.mode {
	case "percent":
		tip += fmt.Sprintf("\n同套餐 %d 个账号的平均值", t.samples)
	case "count":
		tip += fmt.Sprintf("\n%d 个账号合计 %s", t.samples, w.Count(!used))
	default:
		tip += fmt.Sprintf("\n%d 个启用账号", t.samples)
	}
	if t.stale+t.off > 0 {
		tip += fmt.Sprintf("\n%d 个读数过期，%d 个未启用相应模型", t.stale, t.off)
	}
	if t.missing > 0 {
		tip += fmt.Sprintf("\n另有 %d 个账号缺少该窗口的读数，已排除", t.missing)
	}
	if t.held > 0 {
		tip += fmt.Sprintf("\n%d 个账号受其他窗口限制，当前可用量为零", t.held)
	}
	if !t.reset.IsZero() {
		tip += "\n最早重置 " + t.reset.Local().Format("01/02 15:04")
	}
	if !t.expires.IsZero() {
		tip += "\n各账号只计最先到期的一批，最早到期 " + t.expires.Local().Format("01/02 15:04")
	}
	return
}

func (d *desktop) quotaPanelHeader(c *ui.Context, panel quotaPanel, width float32) bool {
	rows := panel.accounts
	q := rows[0].q
	key := quotaGroupID(q)
	open := !d.options.FoldProviders[key]
	name := fallback(q.Name, q.Provider)
	if q.From != "" {
		name += " · " + q.From
	}
	active, failed := 0, 0
	for _, row := range rows {
		if !row.q.Off {
			active++
			if row.q.Error != "" {
				failed++
			}
		}
	}
	note := fmt.Sprintf("%d 个账号", len(rows))
	if active < len(rows) {
		note += fmt.Sprintf("  ·  %d 个暂停", len(rows)-active)
	}
	if failed > 0 {
		note += fmt.Sprintf("  ·  %d 个读取失败", failed)
	}
	rule(c)
	action(c, "供应商额度 "+key, func() {
		if d.options.FoldProviders == nil {
			d.options.FoldProviders = map[string]bool{}
		}
		d.options.FoldProviders[key] = open
		d.savePreferences()
	}).FillWidth().Height(52).Gap(12).PaddingX(5).Children(func() {
		if open {
			ui.Icon(c, downIcon).Size(16, 16).TextColor(body)
		} else {
			icon(c, "next", 16, body)
		}
		label(c, name, 16, ink).MaxWidth(width * .35).FontWeight(690).Tooltip(name)
		flex(label(c, note, 14, body)).Tooltip(note)
		if total := balanceSum(rows); total != "" {
			label(c, "余额合计  "+total, 15, ink).FontWeight(650).Tooltip("启用账号合计，共享余额按最近一次读数计入")
		}
	})
	totals := quotaTotals(rows, time.Now())
	cols := max(2, int(width/202))
	for start := 0; start < len(totals); start += cols {
		ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(24).PaddingBottom(18).Children(func() {
			for _, t := range totals[start:min(len(totals), start+cols)] {
				name, value, tip, share := t.display(d.options.QuotaUsed)
				flex(ui.Column(c)).Gap(9).Tooltip(tip).Children(func() {
					row(c, 21).Gap(8).Children(func() {
						flex(label(c, name, 14, body)).Tooltip(tip)
						label(c, value, 15, ink).FontWeight(650).Tooltip(tip)
					})
					if share >= 0 {
						meter(c, share/100, 4)
					}
					if t.expiring > 0 {
						n := strings.TrimSpace(fmt.Sprintf("%g %s", math.Round(t.expiring*100)/100, t.key.unit))
						label(c, "7 天内到期  "+n, 13, body).Tooltip(tip)
					}
				})
			}
		})
	}
	return open
}
