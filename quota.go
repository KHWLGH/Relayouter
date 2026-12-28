package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type quotaView struct {
	accountAPI                     magpieapi.Client
	quotaDisplay                   quotaPresentation
	quotaReadAt                    time.Time
	quotaEpoch                     uint64
	budgets                        dataset[[]spendCap]
	checkinAuto                    map[string]bool
	quotaHistory                   dataset[quotaArchive]
	quotaJump                      string
	tableExpanded                  map[string]bool
	tableAll                       bool
	showOffCheckins                bool
	offCheckins                    []provider.SubscriptionQuota
	quotaExcluded, quotaExcludedBy []string
	checking                       bool
	checkProgress                  string
	checkResults                   []checkinResult
	resetSince                     map[quotaAccount]time.Time
	queuedQuota                    *provider.SubscriptionQuota
	queuedAll                      bool
	quotaQuery                     string
	focusQuotaSearch               bool
	showHiddenCards                bool
	quotaSort                      string
	quotaDesc                      bool
	cardLine                       map[string]string
	cardCycle                      map[string]int64
	zoomCurve                      string
	quotaIssue                     string
	quotaRequest                   string
}

func (d *desktop) readQuota(force bool) {
	stale := force || time.Since(d.quotaReadAt) >= 30*time.Second
	d.loadQuotaHistory(stale)
	d.readBudgets(stale)
	if !force && time.Since(d.quotaReadAt) < 30*time.Second {
		return
	}
	d.fetchQuota(false, nil)
}

// Opening a page reads the last known values immediately. The refresh
// buttons ask the provider for the specific account or for every card.
func (d *desktop) fetchQuota(ask bool, one *provider.SubscriptionQuota) {
	if d.quotaLoading || d.checking {
		// A confirmed reset can finish while the periodic cache read is in flight.
		// The new account reading must start after that read has been published.
		if ask && one != nil {
			d.queuedQuota = one
		} else if ask {
			d.queuedAll = true
		}
		return
	}
	if d.win == nil {
		return
	}
	d.quotaLoading = true
	d.quotaIssue = ""
	if ask {
		d.quotaRequest = "all"
	}
	if one != nil {
		d.quotaRequest = cardID(*one)
	}
	old, epoch := d.quotas, d.quotaEpoch
	go func() {
		ctx, cancel := context.WithTimeout(d.ctx, 45*time.Second)
		defer cancel()
		if one != nil {
			provider.RefreshUsage(ctx, one.Provider, one.User)
		} else if ask {
			provider.ReadAllCards(ctx)
		}
		now := time.Now()
		cards := provider.CachedCards(now)
		// The persisted peer view deliberately omits local plugin actions.
		// Recover them only from a subscription read the user asked for.
		// KeptOnly may start discovery when its process cache is empty.
		// Only a refresh of every account is allowed to populate that cache.
		if ask && one == nil && ctx.Err() == nil {
			actionCards := provider.SubscriptionUsage(provider.KeptOnly(ctx))
			for _, sub := range actionCards {
				if len(sub.Actions) == 0 || sub.From != "" {
					continue
				}
				for i, q := range cards {
					if q.From == "" && q.Provider == sub.Provider && strings.EqualFold(q.User, sub.User) {
						cards[i].Actions = sub.Actions
					}
				}
			}
		}
		cards = mergeQuotaRefresh(old, cards, one)
		cards = provider.InProviderOrder(provider.WithCheckins(cards))
		cards = provider.WithWindowStarts(cards, now)
		cards = provider.WithWindowPeriods(cards)
		cards = provider.WithHeldWindows(cards, now)
		cards = provider.WithModelsOff(cards)
		cards = provider.WithAccountsOff(cards)
		cards = provider.WithCappedList(provider.WithModelScope(cards))
		prepared := prepareQuotaCards(cards)
		if ask {
			provider.FlushQuotaHistory()
		}
		set := settings.Load()
		units := readUnits(&set)
		clients := clientNames(&set)
		off := provider.OffCheckins()
		auto := make(map[string]bool)
		for _, q := range cards {
			if q.Checkins {
				auto[q.CheckinBy] = vendorAuto(q.CheckinBy, &set)
			}
		}
		if d.ctx.Err() != nil {
			return
		}
		issue := ""
		if ctx.Err() != nil {
			issue = "额度读取超时，已保留最近一次读数"
		}
		d.win.Update(func() {
			d.quotaLoading = false
			d.quotaRequest = ""
			defer d.drainQuotaRefresh()
			if epoch != d.quotaEpoch {
				if d.section == "01-Usage" && (d.tab == "额度" || d.tab == "概览") || d.section == "02-Requests" && d.sub == "" {
					d.readQuota(true)
				}
				return
			}
			d.quotaIssue = issue
			d.applyUnits(units)
			d.quotaReadAt = now
			d.quotas, d.quotaDisplay = cards, prepared
			d.reconcileResets(cards)
			if !d.options.QuotaModeChosen {
				d.options.QuotaTable = len(prepared.cards) >= 2
			}
			d.clients = clients
			d.offCheckins = off
			d.checkinAuto = auto
			d.quotaExcluded, d.quotaExcludedBy = set.CheckinAllOff, set.CheckinAllOffBy
			d.inheritLayout(&set)
			if ask {
				d.loadQuotaHistory(true)
				d.readBudgets(true)
			}
		})
	}()
}

