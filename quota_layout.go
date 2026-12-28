package main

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
	"github.com/yetone/magpie/relayouter/internal/stats"
)

// A plan and its key balance can arrive as two cards. Keep the raw
// readings independent for refresh, check-in and historical estimates.
type quotaPresentation struct {
	cards   []provider.SubscriptionQuota
	balance map[string]provider.SubscriptionQuota
	shared  map[string]int
}

func prepareQuotaCards(raw []provider.SubscriptionQuota) quotaPresentation {
	type source struct{ provider, remote string }
	cards, more := provider.FoldShared(raw)
	layout := quotaPresentation{balance: map[string]provider.SubscriptionQuota{}, shared: map[string]int{}}
	plans := map[source]int{}
	balances := map[source][]int{}
	for i, q := range cards {
		origin := source{q.Provider, q.From}
		switch {
		case len(q.Windows) > 0 && q.Balance == "" && q.Error == "":
			plans[origin]++
		case q.Balance != "" && len(q.Windows) == 0 && q.Plan == "":
			balances[origin] = append(balances[origin], i)
		}
	}
	paired := make([]bool, len(cards))
	for _, q := range cards {
		if len(q.Windows) == 0 || q.Balance != "" || q.Error != "" {
			continue
		}
		origin := source{q.Provider, q.From}
		choices := balances[origin]
		match := -1
		for _, i := range choices {
			b := cards[i]
			if paired[i] || b.Error != "" || b.ReadError != "" || b.AsOf != nil {
				continue
			}
			if q.Key != "" && b.Key != "" {
				if q.Key == b.Key {
					match = i
					break
				}
				continue
			}
			if match < 0 && (q.User != "" && q.User == b.User || q.User == "" && len(choices) == 1 && plans[origin] == 1) {
				match = i
			}
		}
		if match >= 0 {
			key := cardID(q)
			layout.balance[key] = cards[match]
			if more[match] > 0 {
				layout.shared[key] = more[match] + 1
			}
			paired[match] = true
		}
	}
	for i, q := range cards {
		if more[i] > 0 {
			layout.shared[cardID(q)] = more[i] + 1
		}
		if !paired[i] {
			layout.cards = append(layout.cards, q)
		}
	}
	return layout
}

// Start from the layout already in use. Local changes are display-only
// and never reorder gateway routing or write account names to preferences.
func (d *desktop) inheritLayout(set *settings.Settings) {
	if !d.options.QuotaBasisChosen {
		d.options.QuotaUsed = !set.QuotaLeft
	}
	if d.options.LayoutChosen {
		return
	}
	d.options.HiddenCards = nil
	for _, q := range d.quotas {
		if provider.QuotaCardHidden(q, set) {
			d.options.HiddenCards = append(d.options.HiddenCards, cardID(q))
		}
	}
	d.options.HiddenWindows = slices.Clone(set.UsageWindowsHidden)
	d.options.Bound = maps.Clone(set.UsageBound)
	d.options.HiddenAgents = slices.Clone(set.UsageAgentsHidden)
	d.options.CardOrder = nil
	for _, id := range set.UsageOrder {
		for _, q := range d.quotas {
			if q.Provider == id {
				d.options.CardOrder = append(d.options.CardOrder, cardID(q))
			}
		}
	}
}
func (d *desktop) saveLayout() {
	d.options.LayoutChosen = true
	d.savePreferences()
}

// Magpie keeps the plan and balance as separate hidden entries. Hiding a
// combined card affects both. A plan hidden independently still leaves its
// key's balance visible.
func (d *desktop) setCardHidden(key string, hidden bool) {
	at := slices.Index(d.options.HiddenCards, key)
	if hidden && at < 0 {
		d.options.HiddenCards = append(d.options.HiddenCards, key)
	} else if !hidden && at >= 0 {
		d.options.HiddenCards = slices.Delete(d.options.HiddenCards, at, at+1)
	}
}

func (d *desktop) toggleQuotaVisibility(key string) {
	hidden := !slices.Contains(d.options.HiddenCards, key)
	d.setCardHidden(key, hidden)
	if b, ok := d.quotaDisplay.balance[key]; ok {
		d.setCardHidden(cardID(b), hidden)
	}
	d.saveLayout()
}

