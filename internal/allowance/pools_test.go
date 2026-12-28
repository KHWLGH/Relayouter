package allowance

import (
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

func TestQuotaWorkspaceAndPools(t *testing.T) {
	now := time.Now()
	older, later := now.Add(-time.Hour), now.Add(time.Hour)
	rows := []QuotaRow{
		{Quota: provider.SubscriptionQuota{Provider: "codex", User: "a", CreditsPool: "shared", Balance: "1,272 credits", ReadAt: &now}},
		{Quota: provider.SubscriptionQuota{Provider: "codex", User: "b", CreditsPool: "shared", Balance: "1,300 credits", ReadAt: &older}},
		{Quota: provider.SubscriptionQuota{Provider: "codex", User: "c", Balance: "85 credits"}},
		{Quota: provider.SubscriptionQuota{Provider: "codex", User: "d", Balance: "100 credits", Off: true}},
	}
	if sum := BalanceSum(rows); sum != "1,357 credits" {
		t.Fatalf("workspace counted twice or stale seat won: %q", sum)
	}
	rows[0].Quota.Balance, rows[1].Quota.Balance = "1.2K", "3.1K"
	if BalanceSum(rows[:2]) != "" {
		t.Fatal("summed abbreviated balances")
	}
	for i := range rows {
		rows[i].Quota.Plan = "Team"
		rows[i].Quota.Windows = []provider.QuotaWindow{
			{Name: "weekly", Used: float64(i * 20), ResetsAt: &later},
			{Name: "credits", Amount: float64(10 + i), Limit: float64(50 + i), Unit: "credits"},
			{Name: "5 hours", Pool: "Dev", Used: float64(i * 10)},
		}
	}
	rows[0].Quota.Windows[0].HeldBy = "longer"
	rows[1].Quota.Windows[1].NotReadSince = &older
	rows[2].Quota.Plan = "Max"
	rows[2].Quota.Windows[2].ModelsOff = true
	totals := QuotaTotals(rows, now)
	if len(totals) != 4 || totals[0].samples != 2 || totals[0].held != 1 || totals[0].amount != 120 || totals[0].limit != 200 || totals[0].reset != later {
		t.Fatalf("wrong plan mean or missed hold: %+v", totals)
	}
	if totals[1].samples != 2 || totals[1].amount != 22 || totals[1].limit != 102 || totals[1].stale != 1 {
		t.Fatal("counts were not weighted by their limits")
	}
	if _, text, _, _ := totals[0].Display(false); text != "40.0%" {
		t.Fatal(text)
	}
	q := rows[0].Quota
	stale := now.Add(-6 * time.Hour)
	q.AsOf = &stale
	ws := VisibleWindows(q, now)
	if got := ws[2].LineName(); got != "Dev · 5 hours" || ws[2].NotReadSince == nil || q.Windows[2].NotReadSince != nil {
		t.Fatalf("pool name or expiry: %q", got)
	}
}

func TestQuotaEquivalentWindowsAndExpiry(t *testing.T) {
	now := time.Now()
	tomorrow, week, later := now.Add(24*time.Hour), now.Add(7*24*time.Hour), now.Add(8*24*time.Hour)
	denied := provider.QuotaWindow{Name: "tokens", Period: 86400, Used: 100, ForModels: []string{"A", "B"}}
	estimated := provider.QuotaWindow{Name: "tokens (est.)", Period: 86400, Amount: 100, Limit: 500, ForModels: []string{"b", "a", "B"}}
	rows := []QuotaRow{
		{Quota: provider.SubscriptionQuota{User: "a", Plan: "Team", Windows: []provider.QuotaWindow{denied}}},
		{Quota: provider.SubscriptionQuota{User: "b", Plan: "Team", Windows: []provider.QuotaWindow{estimated}}},
		{Quota: provider.SubscriptionQuota{User: "c", Plan: "Team", Models: []string{"a"}}},
		{Quota: provider.SubscriptionQuota{User: "d", Plan: "Team", Models: []string{"other"}}},
	}
	totals := QuotaTotals(rows, now)
	if len(totals) != 1 || totals[0].Key.name != estimated.Name || totals[0].amount != 120 || totals[0].limit != 200 || totals[0].missing != 1 || rows[1].Quota.Windows[0].Limit != 500 {
		t.Fatalf("same-model refusal and count were combined incorrectly: %+v", totals)
	}
	rows[1].Quota.Plan = "Pro"
	if len(QuotaTotals(rows, now)) > 0 {
		t.Fatal("two single-account plans do not have a combined percentage")
	}
	rows[1].Quota.Plan = "Team"
	rows[0].Quota.Windows = append(rows[0].Quota.Windows, estimated)
	totals = QuotaTotals(rows, now)
	if len(totals) != 1 || totals[0].Key.mode != "count" || totals[0].samples != 2 || totals[0].amount != 200 {
		t.Fatal("joined distinct windows on one account")
	}
	for i, expiry := range []time.Time{week, tomorrow, later, now} {
		rows[i].Quota.Windows = []provider.QuotaWindow{{Name: "余额", Unit: "积分", Limit: 1000, RunsOutAt: &expiry, RunsOut: float64(50 + i)}}
	}
	totals = QuotaTotals(rows, now)
	if len(totals) != 1 || totals[0].Expiring != 101 || totals[0].expires != tomorrow {
		t.Fatal("wrong expiring amount", totals)
	}
}