func (d *desktop) drainQuotaRefresh() {
	if d.quotaLoading || d.checking {
		return
	}
	if d.queuedQuota != nil {
		q := d.queuedQuota
		d.queuedQuota = nil
		d.fetchQuota(true, q)
	} else if d.queuedAll {
		d.queuedAll = false
		d.fetchQuota(true, nil)
	}
}

func cardID(q provider.SubscriptionQuota) string {
	return stats.SessionID("quota", strings.Join([]string{provider.QuotaHideKey(q), q.From, q.Kind}, "\x00"))
}

func mergeQuotaRefresh(old, fresh []provider.SubscriptionQuota, one *provider.SubscriptionQuota) []provider.SubscriptionQuota {
	if len(old) == 0 {
		return fresh
	}
	// A balance-only reading can return as an error without a balance.
	// The hide key then changes, but the provider's account ID stays stable.
	byAccount := func(q provider.SubscriptionQuota) string {
		return strings.Join([]string{provider.QuotaCardID(q), q.From, q.Kind}, "\x00")
	}
	previous := make(map[string]int, len(old))
	byReading := make(map[string]int, len(old))
	for i, q := range old {
		key := byAccount(q)
		// Only use the account as a fallback for an unambiguous card.
		if _, exists := previous[key]; exists {
			previous[key] = -1
		} else {
			previous[key] = i
		}
		byReading[cardID(q)] = i
	}
	matched := make([]bool, len(old))
	out := slices.Clone(fresh)
	for i, q := range out {
		key := byAccount(q)
		idx, ok := byReading[cardID(q)]
		if !ok {
			idx, ok = previous[key]
		}
		if !ok || idx < 0 || matched[idx] {
			continue
		}
		matched[idx] = true
		prev := old[idx]
		if q.Error != "" && q.Balance == "" && len(q.Windows) == 0 && (prev.Balance != "" || len(prev.Windows) > 0) {
			prev.ReadError = q.Error
			if prev.AsOf == nil {
				prev.AsOf = prev.ReadAt
			}
			prev.Actions = nil
			out[i] = prev
		} else if q.From == "" && q.Error == "" && q.ReadError == "" && len(q.Actions) == 0 && len(prev.Actions) > 0 &&
			(one != nil && key == byAccount(*one) || q.ReadAt != nil && prev.ReadAt != nil && q.ReadAt.Equal(*prev.ReadAt)) {
			out[i].Actions = prev.Actions
		}
	}
	if one != nil {
		for i, q := range old {
			if matched[i] {
				continue
			}
			if byAccount(q) == byAccount(*one) {
				q.ReadError = "该账号没有返回新读数，显示上次记录"
				q.Actions = nil
				if q.AsOf == nil {
					q.AsOf = q.ReadAt
				}
			}
			out = append(out, q)
		}
	}
	return out
}

func (d *desktop) cardAccount(q provider.SubscriptionQuota) string {
	name := fallback(q.Alias, fallback(q.User, q.Seat))
	if !d.options.RevealAccounts && name != "" && !q.Named {
		name = opaqueName(cardID(q))
	}
	if n := d.quotaDisplay.shared[cardID(q)]; n > 1 && q.Balance != "" {
		name += fmt.Sprintf(" · %d 个密钥共享", n)
	}
	return name
}

func (d *desktop) cardName(q provider.SubscriptionQuota) string {
	title := fallback(q.Name, q.Provider)
	name := d.cardAccount(q)
	if name != "" && name != title {
		title += " / " + name
	}
	return title
}

func (d *desktop) quotaActions(c *ui.Context) {
	for i, title := range []string{"卡片", "表格"} {
		segment(c, title, title, d.options.QuotaTable == (i == 1), func() {
			d.options.QuotaTable = i == 1
			d.options.QuotaModeChosen = true
			d.quotaScroll.Y = 0
			d.savePreferences()
		})
	}
	button(c, d.quotaFoldLabel(), false, d.foldAllQuotas).MarginLeft(14)
}

func (d *desktop) quotaFoldLabel() string {
	if d.anyQuotaOpen() {
		return "全部折叠"
	}
	return "全部展开"
}

func (d *desktop) setQuotaUsed(used bool) {
	d.options.QuotaUsed = used
	d.options.QuotaBasisChosen = true
	d.savePreferences()
}

