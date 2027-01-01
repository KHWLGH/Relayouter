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
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type quotaGroup struct {
	allowance.QuotaRow
	Accounts []allowance.QuotaRow
	balance  string
}

const quotaActionsWidth = 66

// Every row uses the same columns, including groups with only a balance.
// In a narrow mixed table the timestamp sits under the amount.
type quotaTableLayout struct {
	windows                     []string
	account, gap                float32
	balance, stackTime, compact bool
}

func tableLayout(cards []provider.SubscriptionQuota, width float32) quotaTableLayout {
	limit := 2
	if width >= 1060 {
		limit = 4
	} else if width >= 858 {
		limit = 3
	}
	l := quotaTableLayout{
		windows: allowance.QuotaColumns(cards, limit),
		account: min(300, max(172, width*.33)),
		gap:     10,
	}
	if width >= 700 {
		l.gap = 16
	}
	columns := len(l.windows)
	cellWidth := func(n int) float32 {
		return (width-l.account-quotaActionsWidth-l.gap)/float32(n) - l.gap
	}
	l.balance = columns == 0 || slices.ContainsFunc(cards, func(q provider.SubscriptionQuota) bool { return q.Balance != "" })
	if l.balance {
		l.stackTime = columns > 0 && cellWidth(columns+2) < 108
		columns += 2
		if l.stackTime {
			columns--
		}
	}
	l.compact = cellWidth(columns) < 144
	return l
}

func (l quotaTableLayout) balanceCells(c *ui.Context, amount, timestamp func()) {
	if !l.balance {
		return
	}
	widgets.Flex(ui.Column(c)).Gap(2).Children(func() {
		amount()
		if l.stackTime {
			timestamp()
		}
	})
	if !l.stackTime {
		widgets.Flex(ui.Column(c)).Children(timestamp)
	}
}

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

func quotaDescendingFirst(name string) bool {
	return name != "订阅" && name != "账号"
}

func (d *Dashboard) SortQuota(name string) {
	firstDesc := quotaDescendingFirst(name)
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
	layout := tableLayout(cards, width)
	now := time.Now().In(widgets.DisplayZone())
	groups := d.QuotaRows(cards, layout.windows, now)
	head := func(name string) {
		key := i18n.F("按%s排序", i18n.T(name))
		tip := key
		arrow := ""
		if name == d.QuotaSort {
			arrow = "↑"
			if d.quotaDesc {
				arrow = "↓"
			}
			if d.quotaDesc == quotaDescendingFirst(name) {
				tip += "，点击反向排序"
			} else {
				tip += "，点击恢复默认顺序"
			}
		}
		button := widgets.Flex(widgets.Action(c, key, func() { d.SortQuota(name) }))
		widgets.Tip(c, button.Height(34).Justify(ui.Start).Gap(4), tip).Children(func() {
			// The button's flex basis must match the data cells below it.
			label := widgets.Label(c, name, 14, widgets.Body).MinWidth(0).Shrink(1).MarginLeft(6)
			if arrow != "" {
				label.TextColor(widgets.Ink).FontWeight(650)
				widgets.Label(c, arrow, 14, widgets.Ink).Shrink(0).MarginRight(5)
			} else {
				label.MarginRight(6)
			}
		})
	}
	widgets.Rule(c)
	height := float32(36)
	if layout.stackTime {
		height = 46
	}
	widgets.Row(c, height).Gap(layout.gap).Children(func() {
		ui.Row(c).Width(layout.account).Gap(10).AlignItems(ui.Center).Children(func() {
			head("订阅")
			ui.Box(c).Size(1, 14).Background(widgets.Line)
			head("账号")
		})
		for _, name := range layout.windows {
			head(name)
		}
		layout.balanceCells(c, func() {
			widgets.Label(c, "余额", 14, widgets.Body)
		}, func() {
			widgets.Label(c, "上次读取", 13, widgets.Body)
		})
		widgets.Label(c, "操作", 13, widgets.Body).Width(quotaActionsWidth).TextAlign(ui.Center)
	})
	for _, g := range groups {
		several := len(g.Accounts) > 1
		if several && !d.tableGroup(c, g, layout, len(cards) <= 6 || d.QuotaQuery != "") {
			continue
		}
		for _, item := range g.Accounts {
			d.tableAccount(c, item, layout, several, now)
		}
	}
	widgets.Rule(c)
}

