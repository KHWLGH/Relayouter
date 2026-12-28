package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

// The provider budget and a particular key's spend cap are separate
// from the vendor's balance. Magpie supplies their exact reset clocks.
type spendCap struct {
	ID, Provider, Name, Key string
	provider.SpendCap
	Spent         float64
	Used          int64
	Reset         *time.Time
	Held, Unknown bool
}

func (d *desktop) readBudgets(force bool) {
	if d.tab != "额度" && d.tab != "概览" {
		return
	}
	loadData(d, &d.budgets, force, func(ctx context.Context) (*[]spendCap, error) {
		var caps []spendCap
		err := d.accountAPI.Call(ctx, "usage/spendcaps", nil, nil, &caps)
		return &caps, err
	})
}

func (cap spendCap) amount() (string, float64) {
	if cap.Unknown {
		return "暂时无法读取用量", -1
	}
	if cap.IsTokens() {
		return shortNum(int(cap.Used)) + " / " + shortNum(int(cap.Tokens)) + " Token", float64(cap.Used) / float64(cap.Tokens)
	}
	if cap.USD <= 0 {
		return "—", -1
	}
	if cap.CNY != nil && cap.Rate > 0 {
		return fmt.Sprintf("¥%.2f / ¥%.2f", cap.Spent*cap.Rate, *cap.CNY), cap.Spent / cap.USD
	}
	return fmt.Sprintf("$%.2f / $%.2f", cap.Spent, cap.USD), cap.Spent / cap.USD
}

func (cap spendCap) query(now time.Time) stats.Query {
	q := stats.Query{Provider: cap.Provider, Period: usage.All, Source: usage.SourceGateway, Computer: usage.ThisComputer}
	start, end := cap.Window(now)
	if !start.IsZero() {
		q.Since = start.UnixNano()
	}
	if !end.IsZero() {
		q.Before = end.UnixNano()
	}
	if _, key, ok := strings.Cut(cap.ID, "|key|"); ok {
		// The same key may serve requests under more than one provider.
		q.Provider = ""
		q.UpstreamKey = stats.SessionID("provider", key)
	}
	return q
}

func (d *desktop) budgetRows(c *ui.Context) int {
	if d.budgets.issue != "" {
		linkRow(c, "重新读取预算", d.budgets.issue, func() { d.readBudgets(true) })
	}
	if d.budgets.data == nil {
		return 0
	}
	count := 0
	for _, cap := range *d.budgets.data {
		name := fallback(cap.Name, cap.Provider)
		if cap.Key != "" {
			key := cap.Key
			if !d.options.RevealAccounts {
				key = opaqueName(stats.SessionID("budget", cap.ID))
			}
			name += " · " + key
		}
		if d.tab == "额度" && !matches(d.quotaQuery, name, cap.Provider) {
			continue
		}
		if count == 0 {
			row(c, 58).Children(func() {
				heading(c, "预算与密钥限额")
				ui.Spacer(c)
				label(c, "已用 / 上限", 13, body)
			})
		}
		count++
		rule(c)
		value, ratio := cap.amount()
		period := map[string]string{"day": "每日", "week": "每周", "month": "每月", "total": "累计"}[cap.Period]
		note := period + "预算"
		if cap.Key != "" {
			note = period + "密钥限额"
		}
		if cap.Held {
			note += " · 已限制"
		}
		if cap.Reset != nil {
			note += " · " + cap.Reset.Local().Format("01/02 15:04") + " 重置"
		}
		action(c, "查看预算请求 "+cap.ID, func() { d.requests(cap.query(time.Now())) }).FillWidth().Height(70).Gap(24).Children(func() {
			flex(ui.Column(c)).Gap(5).Children(func() {
				label(c, name, 15, ink).FontWeight(640).Tooltip(name)
				label(c, note, 13, body).Tooltip(note)
			})
			flex(ui.Column(c)).Gap(8).Children(func() {
				row(c, 20).Children(func() {
					flex(label(c, value, 14, ink)).Tooltip(value)
					if ratio >= 0 {
						label(c, pct(ratio), 14, body)
					}
				})
				if ratio >= 0 {
					meter(c, ratio, 5)
				}
			})
			icon(c, "next", 15, body)
		})
	}
	return count
}
