package quota

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type quotaGroup struct {
	allowance.QuotaRow
	Accounts []allowance.QuotaRow
	balance  string
}

const accountColumn = 1.12

func (d *Dashboard) quotaGroupOpen(q provider.SubscriptionQuota, initial bool) bool {
	if open, ok := d.Options.TableOpen[allowance.QuotaGroupID(q)]; ok {
		return open
	}
	// Older layouts only had a single preference per provider.
	if open, ok := d.Options.TableOpen[q.Provider]; ok {
		return open
	}
	return initial
}

func (d *Dashboard) MakeQuotaRow(q provider.SubscriptionQuota, columns []string, now time.Time) allowance.QuotaRow {
	item := allowance.QuotaRow{Quota: q, Account: d.cardAccount(q), Cells: make([]allowance.QuotaCell, len(columns))}
	for i := range item.Cells {
		item.Cells[i].Share = -1
	}
	if q.Error != "" {
		return item
	}
	for _, w := range q.Windows {
		if w.ModelsOff {
			continue
		}
		i := slices.Index(columns, allowance.WindowColumn(w))
		if i < 0 {
			i = slices.Index(columns, "其他")
		}
		if i < 0 {
			continue
		}
		cell := &item.Cells[i]
		cell.Windows = append(cell.Windows, w)
		_, share := allowance.WindowReading(w, d.Options.QuotaUsed, now)
		cell.Share = max(cell.Share, share)
	}
	return item
}

func (d *Dashboard) QuotaRows(cards []provider.SubscriptionQuota, columns []string, now time.Time) []quotaGroup {
	type origin struct{ provider, remote string }
	index := map[origin]int{}
	var groups []quotaGroup
	for _, q := range cards {
		item := d.MakeQuotaRow(q, columns, now)
		key := origin{q.Provider, q.From}
		i, found := index[key]
		if !found || q.User == "" {
			i = len(groups)
			if q.User != "" {
				index[key] = i
			}
			groups = append(groups, quotaGroup{QuotaRow: item})
		}
		groups[i].Accounts = append(groups[i].Accounts, item)
	}
	col := slices.Index(columns, d.QuotaSort)
	by := func(a, b allowance.QuotaRow) int {
		var order int
		var missingA, missingB bool
		switch {
		case d.QuotaSort == "订阅":
			order = strings.Compare(strings.ToLower(widgets.Fallback(a.Quota.Name, a.Quota.Provider)), strings.ToLower(widgets.Fallback(b.Quota.Name, b.Quota.Provider)))
		case d.QuotaSort == "账号":
			order = strings.Compare(strings.ToLower(a.Account), strings.ToLower(b.Account))
			missingA, missingB = a.Account == "", b.Account == ""
		case col >= 0:
			x, y := a.Cells[col].Share, b.Cells[col].Share
			order = cmp.Compare(x, y)
			missingA, missingB = x < 0, y < 0
		}
		if missingA != missingB {
			if missingA {
				return 1
			}
			return -1
		}
		if d.quotaDesc {
			return -order
		}
		return order
	}
	for i := range groups {
		g := &groups[i]
		if len(g.Accounts) < 2 {
			continue
		}
		g.balance = allowance.BalanceSum(g.Accounts)
		if d.QuotaSort != "" {
			slices.SortStableFunc(g.Accounts, by)
		}
		g.Account = g.Accounts[0].Account
		g.Cells = make([]allowance.QuotaCell, len(columns))
		for j := range columns {
			cell := &g.Cells[j]
			cell.Unread = allowance.QuotaUnread(g.Accounts, j, columns[j])
			for _, item := range g.Accounts {
				if n := item.Cells[j].Share; !item.Quota.Off && n >= 0 {
					cell.Share += n
					cell.Samples++
				}
			}
			if cell.Samples > 0 {
				cell.Share = math.Round(cell.Share / float64(cell.Samples))
			} else {
				cell.Share = -1
			}
		}
	}
	if d.QuotaSort != "" {
		slices.SortStableFunc(groups, func(a, b quotaGroup) int { return by(a.QuotaRow, b.QuotaRow) })
	}
	return groups
}

func (d *Dashboard) SortQuota(name string) {
	firstDesc := name != "订阅" && name != "账号"
	switch {
	case d.QuotaSort != name:
		d.QuotaSort, d.quotaDesc = name, firstDesc
	case d.quotaDesc == firstDesc:
		d.quotaDesc = !firstDesc
	default:
		d.QuotaSort, d.quotaDesc = "", false
	}
}

