package quota

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

// Start from the layout already in use. Local changes are display-only
// and never reorder gateway routing or write account names to preferences.
func (d *Dashboard) InheritLayout(set *settings.Settings) {
	if !d.Options.QuotaBasisChosen {
		d.Options.QuotaUsed = !set.QuotaLeft
	}
	if d.Options.LayoutChosen {
		return
	}
	d.Options.HiddenCards = nil
	for _, q := range d.Quotas {
		if provider.QuotaCardHidden(q, set) {
			d.Options.HiddenCards = append(d.Options.HiddenCards, allowance.CardID(q))
		}
	}
	d.Options.HiddenWindows = slices.Clone(set.UsageWindowsHidden)
	d.Options.Bound = maps.Clone(set.UsageBound)
	d.Options.HiddenAgents = slices.Clone(set.UsageAgentsHidden)
	d.Options.CardOrder = nil
	for _, id := range set.UsageOrder {
		for _, q := range d.Quotas {
			if q.Provider == id {
				d.Options.CardOrder = append(d.Options.CardOrder, allowance.CardID(q))
			}
		}
	}
}

func (d *Dashboard) SaveLayout() {
	d.Options.LayoutChosen = true
	d.Host.SavePreferences()
	d.Host.QuotaChanged()
}

// Magpie keeps the plan and balance as separate hidden entries. Hiding a
// combined card affects both. A plan hidden independently still leaves its
// key's balance visible.
func (d *Dashboard) SetCardHidden(key string, hidden bool) {
	at := slices.Index(d.Options.HiddenCards, key)
	if hidden && at < 0 {
		d.Options.HiddenCards = append(d.Options.HiddenCards, key)
	} else if !hidden && at >= 0 {
		d.Options.HiddenCards = slices.Delete(d.Options.HiddenCards, at, at+1)
	}
}

func (d *Dashboard) ToggleQuotaVisibility(key string) {
	hidden := !slices.Contains(d.Options.HiddenCards, key)
	d.SetCardHidden(key, hidden)
	if b, ok := d.QuotaDisplay.Balance[key]; ok {
		d.SetCardHidden(allowance.CardID(b), hidden)
	}
	d.SaveLayout()
}

func (d *Dashboard) OrderedCards() []provider.SubscriptionQuota {
	return d.orderedCards(d.ShowHiddenCards)
}

func (d *Dashboard) orderedCards(showHidden bool) []provider.SubscriptionQuota {
	source := d.QuotaDisplay.Cards
	if source == nil {
		source = d.Quotas
	}
	cards := source
	if !showHidden && len(d.Options.HiddenCards) > 0 && len(d.QuotaDisplay.Balance) > 0 {
		cards = slices.Clone(source)
		for i, q := range cards {
			key := allowance.CardID(q)
			if b, ok := d.QuotaDisplay.Balance[key]; ok && slices.Contains(d.Options.HiddenCards, key) {
				cards[i] = b
			}
		}
		if len(d.Options.CardOrder) == 0 {
			return cards
		}
	} else if len(d.Options.CardOrder) == 0 {
		return slices.Clone(source)
	}
	order := map[string]int{}
	for i, key := range d.Options.CardOrder {
		order[key] = i + 1
	}
	// Rank once per card. Sorting the full account records repeatedly
	// copies large structs and recomputes the same display IDs.
	type position struct{ index, rank int }
	positions := make([]position, len(cards))
	for i := range cards {
		rank := cmp.Or(order[allowance.CardID(cards[i])], len(d.Options.CardOrder)+1)
		positions[i] = position{i, rank}
	}
	slices.SortStableFunc(positions, func(a, b position) int { return a.rank - b.rank })
	sorted := make([]provider.SubscriptionQuota, len(cards))
	for i, pos := range positions {
		sorted[i] = cards[pos.index]
	}
	return sorted
}

