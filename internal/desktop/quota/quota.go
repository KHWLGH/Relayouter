package quota

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func (d *Dashboard) accountParts(q provider.SubscriptionQuota) (name, shared string) {
	name = widgets.Fallback(q.Alias, widgets.Fallback(q.User, q.Seat))
	if !d.Options.RevealAccounts && name != "" && (!q.Named || q.Alias == "") {
		name = widgets.OpaqueName(allowance.CardID(q))
	}
	if n := d.QuotaDisplay.Shared[allowance.CardID(q)]; n > 1 && q.Balance != "" {
		shared = fmt.Sprintf("%d 个密钥共享", n)
	}
	return name, shared
}

func (d *Dashboard) cardAccount(q provider.SubscriptionQuota) string {
	name, shared := d.accountParts(q)
	if name == "" {
		return shared
	}
	if shared != "" {
		return name + "  " + shared
	}
	return name
}

func (d *Dashboard) AccountName(id string) string {
	if card := d.QuotaDisplay.Accounts[id]; card != nil {
		return d.CardName(*card)
	}
	return ""
}

func (d *Dashboard) CardName(q provider.SubscriptionQuota) string {
	return accountTitle(widgets.Fallback(q.Name, q.Provider), d.cardAccount(q))
}

func accountTitle(title, name string) string {
	if name != "" && name != title {
		title += " / " + name
	}
	return title
}

func (d *Dashboard) QuotaActions(c *ui.Context) {
	for i, title := range []string{"卡片", "表格"} {
		widgets.Segment(c, title, title, d.Options.QuotaTable == (i == 1), func() {
			d.Options.QuotaTable = i == 1
			d.Options.QuotaModeChosen = true
			d.QuotaScroll.Y = 0
			d.Host.SavePreferences()
		})
	}
	widgets.Button(c, d.quotaFoldLabel(), false, d.FoldAllQuotas).MarginLeft(14)
}

func (d *Dashboard) quotaFoldLabel() string {
	if d.AnyQuotaOpen() {
		return "全部折叠"
	}
	return "全部展开"
}

func (d *Dashboard) setQuotaUsed(used bool) {
	d.Options.QuotaUsed = used
	d.Options.QuotaBasisChosen = true
	d.Host.SavePreferences()
	d.Host.QuotaChanged()
}

func (d *Dashboard) AnyQuotaOpen() bool {
	if d.Options.QuotaTable {
		if len(d.TableExpanded) == 0 {
			return d.TableAll
		}
		for _, q := range d.VisibleCards() {
			if d.TableExpanded[allowance.CardID(q)] != d.TableAll {
				return true
			}
		}
		return false
	}
	if len(d.Options.CardFolds) == 0 && len(d.Options.FoldProviders) == 0 {
		return !d.Options.FoldCards
	}
	for _, panel := range d.QuotaPanels(d.VisibleCards()) {
		if len(panel.Accounts) > 1 {
			if !d.Options.FoldProviders[allowance.QuotaGroupID(panel.Accounts[0].Quota)] {
				return true
			}
			continue
		}
		for _, q := range panel.cards[0] {
			if !d.cardFolded(allowance.CardID(q)) {
				return true
			}
		}
	}
	return false
}

func (d *Dashboard) FoldAllQuotas() {
	closeAll := d.AnyQuotaOpen()
	cards := d.VisibleCards()
	if d.Options.QuotaTable {
		if d.Tab != "额度" || d.QuotaQuery == "" {
			d.TableAll = !closeAll
			d.TableExpanded = nil
		}
		if d.Options.TableOpen == nil {
			d.Options.TableOpen = map[string]bool{}
		}
		for _, q := range cards {
			d.Options.TableOpen[allowance.QuotaGroupID(q)] = !closeAll
			if (d.TableExpanded[allowance.CardID(q)] != d.TableAll) == closeAll {
				d.ToggleTableCard(allowance.CardID(q))
			}
		}
	} else {
		if d.Tab != "额度" || d.QuotaQuery == "" {
			d.Options.FoldCards = closeAll
			d.Options.CardFolds = nil
			d.Options.FoldProviders = nil
		}
		if d.Options.CardFolds == nil {
			d.Options.CardFolds = map[string]bool{}
		}
		if d.Options.FoldProviders == nil {
			d.Options.FoldProviders = map[string]bool{}
		}
		for _, panel := range d.QuotaPanels(cards) {
			grouped := len(panel.Accounts) > 1
			if grouped {
				d.Options.FoldProviders[allowance.QuotaGroupID(panel.Accounts[0].Quota)] = closeAll
			}
			for _, card := range panel.cards {
				for _, q := range card {
					key := allowance.CardID(q)
					if (closeAll && !grouped) != d.Options.FoldCards {
						d.Options.CardFolds[key] = true
					} else {
						delete(d.Options.CardFolds, key)
					}
				}
			}
		}
	}
	d.Host.SavePreferences()
}