func (d *desktop) anyQuotaOpen() bool {
	if d.options.QuotaTable {
		if len(d.tableExpanded) == 0 {
			return d.tableAll
		}
		for _, q := range d.visibleCards() {
			if d.tableExpanded[cardID(q)] != d.tableAll {
				return true
			}
		}
		return false
	}
	if len(d.options.CardFolds) == 0 && len(d.options.FoldProviders) == 0 {
		return !d.options.FoldCards
	}
	for _, panel := range d.quotaPanels(d.visibleCards()) {
		if len(panel.accounts) > 1 {
			if !d.options.FoldProviders[quotaGroupID(panel.accounts[0].q)] {
				return true
			}
			continue
		}
		for _, q := range panel.cards[0] {
			if d.options.CardFolds[cardID(q)] == d.options.FoldCards {
				return true
			}
		}
	}
	return false
}

func (d *desktop) foldAllQuotas() {
	closeAll := d.anyQuotaOpen()
	cards := d.visibleCards()
	if d.options.QuotaTable {
		if d.tab != "额度" || d.quotaQuery == "" {
			d.tableAll = !closeAll
			d.tableExpanded = nil
		}
		if d.options.TableOpen == nil {
			d.options.TableOpen = map[string]bool{}
		}
		for _, q := range cards {
			d.options.TableOpen[quotaGroupID(q)] = !closeAll
			if (d.tableExpanded[cardID(q)] != d.tableAll) == closeAll {
				d.toggleTableCard(cardID(q))
			}
		}
	} else {
		if d.tab != "额度" || d.quotaQuery == "" {
			d.options.FoldCards = closeAll
			d.options.CardFolds = nil
			d.options.FoldProviders = nil
		}
		if d.options.CardFolds == nil {
			d.options.CardFolds = map[string]bool{}
		}
		if d.options.FoldProviders == nil {
			d.options.FoldProviders = map[string]bool{}
		}
		for _, panel := range d.quotaPanels(cards) {
			grouped := len(panel.accounts) > 1
			if grouped {
				d.options.FoldProviders[quotaGroupID(panel.accounts[0].q)] = closeAll
			}
			for _, card := range panel.cards {
				for _, q := range card {
					key := cardID(q)
					if (closeAll && !grouped) != d.options.FoldCards {
						d.options.CardFolds[key] = true
					} else {
						delete(d.options.CardFolds, key)
					}
				}
			}
		}
	}
	d.savePreferences()
}

func (d *desktop) quotaStrip(c *ui.Context, width float32) float32 {
	cards := d.visibleCards()
	paid := d.paidProviders()
	n := len(cards) + len(paid)
	if d.budgets.data != nil {
		n += len(*d.budgets.data)
	}
	if n == 0 {
		return 0
	}
	height := float32(58)
	twoRows := d.options.ExpandQuota && width < 650
	if d.options.ExpandQuota {
		height = 66
	}
	row(c, height).Gap(15).Children(func() {
		action(c, "概览账号额度", func() {
			d.options.ExpandQuota = !d.options.ExpandQuota
			d.loadQuotaHistory(false)
			d.readBudgets(false)
			d.savePreferences()
		}).Height(36).Gap(8).Children(func() {
			if d.options.ExpandQuota {
				ui.Icon(c, downIcon).Size(15, 15).TextColor(body)
			} else {
				icon(c, "next", 15, body)
			}
			title := "账号额度"
			if len(cards) == 0 {
				title = "预算与费用"
			}
			label(c, title, 14, ink).FontWeight(650)
			if len(cards) > 0 {
				label(c, number(len(cards)), 14, body)
			}
		})
		if len(cards) == 0 && !d.options.ExpandQuota {
			if d.budgets.data != nil && len(*d.budgets.data) > 0 {
				cap := (*d.budgets.data)[0]
				amount, _ := cap.amount()
				flex(label(c, fallback(cap.Name, cap.Provider)+" · "+amount, 14, body))
			} else {
				flex(label(c, "按量计费", 14, body))
			}
		} else if !d.options.ExpandQuota {
			shown := cards[:min(2, len(cards))]
			if slices.ContainsFunc(shown, func(q provider.SubscriptionQuota) bool { return len(q.Windows) != 0 }) {
				scope, next := "剩余", "已用"
				if d.options.QuotaUsed {
					scope, next = next, scope
				}
				action(c, "概览额度口径", func() { d.setQuotaUsed(!d.options.QuotaUsed) }).Height(34).Gap(5).Tooltip("切换为" + next + "额度").Children(func() {
					label(c, scope, 13, body)
					icon(c, "请求路由", 14, body)
				})
			}
			for _, q := range shown {
				name := fallback(q.Name, q.Provider)
				if len(shown) > 1 && shown[0].Provider == shown[1].Provider {
					name = fallback(d.cardAccount(q), name)
				}
				d.quotaPreview(c, q, name, width >= 650 || len(shown) == 1)
			}
		}
		if d.options.ExpandQuota {
			ui.Spacer(c)
			if !twoRows {
				d.quotaRangeMenu(c)
				d.quotaMask(c)
				d.quotaBasis(c)
			}
			ui.Row(c).AlignItems(ui.Center).Children(func() { d.quotaActions(c) })
		} else {
			action(c, "全部额度", func() { d.selectTab("额度") }).Height(34).Gap(6).PaddingX(5).Tooltip("全部额度").Children(func() {
				if width >= 740 {
					label(c, "全部额度", 14, body)
				}
				icon(c, "next", 16, body)
			})
		}
	})
	if twoRows {
		row(c, 47).Gap(14).PaddingBottom(13).Children(func() {
			d.quotaBasis(c)
			ui.Spacer(c)
			d.quotaRangeMenu(c)
			d.quotaMask(c)
		})
	}
	if d.options.ExpandQuota {
		d.quotaCheckins(c)
		if d.options.QuotaTable && len(cards) != 0 {
			d.quotaTable(c, cards, width)
		} else {
			d.quotaCards(c, cards, width)
		}
		d.budgetRows(c)
		d.spendRows(c, paid)
	}
	rule(c)
	if d.options.ExpandQuota {
		// The chart follows the whole list. Give it its usual height.
		return 0
	}
	return height + 1
}