func (d *desktop) orderedCards() []provider.SubscriptionQuota {
	source := d.quotaDisplay.cards
	if source == nil {
		source = d.quotas
	}
	cards := slices.Clone(source)
	if !d.showHiddenCards && len(d.options.HiddenCards) > 0 {
		for i, q := range cards {
			key := cardID(q)
			if b, ok := d.quotaDisplay.balance[key]; ok && slices.Contains(d.options.HiddenCards, key) {
				cards[i] = b
			}
		}
	}
	if len(d.options.CardOrder) == 0 {
		return cards
	}
	order := map[string]int{}
	for i, key := range d.options.CardOrder {
		order[key] = i + 1
	}
	rank := func(q provider.SubscriptionQuota) int { return cmp.Or(order[cardID(q)], len(d.options.CardOrder)+1) }
	slices.SortStableFunc(cards, func(a, b provider.SubscriptionQuota) int { return rank(a) - rank(b) })
	return cards
}
func (d *desktop) visibleCards() []provider.SubscriptionQuota {
	cards := d.orderedCards()
	vis := settings.Settings{UsageWindowsHidden: d.options.HiddenWindows}
	now := time.Now()
	out := cards[:0]
	for _, q := range cards {
		if d.tab == "额度" && !matches(d.quotaQuery, d.cardName(q), q.Provider, q.Plan, q.From, q.Alias, q.User, q.Seat) {
			continue
		}
		if !d.showHiddenCards {
			if slices.Contains(d.options.HiddenCards, cardID(q)) {
				continue
			}
			q = provider.QuotaRowsShown(q, &vis)
		}
		if b, ok := d.quotaDisplay.balance[cardID(q)]; ok && (d.showHiddenCards || !slices.Contains(d.options.HiddenCards, cardID(b))) {
			q.Balance, q.BalanceParts, q.BalanceSplit = b.Balance, b.BalanceParts, b.BalanceSplit
			q.BalanceTrend, q.SharedBalance, q.MaybeShared = b.BalanceTrend, b.SharedBalance, b.MaybeShared
			if b.CreditsPool != "" {
				q.CreditsPool = b.CreditsPool
			}
		}
		q.Windows = visibleWindows(q, now)
		if q.Balance != "" && len(q.Windows) > 0 && provider.BalanceRepeated(q) {
			q.Balance, q.BalanceSplit, q.BalanceTrend = "", nil, nil
		}
		out = append(out, q)
	}
	return out
}

func visibleWindows(q provider.SubscriptionQuota, now time.Time) []provider.QuotaWindow {
	windows := provider.PooledWindows(q.Windows)
	copied := false
	for i, w := range windows {
		// PooledWindows prefixes the display name. History and the charts
		// both use LineName, which adds that prefix itself.
		name := w.Name
		if w.Pool != "" && w.Model == "" {
			name = strings.TrimPrefix(name, w.Pool+" · ")
		}
		var expired time.Time
		if q.AsOf != nil && w.ResetsAt == nil && w.NotReadSince == nil && w.Balance == nil && !w.Text && !w.Unlimited {
			if span := w.Length(); span > 0 && now.Sub(*q.AsOf) >= span {
				expired = q.AsOf.Add(span)
			}
		}
		if name == w.Name && expired.IsZero() {
			continue
		}
		if !copied {
			windows = slices.Clone(windows)
			copied = true
		}
		windows[i].Name = name
		if !expired.IsZero() {
			windows[i].NotReadSince = &expired
		}
	}
	return windows
}

type quotaDrag string

func (d *desktop) placeCard(key, target string) {
	if key == target {
		return
	}
	var order []string
	for _, q := range d.orderedCards() {
		order = append(order, cardID(q))
	}
	i, j := slices.Index(order, key), slices.Index(order, target)
	if i < 0 || j < 0 {
		return
	}
	order = slices.Delete(order, i, i+1)
	d.options.CardOrder = slices.Insert(order, j, key)
	d.saveLayout()
}
func (d *desktop) moveCard(q provider.SubscriptionQuota, by int) {
	list := d.visibleCards()
	key := cardID(q)
	i := slices.IndexFunc(list, func(v provider.SubscriptionQuota) bool { return cardID(v) == key })
	if i >= 0 && i+by >= 0 && i+by < len(list) {
		d.placeCard(key, cardID(list[i+by]))
	}
}
func (d *desktop) cardWindows(m *ui.Menu, q provider.SubscriptionQuota) {
	var groups []string
	for _, original := range d.quotas {
		if cardID(q) != cardID(original) {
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
		if !slices.Contains(d.options.HiddenWindows, q.Provider+"|"+g) {
			visible++
		}
	}
	for _, g := range groups {
		id := q.Provider + "|" + g
		at := slices.Index(d.options.HiddenWindows, id)
		if m.Item("显示 " + g).Checked(at < 0).Disabled(at < 0 && visible == 1).Chosen() {
			if at < 0 {
				d.options.HiddenWindows = append(d.options.HiddenWindows, id)
			} else {
				d.options.HiddenWindows = slices.Delete(d.options.HiddenWindows, at, at+1)
			}
			d.saveLayout()
		}
	}
}

func (d *desktop) bindCard(q provider.SubscriptionQuota) {
	target := ""
	list := []namedValue{{"", "单独显示"}}
	seen := map[string]bool{q.Provider: true}
	for _, v := range d.quotas {
		if seen[v.Provider] || v.From != "" || d.options.Bound[v.Provider] != "" {
			continue
		}
		list = append(list, namedValue{v.Provider, fallback(v.Name, v.Provider)})
		seen[v.Provider] = true
	}
	s := &sheet{title: "合并额度卡片", submit: "应用"}
	s.body = func(c *ui.Context) {
		paragraph(c, "将 "+fallback(q.Name, q.Provider)+" 的额度显示在所选供应商的卡片中。各账号单独计算用量和重置时间。")
		selectValue(c, "目标供应商", target, list, func(v string) { target = v }).FillWidth()
	}
	s.submitLocal = func() {
		if target != "" {
			if d.options.Bound == nil {
				d.options.Bound = map[string]string{}
			}
			d.options.Bound[q.Provider] = target
			d.saveLayout()
		}
		d.promptSheet(nil)
	}
	d.promptSheet(s)
}

func (d *desktop) quotaGroups(cards []provider.SubscriptionQuota) [][]provider.SubscriptionQuota {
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
		to := d.options.Bound[q.Provider]
		if idx, ok := first[to]; ok && q.From == "" && to != "" && to != q.Provider && d.options.Bound[to] == "" {
			groups[idx] = append(groups[idx], q)
		} else {
			groups[i] = slices.Insert(groups[i], 0, q)
		}
	}
	return slices.DeleteFunc(groups, func(group []provider.SubscriptionQuota) bool { return len(group) == 0 })
}