func (d *Dashboard) ToggleTableCard(key string) {
	if d.TableExpanded == nil {
		d.TableExpanded = map[string]bool{}
	}
	d.TableExpanded[key] = !d.TableExpanded[key]
}

func (d *Dashboard) quotaTable(c *ui.Context, cards []provider.SubscriptionQuota, width float32) {
	limit := 2
	if width >= 1060 {
		limit = 4
	} else if width >= 858 {
		limit = 3
	}
	columns := allowance.QuotaColumns(cards, limit)
	now := time.Now()
	groups := d.QuotaRows(cards, columns, now)
	head := func(name string) {
		caption := name
		if name == d.QuotaSort {
			if d.quotaDesc {
				caption += " ↓"
			} else {
				caption += " ↑"
			}
		}
		widgets.Flex(widgets.Action(c, "按"+name+"排序", func() { d.SortQuota(name) })).Height(34).Justify(ui.Start).Children(func() { widgets.Tip(c, widgets.Label(c, caption, 14, widgets.Body), caption) })
	}
	widgets.Rule(c)
	widgets.Row(c, 36).Gap(18).Children(func() {
		widgets.Flex(ui.Row(c)).Grow(accountColumn).Gap(10).AlignItems(ui.Center).Children(func() {
			head("订阅")
			ui.Box(c).Size(1, 14).Background(widgets.Line)
			head("账号")
		})
		for _, name := range columns {
			head(name)
		}
		if len(columns) == 0 {
			widgets.Flex(widgets.Label(c, "余额", 14, widgets.Body))
			widgets.Flex(widgets.Label(c, "上次读取", 14, widgets.Body))
		}
		ui.Box(c).Width(66)
	})
	for _, g := range groups {
		several := len(g.Accounts) > 1
		if several {
			if !d.tableGroup(c, g, len(cards) <= 6 || d.QuotaQuery != "") {
				continue
			}
		}
		for _, item := range g.Accounts {
			d.tableAccount(c, item, columns, several, now)
		}
	}
	widgets.Rule(c)
}

func (d *Dashboard) tableGroup(c *ui.Context, g quotaGroup, initial bool) bool {
	id := allowance.QuotaGroupID(g.Quota)
	open := d.quotaGroupOpen(g.Quota, initial)
	balanceOnly := len(g.Cells) == 0 || g.balance != "" && !slices.ContainsFunc(g.Accounts, func(row allowance.QuotaRow) bool { return len(row.Quota.Windows) > 0 })
	widgets.Rule(c)
	widgets.Action(c, "额度分组 "+id, func() {
		if d.Options.TableOpen == nil {
			d.Options.TableOpen = map[string]bool{}
		}
		d.Options.TableOpen[id] = !open
		d.Host.SavePreferences()
	}).FillWidth().Height(59).Gap(18).Children(func() {
		widgets.Flex(ui.Row(c)).Grow(accountColumn).Gap(8).AlignItems(ui.Center).Children(func() {
			if open {
				ui.Icon(c, widgets.DownIcon).Size(15, 15).TextColor(widgets.Body)
			} else {
				widgets.Icon(c, "next", 15, widgets.Body)
			}
			d.QuotaBrand(c, g.Quota, 20)
			name := widgets.Fallback(g.Quota.Name, g.Quota.Provider)
			widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
				widgets.Tip(c, widgets.Label(c, name, 14, widgets.Ink).FontWeight(650), name)
				note := fmt.Sprintf("%d 个账号", len(g.Accounts))
				if g.Quota.From != "" {
					note += " · " + g.Quota.From
				}
				widgets.Tip(c, widgets.Label(c, note, 13, widgets.Body), note)
				if g.balance != "" && !balanceOnly {
					widgets.Tip(c, widgets.Label(c, "合计 "+g.balance, 14, widgets.Ink), "共享余额按账号计一次")
				}
			})
		})
		if balanceOnly {
			title := widgets.Display(g.balance)
			if len(g.Cells) != 0 {
				title = "合计  " + title
			}
			widgets.Tip(c, widgets.Flex(widgets.Label(c, title, 16, widgets.Ink)).FontWeight(650), "账号余额合计，共享余额按账号计一次")
			if len(g.Cells) != 1 {
				widgets.Flex(ui.Box(c)).Grow(float32(max(1, len(g.Cells)-1)))
			}
			g.Cells = nil
		}
		for _, cell := range g.Cells {
			widgets.Flex(ui.Column(c)).Gap(6).Children(func() {
				widgets.Row(c, 20).Gap(6).Children(func() {
					text := "—"
					if cell.Samples > 0 {
						text = fmt.Sprintf("%.0f%%", cell.Share)
					}
					widgets.Tip(c, widgets.Label(c, text, 15, widgets.Ink), fmt.Sprintf("%d 个启用账号的有效读数均值", cell.Samples))
					if cell.Unread > 0 {
						ui.Spacer(c)
						widgets.Tip(c, widgets.Label(c, fmt.Sprintf("%d 个待读取", cell.Unread), 13, widgets.Body), "缺少有效额度的账号不计入均值")
					}
				})
				if cell.Samples > 0 {
					d.quotaTicks(c, cell.Share, nil, -1, 17)
				}
			})
		}
		ui.Box(c).Width(66)
	})
	return open
}