func (d *desktop) quotaPreview(c *ui.Context, q provider.SubscriptionQuota, name string, showMeter bool) {
	now := time.Now()
	value, share := display(q.Balance), -1.
	tip := d.cardName(q)
	scope := "剩余"
	if d.options.QuotaUsed {
		scope = "已用"
	}
	switch {
	case q.Off:
		value = "已暂停"
	case q.Error != "":
		value = "读取失败"
	default:
		first := true
		for _, w := range q.Windows {
			if w.ModelsOff {
				continue
			}
			text, portion := windowReading(w, d.options.QuotaUsed, now)
			if first {
				value, share, first = text, portion, false
			}
			tip += "\n" + w.LineName() + "   " + text
			if portion >= 0 {
				tip += " " + scope
			}
			if reset := resetText(w, now); reset != "" {
				tip += "   " + reset
			}
		}
	}
	b := flex(action(c, "额度 "+cardID(q), func() { d.openCard(q) })).Height(36).Gap(9).PopoverMenu(d.cardMenu(q))
	b.Tooltip(tip).Children(func() {
		flex(label(c, name, 14, body))
		if showMeter && share >= 0 {
			ui.Column(c).Width(44).Children(func() { meter(c, share/100, 4) })
		}
		label(c, value, 14, ink).MaxWidthPercent(55)
	})
}

func (d *desktop) quotaBasis(c *ui.Context) {
	ui.Row(c).Gap(2).Children(func() {
		for i, title := range []string{"剩余", "已用"} {
			segment(c, title, title, d.options.QuotaUsed == (i == 1), func() { d.setQuotaUsed(i == 1) })
		}
	})
}

func (d *desktop) quotaMask(c *ui.Context) {
	mask, glyph := "显示账号", "reveal"
	if d.options.RevealAccounts {
		mask, glyph = "隐藏账号", "mask"
	}
	action(c, mask, func() {
		d.options.RevealAccounts = !d.options.RevealAccounts
		d.savePreferences()
	}).Size(32, 34).Tooltip(mask).Children(func() { icon(c, glyph, 18, body) })
}

func (d *desktop) quotaToolbar(c *ui.Context) {
	rule(c)
	row(c, 74).Gap(14).Children(func() {
		search := flex(searchField(c, "搜索额度", &d.quotaQuery, "搜索供应商、账号或套餐")).Label("搜索额度").Tooltip("搜索额度   Ctrl + F")
		search.OnChange(func() { d.quotaScroll.Y = 0 })
		if d.focusQuotaSearch {
			search.Focus()
			d.focusQuotaSearch = false
		}
		if d.quotaQuery != "" {
			action(c, "清除额度搜索", func() {
				d.quotaQuery = ""
				d.quotaScroll.Y = 0
				d.focusQuotaSearch = true
			}).Size(25, 34).Tooltip("清除搜索   Esc").Children(func() { ui.Icon(c, closeIcon).Size(15, 15).TextColor(body) })
		}
		d.quotaBasis(c)
		d.quotaRangeMenu(c)
		d.quotaMask(c)
		moreMenu(c, "额度选项", func(m *ui.Menu) {
			if m.Item("显示已隐藏的卡片").Checked(d.showHiddenCards).Chosen() {
				d.showHiddenCards = !d.showHiddenCards
			}
			if m.Item("显示所有卡片和窗口").Disabled(len(d.options.HiddenCards)+len(d.options.HiddenWindows) == 0).Chosen() {
				d.restoreQuotaLayout()
			}
			if m.Item("恢复供应商顺序").Chosen() {
				d.options.CardOrder = nil
				d.saveLayout()
			}
			m.Separator()
			if m.Item("管理供应商").Chosen() {
				d.visit("03-Providers", "")
			}
			if m.Item("额度设置").Chosen() {
				d.openSettings("用量与通知")
			}
		})
	})
}