func (d *desktop) openCard(q provider.SubscriptionQuota) {
	d.quotaQuery = ""
	delete(d.options.FoldProviders, quotaGroupID(q))
	if parent := d.options.Bound[q.Provider]; !d.options.QuotaTable && q.From == "" && parent != "" {
		delete(d.options.FoldProviders, quotaGroupID(provider.SubscriptionQuota{Provider: parent}))
	}
	d.quotaJump = cardID(q)
	if d.options.QuotaTable {
		if d.options.TableOpen == nil {
			d.options.TableOpen = map[string]bool{}
		}
		d.options.TableOpen[quotaGroupID(q)] = true
		if d.tableExpanded == nil {
			d.tableExpanded = map[string]bool{}
		}
		d.tableExpanded[d.quotaJump] = !d.tableAll
	} else {
		if d.options.CardFolds == nil {
			d.options.CardFolds = map[string]bool{}
		}
		d.options.CardFolds[d.quotaJump] = d.options.FoldCards
	}
	d.selectTab("额度")
}
func (d *desktop) jumpToCard(b ui.Element, q provider.SubscriptionQuota) {
	if (d.tab == "额度" || d.tab == "概览" && d.options.ExpandQuota) && d.quotaJump == cardID(q) {
		b.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
		d.quotaJump = ""
	}
}

// An API-only provider can have spending without a reported balance.
// Its amounts come from the selected period's gateway breakdown.
func (d *desktop) paidProviders() []stats.Group {
	if d.page == nil || d.page.Through == nil || d.page.Query.Period != d.query.Period {
		return nil
	}
	known := map[string]bool{}
	for _, q := range d.quotas {
		known[q.Provider] = true
	}
	var spend []stats.Group
	for _, v := range d.page.Through.Providers {
		if known[v.ID] || v.Calls == 0 || v.ID == "" || d.tab == "额度" && !matches(d.quotaQuery, v.ID) {
			continue
		}
		spend = append(spend, v)
	}
	return spend
}
func (d *desktop) spendRows(c *ui.Context, list []stats.Group) {
	if len(list) == 0 {
		return
	}
	row(c, 58).Gap(12).Children(func() {
		heading(c, "按量计费")
		label(c, periodName(d.query.Period), 14, body)
		ui.Spacer(c)
		label(c, "供应商未提供余额", 13, body)
	})
	for _, v := range list {
		rule(c)
		action(c, "按量计费 "+v.ID, func() { q := d.base(); q.Through = true; q.Provider = v.ID; d.requests(q) }).FillWidth().Height(58).Gap(14).Children(func() {
			flex(label(c, v.ID, 15, ink)).FontWeight(650)
			label(c, number(v.Calls)+" 次请求", 14, body)
			label(c, shortNum(d.countTokens(v.Tokens, v.Input, v.Output))+" Token", 14, body).Width(128).TextAlign(ui.End)
			cost := money(v.Cost, v.ID, -1)
			if v.Unpriced > 0 && v.Cost == 0 {
				cost = "未计价"
			}
			label(c, cost, 15, ink).Width(98).TextAlign(ui.End)
			icon(c, "next", 16, body)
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
	return strings.Join(notes, " · ")
}
