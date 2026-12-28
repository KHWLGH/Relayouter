package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func TestResetConfirmationAndReconciliation(t *testing.T) {
	loadDesign()
	received := []string{}
	status := http.StatusGatewayTimeout
	reply := provider.ResetOutcome{}
	old := usageHandler
	t.Cleanup(func() { usageHandler = old })
	usageHandler = func() http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req struct{ Provider, User, Credit string }
			if r.Method != "POST" || r.URL.Path != "/api/usage/codex-reset" || json.NewDecoder(r.Body).Decode(&req) != nil || req.Provider != "codex" || req.User != "sample" {
				t.Fatal("unexpected reset request")
			}
			received = append(received, req.Credit)
			w.WriteHeader(status)
			json.NewEncoder(w).Encode(reply)
		})
	}
	d := fixture()
	expired, valid := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	q := provider.SubscriptionQuota{Provider: "codex", User: "sample", Resets: &provider.ResetCredits{
		Count: 2, Each: []provider.ResetCard{{ID: "a", Until: &valid}, {ID: "b"}},
	}}
	d.confirmReset(q)
	tt := ui.NewTester(d.view, minWidth, minHeight)
	if !tt.HasText("2 张") || !tt.HasText("确认消耗 1 张") {
		t.Fatal("reset confirmation must show the available count and action")
	}
	clickOn(t, tt, "取消")
	if d.dialog != nil || len(received) != 0 {
		t.Fatal("cancelled reset made a request")
	}
	d.confirmReset(q)
	tt.Frame()
	clickOn(t, tt, "选择重置卡")
	clickOn(t, tt, "第 2 张  ·  长期有效")
	form := d.dialog
	msg, err := form.apply(t.Context())
	if err != nil || !strings.Contains(msg, "核实") || !slices.Equal(received, []string{"b"}) {
		t.Fatalf("uncertain reset must lead to verification: %v %s %v", received, msg, err)
	}
	d.dialog = nil
	d.quotaLoading = true
	form.success(msg)
	if d.queuedQuota == nil || d.queuedQuota.User != q.User || !d.awaitingReset(q) {
		t.Fatal("a concurrent cache read dropped the verification")
	}
	d.quotaLoading = false
	d.drainQuotaRefresh()
	for _, s := range []provider.SubscriptionQuota{
		{Provider: "codex", User: q.User, ReadAt: &expired},
		{Provider: "codex", User: q.User, ReadAt: &valid, AsOf: &expired},
		{Provider: "codex", User: q.User, ReadAt: &valid, ReadError: "error"},
		{Provider: "codex", User: "other", ReadAt: &valid},
	} {
		d.reconcileResets([]provider.SubscriptionQuota{s})
		d.confirmReset(q)
		if d.dialog != nil || !d.awaitingReset(q) || len(received) != 1 {
			t.Fatal("unrelated or cached reading enabled another redemption")
		}
	}
	q.ReadAt = &valid
	d.reconcileResets([]provider.SubscriptionQuota{q})
	if d.awaitingReset(q) {
		t.Fatal("a fresh account reading was ignored")
	}
	status = http.StatusOK
	for code, want := range map[string]string{"reset": "已重置 2", "no_credit": "失效", "already_used": "失效", "nothing_to_reset": "保留"} {
		d.confirmReset(q)
		reply = provider.ResetOutcome{Code: code, Windows: 2}
		msg, err = d.dialog.apply(t.Context())
		if err != nil || !strings.Contains(msg, want) || received[len(received)-1] != "a" {
			t.Fatalf("%s: unexpected response %q, %v", code, msg, err)
		}
		d.promptSheet(nil)
	}
	q.Resets.Each = []provider.ResetCard{{ID: "old", Until: &expired}}
	d.confirmReset(q)
	if d.dialog != nil {
		t.Fatal("offered an expired credit")
	}
	q.Resets.Count = 0
	d.confirmReset(q)
	if d.dialog != nil {
		t.Fatal("offered an unavailable credit")
	}
}

func TestQuotaLegend(t *testing.T) {
	now := time.Date(2026, 12, 1, 6, 0, 0, 0, time.Local)
	line := provider.QuotaLine{Name: "5 小时"}
	for i := range 10 {
		at := now.Add(time.Duration(i) * time.Hour)
		reset := now.Add(time.Duration(5+i/5*5) * time.Hour)
		line.Points = append(line.Points, provider.QuotaPoint{At: at, Left: 100 - float64(i%5)*7, ResetsAt: &reset})
	}
	remaining := quotaLegend(line, false, "")
	used := quotaLegend(line, true, "")
	if strings.Contains(remaining, "07:00") || !strings.Contains(remaining, "↻ 重置") || !strings.Contains(remaining, "重置时间  12/01 16:00") ||
		!strings.HasPrefix(remaining, "5 小时  ·  剩余\n12/01 15:00   72.0%") || !strings.Contains(used, "15:00   28.0%") || strings.Count(used, "\n") != 9 {
		t.Fatal(remaining, used)
	}
}