func (d *Dashboard) OverviewQuota(c *ui.Context, width float32) {
	cards := d.VisibleCards()
	paid := d.paidProviders()
	hasBudget := d.Budgets.Data != nil && len(*d.Budgets.Data) > 0
	if len(cards) == 0 && len(paid) == 0 && !hasBudget {
		return
	}
	expanded := d.Options.ExpandQuota
	shown := cards[:min(4, len(cards))]
	twoRows := expanded && width < 680
	header := widgets.Row(c, widgets.OverviewQuotaHeader).Gap(14)
	// A user may expand cached accounts before the ledger inserts its chart.
	ready := d.Page != nil && d.Page.Query == d.Query
	if d.focusOverviewQuota || d.quotaAwaitingLedger && ready {
		header.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
		d.focusOverviewQuota = false
		d.quotaAwaitingLedger = !ready
	}
	header.Children(func() {
		widgets.TextAction(c, "概览账号额度", func() {
			d.Options.ExpandQuota = !expanded
			d.focusOverviewQuota = !expanded
			d.quotaAwaitingLedger = false
			d.loadQuotaHistory(false)
			d.readBudgets(false)
			d.Host.SavePreferences()
		}).Height(34).Gap(8).Children(func() {
			title := "账号额度"
			if len(cards) == 0 {
				title = "预算与费用"
			}
			widgets.Heading(c, title)
			arrow := widgets.DownIcon
			if expanded {
				arrow = widgets.UpIcon
			}
			ui.Icon(c, arrow).Size(16, 16).TextColor(widgets.Body)
		})
		ui.Spacer(c)
		switch {
		case expanded && len(cards) > 0:
			if !twoRows {
				d.quotaRangeMenu(c)
				d.AccountVisibility(c)
				d.quotaBasis(c)
			}
			ui.Row(c).AlignItems(ui.Center).Children(func() { d.QuotaActions(c) })
		case !expanded && len(cards) == 0:
			note := "按量计费"
			if hasBudget {
				cap := (*d.Budgets.Data)[0]
				amount, _ := cap.amount()
				note = widgets.Fallback(cap.Name, cap.Provider) + "  " + amount
			}
			widgets.Label(c, note, 14, widgets.Body).MinWidth(0)
		case slices.ContainsFunc(shown, func(q provider.SubscriptionQuota) bool { return len(q.Windows) > 0 }):
			scope, next := "剩余", "已用"
			if d.Options.QuotaUsed {
				scope, next = next, scope
			}
			widgets.Tip(c, widgets.TextAction(c, "概览额度口径", func() { d.setQuotaUsed(!d.Options.QuotaUsed) }).Height(34).Gap(5), "点击切换为"+next+"额度").Children(func() {
				widgets.Label(c, scope, 13, widgets.Body)
				widgets.Icon(c, "请求路由", 14, widgets.Body)
			})
		}
		widgets.TextAction(c, "全部额度", d.OpenAllQuotas).Height(34).Gap(6).Shrink(0).Children(func() {
			widgets.Label(c, "全部额度", 13, widgets.Body)
			if len(cards) > len(shown) {
				widgets.Label(c, widgets.Number(len(cards)), 13, widgets.Body)
			}
			widgets.Icon(c, "next", 16, widgets.Body)
		})
	})
	if !expanded {
		if len(shown) > 0 {
			d.overviewAccounts(c, shown, width)
		}
		return
	}
	if twoRows && len(cards) > 0 {
		widgets.Row(c, 47).Gap(14).PaddingBottom(13).Children(func() {
			d.quotaBasis(c)
			ui.Spacer(c)
			d.quotaRangeMenu(c)
			d.AccountVisibility(c)
		})
	}
	d.quotaCheckins(c)
	if d.Options.QuotaTable && len(cards) > 0 {
		d.quotaTable(c, cards, width)
	} else {
		d.quotaCards(c, cards, width)
	}
	d.budgetRows(c)
	d.spendRows(c, paid)
}

func balanceLabel(raw string) string {
	return strings.ReplaceAll(raw, " · ", "，")
}

// Translate plain duration labels only. The original line is also a pool
// and history key, and custom model names can contain numbers.
func windowCaption(line string) string {
	at := strings.LastIndex(line, " · ")
	if at < 0 {
		at = 0
	} else {
		at += len(" · ")
	}
	n, unit, ok := strings.Cut(line[at:], " ")
	if ok && n != "" && strings.Trim(n, "0123456789") == "" {
		switch strings.ToLower(unit) {
		case "hour", "hours":
			line = line[:at] + n + " 小时"
		case "day", "days":
			line = line[:at] + n + " 天"
		}
	}
	return widgets.MagpieCaption(line)
}

func (d *Dashboard) QuotaReading(q provider.SubscriptionQuota) (string, float64, string) {
	now := time.Now()
	value, share := widgets.Display(balanceLabel(q.Balance)), -1.
	tip := d.CardName(q)
	scope := "剩余"
	if d.Options.QuotaUsed {
		scope = "已用"
	}
	first := true
	switch {
	case q.Off:
		value = "已暂停"
	case q.Error != "":
		value = "读取失败"
	default:
		for _, w := range q.Windows {
			if w.ModelsOff {
				continue
			}
			text, portion := allowance.WindowReading(w, d.Options.QuotaUsed, now)
			if first {
				value, share, first = text, portion, false
			}
			tip += "\n" + windowCaption(w.LineName()) + "   "
			if portion >= 0 {
				tip += scope + " "
			}
			tip += text
			if reset := resetText(w, now); reset != "" {
				tip += "\n" + reset
			}
		}
	}
	if first {
		tip += "\n" + value
	}
	return value, share, tip
}

func (d *Dashboard) overviewAccounts(c *ui.Context, shown []provider.SubscriptionQuota, width float32) {
	gap := widgets.OverviewGap(width)
	cell := (width+gap)/float32(len(shown)) - gap
	counts := make(map[string]int)
	for _, q := range shown {
		counts[q.Provider]++
	}
	widgets.Row(c, widgets.OverviewQuotaRow).Gap(gap).MarginBottom(widgets.OverviewQuotaGap).Children(func() {
		for _, q := range shown {
			name := widgets.Fallback(q.Name, q.Provider)
			if counts[q.Provider] > 1 {
				name = widgets.Fallback(d.cardAccount(q), name)
			}
			d.quotaPreview(c, q, name, cell)
		}
	})
}