func (d *Dashboard) tableAccount(c *ui.Context, item allowance.QuotaRow, columns []string, grouped bool, now time.Time) {
	q := item.Quota
	key := allowance.CardID(q)
	open := d.TableExpanded[key] != d.TableAll
	bare := len(columns) == 0 || q.Balance != "" && len(q.Windows) == 0
	widgets.Rule(c)
	wrap := ui.Row(c.Key("额度行 " + key)).FillWidth().AlignItems(ui.Center).Gap(18).PaddingY(8).MinHeight(64).PopoverMenu(d.cardMenu(q))
	d.jumpToCard(wrap, q)
	wrap.Children(func() {
		widgets.Flex(widgets.Action(c, "额度详情 "+key, func() {
			d.ToggleTableCard(key)
			if !open {
				d.QuotaJump = key
			}
		})).Grow(accountColumn).MinHeight(46).Gap(8).Children(func() {
			if open {
				ui.Icon(c, widgets.DownIcon).Size(14, 14).TextColor(widgets.Body)
			} else {
				widgets.Icon(c, "next", 14, widgets.Body)
			}
			if !grouped {
				d.QuotaBrand(c, q, 20)
			}
			widgets.Flex(ui.Column(c)).Gap(5).Children(func() {
				name := widgets.Fallback(q.Name, q.Provider)
				if grouped {
					name = widgets.Fallback(item.Account, name)
				}
				widgets.Tip(c, widgets.Label(c, name, 14, widgets.Ink).FontWeight(650), d.CardName(q))
				sub := q.Plan
				if !grouped && item.Account != "" && item.Account != name {
					sub = strings.TrimSpace(item.Account + "   " + sub)
				}
				if !grouped && q.From != "" {
					sub = strings.TrimSpace(q.From + "   " + sub)
				}
				if sub != "" {
					widgets.Tip(c, widgets.Label(c, sub, 13, widgets.Body), sub)
				}
				status := ""
				if !bare {
					status = q.Balance
				}
				refresh := d.RefreshStatus(&q)
				switch {
				case refresh != "":
					status = refresh
				case d.AwaitingReset(q):
					status = "重置次数待核实"
				case q.Error != "":
					status = "读取失败"
				case q.ReadError != "":
					status = "沿用上次读数"
				case q.ReadDeferred && !q.ReadWhenAsked:
					status = strings.TrimSpace(status + "  缓存读数")
				}
				if q.Off {
					status = strings.TrimSpace("已暂停 " + status)
				}
				if status != "" {
					widgets.Tip(c, widgets.Label(c, status, 13, widgets.Body), status)
				}
			})
		})
		if bare {
			value := widgets.Display(q.Balance)
			widgets.Tip(c, widgets.Flex(widgets.Action(c, "余额明细 "+key, func() { d.quotaDetails(q) })).Height(36).Justify(ui.Start), "查看余额明细").Children(func() {
				if len(columns) > 0 {
					widgets.Label(c, "余额", 13, widgets.Body).MarginRight(10)
				}
				widgets.Tip(c, widgets.Label(c, value, 16, widgets.Ink).FontWeight(630), value)
			})
			updated := "—"
			if q.AsOf != nil {
				updated = widgets.SessionLast(*q.AsOf)
			} else if q.ReadAt != nil {
				updated = widgets.SessionLast(*q.ReadAt)
			}
			if len(columns) != 1 {
				if len(columns) > 0 && updated != "—" {
					updated += " 读取"
				}
				widgets.Flex(widgets.Label(c, updated, 14, widgets.Body)).Grow(float32(max(1, len(columns)-1)))
			}
			item.Cells = nil
		}
		for j, cell := range item.Cells {
			widgets.Flex(ui.Column(c)).Gap(12).Children(func() {
				if len(cell.Windows) == 0 {
					widgets.Label(c, "—", 14, widgets.Body)
				}
				for _, v := range cell.Windows {
					d.quotaTableWindow(c, q, v, len(cell.Windows) > 1 || v.Pool != "" || columns[j] == "其他", now)
				}
			})
		}
		ui.Row(c).Width(66).AlignItems(ui.Center).Children(func() {
			d.quotaRefreshButton(c, q)
			widgets.MoreMenu(c, "此账号的操作 "+key, d.cardMenu(q))
		})
	})
	if open {
		ui.Column(c.Key("展开 "+key)).FillWidth().Padding(10, 20).Background(widgets.Soft).Children(func() { d.quotaCard(c, q, nil) })
	}
}