func (d *Dashboard) VisibleCards() []provider.SubscriptionQuota {
	query := ""
	if d.Tab == "额度" {
		query = d.QuotaQuery
	}
	return d.visibleCards(d.ShowHiddenCards, query, nil)
}

// The tray follows saved visibility, independently of searches and
// "show hidden" in the main window.
func (d *Dashboard) TrayCards(hiddenProviders []string) []provider.SubscriptionQuota {
	return d.visibleCards(false, "", hiddenProviders)
}

func (d *Dashboard) matchesQuota(q provider.SubscriptionQuota, query string) bool {
	return widgets.Matches(query, d.CardName(q), q.Provider, q.Plan, q.From) ||
		d.Options.RevealAccounts && widgets.Matches(query, q.User, q.Seat)
}

func (d *Dashboard) visibleCards(showHidden bool, query string, hiddenProviders []string) []provider.SubscriptionQuota {
	cards := d.orderedCards(showHidden)
	vis := settings.Settings{UsageWindowsHidden: d.Options.HiddenWindows}
	now := time.Now()
	out := cards[:0]
	for _, q := range cards {
		if slices.Contains(hiddenProviders, q.Provider) {
			continue
		}
		var key string
		if len(d.Options.HiddenCards) > 0 || len(d.QuotaDisplay.Balance) > 0 {
			key = allowance.CardID(q)
		}
		if !showHidden {
			if slices.Contains(d.Options.HiddenCards, key) {
				continue
			}
			q = provider.QuotaRowsShown(q, &vis)
		}
		if b, ok := d.QuotaDisplay.Balance[key]; ok && (showHidden || !slices.Contains(d.Options.HiddenCards, allowance.CardID(b))) {
			q.Balance, q.BalanceParts, q.BalanceSplit = b.Balance, b.BalanceParts, b.BalanceSplit
			q.Estimate = b.Estimate
			q.BalanceTrend, q.SharedBalance, q.MaybeShared = b.BalanceTrend, b.SharedBalance, b.MaybeShared
			if b.CreditsPool != "" {
				q.CreditsPool = b.CreditsPool
			}
		}
		q.Windows = allowance.VisibleWindows(q, now)
		if q.Balance != "" && len(q.Windows) > 0 && provider.BalanceRepeated(q) {
			q.Balance, q.BalanceSplit, q.BalanceTrend = "", nil, nil
		}
		if query != "" && !d.matchesQuota(q, query) {
			continue
		}
		out = append(out, q)
	}
	return out
}

type quotaDrag string

func (d *Dashboard) placeCard(key, target string) {
	if key == target {
		return
	}
	var order []string
	for _, q := range d.OrderedCards() {
		order = append(order, allowance.CardID(q))
	}
	i, j := slices.Index(order, key), slices.Index(order, target)
	if i < 0 || j < 0 {
		return
	}
	order = slices.Delete(order, i, i+1)
	d.Options.CardOrder = slices.Insert(order, j, key)
	d.SaveLayout()
}

func (d *Dashboard) MoveCard(q provider.SubscriptionQuota, by int) {
	list := d.VisibleCards()
	key := allowance.CardID(q)
	i := slices.IndexFunc(list, func(v provider.SubscriptionQuota) bool { return allowance.CardID(v) == key })
	if i >= 0 && i+by >= 0 && i+by < len(list) {
		d.placeCard(key, allowance.CardID(list[i+by]))
	}
}