func (d *Dashboard) quotaPreview(c *ui.Context, q provider.SubscriptionQuota, name string, width float32) {
	value, share, tip := d.QuotaReading(q)
	period := ""
	now := time.Now().In(widgets.DisplayZone())
	if share >= 0 && width >= 180 {
		for _, w := range q.Windows {
			if w.ModelsOff {
				continue
			}
			period = windowCaption(w.LineName())
			if w.ResetsAt != nil && w.ResetsAt.After(now) {
				full := period + "  " + quotaResetClock(*w.ResetsAt, now)
				size, _ := c.MeasureText(0, ui.Span{Text: full, Font: c.Theme().Font, Size: 12})
				if size+2 <= (width-16)*.55 {
					period = full
				}
			}
			break
		}
	}
	b := widgets.Flex(widgets.TextAction(c, "额度 "+allowance.CardID(q), func() { d.OpenCard(q) })).FillHeight().PopoverMenu(d.cardMenu(q))
	nameSize, gap := float32(14), float32(6)
	if width < 140 {
		nameSize, gap = 13, 4
	}
	widgets.CardTip(c, b, tip).Children(func() {
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			widgets.Row(c, 20).Gap(gap).Children(func() {
				d.QuotaBrand(c, q, 16)
				widgets.Flex(widgets.Label(c, name, nameSize, widgets.Ink)).TruncateMiddle()
				if period != "" {
					widgets.Label(c, period, 12, widgets.Body).MaxWidthPercent(55)
				}
			})
			widgets.Row(c, 20).Gap(10).Children(func() {
				if share >= 0 {
					widgets.Flex(ui.Column(c)).Children(func() { widgets.Meter(c, share/100, 5) })
				}
				widgets.Label(c, value, 14, widgets.Ink).MinWidth(0)
			})
		})
	})
}

func (d *Dashboard) QuotaBrand(c *ui.Context, q provider.SubscriptionQuota, size float32) {
	icon := q.Icon
	if q.From == "" {
		icon = widgets.Fallback(d.ProviderIcons[q.Provider], icon)
	}
	widgets.Brand(c, q.Provider, icon, size)
}

func (d *Dashboard) quotaBasis(c *ui.Context) {
	ui.Row(c).Gap(2).Children(func() {
		for i, title := range []string{"剩余", "已用"} {
			widgets.Segment(c, title, title, d.Options.QuotaUsed == (i == 1), func() { d.setQuotaUsed(i == 1) })
		}
	})
}

func (d *Dashboard) SetAccountVisibility(reveal bool) {
	if d.Options.RevealAccounts == reveal {
		return
	}
	d.Options.RevealAccounts = reveal
	d.Host.SavePreferences()
	d.Host.QuotaChanged()
}

func (d *Dashboard) AccountVisibility(c *ui.Context) {
	mask, glyph := "显示账号", "reveal"
	if d.Options.RevealAccounts {
		mask, glyph = "隐藏账号", "mask"
	}
	widgets.Tip(c, widgets.Action(c, mask, func() {
		d.SetAccountVisibility(!d.Options.RevealAccounts)
	}).Size(32, 34), mask).Children(func() { widgets.Icon(c, glyph, 18, widgets.Body) })
}

func (d *Dashboard) QuotaToolbar(c *ui.Context) {
	widgets.Rule(c)
	widgets.Row(c, 52).Gap(8).Children(func() {
		search := widgets.Tip(c, widgets.Flex(widgets.SearchField(c, "搜索额度", &d.QuotaQuery, "搜索供应商、账号或套餐")).Label(i18n.T("搜索额度")), "搜索额度   Ctrl + F")
		search.OnChange(func() { d.QuotaScroll.Y = 0 })
		if d.FocusQuotaSearch {
			search.Focus()
			d.FocusQuotaSearch = false
		}
		if d.QuotaQuery != "" {
			widgets.Tip(c, widgets.Action(c, "清除额度搜索", func() {
				d.QuotaQuery = ""
				d.QuotaScroll.Y = 0
				d.FocusQuotaSearch = true
			}).Size(25, 34), "清除搜索   Esc").Children(func() { ui.Icon(c, widgets.CloseIcon).Size(15, 15).TextColor(widgets.Body) })
		}
		d.quotaBasis(c)
		d.quotaRangeMenu(c)
		d.AccountVisibility(c)
		widgets.MoreMenu(c, "额度选项", func(m *ui.Menu) {
			if m.Item(i18n.T("临时显示已隐藏的项目")).Checked(d.ShowHiddenCards).Chosen() {
				d.toggleHiddenQuotas()
			}
			if m.Item(i18n.T("全部取消隐藏")).Disabled(len(d.Options.HiddenCards)+len(d.Options.HiddenWindows) == 0).Chosen() {
				d.RestoreQuotaLayout()
			}
			if m.Item(i18n.T("恢复供应商顺序")).Chosen() {
				d.Options.CardOrder = nil
				d.SaveLayout()
			}
			m.Separator()
			if m.Item(i18n.T("管理供应商")).Chosen() {
				d.Host.Visit("03-Providers", "")
			}
			if m.Item(i18n.T("额度设置")).Chosen() {
				d.Host.OpenSettings("用量与通知")
			}
			if m.Item(i18n.T("托盘设置")).Chosen() {
				d.Host.OpenSettings("托盘")
			}
		})
	})
}

func (d *Dashboard) toggleHiddenQuotas() {
	d.ShowHiddenCards = !d.ShowHiddenCards
	d.QuotaJump = ""
	d.QuotaScroll.Y = 0
}

