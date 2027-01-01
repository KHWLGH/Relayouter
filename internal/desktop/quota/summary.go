package quota

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// A card may have other providers attached by the user. Keep those cards
// together when moving the group, but count only its own accounts.
type quotaPanel struct {
	cards    [][]provider.SubscriptionQuota
	Accounts []allowance.QuotaRow
}

func (d *Dashboard) QuotaPanels(cards []provider.SubscriptionQuota) []quotaPanel {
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
		panels[i].Accounts = append(panels[i].Accounts, allowance.QuotaRow{Quota: q})
	}
	return panels
}

func (d *Dashboard) quotaPanelHeader(c *ui.Context, panel quotaPanel, width float32) bool {
	rows := panel.Accounts
	q := rows[0].Quota
	key := allowance.QuotaGroupID(q)
	open := !d.Options.FoldProviders[key]
	name := widgets.Fallback(q.Name, q.Provider)
	if q.From != "" {
		name += "  " + q.From
	}
	active, failed := 0, 0
	for _, row := range rows {
		if !row.Quota.Off {
			active++
			if row.Quota.Error != "" {
				failed++
			}
		}
	}
	note := i18n.T(fmt.Sprintf("%d 个账号", len(rows)))
	if active < len(rows) {
		note += i18n.F("，%d 个暂停", len(rows)-active)
	}
	if failed > 0 {
		note += i18n.F("，%d 个读取失败", failed)
	}
	widgets.Rule(c)
	widgets.Action(c, "供应商额度 "+key, func() {
		if d.Options.FoldProviders == nil {
			d.Options.FoldProviders = map[string]bool{}
		}
		d.Options.FoldProviders[key] = open
		d.Host.SavePreferences()
	}).FillWidth().Height(52).Gap(12).PaddingX(5).Children(func() {
		if open {
			ui.Icon(c, widgets.DownIcon).Size(16, 16).TextColor(widgets.Body)
		} else {
			widgets.Icon(c, "next", 16, widgets.Body)
		}
		widgets.RawTip(c, widgets.RawLabel(c, name, 16, widgets.Ink).MaxWidth(width*.35).FontWeight(690), name)
		widgets.Tip(c, widgets.Flex(widgets.Label(c, note, 14, widgets.Body)), note)
		if total := allowance.BalanceSum(rows); total != "" {
			widgets.Tip(c, widgets.Label(c, "余额合计  "+total, 15, widgets.Ink).FontWeight(650), "启用账号合计，共享余额按最近一次读数计入")
		}
	})
	totals := allowance.QuotaTotals(rows, time.Now())
	cols := max(2, int(width/202))
	for start := 0; start < len(totals); start += cols {
		ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(24).PaddingBottom(18).Children(func() {
			for _, t := range totals[start:min(len(totals), start+cols)] {
				name, value, tip, share := t.Display(d.Options.QuotaUsed)
				widgets.Tip(c, widgets.Flex(ui.Column(c)).Gap(9), tip).Children(func() {
					widgets.Row(c, 21).Gap(8).Children(func() {
						widgets.Tip(c, widgets.Flex(widgets.Label(c, name, 14, widgets.Body)), tip)
						widgets.Tip(c, widgets.Label(c, value, 15, widgets.Ink).FontWeight(650), tip)
					})
					if share >= 0 {
						widgets.Meter(c, share/100, 4)
					}
					if t.Expiring > 0 {
						n := strings.TrimSpace(fmt.Sprintf("%g %s", math.Round(t.Expiring*100)/100, t.Key.Unit))
						widgets.Tip(c, widgets.Label(c, "7 天内到期  "+n, 13, widgets.Body), tip)
					}
				})
			}
		})
	}
	return open
}