func (d *desktop) restoreQuotaLayout() {
	d.options.HiddenCards, d.options.HiddenWindows = nil, nil
	d.showHiddenCards = false
	d.quotaScroll.Y = 0
	d.saveLayout()
}

func (d *desktop) quota(c *ui.Context, width float32) {
	if d.quotaIssue != "" {
		paragraph(c, d.quotaIssue)
	}
	if d.quotaHistory.issue != "" {
		linkRow(c, "重试读取趋势", d.quotaHistory.issue, func() { d.loadQuotaHistory(true) })
	}
	cards := d.visibleCards()
	paid := d.paidProviders()
	d.quotaCheckins(c)
	hasBudgets := d.budgets.data != nil && len(*d.budgets.data) > 0
	switch {
	case len(cards) == 0 && d.quotaLoading:
		empty(c, "正在读取账号额度…")
	case len(cards) == 0 && d.quotaQuery == "" && len(d.quotas) > 0 && len(d.options.HiddenCards) > 0:
		row(c, 80).Gap(18).Children(func() {
			flex(label(c, "所有账号额度均已隐藏", 15, body))
			button(c, "恢复全部额度", false, d.restoreQuotaLayout)
		})
	case len(d.quotas)+len(paid) == 0 && !hasBudgets && d.quotaQuery == "":
		empty(c, "暂无已保存的账号额度")
		row(c, 44).Gap(14).Center().Children(func() {
			button(c, "登录订阅", false, d.chooseLogin)
			button(c, "查询额度", true, func() { d.fetchQuota(true, nil) })
		})
	case len(cards) == 0:
	case d.options.QuotaTable:
		d.quotaTable(c, cards, width)
	default:
		d.quotaCards(c, cards, width)
	}
	nBudgets := d.budgetRows(c)
	if len(cards)+len(paid)+nBudgets == 0 && d.quotaQuery != "" && !d.quotaLoading {
		empty(c, "没有找到匹配的账号或套餐")
	}
	d.spendRows(c, paid)
	if n := len(d.options.HiddenCards) + len(d.options.HiddenWindows); n > 0 {
		name := fmt.Sprintf("显示已隐藏的 %d 项", n)
		if d.showHiddenCards {
			name = "收起已隐藏的项目"
		}
		row(c, 62).Gap(18).Children(func() {
			button(c, name, false, func() { d.showHiddenCards = !d.showHiddenCards; d.quotaScroll.Y = 0 })
			if d.showHiddenCards {
				button(c, "全部取消隐藏", false, d.restoreQuotaLayout)
			}
		})
	}
}

func (d *desktop) cardMenu(q provider.SubscriptionQuota) func(*ui.Menu) {
	return func(m *ui.Menu) {
		if m.Item("刷新此账号").Disabled(d.quotaLoading || d.checking).Chosen() {
			d.fetchQuota(true, &q)
		}
		if m.Item("额度明细与估算").Chosen() {
			d.quotaDetails(q)
		}
		if canReset(q) && m.Item("使用重置卡…").Disabled(d.resetBlocked(q)).Chosen() {
			d.confirmReset(q)
		}
		d.checkinOptions(m, q)
		if m.Item("查看请求").Chosen() {
			d.cardRequests(q)
		}
		if m.Item("管理供应商").Chosen() {
			d.providerMenu = collection{selected: q.Provider}
			d.visit("03-Providers", "")
		}
		m.Separator()
		if m.Item("上移").Chosen() {
			d.moveCard(q, -1)
		}
		if m.Item("下移").Chosen() {
			d.moveCard(q, 1)
		}
		if d.options.Bound[q.Provider] != "" {
			if m.Item("独立显示").Chosen() {
				delete(d.options.Bound, q.Provider)
				d.saveLayout()
			}
		} else if q.From == "" && len(d.quotas) > 1 {
			if m.Item("合并到其他卡片…").Chosen() {
				d.bindCard(q)
			}
		}
		key := cardID(q)
		at := slices.Index(d.options.HiddenCards, key)
		name := "隐藏这张卡片"
		if at >= 0 {
			name = "取消隐藏"
		}
		if m.Item(name).Chosen() {
			d.toggleQuotaVisibility(key)
		}
		if balance, ok := d.quotaDisplay.balance[key]; ok {
			balanceKey := cardID(balance)
			idx := slices.Index(d.options.HiddenCards, balanceKey)
			if m.Item("显示密钥余额").Checked(idx < 0).Chosen() {
				d.setCardHidden(balanceKey, idx < 0)
				d.saveLayout()
			}
		}
		if len(d.options.HiddenCards)+len(d.options.HiddenWindows) > 0 && m.Item("查看已隐藏的项目").Chosen() {
			d.showHiddenCards = true
			d.quotaQuery = ""
			d.selectTab("额度")
		}
		d.cardWindows(m, q)
	}
}

