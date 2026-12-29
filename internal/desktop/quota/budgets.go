package quota

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

// The provider budget and a particular key's spend cap are separate
// from the vendor's balance. Magpie supplies their exact reset clocks.
type SpendCap struct {
	ID, Provider, Name, Key string
	provider.SpendCap
	Spent         float64
	Used          int64
	Reset         *time.Time
	Held, Unknown bool
}

func (d *Dashboard) readBudgets(force bool) {
	if d.Tab != "额度" && d.Tab != "概览" {
		return
	}
	core.LoadData(d.Runtime, &d.Budgets, force, func(ctx context.Context) (*[]SpendCap, error) {
		var caps []SpendCap
		err := d.AccountAPI.Call(ctx, "usage/spendcaps", nil, nil, &caps)
		return &caps, err
	})
}

func (cap SpendCap) amount() (string, float64) {
	if cap.Unknown {
		return "暂时无法读取用量", -1
	}
	if cap.IsTokens() {
		return widgets.ShortNum(int(cap.Used)) + " / " + widgets.ShortNum(int(cap.Tokens)) + " Token", float64(cap.Used) / float64(cap.Tokens)
	}
	if cap.USD <= 0 {
		return "—", -1
	}
	if cap.CNY != nil && cap.Rate > 0 {
		return fmt.Sprintf("¥%.2f / ¥%.2f", cap.Spent*cap.Rate, *cap.CNY), cap.Spent / cap.USD
	}
	return fmt.Sprintf("$%.2f / $%.2f", cap.Spent, cap.USD), cap.Spent / cap.USD
}

func (cap SpendCap) query(now time.Time) stats.Query {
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

func (d *Dashboard) budgetRows(c *ui.Context) int {
	if d.Budgets.Issue != "" {
		widgets.LinkRow(c, "重新读取预算", d.Budgets.Issue, func() { d.readBudgets(true) })
	}
	if d.Budgets.Data == nil {
		return 0
	}
	count := 0
	for _, cap := range *d.Budgets.Data {
		name := widgets.Fallback(cap.Name, cap.Provider)
		if cap.Key != "" {
			key := cap.Key
			if !d.Options.RevealAccounts {
				key = widgets.OpaqueName(stats.SessionID("budget", cap.ID))
			}
			name += " · " + key
		}
		if d.Tab == "额度" && !widgets.Matches(d.QuotaQuery, name, cap.Provider) {
			continue
		}
		if count == 0 {
			widgets.Row(c, 58).Children(func() {
				widgets.Heading(c, "预算与密钥限额")
				ui.Spacer(c)
				widgets.Label(c, "已用 / 上限", 13, widgets.Body)
			})
		}
		count++
		widgets.Rule(c)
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
		widgets.Row(c.Key(cap.ID), 70).Gap(9).Children(func() {
			open := widgets.Action(c, "查看预算请求 "+cap.ID, func() { d.Host.Requests(cap.query(time.Now())) })
			widgets.Flex(open).Height(70).Gap(20).Children(func() {
				widgets.Flex(ui.Column(c)).Gap(5).Children(func() {
					widgets.Tip(c, widgets.Label(c, name, 15, widgets.Ink).FontWeight(640), name)
					widgets.Tip(c, widgets.Label(c, note, 13, widgets.Body), note)
				})
				widgets.Flex(ui.Column(c)).Gap(8).Children(func() {
					widgets.Row(c, 20).Children(func() {
						widgets.Tip(c, widgets.Flex(widgets.Label(c, value, 14, widgets.Ink)), value)
						if ratio >= 0 {
							widgets.Label(c, widgets.Pct(ratio), 14, widgets.Body)
						}
					})
					if ratio >= 0 {
						widgets.Meter(c, ratio, 5)
					}
				})
				widgets.Icon(c, "next", 15, widgets.Body)
			})
			_, key, _ := strings.Cut(cap.ID, "|key|")
			edit := "编辑供应商预算"
			if key != "" {
				edit = "编辑密钥消费上限"
			}
			widgets.Quick(c, "edit", edit, func() {
				d.Host.EditSpendLimit(cap.Provider, key, cap.Period, cap.IsTokens())
			}).Disabled(d.Budgets.Busy || d.Saving)
		})
	}
	return count
}