func (d *Dashboard) RestoreQuotaLayout() {
	d.Options.HiddenCards, d.Options.HiddenWindows = nil, nil
	d.ShowHiddenCards = false
	d.QuotaJump = ""
	d.QuotaScroll.Y = 0
	d.SaveLayout()
}

func (d *Dashboard) Quota(c *ui.Context, width float32) {
	if d.timedOut && !d.QuotaLoading {
		title := "重试全部额度"
		message := "查询超时，已保留最近一次读数"
		if d.retry != nil {
			title = "重试此账号"
			message = d.CardName(*d.retry) + "  " + message
		}
		widgets.LinkRow(c, title, message, func() { d.FetchQuota(true, d.retry) })
	}
	if d.QuotaHistory.Issue != "" {
		widgets.LinkRow(c, "重试读取趋势", d.QuotaHistory.Issue, func() { d.loadQuotaHistory(true) })
	}
	cards := d.VisibleCards()
	paid := d.paidProviders()
	d.quotaCheckins(c)
	hasBudgets := d.Budgets.Data != nil && len(*d.Budgets.Data) > 0
	switch {
	case len(cards) == 0 && d.QuotaLoading:
		widgets.Empty(c, "正在读取账号额度…")
	case len(cards) == 0 && d.QuotaQuery == "" && len(d.Quotas) > 0 && len(d.Options.HiddenCards) > 0:
		widgets.Row(c, 58).Children(func() {
			widgets.Label(c, "所有账号额度均已隐藏", 15, widgets.Body)
			ui.Spacer(c)
			widgets.Button(c, "临时显示已隐藏的项目", false, d.toggleHiddenQuotas)
		})
	case len(d.Quotas)+len(paid) == 0 && !hasBudgets && d.QuotaQuery == "":
		widgets.Empty(c, "暂无已保存的账号额度")
		widgets.Row(c, 44).Gap(14).Center().Children(func() {
			widgets.Button(c, "登录订阅", false, d.Host.ChooseLogin)
			widgets.Button(c, "查询额度", true, func() { d.FetchQuota(true, nil) })
		})
	case len(cards) == 0:
	case d.Options.QuotaTable:
		d.quotaTable(c, cards, width)
	default:
		d.quotaCards(c, cards, width)
	}
	nBudgets := d.budgetRows(c)
	if len(cards)+len(paid)+nBudgets == 0 && d.QuotaQuery != "" && !d.QuotaLoading {
		widgets.Empty(c, "没有找到匹配的账号或套餐")
	}
	d.spendRows(c, paid)
	if n := len(d.Options.HiddenCards) + len(d.Options.HiddenWindows); n > 0 && (len(cards) > 0 || d.QuotaQuery != "" || d.ShowHiddenCards) {
		name := fmt.Sprintf("显示已隐藏的 %d 项", n)
		if d.ShowHiddenCards {
			name = "收起已隐藏的项目"
		}
		widgets.Row(c, 62).Gap(18).Children(func() {
			widgets.Tip(c, widgets.Button(c, name, false, d.toggleHiddenQuotas), "仅切换本次显示，保留已保存的隐藏设置")
			if d.ShowHiddenCards {
				widgets.Button(c, "全部取消隐藏", false, d.RestoreQuotaLayout)
			}
		})
	}
}

func (d *Dashboard) cardMenu(q provider.SubscriptionQuota) func(*ui.Menu) {
	return func(m *ui.Menu) {
		if m.Item(i18n.T("刷新此账号")).Disabled(d.RefreshStatus(&q) != "").Chosen() {
			d.FetchQuota(true, &q)
		}
		if m.Item(i18n.T("额度明细与估算")).Chosen() {
			d.quotaDetails(q)
		}
		target, canCap := d.capTargets[allowance.CardID(q)]
		if canCap && m.Item(i18n.T(capTitle+"…")).Disabled(d.Saving).Chosen() {
			d.openCaps(q, target)
		}
		if d.canWarm(q, time.Now()) && m.Item(i18n.T("立即预热此账号…")).Disabled(d.QuotaLoading || d.checking || d.Saving).Chosen() {
			d.warmAccount(q)
		}
		if d.canScheduleWarm(q) && m.Item(i18n.T("账号预热时间…")).Disabled(d.QuotaLoading || d.checking || d.Saving).Chosen() {
			d.editSchedule(q, true)
		}
		if q.From == "" && !slices.Contains(d.TrayPrefs.Hidden, q.Provider) {
			if m.Item(i18n.T("固定到托盘")).Checked(d.pinIndex(q) >= 0).Disabled(d.Saving).Chosen() {
				d.togglePin(q)
			}
		}
		if canReset(q) && m.Item(i18n.T("使用重置卡…")).Disabled(d.resetBlocked(q)).Chosen() {
			d.ConfirmReset(q)
		}
		if canSetAutoReset(q, target) && m.Item(i18n.T(automaticResetTitle+"…")).Disabled(d.Saving).Chosen() {
			d.autoResetOptions(q, target)
		}
		d.checkinOptions(m, q)
		if m.Item(i18n.T("查看请求")).Chosen() {
			d.cardRequests(q)
		}
		if m.Item(i18n.T("管理供应商")).Chosen() {
			d.Host.OpenProvider(q.Provider)
		}
		m.Separator()
		if m.Item(i18n.T("上移")).Chosen() {
			d.MoveCard(q, -1)
		}
		if m.Item(i18n.T("下移")).Chosen() {
			d.MoveCard(q, 1)
		}
		if d.Options.Bound[q.Provider] != "" {
			if m.Item(i18n.T("独立显示")).Chosen() {
				delete(d.Options.Bound, q.Provider)
				d.SaveLayout()
			}
		} else if q.From == "" && len(d.Quotas) > 1 {
			if m.Item(i18n.T("合并到其他卡片…")).Chosen() {
				d.bindCard(q)
			}
		}
		key := allowance.CardID(q)
		at := slices.Index(d.Options.HiddenCards, key)
		name := "隐藏这张卡片"
		if at >= 0 {
			name = "取消隐藏"
		}
		if m.Item(i18n.T(name)).Chosen() {
			d.ToggleQuotaVisibility(key)
		}
		if balance, ok := d.QuotaDisplay.Balance[key]; ok {
			balanceKey := allowance.CardID(balance)
			idx := slices.Index(d.Options.HiddenCards, balanceKey)
			if m.Item(i18n.T("显示密钥余额")).Checked(idx < 0).Chosen() {
				d.SetCardHidden(balanceKey, idx < 0)
				d.SaveLayout()
			}
		}
		if len(d.Options.HiddenCards)+len(d.Options.HiddenWindows) > 0 && m.Item(i18n.T("查看已隐藏的项目")).Chosen() {
			d.ShowHiddenCards = true
			d.OpenProviderQuota("")
		}
		d.cardWindows(m, q)
	}
}