func (d *Dashboard) cardWindows(m *ui.Menu, q provider.SubscriptionQuota) {
	var groups []string
	for _, original := range d.Quotas {
		if allowance.CardID(q) != allowance.CardID(original) {
			continue
		}
		for _, w := range original.Windows {
			g := cmp.Or(w.Pool, w.Family, w.Name)
			if !w.ModelsOff && g != "" && !slices.Contains(groups, g) {
				groups = append(groups, g)
			}
		}
		break
	}
	if len(groups) < 2 {
		return
	}
	m.Separator()
	visible := 0
	for _, g := range groups {
		if !slices.Contains(d.Options.HiddenWindows, q.Provider+"|"+g) {
			visible++
		}
	}
	for _, g := range groups {
		id := q.Provider + "|" + g
		at := slices.Index(d.Options.HiddenWindows, id)
		if m.Item(i18n.T("显示 " + g)).Checked(at < 0).Disabled(at < 0 && visible == 1).Chosen() {
			if at < 0 {
				d.Options.HiddenWindows = append(d.Options.HiddenWindows, id)
			} else {
				d.Options.HiddenWindows = slices.Delete(d.Options.HiddenWindows, at, at+1)
			}
			d.SaveLayout()
		}
	}
}

func (d *Dashboard) bindCard(q provider.SubscriptionQuota) {
	target := ""
	list := []widgets.NamedValue{{Value: "", Name: "单独显示"}}
	seen := map[string]bool{q.Provider: true}
	for _, v := range d.Quotas {
		if seen[v.Provider] || v.From != "" || d.Options.Bound[v.Provider] != "" {
			continue
		}
		list = append(list, widgets.NamedValue{Value: v.Provider, Name: widgets.Fallback(v.Name, v.Provider)})
		seen[v.Provider] = true
	}
	s := &core.Sheet{Title: "合并额度卡片", Submit: "应用"}
	s.Body = func(c *ui.Context) {
		widgets.Paragraph(c, "将 "+widgets.Fallback(q.Name, q.Provider)+" 的额度显示在所选供应商的卡片中。各账号单独计算用量和重置时间。")
		widgets.SelectValue(c, "目标供应商", target, list, func(v string) { target = v }).FillWidth()
	}
	s.SubmitLocal = func() {
		if target != "" {
			if d.Options.Bound == nil {
				d.Options.Bound = map[string]string{}
			}
			d.Options.Bound[q.Provider] = target
			d.SaveLayout()
		}
		d.Host.PromptSheet(nil)
	}
	d.Host.PromptSheet(s)
}

func (d *Dashboard) quotaGroups(cards []provider.SubscriptionQuota) [][]provider.SubscriptionQuota {
	first := map[string]int{}
	for i, q := range cards {
		if q.From != "" {
			continue
		}
		if _, ok := first[q.Provider]; !ok {
			first[q.Provider] = i
		}
	}
	groups := make([][]provider.SubscriptionQuota, len(cards))
	for i, q := range cards {
		to := d.Options.Bound[q.Provider]
		if idx, ok := first[to]; ok && q.From == "" && to != "" && to != q.Provider && d.Options.Bound[to] == "" {
			groups[idx] = append(groups[idx], q)
		} else {
			groups[i] = slices.Insert(groups[i], 0, q)
		}
	}
	return slices.DeleteFunc(groups, func(group []provider.SubscriptionQuota) bool { return len(group) == 0 })
}

func (d *Dashboard) OpenAllQuotas() {
	d.ShowHiddenCards = false
	d.OpenProviderQuota("")
}

func (d *Dashboard) OpenProviderQuota(id string) {
	d.QuotaQuery = id
	d.FocusQuotaSearch = false
	d.QuotaScroll.Y = 0
	d.QuotaJump = ""
	d.Host.SelectTab("额度")
}

func (d *Dashboard) OpenCard(q provider.SubscriptionQuota) {
	d.QuotaQuery = ""
	delete(d.Options.FoldProviders, allowance.QuotaGroupID(q))
	if parent := d.Options.Bound[q.Provider]; !d.Options.QuotaTable && q.From == "" && parent != "" {
		delete(d.Options.FoldProviders, allowance.QuotaGroupID(provider.SubscriptionQuota{Provider: parent}))
	}
	d.QuotaJump = allowance.CardID(q)
	if d.Options.QuotaTable {
		if d.Options.TableOpen == nil {
			d.Options.TableOpen = map[string]bool{}
		}
		d.Options.TableOpen[allowance.QuotaGroupID(q)] = true
		if d.TableExpanded == nil {
			d.TableExpanded = map[string]bool{}
		}
		d.TableExpanded[d.QuotaJump] = !d.TableAll
	} else {
		if d.Options.CardFolds == nil {
			d.Options.CardFolds = map[string]bool{}
		}
		d.Options.CardFolds[d.QuotaJump] = d.Options.FoldCards
	}
	d.Host.SelectTab("额度")
}