func TestQuotaCycleNavigation(t *testing.T) {
	loadDesign()
	d := fixture()
	card := d.quotas[0]
	id := cardID(card)
	tt := ui.NewTester(d.view, defaultWidth, defaultHeight)
	clickOn(t, tt, "用量 额度")
	clickOn(t, tt, "趋势窗口 "+id+" 5 小时")
	solo := d.quotaPlot(card, time.Now())
	if solo.span.to.Sub(solo.span.from) != 5*time.Hour || d.cardLine[id] != "5 小时" {
		t.Fatal("expected 5h span")
	}
	clickOn(t, tt, "趋势窗口 "+id+" 5 小时")
	both := d.quotaPlot(card, time.Now())
	if both.span.to.Sub(both.span.from) != 7*24*time.Hour || d.cardLine[id] != "" {
		t.Fatal("expected combined weekly span")
	}
	clickOn(t, tt, "prev 额度周期 "+id)
	past := d.quotaPlot(card, time.Now())
	if past.picked != 1 || len(past.lines) != 1 || past.lines[0].Name != "每周" || !tt.HasText("历史周期 · 期末读数") {
		t.Fatalf("wrong historical card: %d lines, picked %d", len(past.lines), past.picked)
	}
	d.quotaScroll.Y = 57
	tt.Frame()
	clickOn(t, tt, "查看账号请求 "+id)
	if d.query.Account != stats.AccountID(card.Provider, card.User) || d.query.Provider != card.Provider || d.query.Since != past.span.from.UnixNano() || d.query.Before != past.span.to.UnixNano() || d.query.Period != usage.All {
		t.Fatalf("wrong account range: %+v", d.query)
	}
	clickOn(t, tt, "后退")
	if d.tab != "额度" || d.quotaScroll.Y != 57 || d.quotaPlot(card, time.Now()).picked != 1 {
		t.Fatal("lost card or scroll on return")
	}
	clickOn(t, tt, "回到本期 "+id)
	if d.quotaPlot(card, time.Now()).historical() {
		t.Fatal("past reading persisted")
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("user1@")
	if cards := d.visibleCards(); len(cards) != 1 || cards[0].Provider != d.quotas[1].Provider {
		t.Fatalf("account search %q", d.quotaQuery)
	}
	tt.Key(0, ui.KeyEscape)
	if d.quotaQuery != "" {
		t.Fatal("search was not cleared")
	}
}

func TestQuotaObservedCycles(t *testing.T) {
	origin := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	end := origin.Add(5 * time.Hour)
	next := end.Add(5 * time.Hour)
	points := []provider.QuotaPoint{
		{At: origin, Start: &origin, ResetsAt: &end, Left: 100},
		{At: origin.Add(time.Hour), Start: &origin, ResetsAt: &end, Left: 65},
		{At: origin.Add(2 * time.Hour), Start: &origin, ResetsAt: &end, Left: 30},
		{At: origin.Add(3 * time.Hour), Start: &origin, ResetsAt: &end, Left: 100},
		{At: origin.Add(4 * time.Hour), Start: &origin, ResetsAt: &end, Left: 75},
		{At: end, Start: &end, ResetsAt: &next, Left: 100},
	}
	cycles := recordWindow(points).cycles
	if len(cycles) != 3 || len(cycles[0].points) != 3 || len(cycles[1].points) != 2 || !cycles[0].to.Equal(points[3].At) || !cycles[1].from.Equal(points[3].At) || !cycles[1].to.Equal(end) {
		t.Fatalf("refill or reset counted twice: %+v", cycles)
	}
	pace := estimatePace(cycles[0], points[2].At)
	if pace.out.IsZero() || !pace.out.Before(points[3].At) || !strings.Contains(pace.text(points[2].At), "耗尽") {
		t.Fatal("expected early exhaustion")
	}
	if got := estimatePace(cycles[1], points[4].At); got.text(points[4].At) != "" {
		t.Fatal("two samples should not be extrapolated")
	}
	w := provider.QuotaWindow{Name: "5 hours", Period: 18000}
	q := provider.SubscriptionQuota{Provider: "foo", User: "Test", Windows: []provider.QuotaWindow{w}}
	d := desktop{quotas: []provider.SubscriptionQuota{q}}
	history := quotaArchive{}
	d.quotaHistory.data = &history
	h := provider.QuotaHistory{Provider: "foo", User: "test", Lines: []provider.QuotaLine{
		{Name: w.Name, Points: points},
		{Name: "former pool", Points: points[:3]},
		{Name: "hidden", Points: points[:3]},
	}}
	history.add(h)
	d.options.HiddenWindows = []string{"foo|hidden"}
	now := end.Add(time.Hour)
	key := cardID(q)
	d.pickCycle(key, d.quotaPlot(q, now), 2)
	old := d.quotaPlot(q, now)
	if old.picked != 2 || len(old.lines) != 2 || !old.span.to.Equal(points[3].At) || len(old.lines[0].Points) != 3 || len(old.lines[1].Points) != 3 {
		t.Fatalf("wrong old window: %+v", old)
	}
	later := next.Add(5 * time.Hour)
	h.Lines[0].Points = append(points, provider.QuotaPoint{At: next, Start: &next, ResetsAt: &later, Left: 95})
	history.add(h)
	expanded := d.quotaPlot(q, next.Add(time.Hour))
	if expanded.picked != 3 || !expanded.span.from.Equal(old.span.from) || !expanded.span.to.Equal(old.span.to) {
		t.Fatal("refresh shifted the chosen cycle")
	}
}

func TestQuotaInlineTrend(t *testing.T) {
	loadDesign()
	for _, size := range [][2]int{{defaultWidth, defaultHeight}, {minWidth, minHeight}} {
		d := fixture()
		q := d.quotas[0]
		key := cardID(q)
		tt := ui.NewTester(d.view, size[0], size[1])
		clickOn(t, tt, "用量 额度")
		clickOn(t, tt, "表格")
		clickOn(t, tt, "额度窗口 "+key+" 5 小时")
		tt.Frame()
		if !d.tableExpanded[key] || d.cardLine[key] != "5 小时" || d.quotaPlot(q, time.Now()).span.to.Sub(d.quotaPlot(q, time.Now()).span.from) != 5*time.Hour {
			t.Fatal("the table did not open the selected short window")
		}
		if _, ok := tt.Find("展开额度 " + key); ok {
			t.Fatal("a duplicate card header appeared under the row")
		}
		clickOn(t, tt, "额度窗口 "+key+" 5 小时")
		if d.cardLine[key] != "" || !d.tableExpanded[key] {
			t.Fatal("the active window did not switch back to all")
		}
		clickOn(t, tt, "额度详情 "+key)
		if d.tableExpanded[key] {
			t.Fatal("the row did not collapse")
		}
	}
}

func TestQuotaReadingGaps(t *testing.T) {
	start := time.Date(2026, 11, 1, 3, 0, 0, 0, time.UTC)
	points := []provider.QuotaPoint{
		{At: start, Left: 85},
		{At: start.Add(time.Hour), Left: 70},
		{At: start.Add(2 * time.Hour), Left: 98},
		{At: start.Add(3 * time.Hour), Left: 94},
	}
	h := recordWindow(points)
	if len(h.cycles) != 2 || h.cycles[0].to.After(points[2].At) || h.cycles[1].from != points[2].At {
		t.Fatal("an allowance without reset deadlines should restart on a refill")
	}
	now := start.Add(4 * time.Hour)
	v := quotaPlot{span: curveRange{from: start, to: now},
		history: &quotaReadings{lines: map[string]*recordedWindow{"a": h, "b": h}}}
	lines := []provider.QuotaLine{{Name: "a", Points: points}, {Name: "b", Points: points}}
	gaps := v.gaps(lines, now)
	if len(gaps) != 2 || gaps[0].from != points[1].At || gaps[0].to != points[2].At || gaps[1].from != points[3].At || gaps[1].to != now {
		t.Fatalf("gaps over resets and live tail %v", gaps)
	}
	v.picked = 1
	if len(v.gaps(lines, now)) != 1 {
		t.Fatal("a past cycle was extended to the present")
	}
}

func TestQuotaTableAndLayout(t *testing.T) {
	now := time.Now()
	reset := now.Add(time.Hour)
	q := provider.SubscriptionQuota{Provider: "p", Name: "Plus", User: "user1", Windows: []provider.QuotaWindow{
		{Name: "5 hours", Period: 18000, ResetsAt: &reset, Used: 20},
		{Name: "5 hours", Pool: "Beta", Period: 18000, ResetsAt: &reset, Used: 40},
	}}
	cards := []provider.SubscriptionQuota{q}
	for i, user := range []string{"user2", "off", "expired", "unknown"} {
		card := q
		card.User = user
		card.Windows = slices.Clone(q.Windows[:1])
		card.Windows[0].Used = 65
		switch i {
		case 1:
			card.Off = true
		case 2:
			card.Windows[0].ResetsAt = &now
		case 3:
			card.Windows[0].NotReadSince = &now
		}
		cards = append(cards, card)
	}
	d := desktop{quotas: cards}
	columns := quotaColumns(cards, 3)
	if len(columns) != 1 || columns[0] != "5 小时" {
		t.Fatal(columns)
	}
	for i, want := range []string{"user1", "user2", "user1"} {
		d.sortQuota(columns[0])
		groups := d.quotaRows(cards, columns, now)
		if len(groups) != 1 || len(groups[0].accounts) != 5 || groups[0].accounts[0].q.User != want {
			t.Fatalf("sort %d failed", i)
		}
		cell := groups[0].cells[0]
		if cell.samples != 2 || cell.share != 58 {
			t.Fatalf("average includes unavailable accounts: %+v", cell)
		}
	}
	if d.quotaSort != "" || len(d.makeQuotaRow(q, columns, now).cells[0].windows) != 2 {
		t.Fatal("lost one of the pools or did not restore order")
	}
	d.options.QuotaUsed = true
	if got := d.quotaRows(cards, columns, now)[0].cells[0].share; got != 53 {
		t.Fatalf("used = %v", got)
	}
	d.prefFile = filepath.Join(t.TempDir(), "window.json")
	key := cardID(q)
	d.moveCard(q, 1)
	d.toggleCard(key)
	d.options.HiddenCards = []string{key}
	d.saveLayout()
	if len(d.visibleCards()) != 4 || d.orderedCards()[1].User != q.User {
		t.Fatal("hide or reorder failed")
	}
	d.showHiddenCards = true
	if len(d.visibleCards()) != 5 {
		t.Fatal("could not restore hidden cards")
	}
	saved, err := os.ReadFile(d.prefFile)
	if err != nil || strings.Contains(string(saved), q.User) || !strings.Contains(string(saved), key) {
		t.Fatal("layout should store opaque ids only")
	}
}

func TestQuotaPlanAndKeyVisibility(t *testing.T) {
	plan := provider.SubscriptionQuota{Provider: "p", User: "same name", Key: "key-a", Plan: "Pro", Windows: []provider.QuotaWindow{
		{Name: "monthly", Amount: 30, Limit: 100, Unit: "USD"}, {Name: "daily", Used: 12},
	}}
	otherPlan := plan
	otherPlan.Key = "key-b"
	key := provider.SubscriptionQuota{Provider: "p", User: plan.User, Key: plan.Key, Balance: "$49"}
	otherKey := key
	otherKey.Key, otherKey.Balance = otherPlan.Key, "$70"
	raw := []provider.SubscriptionQuota{plan, otherPlan, otherKey, key}
	d := desktop{quotas: raw}
	d.quotaDisplay = prepareQuotaCards(raw)
	got := d.visibleCards()
	if len(got) != 2 || got[0].Balance != key.Balance || got[1].Balance != "" || raw[0].Balance != "" || raw[2].Balance != "$70" {
		t.Fatal("wrong fingerprint, duplicated window balance, or source mutation")
	}
	d.options.HiddenWindows = []string{"p|monthly"}
	if got = d.visibleCards(); got[1].Balance != "$70" || len(got[1].Windows) != 1 {
		t.Fatal("hiding a repeating window must restore its balance")
	}
	d.setCardHidden(cardID(key), true)
	if got = d.visibleCards(); got[0].Balance != "" || got[0].Plan != plan.Plan {
		t.Fatal("balance and plan could not be hidden separately")
	}
	d.toggleQuotaVisibility(cardID(plan))
	if len(d.visibleCards()) != 1 || len(d.options.HiddenCards) != 2 {
		t.Fatal("hiding merged card left duplicate preferences or an orphan")
	}
	d.toggleQuotaVisibility(cardID(plan))
	if got = d.visibleCards(); len(got) != 2 || got[0].Balance != "$49" || len(d.options.HiddenCards) != 0 {
		t.Fatal("showing a combined card did not restore both entries")
	}
	d.setCardHidden(cardID(plan), true)
	if got = d.visibleCards(); len(got) != 2 || got[0].Plan != "" || got[0].Balance != "$49" {
		t.Fatal("independently hidden plan hid a visible balance")
	}
	d.restoreQuotaLayout()
	if len(d.options.HiddenWindows) != 0 || len(d.options.HiddenCards) != 0 {
		t.Fatal("restore left hidden entries")
	}
	refreshed := mergeQuotaRefresh(raw, []provider.SubscriptionQuota{plan, otherPlan, otherKey}, &plan)
	if len(refreshed) != 4 || refreshed[3].Balance != key.Balance || refreshed[3].ReadError == "" {
		t.Fatal("refresh lost one of two readings for the same key")
	}
}

func TestQuotaSharedReadingsAndSources(t *testing.T) {
	now := time.Now()
	earlier := now.Add(-time.Minute)
	plan := provider.SubscriptionQuota{Provider: "p", User: "first", Key: "key-a", Windows: []provider.QuotaWindow{{Name: "5 hours", Used: 15}}}
	key := provider.SubscriptionQuota{Provider: "p", User: plan.User, Key: plan.Key, SharedBalance: plan.User, Balance: "$32", ReadAt: &earlier}
	latest := key
	latest.User, latest.Key, latest.Balance, latest.ReadAt = "second", "key-b", "$17", &now
	peer := key
	peer.From, peer.Balance = "peer", "$6"
	raw := []provider.SubscriptionQuota{plan, key, latest, peer}
	d := desktop{quotas: raw}
	d.quotaDisplay = prepareQuotaCards(raw)
	cards := d.visibleCards()
	if len(cards) != 2 || cards[0].Balance != "$17" || cards[1].Balance != "$6" || !strings.Contains(d.cardAccount(cards[0]), "2 个密钥") {
		t.Fatal("shared account should show the latest local balance once")
	}
	if len(d.quotaRows(cards, nil, now)) != 2 || quotaGroupID(plan) == quotaGroupID(peer) {
		t.Fatal("remote group merged into local accounts")
	}
	d.options.TableOpen = map[string]bool{"p": true, quotaGroupID(peer): false}
	if !d.quotaGroupOpen(plan, false) || d.quotaGroupOpen(peer, true) {
		t.Fatal("source choice did not override legacy provider preference")
	}
	for _, mode := range []string{"stale", "failed", "cached", "other provider", "other key"} {
		b := key
		switch mode {
		case "stale":
			b.AsOf = &earlier
		case "failed":
			b.Error = "offline"
		case "cached":
			b.ReadError = "offline"
		case "other provider":
			b.Provider = "other"
		case "other key":
			b.Key = "another"
		}
		if len(prepareQuotaCards([]provider.SubscriptionQuota{plan, b}).cards) != 2 {
			t.Fatalf("merged an unrelated or unavailable balance: %s", mode)
		}
	}
}

func TestQuotaBalanceSum(t *testing.T) {
	raw := []provider.SubscriptionQuota{
		{Provider: "p", User: "a", SharedBalance: "one", Balance: "$31.20"},
		{Provider: "p", User: "b", SharedBalance: "one", Balance: "$31.20"},
		{Provider: "p", User: "c", Balance: "$-2.50"},
	}
	d := &desktop{quotas: raw}
	d.quotaDisplay = prepareQuotaCards(raw)
	groups := d.quotaRows(d.visibleCards(), nil, time.Now())
	if len(groups) != 1 || groups[0].balance != "$28.70" {
		t.Fatal("shared balance counted twice, or missed negative balance")
	}
	a := groups[0].accounts
	a[0].q.Balance = "$1,032.50"
	if got := balanceSum(a); got != "$1,030" {
		t.Fatal(got)
	}
	for _, q := range []provider.SubscriptionQuota{
		{Balance: "$3", AsOf: new(time.Time)}, {Balance: "$3", BalanceTrend: &provider.BalanceTrend{Currency: "¥"}},
		{Balance: "¥22.00"}, {Balance: "$4.00", MaybeShared: true}, {Balance: "$2 · €3"}, {Balance: "$8", ReadError: "stale"}, {Balance: "$3", BalanceParts: []provider.BalancePart{{}}},
	} {
		a[1].q = q
		if got := balanceSum(a); got != "" {
			t.Fatalf("summed incomparable balances: %s", got)
		}
	}
	a[0].q, a[1].q = provider.SubscriptionQuota{Balance: "52%"}, provider.SubscriptionQuota{Balance: "60%"}
	if got := balanceSum(a); got != "" {
		t.Fatal("summed percentage balances", got)
	}
}

func TestQuotaWorkspaceAndPools(t *testing.T) {
	now := time.Now()
	older, later := now.Add(-time.Hour), now.Add(time.Hour)
	rows := []quotaRow{
		{q: provider.SubscriptionQuota{Provider: "codex", User: "a", CreditsPool: "shared", Balance: "1,272 credits", ReadAt: &now}},
		{q: provider.SubscriptionQuota{Provider: "codex", User: "b", CreditsPool: "shared", Balance: "1,300 credits", ReadAt: &older}},
		{q: provider.SubscriptionQuota{Provider: "codex", User: "c", Balance: "85 credits"}},
		{q: provider.SubscriptionQuota{Provider: "codex", User: "d", Balance: "100 credits", Off: true}},
	}
	if sum := balanceSum(rows); sum != "1,357 credits" {
		t.Fatalf("workspace counted twice or stale seat won: %q", sum)
	}
	rows[0].q.Balance, rows[1].q.Balance = "1.2K", "3.1K"
	if balanceSum(rows[:2]) != "" {
		t.Fatal("summed abbreviated balances")
	}
	for i := range rows {
		rows[i].q.Plan = "Team"
		rows[i].q.Windows = []provider.QuotaWindow{
			{Name: "weekly", Used: float64(i * 20), ResetsAt: &later},
			{Name: "credits", Amount: float64(10 + i), Limit: float64(50 + i), Unit: "credits"},
			{Name: "5 hours", Pool: "Dev", Used: float64(i * 10)},
		}
	}
	rows[0].q.Windows[0].HeldBy = "longer"
	rows[1].q.Windows[1].NotReadSince = &older
	rows[2].q.Plan = "Max"
	rows[2].q.Windows[2].ModelsOff = true
	totals := quotaTotals(rows, now)
	if len(totals) != 4 || totals[0].samples != 2 || totals[0].held != 1 || totals[0].amount != 120 || totals[0].limit != 200 || totals[0].reset != later {
		t.Fatalf("wrong plan mean or missed hold: %+v", totals)
	}
	if totals[1].samples != 2 || totals[1].amount != 22 || totals[1].limit != 102 || totals[1].stale != 1 {
		t.Fatal("counts were not weighted by their limits")
	}
	if _, text, _, _ := totals[0].display(false); text != "40.0%" {
		t.Fatal(text)
	}
	q := rows[0].q
	stale := now.Add(-6 * time.Hour)
	q.AsOf = &stale
	ws := visibleWindows(q, now)
	if got := ws[2].LineName(); got != "Dev · 5 hours" || ws[2].NotReadSince == nil || q.Windows[2].NotReadSince != nil {
		t.Fatalf("pool name or expiry: %q", got)
	}
}

func TestQuotaProviderFolds(t *testing.T) {
	loadDesign()
	d := fixture()
	d.tab = "额度"
	q := d.quotas[0]
	second := q
	second.User = "second"
	peer := q
	peer.From = "remote"
	d.quotas = []provider.SubscriptionQuota{q, second, peer}
	panels := d.quotaPanels(d.visibleCards())
	if len(panels) != 2 || len(panels[0].accounts) != 2 || len(panels[1].accounts) != 1 {
		t.Fatal("provider cards crossed sources")
	}
	tt := ui.NewTester(d.view, defaultWidth, defaultHeight)
	key := "供应商额度 " + quotaGroupID(q)
	clickOn(t, tt, key)
	if !d.options.FoldProviders[quotaGroupID(q)] || d.options.FoldProviders[quotaGroupID(peer)] {
		t.Fatal("group folding changed a different origin")
	}
	clickOn(t, tt, "全部折叠")
	if d.anyQuotaOpen() {
		t.Fatal("fold all left accounts open")
	}
	clickOn(t, tt, key)
	if !d.anyQuotaOpen() || d.options.FoldCards != d.options.CardFolds[cardID(q)] {
		t.Fatal("reopening a provider required expanding each account again")
	}
	clickOn(t, tt, "表格")
	d.toggleTableCard(cardID(q))
	tt.Frame()
	clickOn(t, tt, "全部折叠")
	if d.anyQuotaOpen() {
		t.Fatal("partially expanded details did not collapse")
	}
	d.quotaQuery = "second"
	d.foldAllQuotas()
	if d.tableExpanded[cardID(q)] || !d.tableExpanded[cardID(second)] {
		t.Fatal("folding a filtered list changed unrelated rows")
	}
}

func TestQuotaEquivalentWindowsAndExpiry(t *testing.T) {
	now := time.Now()
	tomorrow, week, later := now.Add(24*time.Hour), now.Add(7*24*time.Hour), now.Add(8*24*time.Hour)
	denied := provider.QuotaWindow{Name: "tokens", Period: 86400, Used: 100, ForModels: []string{"A", "B"}}
	estimated := provider.QuotaWindow{Name: "tokens (est.)", Period: 86400, Amount: 100, Limit: 500, ForModels: []string{"b", "a", "B"}}
	rows := []quotaRow{
		{q: provider.SubscriptionQuota{User: "a", Plan: "Team", Windows: []provider.QuotaWindow{denied}}},
		{q: provider.SubscriptionQuota{User: "b", Plan: "Team", Windows: []provider.QuotaWindow{estimated}}},
		{q: provider.SubscriptionQuota{User: "c", Plan: "Team", Models: []string{"a"}}},
		{q: provider.SubscriptionQuota{User: "d", Plan: "Team", Models: []string{"other"}}},
	}
	totals := quotaTotals(rows, now)
	if len(totals) != 1 || totals[0].key.name != estimated.Name || totals[0].amount != 120 || totals[0].limit != 200 || totals[0].missing != 1 || rows[1].q.Windows[0].Limit != 500 {
		t.Fatalf("same-model refusal and count were combined incorrectly: %+v", totals)
	}
	rows[1].q.Plan = "Pro"
	if len(quotaTotals(rows, now)) > 0 {
		t.Fatal("two single-account plans do not have a combined percentage")
	}
	rows[1].q.Plan = "Team"
	rows[0].q.Windows = append(rows[0].q.Windows, estimated)
	totals = quotaTotals(rows, now)
	if len(totals) != 1 || totals[0].key.mode != "count" || totals[0].samples != 2 || totals[0].amount != 200 {
		t.Fatal("joined distinct windows on one account")
	}
	for i, expiry := range []time.Time{week, tomorrow, later, now} {
		rows[i].q.Windows = []provider.QuotaWindow{{Name: "余额", Unit: "积分", Limit: 1000, RunsOutAt: &expiry, RunsOut: float64(50 + i)}}
	}
	totals = quotaTotals(rows, now)
	if len(totals) != 1 || totals[0].expiring != 101 || totals[0].expires != tomorrow {
		t.Fatal("wrong expiring amount", totals)
	}
}

func TestQuotaPercentageAndAttachedCard(t *testing.T) {
	loadDesign()
	d := fixture()
	d.tab = "额度"
	q, linked := d.quotas[0], d.quotas[1]
	key := cardID(q)
	tt := ui.NewTester(d.view, defaultWidth, defaultHeight)
	clickOn(t, tt, "切换额度口径 "+key+" 5 小时")
	if !d.options.QuotaUsed || !tt.HasText("31.0%") || d.cardLine[key] != "" {
		t.Fatal("clicking a percentage should flip the units without selecting a curve")
	}
	clickOn(t, tt, "剩余")
	if d.options.QuotaUsed || !tt.HasText("69.0%") {
		t.Fatal("switch and meter disagree")
	}
	other := q
	other.User = "second"
	d.quotas = []provider.SubscriptionQuota{q, other, linked}
	d.options.Bound = map[string]string{linked.Provider: q.Provider}
	d.foldAllQuotas()
	d.openCard(linked)
	tt.Frame()
	if d.options.FoldProviders[quotaGroupID(q)] || d.quotaJump != "" {
		t.Fatal("attached card did not open its parent group")
	}
	now := time.Now()
	start, end := now.Add(-time.Hour), now.Add(3*time.Hour)
	w := provider.QuotaWindow{StartsAt: &start, ResetsAt: &end}
	if windowElapsed(w, now) != 25 || windowElapsed(w, end) >= 0 || windowElapsed(w, start.Add(-time.Second)) >= 0 {
		t.Fatal("incorrect elapsed progress")
	}
}

func TestQuotaBasisAcrossViews(t *testing.T) {
	loadDesign()
	d := fixture()
	d.options.LayoutChosen = true
	d.inheritLayout(&settings.Settings{QuotaLeft: false})
	if !d.options.QuotaUsed {
		t.Fatal("did not inherit Magpie's percentage preference")
	}
	q := d.quotas[0]
	key := cardID(q)
	tt := ui.NewTester(d.view, minWidth, minHeight)
	clickOn(t, tt, "概览额度口径")
	d.inheritLayout(&settings.Settings{QuotaLeft: false})
	if d.options.QuotaUsed || !tt.HasText("69.0%") {
		t.Fatal("a refresh overwrote the user's percentage preference")
	}
	clickOn(t, tt, "全部额度")
	clickOn(t, tt, "表格")
	clickOn(t, tt, "切换额度口径 "+key+" 5 小时")
	if !d.options.QuotaUsed || d.tableExpanded[key] || d.cardLine[key] != "" {
		t.Fatal("percentage click must not open a table row or switch periods")
	}
	clickOn(t, tt, "额度窗口 "+key+" 5 小时")
	if !d.tableExpanded[key] || !d.options.QuotaUsed {
		t.Fatal("the meter must open the graph without changing the percentage")
	}
}

func TestQuotaRefreshQueue(t *testing.T) {
	d := &desktop{}
	d.quotaLoading = true
	q := provider.SubscriptionQuota{Provider: "p", User: "a"}
	d.fetchQuota(false, nil)
	if d.queuedAll || d.queuedQuota != nil {
		t.Fatal("scheduled reads must not enqueue an account request")
	}
	d.fetchQuota(true, &q)
	d.fetchQuota(true, nil)
	d.fetchQuota(true, nil)
	d.drainQuotaRefresh()
	if !d.queuedAll || d.queuedQuota != &q {
		t.Fatal("refresh during cache read was lost")
	}
	d.quotaLoading = false
	d.drainQuotaRefresh()
	if !d.queuedAll || d.queuedQuota != nil {
		t.Fatal("specific account should be next")
	}
	d.drainQuotaRefresh()
	if d.queuedAll {
		t.Fatal("global refresh should be coalesced")
	}
}

func TestQuotaUnread(t *testing.T) {
	now := time.Date(2026, 12, 30, 23, 30, 0, 0, time.Local)
	if quotaResetClock(now.Add(time.Hour), now) != "明天 00:30" || quotaResetClock(now.Add(48*time.Hour), now) != "01/01 23:30" {
		t.Fatal("incorrect local reset day")
	}
	var cards []provider.SubscriptionQuota
	for _, name := range []string{"ok", "missing", "off", "unrelated", "error", "hidden", "other plan", "stale"} {
		q := provider.SubscriptionQuota{Provider: "p", User: name, Models: []string{"Dev"}, Plan: "team", Windows: []provider.QuotaWindow{{Name: "weekly", Period: 7 * 86400, Used: 33}}}
		w := provider.QuotaWindow{Name: "5h", Period: 18000, ForModels: []string{"dev"}, Used: 30}
		switch name {
		case "ok":
			q.Windows = append(q.Windows, w)
		case "off":
			q.Off = true
		case "unrelated":
			q.Models = []string{"prod"}
		case "error":
			q.Error = "offline"
		case "hidden":
			w.ModelsOff = true
			q.Windows = append(q.Windows, w)
		case "other plan":
			q.Plan = "personal"
		case "stale":
			w.NotReadSince = &now
			q.Windows = append(q.Windows, w)
		}
		cards = append(cards, q)
	}
	d := desktop{}
	cell := d.quotaRows(cards, quotaColumns(cards, 2), now)[0].cells[0]
	if cell.samples != 1 || cell.unread != 2 || cell.share != 70 {
		t.Fatalf("missing reads affected the result: %+v", cell)
	}
}

func TestQuotaUpdates(t *testing.T) {
	now := time.Now()
	q := provider.SubscriptionQuota{Provider: "p", User: "u", Balance: "$20", ReadAt: &now, Actions: []plugin.UsageAction{{}}}
	next := provider.SubscriptionQuota{Provider: q.Provider, User: q.User, Error: "failed"}
	other := provider.SubscriptionQuota{Provider: "p", User: "other", Balance: "$35"}
	old := []provider.SubscriptionQuota{q, other}
	changed := mergeQuotaRefresh(old, []provider.SubscriptionQuota{next}, &q)
	if len(changed) != 2 || changed[0].Balance != q.Balance || changed[0].ReadError == "" || changed[0].AsOf == nil || len(changed[0].Actions) != 0 || changed[1].Balance != other.Balance {
		t.Fatal("failed refresh lost a cached reading or kept stale actions")
	}
	next.Error = ""
	next.Balance = "$19"
	changed = mergeQuotaRefresh(old, []provider.SubscriptionQuota{next}, &q)
	if len(changed[0].Actions) != 1 || old[0].Balance != "$20" {
		t.Fatal("successful single refresh discarded the action or edited its source")
	}
	c := provider.SubscriptionQuota{Provider: "one", Checkins: true, CheckinKey: "eligible"}
	done := c
	done.CheckinKey = "done"
	done.Checkin = &provider.WorkBuddyCheckin{Outcome: provider.CheckinDone, Day: "today"}
	remote := c
	remote.From = "other"
	remote.CheckinKey = "remote"
	disabled := c
	disabled.CheckinKey = "disabled"
	excluded := c
	excluded.CheckinKey = "exclude"
	excludedVendor := c
	excludedVendor.CheckinBy = "plugin:b"
	d := desktop{quotas: []provider.SubscriptionQuota{c, done, remote, excluded, excludedVendor}}
	d.quotaExcluded = []string{"exclude"}
	d.quotaExcludedBy = []string{"plugin:b"}
	d.offCheckins = []provider.SubscriptionQuota{disabled, c}
	if rows := d.dueAccounts("today"); len(rows) != 2 || rows[1].CheckinKey != "disabled" {
		t.Fatalf("unexpected eligible accounts %d", len(rows))
	}
	cap := spendCap{ID: "spend:foo|key|secret", Provider: "foo", SpendCap: provider.SpendCap{USD: 10, Period: "day"}}
	query := cap.query(now)
	if query.Computer != usage.ThisComputer || query.Source != usage.SourceGateway || query.UpstreamKey != stats.SessionID("provider", "secret") || query.Provider != "" || query.Since == 0 {
		t.Fatalf("incorrect budget filters %+v", query)
	}
}
