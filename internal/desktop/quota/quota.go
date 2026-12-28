package quota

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
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type quotaView struct {
	AccountAPI                     magpieapi.Client
	QuotaDisplay                   allowance.QuotaPresentation
	QuotaReadAt                    time.Time
	QuotaEpoch                     uint64
	Budgets                        core.Dataset[[]SpendCap]
	checkinAuto                    map[string]bool
	QuotaHistory                   core.Dataset[QuotaArchive]
	QuotaJump                      string
	TableExpanded                  map[string]bool
	TableAll                       bool
	showOffCheckins                bool
	offCheckins                    []provider.SubscriptionQuota
	quotaExcluded, quotaExcludedBy []string
	checking                       bool
	checkProgress                  string
	checkResults                   []checkinResult
	resetSince                     map[quotaAccount]time.Time
	QueuedQuota                    *provider.SubscriptionQuota
	queuedAll                      bool
	QuotaQuery                     string
	FocusQuotaSearch               bool
	ShowHiddenCards                bool
	QuotaSort                      string
	quotaDesc                      bool
	CardLine                       map[string]string
	CardCycle                      map[string]int64
	ZoomCurve                      string
	quotaIssue                     string
	quotaRequest                   string
}

func (d *Dashboard) ReadQuota(force bool) {
	stale := force || time.Since(d.QuotaReadAt) >= 30*time.Second
	d.loadQuotaHistory(stale)
	d.readBudgets(stale)
	if !force && time.Since(d.QuotaReadAt) < 30*time.Second {
		return
	}
	d.FetchQuota(false, nil)
}

// Opening a page reads the last known values immediately. The refresh
// buttons ask the provider for the specific account or for every card.
func (d *Dashboard) FetchQuota(ask bool, one *provider.SubscriptionQuota) {
	if d.QuotaLoading || d.checking {
		// A confirmed reset can finish while the periodic cache read is in flight.
		// The new account reading must start after that read has been published.
		if ask && one != nil {
			d.QueuedQuota = one
		} else if ask {
			d.queuedAll = true
		}
		return
	}
	if d.Win == nil {
		return
	}
	d.QuotaLoading = true
	d.quotaIssue = ""
	if ask {
		d.quotaRequest = "all"
	}
	if one != nil {
		d.quotaRequest = allowance.CardID(*one)
	}
	old, epoch := d.Quotas, d.QuotaEpoch
	go func() {
		ctx, cancel := context.WithTimeout(d.Ctx, 45*time.Second)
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
		cards = allowance.MergeQuotaRefresh(old, cards, one)
		cards = provider.InProviderOrder(provider.WithCheckins(cards))
		cards = provider.WithWindowStarts(cards, now)
		cards = provider.WithWindowPeriods(cards)
		cards = provider.WithHeldWindows(cards, now)
		cards = provider.WithModelsOff(cards)
		cards = provider.WithAccountsOff(cards)
		cards = provider.WithCappedList(provider.WithModelScope(cards))
		prepared := allowance.PrepareQuotaCards(cards)
		if ask {
			provider.FlushQuotaHistory()
		}
		set := settings.Load()
		units := widgets.ReadUnits(&set)
		clients := core.ClientNames(&set)
		off := provider.OffCheckins()
		auto := make(map[string]bool)
		for _, q := range cards {
			if q.Checkins {
				auto[q.CheckinBy] = vendorAuto(q.CheckinBy, &set)
			}
		}
		if d.Ctx.Err() != nil {
			return
		}
		issue := ""
		if ctx.Err() != nil {
			issue = "额度读取超时，已保留最近一次读数"
		}
		d.Win.Update(func() {
			d.QuotaLoading = false
			d.quotaRequest = ""
			defer d.DrainQuotaRefresh()
			if epoch != d.QuotaEpoch {
				if d.Section == "01-Usage" && (d.Tab == "额度" || d.Tab == "概览") || d.Section == "02-Requests" && d.Sub == "" {
					d.ReadQuota(true)
				}
				return
			}
			d.quotaIssue = issue
			d.Host.ApplyUnits(units)
			d.QuotaReadAt = now
			d.Quotas, d.QuotaDisplay = cards, prepared
			d.ReconcileResets(cards)
			if !d.Options.QuotaModeChosen {
				d.Options.QuotaTable = len(prepared.Cards) >= 2
			}
			d.Clients = clients
			d.offCheckins = off
			d.checkinAuto = auto
			d.quotaExcluded, d.quotaExcludedBy = set.CheckinAllOff, set.CheckinAllOffBy
			d.InheritLayout(&set)
			if ask {
				d.loadQuotaHistory(true)
				d.readBudgets(true)
			}
		})
	}()
}

