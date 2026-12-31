package quota

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func TestWarmOnlyIdleAccount(t *testing.T) {
	now := time.Now()
	end := now.Add(5 * time.Hour)
	q := provider.SubscriptionQuota{Provider: "codex", User: "Test", Windows: []provider.QuotaWindow{{Name: "5 hours", ResetsAt: &end}}}
	d := Dashboard{warmAccounts: map[string][]string{"codex": {"test"}, "claude": {"test"}}}
	if !d.canWarm(q, now) {
		t.Fatal("idle window missing")
	}
	d.warmed = map[quotaAccount]time.Time{resetAccount(q): now}
	if d.canWarm(q, now.Add(time.Minute)) {
		t.Fatal("warm-up permitted twice")
	}
	d.warmed = nil
	q.Windows[0].Used = 3
	if d.canWarm(q, now) {
		t.Fatal("running account offered warm-up")
	}
	end = now.Add(-time.Minute)
	if !d.canWarm(q, now) {
		t.Fatal("expired window treated as running")
	}
	q.Windows = nil
	if d.canWarm(q, now) {
		t.Fatal("plan without a five-hour window offered warm-up")
	}
	q.Provider = "claude"
	if !d.canWarm(q, now) {
		t.Fatal("unread local Claude account missing warm-up")
	}
	q.From = "other-device"
	if d.canWarm(q, now) {
		t.Fatal("remote account offered local warm-up")
	}
}