func (d *Dashboard) cardRequests(q provider.SubscriptionQuota) {
	v := d.QuotaPlot(q, time.Now())
	d.Host.Requests(d.cardQuery(q, v.Span))
}

func (d *Dashboard) cardQuery(q provider.SubscriptionQuota, span curveRange) stats.Query {
	filter := d.Base()
	if !span.From.IsZero() && span.To.After(span.From) {
		filter.Period = usage.All
		filter.Since, filter.Before = span.From.UnixNano(), span.To.UnixNano()
	}
	filter.Provider = q.Provider
	if q.Key != "" {
		filter.UpstreamKey = stats.SessionID("provider", q.Key)
	} else if q.User != "" {
		filter.Account = stats.AccountID(q.Provider, q.User)
	}
	return filter
}

func (d *Dashboard) cardFolded(key string) bool {
	return d.Options.FoldCards != d.Options.CardFolds[key]
}

func (d *Dashboard) ToggleCard(key string) {
	if d.Options.CardFolds == nil {
		d.Options.CardFolds = map[string]bool{}
	}
	if d.Options.CardFolds[key] {
		delete(d.Options.CardFolds, key)
	} else {
		d.Options.CardFolds[key] = true
	}
	d.Host.SavePreferences()
}

func (d *Dashboard) quotaCards(c *ui.Context, cards []provider.SubscriptionQuota, width float32) {
	var singles [][]provider.SubscriptionQuota
	for _, panel := range d.QuotaPanels(cards) {
		if len(panel.Accounts) == 1 {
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

type cardLayout struct {
	errorRow bool
	heights  []float32
}

const (
	cardStatusHeight = 30
	cardErrorHeight  = 29
	cardHeaderHeight = 33
	cardFooterHeight = 34
	cardGap          = 12
	cardPaddingY     = 12
	meterHeight      = 78
	meterNoteHeight  = 19
	meterGap         = 4
)

func (layout *cardLayout) meter(column ui.Element, index int) ui.Element {
	height := float32(meterHeight)
	if layout != nil && index < len(layout.heights) {
		height = layout.heights[index]
	}
	return column.FillWidth().Gap(meterGap).PaddingY(7).MinHeight(height)
}

func cardFooter(c *ui.Context) ui.Element {
	return widgets.Row(c, cardFooterHeight).PaddingTop(4)
}

// Optional notes belong to their meter. Reserve the same space at that
// position on adjacent cards so each following reading starts in line.
func (d *Dashboard) measureCards(groups [][]provider.SubscriptionQuota) cardLayout {
	var layout cardLayout
	now := time.Now()
	for _, group := range groups {
		q := group[0]
		if d.cardFolded(allowance.CardID(q)) {
			continue
		}
		if (q.Error != "" || q.ReadError != "") && len(q.Windows) > 0 {
			layout.errorRow = true
		}
		index := 0
		for _, w := range q.Windows {
			if w.ModelsOff {
				continue
			}
			if index == len(layout.heights) {
				layout.heights = append(layout.heights, 0)
			}
			h := float32(meterHeight)
			if w.HeldBy != "" {
				h += meterNoteHeight + meterGap
			}
			if w.CanPace && WindowElapsed(w, now) >= 0 {
				h += meterNoteHeight + meterGap
			}
			layout.heights[index] = max(layout.heights[index], h)
			index++
		}
	}
	return layout
}

// These estimates only choose a column. Each stack lays out its actual
// contents, including provider actions and any attached accounts.
func (d *Dashboard) groupHeight(group []provider.SubscriptionQuota, plotHeight float32) float32 {
	height := float32(2*cardPaddingY + 2 + cardGap)
	for _, q := range group {
		height += cardHeaderHeight
		if d.cardFolded(allowance.CardID(q)) {
			continue
		}
		height += cardStatusHeight + cardFooterHeight
		if q.Error != "" || q.ReadError != "" {
			height += cardErrorHeight
		}
		for _, w := range q.Windows {
			if !w.ModelsOff {
				height += meterHeight
			}
		}
		if d.cardHistory(q) != nil {
			height += plotHeight + curveLegendHeight
		} else if d.Options.QuotaRange != "off" && q.BalanceTrend != nil && len(q.BalanceTrend.Points) >= 2 {
			height += plotHeight + 20
		}
	}
	return height
}

// Keep comparable plans in aligned rows. In mixed rows, stack cards in
// the shortest column while that reduces the gap to the tallest one.
func (d *Dashboard) packRow(groups [][]provider.SubscriptionQuota, columns int, plotHeight float32) (stacks [][]int, count int, align bool) {
	count = min(columns, len(groups))
	stacks = make([][]int, columns)
	align = true
	for i, group := range groups[:count] {
		stacks[i] = []int{i}
		q := group[0]
		if len(group) > 1 || len(q.Windows) == 0 || d.cardFolded(allowance.CardID(q)) {
			align = false
		}
	}
	if align || columns == 1 || count == len(groups) {
		return
	}
	heights := make([]float32, columns)
	for i, group := range groups[:count] {
		heights[i] = d.groupHeight(group, plotHeight)
	}
	for count < len(groups) {
		short := slices.Index(heights, slices.Min(heights))
		next := d.groupHeight(groups[count], plotHeight)
		if slices.Max(heights)-heights[short] <= next/2 {
			break
		}
		stacks[short] = append(stacks[short], count)
		heights[short] += next
		count++
	}
	return
}

func (d *Dashboard) quotaGrid(c *ui.Context, groups [][]provider.SubscriptionQuota, width float32) {
	columns := 2
	if width >= 1090 {
		columns = 3
	}
	if width < 582 {
		columns = 1
	}
	columns = min(columns, len(groups))
	_, height := c.Size()
	plotHeight := cardCurveHeight(height)
	for len(groups) > 0 {
		stacks, count, align := d.packRow(groups, columns, plotHeight)
		var layout cardLayout
		if align {
			layout = d.measureCards(groups[:count])
		}
		ui.Row(c).FillWidth().AlignItems(ui.Stretch).Gap(cardGap).MarginBottom(cardGap).Children(func() {
			for _, stack := range stacks {
				widgets.Flex(ui.Column(c)).Gap(cardGap).Children(func() {
					for _, index := range stack {
						d.quotaGroup(c, groups[index], &layout, align)
					}
				})
			}
		})
		groups = groups[count:]
	}
}

func (d *Dashboard) quotaGroup(c *ui.Context, group []provider.SubscriptionQuota, layout *cardLayout, align bool) {
	key := allowance.CardID(group[0])
	card := ui.Column(c.Key(key)).FillWidth().Shrink(0).Padding(cardPaddingY, 14).Background(widgets.Soft).Border(1, widgets.Line).Radius(10)
	if align {
		card.Grow(1)
	}
	if source, ok := ui.DragOver[quotaDrag](card); ok && string(source) != key {
		card.Border(1, widgets.Ink)
	}
	if source, ok := ui.Drop[quotaDrag](card); ok {
		d.placeCard(string(source), key)
	}
	card.Children(func() {
		for j, q := range group {
			if j > 0 {
				widgets.Rule(c)
				ui.Box(c).Height(cardGap)
			}
			part := ui.Column(c.Key(allowance.CardID(q))).FillWidth().PopoverMenu(d.cardMenu(q))
			if align {
				part.Grow(1)
			}
			d.jumpToCard(part, q)
			part.Children(func() { d.quotaCard(c, q, layout) })
		}
	})
}

func (d *Dashboard) quotaRefreshButton(c *ui.Context, q provider.SubscriptionQuota) {
	key := allowance.CardID(q)
	status := d.RefreshStatus(&q)
	tip, color := "刷新此账号", widgets.Body
	if status != "" {
		tip, color = status, widgets.Dim
	} else if d.QuotaLoading || d.checking {
		tip = "加入刷新队列"
	}
	widgets.Tip(c, widgets.Action(c, "刷新额度 "+key, func() { d.FetchQuota(true, &q) }).Disabled(status != "").Size(32, 32), tip).Children(func() { widgets.Icon(c, "refresh", 16, color) })
}

func quotaReadAt(q provider.SubscriptionQuota) *time.Time {
	if q.AsOf != nil && !q.AsOf.IsZero() {
		return q.AsOf
	}
	return q.ReadAt
}

// A nil layout is a table detail, whose readings are already in columns.
func (d *Dashboard) quotaCard(c *ui.Context, q provider.SubscriptionQuota, layout *cardLayout) {
	expandedRow := layout == nil
	key := allowance.CardID(q)
	if !expandedRow {
		closed := d.cardFolded(key)
		widgets.Row(c, cardHeaderHeight).Gap(3).Children(func() {
			header := widgets.Flex(widgets.TextAction(c, "展开额度 "+key, func() { d.ToggleCard(key) })).Height(cardHeaderHeight).Gap(7).Drag(quotaDrag(key))
			header.Children(func() {
				if closed {
					widgets.Icon(c, "next", 14, widgets.Body)
				} else {
					ui.Icon(c, widgets.DownIcon).Size(14, 14).TextColor(widgets.Body)
				}
				d.QuotaBrand(c, q, 19)
				widgets.Tip(c, widgets.Flex(widgets.Label(c, d.CardName(q), 15, widgets.Ink)).FontWeight(700), d.CardName(q))
			})
			d.quotaRefreshButton(c, q)
			widgets.MoreMenu(c, "此账号的操作 "+key, d.cardMenu(q))
		})
		if closed {
			return
		}
	}
	v := d.QuotaPlot(q, time.Now())
	if v.Historical() {
		d.pastCard(c, q, v, layout)
		return
	}
	plan := quotaStatus(q, time.Now())
	if !expandedRow {
		if plan == "" && q.Balance != "" {
			plan = "可用余额"
		}
		widgets.Row(c, cardStatusHeight).Gap(8).Children(func() {
			widgets.Tip(c, widgets.Flex(widgets.Label(c, plan, 13, widgets.Body)), plan)
			if q.Balance != "" {
				balance := balanceLabel(q.Balance)
				widgets.Tip(c, widgets.Label(c, balance, 15, widgets.Ink).MaxWidthPercent(72).FontWeight(600), "可用余额   "+balance)
			}
		})
	}
	if msg := widgets.Fallback(q.Error, q.ReadError); msg != "" || layout != nil && layout.errorRow {
		if msg != "" && !d.Options.RevealAccounts {
			msg = "上次读取失败，请检查账号或重新查询"
		}
		widgets.Row(c, cardErrorHeight).Children(func() {
			widgets.Tip(c, widgets.Flex(widgets.Label(c, msg, 13, widgets.Body)), msg)
		})
	}
	if len(q.Windows) == 0 && q.Balance == "" && q.Error == "" {
		widgets.Label(c, "暂无可用读数", 14, widgets.Body).MarginY(13)
	}
	if !expandedRow {
		index := 0
		for _, w := range q.Windows {
			if w.ModelsOff {
				continue
			}
			name := w.LineName()
			canPick := v.history != nil && v.history.lines[name] != nil || d.Options.QuotaRange == "off" && !w.Unlimited && !w.Text && w.Balance == nil
			b := layout.meter(ui.Column(c.Key(key+name)), index)
			index++
			if canPick {
				widgets.Tip(c, b.Cursor(ui.CursorPointer).OnClick(func() {
					d.selectQuotaWindow(key, name, d.Options.QuotaRange != "off")
				}), "查看 "+windowCaption(name)+" 的历史趋势")
			}
			b.Children(func() { d.windowMeter(c, key, w) })
		}
	}
	d.quotaCheckin(c, q)
	d.resetAction(c, q)
	d.pluginActions(c, q)
	if !expandedRow {
		ui.Spacer(c)
	}
	if d.Options.QuotaRange != "off" {
		if len(v.Lines) > 0 {
			d.cardCurve(c, q, v)
		} else if q.BalanceTrend != nil {
			d.balanceCurve(c, key, q.BalanceTrend)
		} else if expandedRow && q.Error == "" && len(q.Windows) > 0 {
			note := "暂无历史读数"
			if d.QuotaHistory.Busy {
				note = "正在读取额度历史…"
			}
			widgets.Label(c, note, 13, widgets.Body).MarginY(9)
		}
	}
	last := "本机读数"
	if at := quotaReadAt(q); at != nil && !at.IsZero() {
		stamp := at.In(widgets.DisplayZone()).Format("01/02 15:04")
		last = stamp + " 更新"
		if q.AsOf != nil || q.ReadError != "" {
			last = "截至 " + stamp
		}
	}
	if status := d.RefreshStatus(&q); status != "" {
		last = status
	}
	cardFooter(c).Children(func() {
		widgets.Tip(c, widgets.Flex(widgets.Label(c, last, 12, widgets.Body)), last)
		widgets.TextAction(c, "额度明细 "+key, func() { d.quotaDetails(q) }).Height(32).MarginRight(3).Children(func() { widgets.Label(c, "明细", 13, widgets.Ink) })
		widgets.Tip(c, widgets.TextAction(c, "查看账号请求 "+key, func() { d.Host.Requests(d.cardQuery(q, v.Span)) }).Height(32).Gap(7), v.requestTip()).Children(func() {
			widgets.Label(c, "查看请求", 13, widgets.Ink)
			widgets.Icon(c, "next", 14, widgets.Body)
		})
	})
}

func (v quotaPlot) requestTip() string {
	if v.Span.From.IsZero() {
		return "查看此账号的请求"
	}
	return v.Span.From.Local().Format("01/02 15:04") + " – " + v.Span.To.Local().Format("01/02 15:04") + " 的账号请求"
}

func (d *Dashboard) pastCard(c *ui.Context, q provider.SubscriptionQuota, v quotaPlot, layout *cardLayout) {
	key := allowance.CardID(q)
	widgets.Row(c, cardStatusHeight).Gap(5).Children(func() {
		widgets.Flex(widgets.Label(c, "历史周期的期末读数", 14, widgets.Ink)).FontWeight(600)
		widgets.Action(c, "回到本期 "+key, func() { delete(d.CardCycle, key) }).Height(30).PaddingX(6).Children(func() { widgets.Label(c, "回到本期", 13, widgets.Ink) })
	})
	if layout != nil && layout.errorRow {
		ui.Box(c).Height(cardErrorHeight)
	}
	for i, l := range v.Lines {
		layout.meter(ui.Column(c), i).Children(func() {
			if len(l.Points) == 0 {
				widgets.KeyValue(c, l.Name, "这期暂无读数")
				return
			}
			last := l.Points[len(l.Points)-1]
			d.windowMeter(c, key, provider.QuotaWindow{Name: l.Name, Used: 100 - last.Left})
			widgets.Label(c, "读于 "+last.At.Local().Format("01/02 15:04"), 12, widgets.Body).Height(18)
		})
	}
	ui.Spacer(c)
	d.cardCurve(c, q, v)
	cardFooter(c).Gap(13).Children(func() {
		if q.User != "" && q.From == "" {
			widgets.TextAction(c, "历史估算 "+key, func() { d.quotaEstimate(q, &v.history.QuotaHistory, v.Span) }).Height(32).Children(func() { widgets.Label(c, "整期估算", 13, widgets.Ink) })
		}
		ui.Spacer(c)
		widgets.Tip(c, widgets.TextAction(c, "查看账号请求 "+key, func() { d.Host.Requests(d.cardQuery(q, v.Span)) }), v.requestTip()).Height(32).Gap(6).Children(func() {
			widgets.Label(c, "本期请求", 13, widgets.Ink)
			widgets.Icon(c, "next", 14, widgets.Body)
		})
	})
}

func resetText(w provider.QuotaWindow, now time.Time) string {
	_, full := resetLabels(w, now)
	return full
}

func resetLabels(w provider.QuotaWindow, now time.Time) (short, full string) {
	if w.ResetsAt == nil || !w.ResetsAt.After(now) {
		return "", ""
	}
	remaining := w.ResetsAt.Sub(now)
	eta := i18n.F("%d 分钟", max(1, int(remaining.Minutes())))
	if remaining >= time.Hour {
		eta = i18n.F("%d 小时 %d 分", int(remaining.Hours()), int(remaining.Minutes())%60)
	}
	if remaining > 48*time.Hour {
		eta = i18n.F("%d 天 %d 小时", int(remaining.Hours())/24, int(remaining.Hours())%24)
	}
	short = i18n.F("%s后重置", eta)
	return short, i18n.F("%s（%s）", short, w.ResetsAt.In(widgets.DisplayZone()).Format("01/02 15:04"))
}

// A window's elapsed time is independent of the provider's own marker.
func WindowElapsed(w provider.QuotaWindow, now time.Time) float64 {
	if w.StartsAt == nil || w.ResetsAt == nil || now.Before(*w.StartsAt) || !now.Before(*w.ResetsAt) {
		return -1
	}
	return 100 * float64(now.Sub(*w.StartsAt)) / float64(w.ResetsAt.Sub(*w.StartsAt))
}

func (d *Dashboard) quotaPercentage(c *ui.Context, key string, w provider.QuotaWindow, value string, elapsed float64) {
	tip := "点击切换为已用额度"
	if d.Options.QuotaUsed {
		tip = "点击切换为剩余额度"
	}
	if elapsed >= 0 {
		tip += i18n.F("\n周期已过 %.0f%%，已用 %.1f%%", elapsed, w.Used)
	}
	widgets.Tip(c, widgets.Action(c, "切换额度口径 "+key+" "+w.LineName(), func() {
		d.setQuotaUsed(!d.Options.QuotaUsed)
	}).Height(26).PaddingX(6).MarginX(-4), tip).Children(func() {
		widgets.Label(c, value, 16, widgets.Ink).FontWeight(650)
	})
}

func (d *Dashboard) windowMeter(c *ui.Context, key string, w provider.QuotaWindow) {
	now := time.Now()
	value, share := allowance.WindowReading(w, d.Options.QuotaUsed, now)
	name := windowCaption(w.LineName())
	elapsed := WindowElapsed(w, now)
	widgets.Row(c, 24).Gap(8).Children(func() {
		widgets.Tip(c, widgets.Flex(widgets.Label(c, name, 14, widgets.Body)), name)
		if share < 0 {
			widgets.Tip(c, widgets.Label(c, value, 16, widgets.Ink).MaxWidthPercent(74).FontWeight(650), value)
			return
		}
		d.quotaPercentage(c, key, w, value, elapsed)
	})
	if share >= 0 || w.Marker != nil {
		d.quotaTicks(c, share, w.Marker, elapsed, 14)
	}
	relative, reset := resetLabels(w, now)
	if reset != "" || w.Limit > 0 && share >= 0 {
		widgets.Row(c, 18).Gap(6).Children(func() {
			widgets.Tip(c, widgets.Flex(widgets.Label(c, relative, 12, widgets.Body)), reset)
			if w.Limit > 0 && share >= 0 {
				count := w.Count(!d.Options.QuotaUsed)
				widgets.Tip(c, widgets.Label(c, count, 12, widgets.Body).MaxWidthPercent(60), count)
			}
		})
	}
	if w.HeldBy != "" {
		note := "受限于 " + w.HeldBy
		widgets.Tip(c, widgets.Label(c, note, 13, widgets.Body).Height(meterNoteHeight), note)
	}
	if w.CanPace && elapsed >= 0 && share >= 0 {
		widgets.Label(c, i18n.F("周期已过 %.0f%%，已用 %.1f%%", elapsed, w.Used), 13, widgets.Body).Height(meterNoteHeight)
	}
}

func (d *Dashboard) quotaTicks(c *ui.Context, share float64, marker *float64, elapsed float64, height float32) {
	ui.Box(c).FillWidth().Height(height).Draw(func(p *ui.Painter, r ui.Rect) {
		// Keep the ten major marks and a pixel of space between narrow ticks.
		perTenth := min(5, max(1, int(r.W*p.Scale()/26)))
		ticks := 10 * perTenth
		step := r.W / float32(ticks)
		for i := 0; i < ticks; i++ {
			color := widgets.Line
			if (float64(i)+.5)*100 <= share*float64(ticks) {
				color = widgets.Ink
			}
			h := r.H * .8
			if i%perTenth == 0 {
				h = r.H
			}
			p.Fill(ui.Rect{X: r.X + float32(i)*step, Y: r.Y, W: step * .61, H: h}, color, 0)
		}
		mark := func(pos float64, color ui.Color) {
			pos = max(0, min(100, pos))
			if !d.Options.QuotaUsed {
				pos = 100 - pos
			}
			x := r.X + r.W*float32(pos/100)
			p.Line(x, r.Y-2, x, r.Y+r.H+2, 4, widgets.Soft)
			p.Line(x, r.Y-2, x, r.Y+r.H+2, 2, color)
		}
		if elapsed >= 0 && share >= 0 {
			mark(elapsed, widgets.Dim)
		}
		if marker != nil {
			mark(*marker, widgets.Ink)
		}
	})
}