func (d *desktop) cardRequests(q provider.SubscriptionQuota) {
	v := d.quotaPlot(q, time.Now())
	d.requests(d.cardQuery(q, v.span))
}

func (d *desktop) cardQuery(q provider.SubscriptionQuota, span curveRange) stats.Query {
	filter := d.base()
	if !span.from.IsZero() && span.to.After(span.from) {
		filter.Period = usage.All
		filter.Since, filter.Before = span.from.UnixNano(), span.to.UnixNano()
	}
	filter.Provider = q.Provider
	if q.Key != "" {
		filter.UpstreamKey = stats.SessionID("provider", q.Key)
	} else if q.User != "" {
		filter.Account = stats.AccountID(q.Provider, q.User)
	}
	return filter
}

func (d *desktop) toggleCard(key string) {
	if d.options.CardFolds == nil {
		d.options.CardFolds = map[string]bool{}
	}
	if d.options.CardFolds[key] {
		delete(d.options.CardFolds, key)
	} else {
		d.options.CardFolds[key] = true
	}
	d.savePreferences()
}

func (d *desktop) quotaCards(c *ui.Context, cards []provider.SubscriptionQuota, width float32) {
	var singles [][]provider.SubscriptionQuota
	for _, panel := range d.quotaPanels(cards) {
		if len(panel.accounts) == 1 {
			singles = append(singles, panel.cards[0])
			continue
		}
		d.quotaGrid(c, singles, width)
		singles = nil
		if d.quotaPanelHeader(c, panel, width) {
			d.quotaGrid(c, panel.cards, width)
		}
	}
	d.quotaGrid(c, singles, width)
}

func (d *desktop) quotaGrid(c *ui.Context, groups [][]provider.SubscriptionQuota, width float32) {
	columns := 2
	if width >= 1090 {
		columns = 3
	}
	if width < 666 || len(groups) == 1 {
		columns = 1
	}
	for start := 0; start < len(groups); start += columns {
		ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(20).MarginBottom(20).Children(func() {
			for i := start; i < start+columns; i++ {
				if i >= len(groups) {
					flex(ui.Box(c))
					continue
				}
				group := groups[i]
				key := cardID(group[0])
				card := flex(ui.Column(c.Key(key))).Padding(17, 19).Background(soft).Border(1, line).Radius(6)
				if source, ok := ui.DragOver[quotaDrag](card); ok && string(source) != key {
					card.Border(1, ink)
				}
				if source, ok := ui.Drop[quotaDrag](card); ok {
					d.placeCard(string(source), key)
				}
				card.Children(func() {
					for j, q := range group {
						if j > 0 {
							rule(c)
							ui.Box(c).Height(12)
						}
						part := ui.Column(c.Key(cardID(q))).FillWidth().PopoverMenu(d.cardMenu(q))
						d.jumpToCard(part, q)
						part.Children(func() { d.quotaCard(c, q, false) })
					}
				})
			}
		})
	}
}

func (d *desktop) quotaRefreshButton(c *ui.Context, q provider.SubscriptionQuota) {
	key := cardID(q)
	tip := "刷新此账号"
	if d.quotaRequest == key || d.quotaRequest == "all" {
		tip = "正在刷新…"
	}
	action(c, "刷新额度 "+key, func() { d.fetchQuota(true, &q) }).Disabled(d.quotaLoading || d.checking).Size(32, 32).Tooltip(tip).Children(func() { icon(c, "refresh", 16, body) })
}