func TestQuotaLegend(t *testing.T) {
	if windowCaption("Beta · 5 hours") != "Beta（5 小时）" || windowCaption("Demo 7 days") != "Demo 7 days" {
		t.Fatal("duration captions must preserve pool and model names")
	}
	now := time.Date(2026, 12, 1, 6, 0, 0, 0, time.Local)
	line := provider.QuotaLine{Name: "5 小时"}
	for i := range 10 {
		at := now.Add(time.Duration(i) * time.Hour)
		reset := now.Add(time.Duration(5+i/5*5) * time.Hour)
		line.Points = append(line.Points, provider.QuotaPoint{At: at, Left: 100 - float64(i%5)*7, ResetsAt: &reset})
	}
	remaining := quotaLegend(line, "")
	if strings.Contains(remaining, "07:00") || !strings.Contains(remaining, "↻ 重置") || !strings.Contains(remaining, "重置时间  12/01 16:00") ||
		!strings.HasPrefix(remaining, "5 小时剩余额度\n12/01 15:00   72.0%") || strings.Count(remaining, "\n") != 9 {
		t.Fatal(remaining)
	}
	window := provider.QuotaWindow{Pool: "Dev", Name: "5 小时"}
	line.Name = window.LineName()
	if !strings.HasPrefix(quotaLegend(line, ""), "Dev（5 小时）剩余额度") || line.Name != "Dev · 5 小时" {
		t.Fatal("pooled quota labels must keep Magpie's original history key")
	}
	if balanceLabel("$1.00 · ¥2.00") != "$1.00，¥2.00" {
		t.Fatal("multi-currency display lost a balance")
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
	if len(cycles) != 3 || len(cycles[0].points) != 3 || len(cycles[1].points) != 2 || !cycles[0].To.Equal(points[3].At) || !cycles[1].From.Equal(points[3].At) || !cycles[1].To.Equal(end) {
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
	d := &Dashboard{Runtime: &core.Runtime{}}
	d.Quotas = []provider.SubscriptionQuota{q}
	history := QuotaArchive{}
	d.QuotaHistory.Data = &history
	h := provider.QuotaHistory{Provider: "foo", User: "test", Lines: []provider.QuotaLine{
		{Name: w.Name, Points: points},
		{Name: "former pool", Points: points[:3]},
		{Name: "hidden", Points: points[:3]},
	}}
	history.Add(h)
	d.Options.HiddenWindows = []string{"foo|hidden"}
	now := end.Add(time.Hour)
	key := allowance.CardID(q)
	d.PickCycle(key, d.QuotaPlot(q, now), 2)
	old := d.QuotaPlot(q, now)
	if old.Picked != 2 || len(old.Lines) != 2 || !old.Span.To.Equal(points[3].At) || len(old.Lines[0].Points) != 3 || len(old.Lines[1].Points) != 3 {
		t.Fatalf("wrong old window: %+v", old)
	}
	later := next.Add(5 * time.Hour)
	h.Lines[0].Points = append(points, provider.QuotaPoint{At: next, Start: &next, ResetsAt: &later, Left: 95})
	history.Add(h)
	expanded := d.QuotaPlot(q, next.Add(time.Hour))
	if expanded.Picked != 3 || !expanded.Span.From.Equal(old.Span.From) || !expanded.Span.To.Equal(old.Span.To) {
		t.Fatal("refresh shifted the chosen cycle")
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
	if len(h.cycles) != 2 || h.cycles[0].To.After(points[2].At) || h.cycles[1].From != points[2].At {
		t.Fatal("an allowance without reset deadlines should restart on a refill")
	}
	now := start.Add(4 * time.Hour)
	v := quotaPlot{Span: curveRange{From: start, To: now},
		history: &quotaReadings{lines: map[string]*recordedWindow{"a": h, "b": h}}}
	lines := []provider.QuotaLine{{Name: "a", Points: points}, {Name: "b", Points: points}}
	gaps := v.gaps(lines, now)
	if len(gaps) != 2 || gaps[0].From != points[1].At || gaps[0].To != points[2].At || gaps[1].From != points[3].At || gaps[1].To != now {
		t.Fatalf("gaps over resets and live tail %v", gaps)
	}
	v.Picked = 1
	if len(v.gaps(lines, now)) != 1 {
		t.Fatal("a past cycle was extended to the present")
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
	d := &Dashboard{Runtime: &core.Runtime{}}
	d.Quotas = raw
	d.QuotaDisplay = allowance.PrepareQuotaCards(raw)
	cards := d.VisibleCards()
	if len(cards) != 2 || cards[0].Balance != "$17" || cards[1].Balance != "$6" || !strings.Contains(d.cardAccount(cards[0]), "2 个密钥") {
		t.Fatal("shared account should show the latest local balance once")
	}
	if len(d.QuotaRows(cards, nil, now)) != 2 || allowance.QuotaGroupID(plan) == allowance.QuotaGroupID(peer) {
		t.Fatal("remote group merged into local accounts")
	}
	d.Options.TableOpen = map[string]bool{"p": true, allowance.QuotaGroupID(peer): false}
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
		if len(allowance.PrepareQuotaCards([]provider.SubscriptionQuota{plan, b}).Cards) != 2 {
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
	d := &Dashboard{Runtime: &core.Runtime{}}
	d.Quotas = raw
	d.QuotaDisplay = allowance.PrepareQuotaCards(raw)
	groups := d.QuotaRows(d.VisibleCards(), nil, time.Now())
	if len(groups) != 1 || groups[0].balance != "$28.70" {
		t.Fatal("shared balance counted twice, or missed negative balance")
	}
	a := groups[0].Accounts
	a[0].Quota.Balance = "$1,032.50"
	if got := allowance.BalanceSum(a); got != "$1,030" {
		t.Fatal(got)
	}
	for _, q := range []provider.SubscriptionQuota{
		{Balance: "$3", AsOf: new(time.Time)}, {Balance: "$3", BalanceTrend: &provider.BalanceTrend{Currency: "¥"}},
		{Balance: "¥22.00"}, {Balance: "$4.00", MaybeShared: true}, {Balance: "$2 · €3"}, {Balance: "$8", ReadError: "stale"}, {Balance: "$3", BalanceParts: []provider.BalancePart{{}}},
	} {
		a[1].Quota = q
		if got := allowance.BalanceSum(a); got != "" {
			t.Fatalf("summed incomparable balances: %s", got)
		}
	}
	a[0].Quota, a[1].Quota = provider.SubscriptionQuota{Balance: "52%"}, provider.SubscriptionQuota{Balance: "60%"}
	if got := allowance.BalanceSum(a); got != "" {
		t.Fatal("summed percentage balances", got)
	}
}

func TestQuotaRefreshQueue(t *testing.T) {
	d := &Dashboard{Runtime: &core.Runtime{}}
	d.QuotaLoading = true
	q := provider.SubscriptionQuota{Provider: "p", User: "a"}
	d.FetchQuota(false, nil)
	if d.queuedAll || len(d.pending) != 0 {
		t.Fatal("scheduled reads must not enqueue an account request")
	}
	d.FetchQuota(true, &q)
	second := provider.SubscriptionQuota{Provider: "p", User: "b"}
	d.FetchQuota(true, &second)
	d.FetchQuota(true, &provider.SubscriptionQuota{Provider: "p", User: "A"})
	if len(d.pending) != 2 || d.RefreshStatus(&second) != "等待刷新" {
		t.Fatal("repeated clicks must coalesce without losing a different account")
	}
	d.FetchQuota(true, nil)
	d.FetchQuota(true, nil)
	d.DrainQuotaRefresh()
	if !d.queuedAll || len(d.pending) != 2 || d.pending[0] != &q {
		t.Fatal("refresh during cache read was lost")
	}
	d.QuotaLoading = false
	d.DrainQuotaRefresh()
	if !d.queuedAll || len(d.pending) != 1 || d.pending[0] != &second {
		t.Fatal("specific accounts should be refreshed in order")
	}
	d.DrainQuotaRefresh()
	if !d.queuedAll || len(d.pending) != 0 {
		t.Fatal("global refresh should follow the individual requests")
	}
	d.DrainQuotaRefresh()
	if d.queuedAll {
		t.Fatal("global refresh should be coalesced")
	}
	d.QuotaLoading, d.activeAll = true, true
	d.FetchQuota(true, nil)
	d.FetchQuota(true, &q)
	if d.queuedAll || len(d.pending) != 0 || d.RefreshStatus(&q) != "正在刷新…" {
		t.Fatal("clicks during an all-account refresh must not start another round")
	}
	d.resetSince = map[quotaAccount]time.Time{resetAccount(q): time.Now()}
	d.FetchQuota(true, &q)
	if len(d.pending) != 1 {
		t.Fatal("a reset needs a reading started after the operation")
	}
	d.InvalidateQuota()
	if len(d.pending) != 0 || d.activeAll || !d.QuotaLoading {
		t.Fatal("invalidating the account list must discard stale targets but keep the worker lock")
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
	d := &Dashboard{Runtime: &core.Runtime{}}
	cell := d.QuotaRows(cards, allowance.QuotaColumns(cards, 2), now)[0].Cells[0]
	if cell.Samples != 1 || cell.Unread != 2 || cell.Share != 70 {
		t.Fatalf("missing reads affected the result: %+v", cell)
	}
}

func TestQuotaUpdates(t *testing.T) {
	now := time.Now()
	q := provider.SubscriptionQuota{Provider: "p", User: "u", Balance: "$20", ReadAt: &now, Actions: []plugin.UsageAction{{}}}
	next := provider.SubscriptionQuota{Provider: q.Provider, User: q.User, Error: "failed"}
	other := provider.SubscriptionQuota{Provider: "p", User: "other", Balance: "$35"}
	old := []provider.SubscriptionQuota{q, other}
	changed := allowance.MergeQuotaRefresh(old, []provider.SubscriptionQuota{next}, &q, false)
	if len(changed) != 2 || changed[0].Balance != q.Balance || changed[0].ReadError == "" || changed[0].AsOf == nil || len(changed[0].Actions) != 0 || changed[1].Balance != other.Balance {
		t.Fatal("failed refresh lost a cached reading or kept stale actions")
	}
	next.Error = ""
	next.Balance = "$19"
	changed = allowance.MergeQuotaRefresh(old, []provider.SubscriptionQuota{next}, &q, false)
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
	d := &Dashboard{Runtime: &core.Runtime{}}
	d.Quotas = []provider.SubscriptionQuota{c, done, remote, excluded, excludedVendor}
	d.quotaExcluded = []string{"exclude"}
	d.quotaExcludedBy = []string{"plugin:b"}
	d.offCheckins = []provider.SubscriptionQuota{disabled, c}
	if rows := d.dueAccounts("today"); len(rows) != 2 || rows[1].CheckinKey != "disabled" {
		t.Fatalf("unexpected eligible accounts %d", len(rows))
	}
	cap := SpendCap{ID: "spend:foo|key|secret", Provider: "foo", SpendCap: provider.SpendCap{USD: 10, Period: "day"}}
	query := cap.query(now)
	if query.Computer != usage.ThisComputer || query.Source != usage.SourceGateway || query.UpstreamKey != stats.SessionID("provider", "secret") || query.Provider != "" || query.Since == 0 {
		t.Fatalf("incorrect budget filters %+v", query)
	}
}
