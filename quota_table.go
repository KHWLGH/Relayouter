package main

import (
	"cmp"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func windowColumn(w provider.QuotaWindow) string {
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
func quotaColumns(cards []provider.SubscriptionQuota, limit int) []string {
	count := map[string]int{}
	duration := map[string]int64{}
	var names []string
	for _, q := range cards {
		if q.Error != "" {
			continue
		}
		seen := map[string]bool{}
		for _, w := range q.Windows {
			k := windowColumn(w)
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

type quotaCell struct {
	windows []provider.QuotaWindow
	share   float64
	samples int
	unread  int
}
type quotaRow struct {
	q       provider.SubscriptionQuota
	account string
	cells   []quotaCell
}
type quotaGroup struct {
	quotaRow
	accounts []quotaRow
	balance  string
}

var balanceNumber = regexp.MustCompile(`^([^0-9-]*)(-?[0-9][0-9,]*(?:\.[0-9]+)?)([^0-9]*)$`)
var abbreviatedBalance = regexp.MustCompile(`(?i)^\s*(?:[kmb](?:\s|$)|[万亿])`)

// The input is already folded by provider.FoldShared. Only show a sum
// when every account reports one amount in the same unit.
func balanceSum(accounts []quotaRow) string {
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
		q := row.q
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

const accountColumn = 1.12

func quotaGroupID(q provider.SubscriptionQuota) string {
	return stats.SessionID("quota-source", q.Provider+"\x00"+q.From)
}

func (d *desktop) quotaGroupOpen(q provider.SubscriptionQuota, initial bool) bool {
	if open, ok := d.options.TableOpen[quotaGroupID(q)]; ok {
		return open
	}
	// Older layouts only had a single preference per provider.
	if open, ok := d.options.TableOpen[q.Provider]; ok {
		return open
	}
	return initial
}

func (d *desktop) makeQuotaRow(q provider.SubscriptionQuota, columns []string, now time.Time) quotaRow {
	item := quotaRow{q: q, account: d.cardAccount(q), cells: make([]quotaCell, len(columns))}
	for i := range item.cells {
		item.cells[i].share = -1
	}
	if q.Error != "" {
		return item
	}
	for _, w := range q.Windows {
		if w.ModelsOff {
			continue
		}
		i := slices.Index(columns, windowColumn(w))
		if i < 0 {
			i = slices.Index(columns, "其他")
		}
		if i < 0 {
			continue
		}
		cell := &item.cells[i]
		cell.windows = append(cell.windows, w)
		_, share := windowReading(w, d.options.QuotaUsed, now)
		cell.share = max(cell.share, share)
	}
	return item
}

// Some model-specific pools only appear after the first charge. A compatible
// account on the same plan with no figure is unknown, never 0% or 100%.
func quotaUnread(rows []quotaRow, column int, name string) int {
	models := map[string]bool{}
	plans := map[string]bool{}
	for _, row := range rows {
		if row.q.Off || row.q.Error != "" {
			continue
		}
		for _, w := range row.cells[column].windows {
			for _, model := range w.ForModels {
				models[strings.ToLower(model)] = true
				plans[row.q.Plan] = true
			}
		}
	}
	count := 0
	for _, row := range rows {
		q, cell := row.q, row.cells[column]
		if q.Off || q.Error != "" || cell.share >= 0 {
			continue
		}
		if slices.ContainsFunc(cell.windows, func(w provider.QuotaWindow) bool { return !w.Text && (w.Unlimited || w.Balance != nil) }) {
			continue
		}
		if slices.ContainsFunc(q.Windows, func(w provider.QuotaWindow) bool { return w.ModelsOff && windowColumn(w) == name }) {
			continue
		}
		silent := len(q.Windows) == 0 && q.Balance == ""
		if !silent && len(cell.windows) == 0 && !plans[q.Plan] {
			continue
		}
		if len(models) == 0 || len(q.Models) == 0 || slices.ContainsFunc(q.Models, func(m string) bool { return models[strings.ToLower(m)] }) {
			count++
		}
	}
	return count
}

func (d *desktop) quotaRows(cards []provider.SubscriptionQuota, columns []string, now time.Time) []quotaGroup {
	type origin struct{ provider, remote string }
	index := map[origin]int{}
	var groups []quotaGroup
	for _, q := range cards {
		item := d.makeQuotaRow(q, columns, now)
		key := origin{q.Provider, q.From}
		i, found := index[key]
		if !found || q.User == "" {
			i = len(groups)
			if q.User != "" {
				index[key] = i
			}
			groups = append(groups, quotaGroup{quotaRow: item})
		}
		groups[i].accounts = append(groups[i].accounts, item)
	}
	col := slices.Index(columns, d.quotaSort)
	by := func(a, b quotaRow) int {
		var order int
		var missingA, missingB bool
		switch {
		case d.quotaSort == "订阅":
			order = strings.Compare(strings.ToLower(fallback(a.q.Name, a.q.Provider)), strings.ToLower(fallback(b.q.Name, b.q.Provider)))
		case d.quotaSort == "账号":
			order = strings.Compare(strings.ToLower(a.account), strings.ToLower(b.account))
			missingA, missingB = a.account == "", b.account == ""
		case col >= 0:
			x, y := a.cells[col].share, b.cells[col].share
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
		if len(g.accounts) < 2 {
			continue
		}
		g.balance = balanceSum(g.accounts)
		if d.quotaSort != "" {
			slices.SortStableFunc(g.accounts, by)
		}
		g.account = g.accounts[0].account
		g.cells = make([]quotaCell, len(columns))
		for j := range columns {
			cell := &g.cells[j]
			cell.unread = quotaUnread(g.accounts, j, columns[j])
			for _, item := range g.accounts {
				if n := item.cells[j].share; !item.q.Off && n >= 0 {
					cell.share += n
					cell.samples++
				}
			}
			if cell.samples > 0 {
				cell.share = math.Round(cell.share / float64(cell.samples))
			} else {
				cell.share = -1
			}
		}
	}
	if d.quotaSort != "" {
		slices.SortStableFunc(groups, func(a, b quotaGroup) int { return by(a.quotaRow, b.quotaRow) })
	}
	return groups
}

func (d *desktop) sortQuota(name string) {
	firstDesc := name != "订阅" && name != "账号"
	switch {
	case d.quotaSort != name:
		d.quotaSort, d.quotaDesc = name, firstDesc
	case d.quotaDesc == firstDesc:
		d.quotaDesc = !firstDesc
	default:
		d.quotaSort, d.quotaDesc = "", false
	}
}
func (d *desktop) toggleTableCard(key string) {
	if d.tableExpanded == nil {
		d.tableExpanded = map[string]bool{}
	}
	d.tableExpanded[key] = !d.tableExpanded[key]
}

func (d *desktop) quotaTable(c *ui.Context, cards []provider.SubscriptionQuota, width float32) {
	limit := 2
	if width >= 1060 {
		limit = 4
	} else if width >= 858 {
		limit = 3
	}
	columns := quotaColumns(cards, limit)
	now := time.Now()
	groups := d.quotaRows(cards, columns, now)
	head := func(name string) {
		caption := name
		if name == d.quotaSort {
			if d.quotaDesc {
				caption += " ↓"
			} else {
				caption += " ↑"
			}
		}
		flex(action(c, "按"+name+"排序", func() { d.sortQuota(name) })).Height(34).Justify(ui.Start).Children(func() { label(c, caption, 14, body).Tooltip(caption) })
	}
	rule(c)
	row(c, 45).Gap(18).Children(func() {
		flex(ui.Row(c)).Grow(accountColumn).Gap(10).AlignItems(ui.Center).Children(func() {
			head("订阅")
			ui.Box(c).Size(1, 14).Background(line)
			head("账号")
		})
		for _, name := range columns {
			head(name)
		}
		if len(columns) == 0 {
			flex(label(c, "余额", 14, body))
			flex(label(c, "上次读取", 14, body))
		}
		ui.Box(c).Width(66)
	})
	for _, g := range groups {
		several := len(g.accounts) > 1
		if several {
			if !d.tableGroup(c, g, len(cards) <= 6 || d.quotaQuery != "") {
				continue
			}
		}
		for _, item := range g.accounts {
			d.tableAccount(c, item, columns, several, now)
		}
	}
	rule(c)
}

func (d *desktop) tableGroup(c *ui.Context, g quotaGroup, initial bool) bool {
	id := quotaGroupID(g.q)
	open := d.quotaGroupOpen(g.q, initial)
	balanceOnly := len(g.cells) == 0 || g.balance != "" && !slices.ContainsFunc(g.accounts, func(row quotaRow) bool { return len(row.q.Windows) > 0 })
	rule(c)
	action(c, "额度分组 "+id, func() {
		if d.options.TableOpen == nil {
			d.options.TableOpen = map[string]bool{}
		}
		d.options.TableOpen[id] = !open
		d.savePreferences()
	}).FillWidth().Height(76).Gap(18).Children(func() {
		flex(ui.Row(c)).Grow(accountColumn).Gap(8).AlignItems(ui.Center).Children(func() {
			if open {
				ui.Icon(c, downIcon).Size(15, 15).TextColor(body)
			} else {
				icon(c, "next", 15, body)
			}
			name := fallback(g.q.Name, g.q.Provider)
			flex(ui.Column(c)).Gap(4).Children(func() {
				label(c, name, 15, ink).FontWeight(650).Tooltip(name)
				note := fmt.Sprintf("%d 个账号", len(g.accounts))
				if g.q.From != "" {
					note += " · " + g.q.From
				}
				label(c, note, 13, body).Tooltip(note)
				if g.balance != "" && !balanceOnly {
					label(c, "合计 "+g.balance, 14, ink).Tooltip("共享余额按账号计一次")
				}
			})
		})
		if balanceOnly {
			title := display(g.balance)
			if len(g.cells) != 0 {
				title = "合计  " + title
			}
			flex(label(c, title, 16, ink)).FontWeight(650).Tooltip("账号余额合计，共享余额按账号计一次")
			if len(g.cells) != 1 {
				flex(ui.Box(c)).Grow(float32(max(1, len(g.cells)-1)))
			}
			g.cells = nil
		}
		for _, cell := range g.cells {
			flex(ui.Column(c)).Gap(6).Children(func() {
				row(c, 20).Gap(6).Children(func() {
					text := "—"
					if cell.samples > 0 {
						text = fmt.Sprintf("%.0f%%", cell.share)
					}
					label(c, text, 15, ink).Tooltip(fmt.Sprintf("%d 个启用账号的有效读数均值", cell.samples))
					if cell.unread > 0 {
						ui.Spacer(c)
						label(c, fmt.Sprintf("%d 个待读取", cell.unread), 13, body).Tooltip("缺少有效额度的账号不计入均值")
					}
				})
				if cell.samples > 0 {
					d.quotaTicks(c, cell.share, nil, -1, 17)
				}
			})
		}
		ui.Box(c).Width(66)
	})
	return open
}

func (d *desktop) tableAccount(c *ui.Context, item quotaRow, columns []string, grouped bool, now time.Time) {
	q := item.q
	key := cardID(q)
	open := d.tableExpanded[key] != d.tableAll
	bare := len(columns) == 0 || q.Balance != "" && len(q.Windows) == 0
	rule(c)
	wrap := ui.Row(c.Key("额度行 " + key)).FillWidth().AlignItems(ui.Center).Gap(18).PaddingY(14).MinHeight(92).PopoverMenu(d.cardMenu(q))
	d.jumpToCard(wrap, q)
	wrap.Children(func() {
		flex(action(c, "额度详情 "+key, func() {
			d.toggleTableCard(key)
			if !open {
				d.quotaJump = key
			}
		})).Grow(accountColumn).MinHeight(60).Gap(8).Children(func() {
			if open {
				ui.Icon(c, downIcon).Size(14, 14).TextColor(body)
			} else {
				icon(c, "next", 14, body)
			}
			flex(ui.Column(c)).Gap(5).Children(func() {
				name := fallback(q.Name, q.Provider)
				if grouped {
					name = fallback(item.account, name)
				}
				label(c, name, 15, ink).FontWeight(650).Tooltip(d.cardName(q))
				sub := q.Plan
				if !grouped && item.account != "" && item.account != name {
					sub = strings.TrimSpace(item.account + "   " + sub)
				}
				if !grouped && q.From != "" {
					sub = strings.TrimSpace(q.From + "   " + sub)
				}
				if sub != "" {
					label(c, sub, 13, body).Tooltip(sub)
				}
				status := ""
				if !bare {
					status = q.Balance
				}
				switch {
				case d.awaitingReset(q):
					status = "重置次数待核实"
				case q.Error != "":
					status = "读取失败"
				case q.ReadError != "":
					status = "沿用上次读数"
				case d.quotaRequest == key || d.quotaRequest == "all":
					status = "正在刷新…"
				case q.ReadDeferred && !q.ReadWhenAsked:
					status = strings.TrimSpace(status + "  缓存读数")
				}
				if q.Off {
					status = strings.TrimSpace("已暂停 " + status)
				}
				if status != "" {
					label(c, status, 13, body).Tooltip(status)
				}
			})
		})
		if bare {
			value := display(q.Balance)
			flex(action(c, "余额明细 "+key, func() { d.quotaDetails(q) })).Height(36).Justify(ui.Start).Tooltip("查看余额明细").Children(func() {
				if len(columns) > 0 {
					label(c, "余额", 13, body).MarginRight(10)
				}
				label(c, value, 16, ink).FontWeight(630).Tooltip(value)
			})
			updated := "—"
			if q.AsOf != nil {
				updated = sessionLast(*q.AsOf)
			} else if q.ReadAt != nil {
				updated = sessionLast(*q.ReadAt)
			}
			if len(columns) != 1 {
				if len(columns) > 0 && updated != "—" {
					updated += " 读取"
				}
				flex(label(c, updated, 14, body)).Grow(float32(max(1, len(columns)-1)))
			}
			item.cells = nil
		}
		for j, cell := range item.cells {
			flex(ui.Column(c)).Gap(12).Children(func() {
				if len(cell.windows) == 0 {
					label(c, "—", 14, body)
				}
				for _, v := range cell.windows {
					d.quotaTableWindow(c, q, v, len(cell.windows) > 1 || v.Pool != "" || columns[j] == "其他", now)
				}
			})
		}
		ui.Row(c).Width(66).AlignItems(ui.Center).Children(func() {
			d.quotaRefreshButton(c, q)
			moreMenu(c, "此账号的操作 "+key, d.cardMenu(q))
		})
	})
	if open {
		ui.Column(c.Key("展开 "+key)).FillWidth().Padding(10, 20).Background(soft).Children(func() { d.quotaCard(c, q, true) })
	}
}

// Percentages switch the basis for the whole page. The meter opens
// this window's curve and the account opens all per-account actions.
func (d *desktop) quotaTableWindow(c *ui.Context, q provider.SubscriptionQuota, w provider.QuotaWindow, named bool, now time.Time) {
	key, name := cardID(q), w.LineName()
	value, share := windowReading(w, d.options.QuotaUsed, now)
	elapsed := windowElapsed(w, now)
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
	btn := ui.Column(c.Key("额度窗口 " + key + " " + name)).Label("额度窗口 " + key + " " + name).FillWidth().Gap(8).Cursor(ui.CursorPointer)
	open := d.tableExpanded[key] != d.tableAll
	active := open && d.cardCycle[key] == 0 && d.options.QuotaRange != "off"
	if active && d.cardLine[key] == name {
		tip += "\n点击查看全部窗口"
	}
	btn.Tooltip(tip).OnClick(func() {
		if !open {
			d.toggleTableCard(key)
		}
		if !w.Unlimited && !w.Text && w.Balance == nil {
			d.selectQuotaWindow(key, name, active)
		}
		d.quotaJump = key
	}).Children(func() {
		row(c, 22).Gap(6).Children(func() {
			if named {
				flex(label(c, fallback(w.Pool, w.Name), 13, body)).Tooltip(name)
			} else if w.ResetsAt != nil && w.ResetsAt.After(now) {
				flex(label(c, quotaResetClock(*w.ResetsAt, now), 13, body))
			} else {
				ui.Spacer(c)
			}
			if share >= 0 {
				d.quotaPercentage(c, key, w, value, elapsed)
			} else {
				label(c, value, 16, ink).FontWeight(600).MaxWidthPercent(75).Tooltip(value)
			}
		})
		if share >= 0 || w.Marker != nil {
			d.quotaTicks(c, share, w.Marker, elapsed, 20)
		}
		if w.Limit > 0 && share >= 0 {
			label(c, w.Count(!d.options.QuotaUsed), 13, body)
		} else if named && w.ResetsAt != nil && w.ResetsAt.After(now) {
			label(c, w.ResetsAt.Local().Format("01/02 15:04")+" 重置", 12, body)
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