// Percentages switch the basis for the whole page. The meter opens
// this window's curve and the account opens all per-account actions.
func (d *Dashboard) quotaTableWindow(c *ui.Context, q provider.SubscriptionQuota, w provider.QuotaWindow, named bool, now time.Time) {
	key, name := allowance.CardID(q), w.LineName()
	value, share := allowance.WindowReading(w, d.Options.QuotaUsed, now)
	elapsed := WindowElapsed(w, now)
	tip := name + " · " + value
	if elapsed >= 0 && share >= 0 {
		tip += fmt.Sprintf("\n周期已过 %.0f%%，已用 %.1f%%", elapsed, w.Used)
	}
	if w.Limit > 0 {
		tip += fmt.Sprintf("\n已用 %g / %g %s", w.Amount, w.Limit, w.Unit)
	}
	if w.HeldBy != "" {
		tip += "\n受限于 " + w.HeldBy
	}
	if reset := resetText(w, now); reset != "" {
		tip += "\n" + reset
	}
	btn := ui.Column(c.Key("额度窗口 " + key + " " + name)).Label("额度窗口 " + key + " " + name).FillWidth().Gap(5).Cursor(ui.CursorPointer)
	open := d.TableExpanded[key] != d.TableAll
	active := open && d.CardCycle[key] == 0 && d.Options.QuotaRange != "off"
	if active && d.CardLine[key] == name {
		tip += "\n点击查看全部窗口"
	}
	widgets.Tip(c, btn, tip).OnClick(func() {
		if !open {
			d.ToggleTableCard(key)
		}
		if !w.Unlimited && !w.Text && w.Balance == nil {
			d.selectQuotaWindow(key, name, active)
		}
		d.QuotaJump = key
	}).Children(func() {
		widgets.Row(c, 22).Gap(6).Children(func() {
			if named {
				widgets.Tip(c, widgets.Flex(widgets.Label(c, widgets.Fallback(w.Pool, w.Name), 13, widgets.Body)), name)
			} else if w.ResetsAt != nil && w.ResetsAt.After(now) {
				widgets.Flex(widgets.Label(c, quotaResetClock(*w.ResetsAt, now), 13, widgets.Body))
			} else {
				ui.Spacer(c)
			}
			if share >= 0 {
				d.quotaPercentage(c, key, w, value, elapsed)
			} else {
				widgets.Tip(c, widgets.Label(c, value, 16, widgets.Ink).FontWeight(600).MaxWidthPercent(75), value)
			}
		})
		if share >= 0 || w.Marker != nil {
			d.quotaTicks(c, share, w.Marker, elapsed, 14)
		}
		if w.Limit > 0 && share >= 0 {
			widgets.Label(c, w.Count(!d.Options.QuotaUsed), 13, widgets.Body)
		} else if named && w.ResetsAt != nil && w.ResetsAt.After(now) {
			widgets.Label(c, w.ResetsAt.Local().Format("01/02 15:04")+" 重置", 12, widgets.Body)
		}
	})
}

func quotaResetClock(at, now time.Time) string {
	at = at.In(now.Location())
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	switch {
	case at.Before(today.AddDate(0, 0, 1)):
		return at.Format("15:04 重置")
	case at.Before(today.AddDate(0, 0, 2)):
		return at.Format("明天 15:04")
	default:
		return at.Format("01/02 15:04")
	}
}