func (d *Dashboard) tableGroup(c *ui.Context, g quotaGroup, layout quotaTableLayout, initial bool) bool {
	id := allowance.QuotaGroupID(g.Quota)
	open := d.quotaGroupOpen(g.Quota, initial)
	widgets.Rule(c)
	widgets.Action(c, "额度分组 "+id, func() {
		if d.Options.TableOpen == nil {
			d.Options.TableOpen = map[string]bool{}
		}
		d.Options.TableOpen[id] = !open
		d.Host.SavePreferences()
	}).FillWidth().MinHeight(59).PaddingY(6).Gap(layout.gap).Children(func() {
		ui.Row(c).Width(layout.account).PaddingX(6).Gap(6).AlignItems(ui.Center).Children(func() {
			if open {
				ui.Icon(c, widgets.DownIcon).Size(14, 14).TextColor(widgets.Body)
			} else {
				widgets.Icon(c, "next", 14, widgets.Body)
			}
			d.QuotaBrand(c, g.Quota, 20)
			name := widgets.Fallback(g.Quota.Name, g.Quota.Provider)
			widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
				widgets.Tip(c, widgets.Label(c, name, 14, widgets.Ink).FontWeight(650).TruncateMiddle(), name)
				note := fmt.Sprintf("%d 个账号", len(g.Accounts))
				if g.Quota.From != "" {
					note += "  " + g.Quota.From
				}
				widgets.Tip(c, widgets.Label(c, note, 13, widgets.Body), note)
			})
		})
		for _, cell := range g.Cells {
			widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
				if cell.Samples > 0 {
					text := fmt.Sprintf("%.0f%%", cell.Share)
					widgets.Tip(c, widgets.Label(c, text, 15, widgets.Ink), fmt.Sprintf("%d 个启用账号的有效读数均值", cell.Samples))
					d.quotaTicks(c, cell.Share, nil, -1, 17)
				} else if cell.Unread == 0 {
					widgets.Label(c, "—", 14, widgets.Body)
				}
				if cell.Unread > 0 {
					widgets.Tip(c, widgets.Label(c, fmt.Sprintf("%d 个待读取", cell.Unread), 13, widgets.Body), "缺少有效额度的账号不计入均值")
				}
			})
		}
		layout.balanceCells(c, func() {
			if g.balance == "" {
				widgets.Label(c, "—", 14, widgets.Body)
				return
			}
			widgets.Tip(c, widgets.Label(c, g.balance, 15, widgets.Ink).FontWeight(650), "合计 "+g.balance+"，共享余额按账号计一次")
			widgets.Label(c, "合计", 12, widgets.Body)
		}, func() {})
		ui.Box(c).Width(quotaActionsWidth)
	})
	return open
}

func (d *Dashboard) tableIdentity(c *ui.Context, q provider.SubscriptionQuota, grouped bool) {
	account, shared := d.accountParts(q)
	name, source := widgets.Fallback(q.Name, q.Provider), q.From
	if grouped {
		name, source = widgets.Fallback(account, name), ""
	}
	if account == name {
		account = ""
	}
	status := d.RefreshStatus(&q)
	if status == "" {
		switch {
		case d.AwaitingReset(q):
			status = "重置次数待核实"
		case q.Error != "":
			status = "读取失败"
		case q.ReadError != "":
			status = "沿用上次读数"
		case q.ReadDeferred && !q.ReadWhenAsked:
			status = "缓存读数"
		}
	}
	if q.Off {
		status = strings.TrimSpace("已暂停 " + status)
	}
	widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
		widgets.Tip(c, widgets.Label(c, name, 14, widgets.Ink).FontWeight(650).TruncateMiddle(), d.CardName(q))
		ui.Row(c).FillWidth().Wrap().GapX(8).GapY(2).Children(func() {
			for _, part := range []string{account, q.Plan, shared, source, status} {
				if part != "" {
					widgets.Tip(c, widgets.Label(c, part, 13, widgets.Body).MaxWidthPercent(100).TruncateMiddle(), part)
				}
			}
		})
	})
}