func (d *desktop) quotaCard(c *ui.Context, q provider.SubscriptionQuota, expandedRow bool) {
	key := cardID(q)
	if !expandedRow {
		closed := d.options.FoldCards != d.options.CardFolds[key]
		row(c, 33).Gap(3).Children(func() {
			header := flex(action(c, "展开额度 "+key, func() { d.toggleCard(key) })).Height(33).Gap(7).Drag(quotaDrag(key))
			header.Children(func() {
				if closed {
					icon(c, "next", 14, body)
				} else {
					ui.Icon(c, downIcon).Size(14, 14).TextColor(body)
				}
				flex(label(c, d.cardName(q), 16, ink)).FontWeight(700).Tooltip(d.cardName(q))
			})
			d.quotaRefreshButton(c, q)
			moreMenu(c, "此账号的操作 "+key, d.cardMenu(q))
		})
		if closed {
			return
		}
	}
	v := d.quotaPlot(q, time.Now())
	if v.historical() {
		d.pastCard(c, q, v)
		return
	}
	plan := quotaStatus(q, time.Now())
	if !expandedRow && (plan != "" || q.Balance != "") {
		row(c, 30).Gap(8).Children(func() {
			flex(label(c, plan, 13, body)).Tooltip(plan)
			if q.Balance != "" {
				label(c, q.Balance, 15, ink).FontWeight(600).Tooltip("可用余额")
			}
		})
	}
	if msg := fallback(q.Error, q.ReadError); msg != "" {
		if !d.options.RevealAccounts {
			msg = "上次读取失败，请检查账号或重新查询"
		}
		label(c, msg, 13, body).Tooltip(msg).MarginY(5)
	}
	d.quotaCheckin(c, q)
	d.resetAction(c, q)
	d.pluginActions(c, q)
	if len(q.Windows) == 0 && q.Balance == "" && q.Error == "" {
		label(c, "暂无可用读数", 14, body).MarginY(13)
	}
	if !expandedRow {
		for _, w := range q.Windows {
			if w.ModelsOff {
				continue
			}
			name := w.LineName()
			canPick := v.history != nil && v.history.lines[name] != nil || d.options.QuotaRange == "off" && !w.Unlimited && !w.Text && w.Balance == nil
			b := ui.Column(c.Key(key + name)).FillWidth().Gap(7).PaddingY(10)
			if canPick {
				b.Cursor(ui.CursorPointer).OnClick(func() {
					d.selectQuotaWindow(key, name, d.options.QuotaRange != "off")
				}).Tooltip("查看 " + name + " 的历史趋势")
			}
			b.Children(func() { d.windowMeter(c, key, w) })
		}
	}
	if d.options.QuotaRange != "off" {
		if len(v.lines) > 0 {
			d.cardCurve(c, q, v)
		} else if q.BalanceTrend != nil {
			d.balanceCurve(c, key, q.BalanceTrend)
		} else if expandedRow && q.Error == "" && len(q.Windows) > 0 {
			note := "暂无历史读数"
			if d.quotaHistory.busy {
				note = "正在读取额度历史…"
			}
			label(c, note, 13, body).MarginY(9)
		}
	}
	at := q.ReadAt
	if q.AsOf != nil {
		at = q.AsOf
	}
	last := "本机读数"
	if at != nil {
		last = at.Local().Format("01/02 15:04") + " 更新"
		if q.AsOf != nil || q.ReadError != "" {
			last = "截至 " + at.Local().Format("01/02 15:04")
		}
	}
	if d.quotaRequest == key || d.quotaRequest == "all" {
		last = "正在刷新…"
	}
	row(c, 34).PaddingTop(4).Children(func() {
		flex(label(c, last, 13, body))
		action(c, "额度明细 "+key, func() { d.quotaDetails(q) }).Height(32).MarginRight(15).Children(func() { label(c, "明细", 13, ink) })
		action(c, "查看账号请求 "+key, func() { d.requests(d.cardQuery(q, v.span)) }).Height(32).Gap(7).Tooltip(v.requestTip()).Children(func() {
			label(c, "查看请求", 13, ink)
			icon(c, "next", 14, body)
		})
	})
}

func (v quotaPlot) requestTip() string {
	if v.span.from.IsZero() {
		return "查看此账号的请求"
	}
	return v.span.from.Local().Format("01/02 15:04") + " – " + v.span.to.Local().Format("01/02 15:04") + " 的账号请求"
}

func (d *desktop) pastCard(c *ui.Context, q provider.SubscriptionQuota, v quotaPlot) {
	key := cardID(q)
	row(c, 37).Gap(5).Children(func() {
		flex(label(c, "历史周期 · 期末读数", 14, ink)).FontWeight(600)
		action(c, "回到本期 "+key, func() { delete(d.cardCycle, key) }).Height(30).PaddingX(6).Children(func() { label(c, "回到本期", 13, ink) })
	})
	for _, l := range v.lines {
		ui.Column(c).FillWidth().Gap(7).PaddingY(9).Children(func() {
			if len(l.Points) == 0 {
				keyValue(c, l.Name, "这期暂无读数")
				return
			}
			last := l.Points[len(l.Points)-1]
			d.windowMeter(c, key, provider.QuotaWindow{Name: l.Name, Used: 100 - last.Left})
			label(c, "读于 "+last.At.Local().Format("01/02 15:04"), 13, body)
		})
	}
	d.cardCurve(c, q, v)
	row(c, 38).Gap(13).Children(func() {
		if q.User != "" && q.From == "" {
			action(c, "历史估算 "+key, func() { d.quotaEstimate(q, &v.history.QuotaHistory, v.span) }).Height(32).Children(func() { label(c, "整期估算", 13, ink) })
		}
		ui.Spacer(c)
		action(c, "查看账号请求 "+key, func() { d.requests(d.cardQuery(q, v.span)) }).Tooltip(v.requestTip()).Height(32).Gap(6).Children(func() {
			label(c, "本期请求", 13, ink)
			icon(c, "next", 14, body)
		})
	})
}