func (d *Dashboard) DrainQuotaRefresh() {
	if d.QuotaLoading || d.checking {
		return
	}
	if d.QueuedQuota != nil {
		q := d.QueuedQuota
		d.QueuedQuota = nil
		d.FetchQuota(true, q)
	} else if d.queuedAll {
		d.queuedAll = false
		d.FetchQuota(true, nil)
	}
}

func (d *Dashboard) cardAccount(q provider.SubscriptionQuota) string {
	name := widgets.Fallback(q.Alias, widgets.Fallback(q.User, q.Seat))
	if !d.Options.RevealAccounts && name != "" && !q.Named {
		name = widgets.OpaqueName(allowance.CardID(q))
	}
	if n := d.QuotaDisplay.Shared[allowance.CardID(q)]; n > 1 && q.Balance != "" {
		name += fmt.Sprintf(" · %d 个密钥共享", n)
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
	title := widgets.Fallback(q.Name, q.Provider)
	name := d.cardAccount(q)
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
			if d.Options.CardFolds[allowance.CardID(q)] == d.Options.FoldCards {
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

func (d *Dashboard) QuotaStrip(c *ui.Context, width float32) float32 {
	cards := d.VisibleCards()
	paid := d.paidProviders()
	n := len(cards) + len(paid)
	if d.Budgets.Data != nil {
		n += len(*d.Budgets.Data)
	}
	if n == 0 {
		return 0
	}
	height := float32(58)
	twoRows := d.Options.ExpandQuota && width < 650
	if d.Options.ExpandQuota {
		height = 66
	}
	widgets.Row(c, height).Gap(15).Children(func() {
		widgets.Action(c, "概览账号额度", func() {
			d.Options.ExpandQuota = !d.Options.ExpandQuota
			d.loadQuotaHistory(false)
			d.readBudgets(false)
			d.Host.SavePreferences()
		}).Height(36).Gap(8).Children(func() {
			if d.Options.ExpandQuota {
				ui.Icon(c, widgets.DownIcon).Size(15, 15).TextColor(widgets.Body)
			} else {
				widgets.Icon(c, "next", 15, widgets.Body)
			}
			title := "账号额度"
			if len(cards) == 0 {
				title = "预算与费用"
			}
			widgets.Label(c, title, 14, widgets.Ink).FontWeight(650)
			if len(cards) > 0 {
				widgets.Label(c, widgets.Number(len(cards)), 14, widgets.Body)
			}
		})
		if len(cards) == 0 && !d.Options.ExpandQuota {
			if d.Budgets.Data != nil && len(*d.Budgets.Data) > 0 {
				cap := (*d.Budgets.Data)[0]
				amount, _ := cap.amount()
				widgets.Flex(widgets.Label(c, widgets.Fallback(cap.Name, cap.Provider)+" · "+amount, 14, widgets.Body))
			} else {
				widgets.Flex(widgets.Label(c, "按量计费", 14, widgets.Body))
			}
		} else if !d.Options.ExpandQuota {
			shown := cards[:min(2, len(cards))]
			if slices.ContainsFunc(shown, func(q provider.SubscriptionQuota) bool { return len(q.Windows) != 0 }) {
				scope, next := "剩余", "已用"
				if d.Options.QuotaUsed {
					scope, next = next, scope
				}
				widgets.Action(c, "概览额度口径", func() { d.setQuotaUsed(!d.Options.QuotaUsed) }).Height(34).Gap(5).Tooltip("切换为" + next + "额度").Children(func() {
					widgets.Label(c, scope, 13, widgets.Body)
					widgets.Icon(c, "请求路由", 14, widgets.Body)
				})
			}
			for _, q := range shown {
				name := widgets.Fallback(q.Name, q.Provider)
				if len(shown) > 1 && shown[0].Provider == shown[1].Provider {
					name = widgets.Fallback(d.cardAccount(q), name)
				}
				d.quotaPreview(c, q, name, width >= 650 || len(shown) == 1)
			}
		}
		if d.Options.ExpandQuota {
			ui.Spacer(c)
			if !twoRows {
				d.quotaRangeMenu(c)
				d.quotaMask(c)
				d.quotaBasis(c)
			}
			ui.Row(c).AlignItems(ui.Center).Children(func() { d.QuotaActions(c) })
		} else {
			widgets.Action(c, "全部额度", func() { d.Host.SelectTab("额度") }).Height(34).Gap(6).PaddingX(5).Tooltip("全部额度").Children(func() {
				if width >= 740 {
					widgets.Label(c, "全部额度", 14, widgets.Body)
				}
				widgets.Icon(c, "next", 16, widgets.Body)
			})
		}
	})
	if twoRows {
		widgets.Row(c, 47).Gap(14).PaddingBottom(13).Children(func() {
			d.quotaBasis(c)
			ui.Spacer(c)
			d.quotaRangeMenu(c)
			d.quotaMask(c)
		})
	}
	if d.Options.ExpandQuota {
		d.quotaCheckins(c)
		if d.Options.QuotaTable && len(cards) != 0 {
			d.quotaTable(c, cards, width)
		} else {
			d.quotaCards(c, cards, width)
		}
		d.budgetRows(c)
		d.spendRows(c, paid)
	}
	widgets.Rule(c)
	if d.Options.ExpandQuota {
		// The chart follows the whole list. Give it its usual height.
		return 0
	}
	return height + 1
}

func (d *Dashboard) quotaPreview(c *ui.Context, q provider.SubscriptionQuota, name string, showMeter bool) {
	now := time.Now()
	value, share := widgets.Display(q.Balance), -1.
	tip := d.CardName(q)
	scope := "剩余"
	if d.Options.QuotaUsed {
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
			text, portion := allowance.WindowReading(w, d.Options.QuotaUsed, now)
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
	b := widgets.Flex(widgets.Action(c, "额度 "+allowance.CardID(q), func() { d.OpenCard(q) })).Height(36).Gap(9).PopoverMenu(d.cardMenu(q))
	b.Tooltip(tip).Children(func() {
		widgets.Flex(widgets.Label(c, name, 14, widgets.Body))
		if showMeter && share >= 0 {
			ui.Column(c).Width(44).Children(func() { widgets.Meter(c, share/100, 4) })
		}
		widgets.Label(c, value, 14, widgets.Ink).MaxWidthPercent(55)
	})
}

func (d *Dashboard) quotaBasis(c *ui.Context) {
	ui.Row(c).Gap(2).Children(func() {
		for i, title := range []string{"剩余", "已用"} {
			widgets.Segment(c, title, title, d.Options.QuotaUsed == (i == 1), func() { d.setQuotaUsed(i == 1) })
		}
	})
}

func (d *Dashboard) quotaMask(c *ui.Context) {
	mask, glyph := "显示账号", "reveal"
	if d.Options.RevealAccounts {
		mask, glyph = "隐藏账号", "mask"
	}
	widgets.Action(c, mask, func() {
		d.Options.RevealAccounts = !d.Options.RevealAccounts
		d.Host.SavePreferences()
	}).Size(32, 34).Tooltip(mask).Children(func() { widgets.Icon(c, glyph, 18, widgets.Body) })
}

func (d *Dashboard) QuotaToolbar(c *ui.Context) {
	widgets.Rule(c)
	widgets.Row(c, 74).Gap(14).Children(func() {
		search := widgets.Flex(widgets.SearchField(c, "搜索额度", &d.QuotaQuery, "搜索供应商、账号或套餐")).Label("搜索额度").Tooltip("搜索额度   Ctrl + F")
		search.OnChange(func() { d.QuotaScroll.Y = 0 })
		if d.FocusQuotaSearch {
			search.Focus()
			d.FocusQuotaSearch = false
		}
		if d.QuotaQuery != "" {
			widgets.Action(c, "清除额度搜索", func() {
				d.QuotaQuery = ""
				d.QuotaScroll.Y = 0
				d.FocusQuotaSearch = true
			}).Size(25, 34).Tooltip("清除搜索   Esc").Children(func() { ui.Icon(c, widgets.CloseIcon).Size(15, 15).TextColor(widgets.Body) })
		}
		d.quotaBasis(c)
		d.quotaRangeMenu(c)
		d.quotaMask(c)
		widgets.MoreMenu(c, "额度选项", func(m *ui.Menu) {
			if m.Item("显示已隐藏的卡片").Checked(d.ShowHiddenCards).Chosen() {
				d.ShowHiddenCards = !d.ShowHiddenCards
			}
			if m.Item("显示所有卡片和窗口").Disabled(len(d.Options.HiddenCards)+len(d.Options.HiddenWindows) == 0).Chosen() {
				d.RestoreQuotaLayout()
			}
			if m.Item("恢复供应商顺序").Chosen() {
				d.Options.CardOrder = nil
				d.SaveLayout()
			}
			m.Separator()
			if m.Item("管理供应商").Chosen() {
				d.Host.Visit("03-Providers", "")
			}
			if m.Item("额度设置").Chosen() {
				d.Host.OpenSettings("用量与通知")
			}
		})
	})
}

func (d *Dashboard) RestoreQuotaLayout() {
	d.Options.HiddenCards, d.Options.HiddenWindows = nil, nil
	d.ShowHiddenCards = false
	d.QuotaScroll.Y = 0
	d.SaveLayout()
}

func (d *Dashboard) Quota(c *ui.Context, width float32) {
	if d.quotaIssue != "" {
		widgets.Paragraph(c, d.quotaIssue)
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
		widgets.Row(c, 80).Gap(18).Children(func() {
			widgets.Flex(widgets.Label(c, "所有账号额度均已隐藏", 15, widgets.Body))
			widgets.Button(c, "恢复全部额度", false, d.RestoreQuotaLayout)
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
	if n := len(d.Options.HiddenCards) + len(d.Options.HiddenWindows); n > 0 {
		name := fmt.Sprintf("显示已隐藏的 %d 项", n)
		if d.ShowHiddenCards {
			name = "收起已隐藏的项目"
		}
		widgets.Row(c, 62).Gap(18).Children(func() {
			widgets.Button(c, name, false, func() { d.ShowHiddenCards = !d.ShowHiddenCards; d.QuotaScroll.Y = 0 })
			if d.ShowHiddenCards {
				widgets.Button(c, "全部取消隐藏", false, d.RestoreQuotaLayout)
			}
		})
	}
}

func (d *Dashboard) cardMenu(q provider.SubscriptionQuota) func(*ui.Menu) {
	return func(m *ui.Menu) {
		if m.Item("刷新此账号").Disabled(d.QuotaLoading || d.checking).Chosen() {
			d.FetchQuota(true, &q)
		}
		if m.Item("额度明细与估算").Chosen() {
			d.quotaDetails(q)
		}
		if canReset(q) && m.Item("使用重置卡…").Disabled(d.resetBlocked(q)).Chosen() {
			d.ConfirmReset(q)
		}
		d.checkinOptions(m, q)
		if m.Item("查看请求").Chosen() {
			d.cardRequests(q)
		}
		if m.Item("管理供应商").Chosen() {
			d.Host.OpenProvider(q.Provider)
		}
		m.Separator()
		if m.Item("上移").Chosen() {
			d.MoveCard(q, -1)
		}
		if m.Item("下移").Chosen() {
			d.MoveCard(q, 1)
		}
		if d.Options.Bound[q.Provider] != "" {
			if m.Item("独立显示").Chosen() {
				delete(d.Options.Bound, q.Provider)
				d.SaveLayout()
			}
		} else if q.From == "" && len(d.Quotas) > 1 {
			if m.Item("合并到其他卡片…").Chosen() {
				d.bindCard(q)
			}
		}
		key := allowance.CardID(q)
		at := slices.Index(d.Options.HiddenCards, key)
		name := "隐藏这张卡片"
		if at >= 0 {
			name = "取消隐藏"
		}
		if m.Item(name).Chosen() {
			d.ToggleQuotaVisibility(key)
		}
		if balance, ok := d.QuotaDisplay.Balance[key]; ok {
			balanceKey := allowance.CardID(balance)
			idx := slices.Index(d.Options.HiddenCards, balanceKey)
			if m.Item("显示密钥余额").Checked(idx < 0).Chosen() {
				d.SetCardHidden(balanceKey, idx < 0)
				d.SaveLayout()
			}
		}
		if len(d.Options.HiddenCards)+len(d.Options.HiddenWindows) > 0 && m.Item("查看已隐藏的项目").Chosen() {
			d.ShowHiddenCards = true
			d.QuotaQuery = ""
			d.Host.SelectTab("额度")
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

func (d *Dashboard) quotaGrid(c *ui.Context, groups [][]provider.SubscriptionQuota, width float32) {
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
					widgets.Flex(ui.Box(c))
					continue
				}
				group := groups[i]
				key := allowance.CardID(group[0])
				card := widgets.Flex(ui.Column(c.Key(key))).Padding(17, 19).Background(widgets.Soft).Border(1, widgets.Line).Radius(6)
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
							ui.Box(c).Height(12)
						}
						part := ui.Column(c.Key(allowance.CardID(q))).FillWidth().PopoverMenu(d.cardMenu(q))
						d.jumpToCard(part, q)
						part.Children(func() { d.quotaCard(c, q, false) })
					}
				})
			}
		})
	}
}

func (d *Dashboard) quotaRefreshButton(c *ui.Context, q provider.SubscriptionQuota) {
	key := allowance.CardID(q)
	tip := "刷新此账号"
	if d.quotaRequest == key || d.quotaRequest == "all" {
		tip = "正在刷新…"
	}
	widgets.Action(c, "刷新额度 "+key, func() { d.FetchQuota(true, &q) }).Disabled(d.QuotaLoading || d.checking).Size(32, 32).Tooltip(tip).Children(func() { widgets.Icon(c, "refresh", 16, widgets.Body) })
}

func (d *Dashboard) quotaCard(c *ui.Context, q provider.SubscriptionQuota, expandedRow bool) {
	key := allowance.CardID(q)
	if !expandedRow {
		closed := d.Options.FoldCards != d.Options.CardFolds[key]
		widgets.Row(c, 33).Gap(3).Children(func() {
			header := widgets.Flex(widgets.Action(c, "展开额度 "+key, func() { d.ToggleCard(key) })).Height(33).Gap(7).Drag(quotaDrag(key))
			header.Children(func() {
				if closed {
					widgets.Icon(c, "next", 14, widgets.Body)
				} else {
					ui.Icon(c, widgets.DownIcon).Size(14, 14).TextColor(widgets.Body)
				}
				widgets.Flex(widgets.Label(c, d.CardName(q), 16, widgets.Ink)).FontWeight(700).Tooltip(d.CardName(q))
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
		d.pastCard(c, q, v)
		return
	}
	plan := quotaStatus(q, time.Now())
	if !expandedRow && (plan != "" || q.Balance != "") {
		widgets.Row(c, 30).Gap(8).Children(func() {
			widgets.Flex(widgets.Label(c, plan, 13, widgets.Body)).Tooltip(plan)
			if q.Balance != "" {
				widgets.Label(c, q.Balance, 15, widgets.Ink).FontWeight(600).Tooltip("可用余额")
			}
		})
	}
	if msg := widgets.Fallback(q.Error, q.ReadError); msg != "" {
		if !d.Options.RevealAccounts {
			msg = "上次读取失败，请检查账号或重新查询"
		}
		widgets.Label(c, msg, 13, widgets.Body).Tooltip(msg).MarginY(5)
	}
	d.quotaCheckin(c, q)
	d.resetAction(c, q)
	d.pluginActions(c, q)
	if len(q.Windows) == 0 && q.Balance == "" && q.Error == "" {
		widgets.Label(c, "暂无可用读数", 14, widgets.Body).MarginY(13)
	}
	if !expandedRow {
		for _, w := range q.Windows {
			if w.ModelsOff {
				continue
			}
			name := w.LineName()
			canPick := v.history != nil && v.history.lines[name] != nil || d.Options.QuotaRange == "off" && !w.Unlimited && !w.Text && w.Balance == nil
			b := ui.Column(c.Key(key + name)).FillWidth().Gap(7).PaddingY(10)
			if canPick {
				b.Cursor(ui.CursorPointer).OnClick(func() {
					d.selectQuotaWindow(key, name, d.Options.QuotaRange != "off")
				}).Tooltip("查看 " + name + " 的历史趋势")
			}
			b.Children(func() { d.windowMeter(c, key, w) })
		}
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
	widgets.Row(c, 34).PaddingTop(4).Children(func() {
		widgets.Flex(widgets.Label(c, last, 13, widgets.Body))
		widgets.Action(c, "额度明细 "+key, func() { d.quotaDetails(q) }).Height(32).MarginRight(15).Children(func() { widgets.Label(c, "明细", 13, widgets.Ink) })
		widgets.Action(c, "查看账号请求 "+key, func() { d.Host.Requests(d.cardQuery(q, v.Span)) }).Height(32).Gap(7).Tooltip(v.requestTip()).Children(func() {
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

func (d *Dashboard) pastCard(c *ui.Context, q provider.SubscriptionQuota, v quotaPlot) {
	key := allowance.CardID(q)
	widgets.Row(c, 37).Gap(5).Children(func() {
		widgets.Flex(widgets.Label(c, "历史周期 · 期末读数", 14, widgets.Ink)).FontWeight(600)
		widgets.Action(c, "回到本期 "+key, func() { delete(d.CardCycle, key) }).Height(30).PaddingX(6).Children(func() { widgets.Label(c, "回到本期", 13, widgets.Ink) })
	})
	for _, l := range v.Lines {
		ui.Column(c).FillWidth().Gap(7).PaddingY(9).Children(func() {
			if len(l.Points) == 0 {
				widgets.KeyValue(c, l.Name, "这期暂无读数")
				return
			}
			last := l.Points[len(l.Points)-1]
			d.windowMeter(c, key, provider.QuotaWindow{Name: l.Name, Used: 100 - last.Left})
			widgets.Label(c, "读于 "+last.At.Local().Format("01/02 15:04"), 13, widgets.Body)
		})
	}
	d.cardCurve(c, q, v)
	widgets.Row(c, 38).Gap(13).Children(func() {
		if q.User != "" && q.From == "" {
			widgets.Action(c, "历史估算 "+key, func() { d.quotaEstimate(q, &v.history.QuotaHistory, v.Span) }).Height(32).Children(func() { widgets.Label(c, "整期估算", 13, widgets.Ink) })
		}
		ui.Spacer(c)
		widgets.Action(c, "查看账号请求 "+key, func() { d.Host.Requests(d.cardQuery(q, v.Span)) }).Tooltip(v.requestTip()).Height(32).Gap(6).Children(func() {
			widgets.Label(c, "本期请求", 13, widgets.Ink)
			widgets.Icon(c, "next", 14, widgets.Body)
		})
	})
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
		tip += fmt.Sprintf("\n周期已过 %.0f%%，已用 %.1f%%", elapsed, w.Used)
	}
	widgets.Action(c, "切换额度口径 "+key+" "+w.LineName(), func() {
		d.setQuotaUsed(!d.Options.QuotaUsed)
	}).Height(24).Tooltip(tip).Children(func() {
		widgets.Label(c, value, 16, widgets.Ink).FontWeight(650)
	})
}

func (d *Dashboard) windowMeter(c *ui.Context, key string, w provider.QuotaWindow) {
	now := time.Now()
	value, share := allowance.WindowReading(w, d.Options.QuotaUsed, now)
	name := w.LineName()
	elapsed := WindowElapsed(w, now)
	widgets.Row(c, 24).Gap(8).Children(func() {
		widgets.Flex(widgets.Label(c, name, 14, widgets.Body)).Tooltip(name)
		if share < 0 {
			widgets.Label(c, value, 16, widgets.Ink).MaxWidthPercent(74).FontWeight(650).Tooltip(value)
			return
		}
		d.quotaPercentage(c, key, w, value, elapsed)
	})
	if share >= 0 || w.Marker != nil {
		d.quotaTicks(c, share, w.Marker, elapsed, 20)
	}
	if w.Limit > 0 && share >= 0 {
		count := w.Count(!d.Options.QuotaUsed)
		widgets.Label(c, count, 13, widgets.Body).Tooltip(count)
	}
	if reset := resetText(w, now); reset != "" {
		relative, _, _ := strings.Cut(reset, " · ")
		widgets.Label(c, relative, 13, widgets.Body).Tooltip(reset)
	}
	if w.HeldBy != "" {
		widgets.Label(c, "受限于 "+w.HeldBy, 13, widgets.Body)
	}
	if w.CanPace && elapsed >= 0 && share >= 0 {
		widgets.Label(c, fmt.Sprintf("周期已过 %.0f%%  ·  已用 %.1f%%", elapsed, w.Used), 13, widgets.Body)
	}
}

func (d *Dashboard) quotaTicks(c *ui.Context, share float64, marker *float64, elapsed float64, height float32) {
	ui.Box(c).FillWidth().Height(height).Draw(func(p *ui.Painter, r ui.Rect) {
		step := r.W / 50
		for i := 0; i < 50; i++ {
			color := widgets.Line
			if float64(i*2+1) <= share {
				color = widgets.Ink
			}
			h := r.H * .8
			if i%5 == 0 {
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