func (d *Dashboard) tableAccount(c *ui.Context, item allowance.QuotaRow, layout quotaTableLayout, grouped bool, now time.Time) {
	q := item.Quota
	key := allowance.CardID(q)
	open := d.TableExpanded[key] != d.TableAll
	widgets.Rule(c)
	wrap := ui.Row(c.Key("额度行 " + key)).FillWidth().AlignItems(ui.Center).Gap(layout.gap).PaddingY(7).MinHeight(64).PopoverMenu(d.cardMenu(q))
	d.jumpToCard(wrap, q)
	wrap.Children(func() {
		widgets.Action(c, "额度详情 "+key, func() {
			d.ToggleTableCard(key)
			if !open {
				d.QuotaJump = key
			}
		}).Width(layout.account).MinHeight(46).Padding(5, 6).Gap(6).Children(func() {
			if open {
				ui.Icon(c, widgets.DownIcon).Size(14, 14).TextColor(widgets.Body)
			} else {
				widgets.Icon(c, "next", 14, widgets.Body)
			}
			if !grouped {
				d.QuotaBrand(c, q, 20)
			}
			d.tableIdentity(c, q, grouped)
		})
		for j, cell := range item.Cells {
			widgets.Flex(ui.Column(c)).Gap(12).Children(func() {
				if len(cell.Windows) == 0 {
					widgets.Label(c, "—", 14, widgets.Body)
				}
				for _, v := range cell.Windows {
					named := len(cell.Windows) > 1 || v.Pool != "" || layout.windows[j] == "其他"
					d.quotaTableWindow(c, q, v, named, layout.compact, now)
				}
			})
		}
		// The paired key has its own reading time and details, independent
		// of the plan's windows and any historical cycle selected below.
		reading := q
		if b, ok := d.QuotaDisplay.Balance[key]; ok && q.Balance != "" {
			reading = b
		}
		layout.balanceCells(c, func() {
			if q.Balance == "" {
				widgets.Label(c, "—", 14, widgets.Body)
				return
			}
			details := widgets.Action(c, "余额明细 "+key, func() { d.quotaDetails(reading) })
			balance := balanceLabel(q.Balance)
			widgets.Tip(c, details.AlignSelf(ui.Stretch).Height(28).PaddingX(6).MarginX(-6).Justify(ui.Start), "查看余额明细 "+balance).Children(func() {
				widgets.Label(c, balance, 15, widgets.Ink).FontWeight(630).MaxWidthPercent(100)
			})
		}, func() {
			at := quotaReadAt(reading)
			if at == nil || at.IsZero() {
				widgets.Label(c, "—", 13, widgets.Body)
				return
			}
			widgets.Tip(c, widgets.Label(c, widgets.SessionLast(*at), 13, widgets.Body), at.In(widgets.DisplayZone()).Format("2006/01/02 15:04:05"))
		})
		ui.Row(c).Width(quotaActionsWidth).AlignItems(ui.Center).Children(func() {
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
func (d *Dashboard) quotaTableWindow(c *ui.Context, q provider.SubscriptionQuota, w provider.QuotaWindow, named, compact bool, now time.Time) {
	key, name := allowance.CardID(q), w.LineName()
	value, share := allowance.WindowReading(w, d.Options.QuotaUsed, now)
	elapsed := WindowElapsed(w, now)
	caption := windowCaption(name)
	tip := caption + "  " + value
	if elapsed >= 0 && share >= 0 {
		tip += i18n.F("\n周期已过 %.0f%%，已用 %.1f%%", elapsed, w.Used)
	}
	if w.Limit > 0 {
		tip += i18n.F("\n已用 %g / %g %s", w.Amount, w.Limit, w.Unit)
	}
	if w.HeldBy != "" {
		tip += "\n受限于 " + w.HeldBy
	}
	if reset := resetText(w, now); reset != "" {
		tip += "\n" + reset
	}
	btn := ui.Column(c.Key("额度窗口 " + key + " " + name)).Label(i18n.T("额度窗口 " + key + " " + name)).FillWidth().Gap(5).Cursor(ui.CursorPointer)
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
		reset := ""
		if w.ResetsAt != nil && w.ResetsAt.After(now) {
			reset = quotaResetClock(*w.ResetsAt, now)
		}
		compact = compact || share < 0
		if named && compact {
			widgets.Tip(c, widgets.Label(c, widgets.Fallback(w.Pool, windowCaption(w.Name)), 13, widgets.Body), caption)
		}
		widgets.Row(c, 22).Gap(6).Children(func() {
			if share >= 0 {
				d.quotaPercentage(c, key, w, value, elapsed)
			} else {
				widgets.Tip(c, widgets.Label(c, value, 13, widgets.Ink).FontWeight(600).MaxWidthPercent(100), value)
			}
			if !compact && named {
				widgets.Tip(c, widgets.Flex(widgets.Label(c, widgets.Fallback(w.Pool, windowCaption(w.Name)), 13, widgets.Body)).TextAlign(ui.End), caption)
			} else if !compact && reset != "" {
				widgets.Flex(widgets.Label(c, reset, 13, widgets.Body)).TextAlign(ui.End)
			}
		})
		if share >= 0 || w.Marker != nil {
			d.quotaTicks(c, share, w.Marker, elapsed, 14)
		}
		if reset != "" && (compact || named) {
			widgets.Label(c, reset, 12, widgets.Body)
		}
		if w.Limit > 0 && share >= 0 {
			widgets.Label(c, w.Count(!d.Options.QuotaUsed), 13, widgets.Body)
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