func windowReading(w provider.QuotaWindow, used bool, now time.Time) (string, float64) {
	switch {
	case w.Unlimited:
		return "不限量", -1
	case w.NotReadSince != nil || w.ResetsAt != nil && !w.ResetsAt.After(now):
		return "重置后待读取", -1
	case w.Text:
		return w.Display, -1
	case w.Balance != nil:
		return fallback(w.BalanceText, fmt.Sprintf("%g %s", *w.Balance, w.Unit)), -1
	}
	value := w.Used
	if !used {
		value = 100 - value
	}
	value = max(0, min(100, value))
	return fmt.Sprintf("%.1f%%", value), value
}

func resetText(w provider.QuotaWindow, now time.Time) string {
	if w.ResetsAt == nil || !w.ResetsAt.After(now) {
		return ""
	}
	remaining := w.ResetsAt.Sub(now)
	eta := fmt.Sprintf("%d 分钟", max(1, int(remaining.Minutes())))
	if remaining >= time.Hour {
		eta = fmt.Sprintf("%d 小时 %d 分", int(remaining.Hours()), int(remaining.Minutes())%60)
	}
	if remaining > 48*time.Hour {
		eta = fmt.Sprintf("%d 天 %d 小时", int(remaining.Hours())/24, int(remaining.Hours())%24)
	}
	return eta + "后重置 · " + w.ResetsAt.Local().Format("01/02 15:04")
}

// A window's elapsed time is independent of the provider's own marker.
func windowElapsed(w provider.QuotaWindow, now time.Time) float64 {
	if w.StartsAt == nil || w.ResetsAt == nil || now.Before(*w.StartsAt) || !now.Before(*w.ResetsAt) {
		return -1
	}
	return 100 * float64(now.Sub(*w.StartsAt)) / float64(w.ResetsAt.Sub(*w.StartsAt))
}

func (d *desktop) quotaPercentage(c *ui.Context, key string, w provider.QuotaWindow, value string, elapsed float64) {
	tip := "点击切换为已用额度"
	if d.options.QuotaUsed {
		tip = "点击切换为剩余额度"
	}
	if elapsed >= 0 {
		tip += fmt.Sprintf("\n周期已过 %.0f%%，已用 %.1f%%", elapsed, w.Used)
	}
	action(c, "切换额度口径 "+key+" "+w.LineName(), func() {
		d.setQuotaUsed(!d.options.QuotaUsed)
	}).Height(24).Tooltip(tip).Children(func() {
		label(c, value, 16, ink).FontWeight(650)
	})
}

func (d *desktop) windowMeter(c *ui.Context, key string, w provider.QuotaWindow) {
	now := time.Now()
	value, share := windowReading(w, d.options.QuotaUsed, now)
	name := w.LineName()
	elapsed := windowElapsed(w, now)
	row(c, 24).Gap(8).Children(func() {
		flex(label(c, name, 14, body)).Tooltip(name)
		if share < 0 {
			label(c, value, 16, ink).MaxWidthPercent(74).FontWeight(650).Tooltip(value)
			return
		}
		d.quotaPercentage(c, key, w, value, elapsed)
	})
	if share >= 0 || w.Marker != nil {
		d.quotaTicks(c, share, w.Marker, elapsed, 20)
	}
	if w.Limit > 0 && share >= 0 {
		count := w.Count(!d.options.QuotaUsed)
		label(c, count, 13, body).Tooltip(count)
	}
	if reset := resetText(w, now); reset != "" {
		relative, _, _ := strings.Cut(reset, " · ")
		label(c, relative, 13, body).Tooltip(reset)
	}
	if w.HeldBy != "" {
		label(c, "受限于 "+w.HeldBy, 13, body)
	}
	if w.CanPace && elapsed >= 0 && share >= 0 {
		label(c, fmt.Sprintf("周期已过 %.0f%%  ·  已用 %.1f%%", elapsed, w.Used), 13, body)
	}
}

func (d *desktop) quotaTicks(c *ui.Context, share float64, marker *float64, elapsed float64, height float32) {
	ui.Box(c).FillWidth().Height(height).Draw(func(p *ui.Painter, r ui.Rect) {
		step := r.W / 50
		for i := 0; i < 50; i++ {
			color := line
			if float64(i*2+1) <= share {
				color = ink
			}
			h := r.H * .8
			if i%5 == 0 {
				h = r.H
			}
			p.Fill(ui.Rect{X: r.X + float32(i)*step, Y: r.Y, W: step * .61, H: h}, color, 0)
		}
		mark := func(pos float64, color ui.Color) {
			pos = max(0, min(100, pos))
			if !d.options.QuotaUsed {
				pos = 100 - pos
			}
			x := r.X + r.W*float32(pos/100)
			p.Line(x, r.Y-2, x, r.Y+r.H+2, 4, soft)
			p.Line(x, r.Y-2, x, r.Y+r.H+2, 2, color)
		}
		if elapsed >= 0 && share >= 0 {
			mark(elapsed, dim)
		}
		if marker != nil {
			mark(*marker, ink)
		}
	})
}