func (d *Dashboard) jumpToCard(b ui.Element, q provider.SubscriptionQuota) {
	if (d.Tab == "额度" || d.Tab == "概览" && d.Options.ExpandQuota) && d.QuotaJump == allowance.CardID(q) {
		b.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
		d.QuotaJump = ""
	}
}

// An API-only provider can have spending without a reported balance.
// Its amounts come from the selected period's gateway breakdown.
func (d *Dashboard) paidProviders() []stats.Group {
	if d.Page == nil || d.Page.Through == nil || d.Page.Query.Period != d.Query.Period {
		return nil
	}
	known := map[string]bool{}
	for _, q := range d.Quotas {
		known[q.Provider] = true
	}
	var spend []stats.Group
	for _, v := range d.Page.Through.Providers {
		if known[v.ID] || v.Calls == 0 || v.ID == "" || d.Tab == "额度" && !widgets.Matches(d.QuotaQuery, v.ID) {
			continue
		}
		spend = append(spend, v)
	}
	return spend
}

func (d *Dashboard) spendRows(c *ui.Context, list []stats.Group) {
	if len(list) == 0 {
		return
	}
	widgets.Row(c, 58).Gap(12).Children(func() {
		widgets.Heading(c, "按量计费")
		widgets.Label(c, widgets.PeriodName(d.Query.Period), 14, widgets.Body)
		ui.Spacer(c)
		widgets.Label(c, "供应商未提供余额", 13, widgets.Body)
	})
	for _, v := range list {
		widgets.Rule(c)
		widgets.TextAction(c, "按量计费 "+v.ID, func() { q := d.Base(); q.Through = true; q.Provider = v.ID; d.Host.Requests(q) }).FillWidth().Height(58).Gap(14).Children(func() {
			widgets.Flex(widgets.Label(c, v.ID, 15, widgets.Ink)).FontWeight(650)
			widgets.Label(c, widgets.Number(v.Calls)+" 次请求", 14, widgets.Body)
			widgets.Label(c, widgets.ShortNum(d.CountTokens(v.Tokens, v.Input, v.Output))+" Token", 14, widgets.Body).Width(128).TextAlign(ui.End)
			cost := widgets.Money(v.Cost, v.ID, -1)
			if v.Unpriced > 0 && v.Cost == 0 {
				cost = "未计价"
			}
			widgets.Label(c, cost, 15, widgets.Ink).Width(98).TextAlign(ui.End)
			widgets.Icon(c, "next", 16, widgets.Body)
		})
	}
}

func quotaStatus(q provider.SubscriptionQuota, now time.Time) string {
	var notes []string
	if q.Off {
		notes = append(notes, "已暂停")
	}
	if q.Plan != "" {
		notes = append(notes, q.Plan)
	}
	if q.From != "" {
		notes = append(notes, q.From)
	}
	if q.Until != nil {
		if q.Until.After(now) {
			suffix := " 到期"
			if q.Renew == "auto" {
				suffix = " 续费"
			}
			notes = append(notes, q.Until.Local().Format("01/02")+suffix)
		} else {
			notes = append(notes, "已到期")
		}
	}
	if q.Resets != nil && q.Resets.Count > 0 {
		notes = append(notes, fmt.Sprintf("重置卡 × %d", q.Resets.Count))
	}
	return strings.Join(notes, "，")
}
