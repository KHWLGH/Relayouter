package connections

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestProviderBudgets(t *testing.T) {
	testenv.IsolateAccounts(t)
	localExchangeRate(t)
	p := provider.Provider{ID: "studio", Name: "Studio", Key: "studio-fake-key", Chat: "http://127.0.0.1:1/v1", NoBalanceProbe: true, Models: []string{"sample"}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	s := settings.Defaults()
	s.ModelPrices = map[string]settings.ModelPrice{"studio/sample": {Input: new(1.0), Output: new(2.0), CacheRead: new(0.0), CacheWrite: new(0.0)}}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	initial, err := readSpendLimits(p.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	d := Manager{Runtime: &core.Runtime{Ctx: t.Context()}}
	sheet := d.spendSheet("供应商预算", initial, "", false)
	tt := balanceTester(sheet)
	for _, label := range []string{"统计周期 每周", "预算类型 Token", "计入缓存读取", "输入 Token 上限"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	tt.Type("1.5M")
	if _, err := sheet.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale token budget was accepted", err)
	}

	// A second editor legitimately updates the same week's money cap.
	week := provider.SpendWeek
	draft := initial.draft(week, false)
	draft.amount = "2.50"
	cost, err := draft.parse(false)
	if err != nil {
		t.Fatal(err)
	}
	if err := initial.save(t.Context(), week, false, cost); err != nil {
		t.Fatal(err)
	}
	current, err := readSpendLimits(p.ID, "")
	if err != nil || len(current.limits) != 2 {
		t.Fatal("money replaced token setting", err)
	}
	v := current.draft(week, true)
	if v.amount != "1500000" || !v.cacheReads || v.currency != "tokens" {
		t.Fatal("lost cache policy or exact token count", v)
	}
	key := provider.KeyID(p.Key)
	usage.Append(usage.Record{Time: time.Now(), Agent: "codex", Model: "sample", Provider: p.ID, ProviderKeyID: key, Input: 1_000_000, CacheRead: 500_001, Status: 200})
	var rows []struct {
		provider.SpendCap
		Provider string
		Spent    float64
		Used     int64
		Held     bool
	}
	if err := magpieapi.Local.Call(t.Context(), "usage/spendcaps", nil, nil, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Provider != p.ID || rows[0].Spent != 1 || rows[0].Held || rows[1].Used != 1_500_001 || !rows[1].Held {
		t.Fatalf("incorrect spend or token hold: %+v", rows)
	}
	if err := current.save(t.Context(), week, true, nil); err != nil {
		t.Fatal(err)
	}
	kept, err := readSpendLimits(p.ID, "")
	if err != nil || len(kept.limits) != 1 || kept.limits[0].USD != 2.5 || kept.limits[0].IsTokens() {
		t.Fatal("removing one budget changed the other", err)
	}
	yuan := kept.draft(provider.SpendMonth, false)
	yuan.currency, yuan.amount = "cny", "140"
	limit, err := yuan.parse(false)
	if err != nil {
		t.Fatal(err)
	}
	if err := kept.save(t.Context(), yuan.period, false, limit); err != nil {
		t.Fatal(err)
	}
	after, err := readSpendLimits(p.ID, "")
	monthly := after.current(yuan.period, false)
	if err != nil || monthly == nil || monthly.Rate != 7 || monthly.USD != 20 || monthly.CNY == nil || *monthly.CNY != 140 {
		t.Fatal("yuan budget did not retain its original amount and exchange rate", err)
	}
}

func TestKeySpendLimit(t *testing.T) {
	testenv.IsolateAccounts(t)
	p := provider.Provider{ID: "team", Name: "Team", Key: "sample-studio-01", Keys: []provider.KeyAccount{{Key: "sample-studio-02"}}, Chat: "http://127.0.0.1:1/v1"}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	key := provider.KeyID(p.Keys[0].Key)
	load := func() spendLimits {
		t.Helper()
		limits, err := readSpendLimits(p.ID, key)
		if err != nil {
			t.Fatal(err)
		}
		return limits
	}
	save := func(limits spendLimits, v spendDraft) {
		t.Helper()
		c, err := v.parse(true)
		if err != nil {
			t.Fatal(err)
		}
		if err := limits.save(t.Context(), v.period, false, c); err != nil {
			t.Fatal(err)
		}
	}
	first := load()
	v := first.draft("", false)
	v.period, v.amount, v.custom = provider.SpendMonth, "10.75", true
	v.day, v.clock, v.zone = "31", "08:15", "Asia/Shanghai"
	for _, change := range []func(*spendDraft){
		func(v *spendDraft) { v.day = "32" },
		func(v *spendDraft) { v.clock = "25:30" },
		func(v *spendDraft) { v.zone = "Local" },
		func(v *spendDraft) { v.currency = "tokens" },
		func(v *spendDraft) { v.amount = "NaN" },
	} {
		bad := v
		change(&bad)
		if _, err := bad.parse(true); err == nil {
			t.Fatalf("accepted invalid limit: %+v", bad)
		}
	}
	save(first, v)
	monthly := load()
	if monthly.draft("", false) != v {
		t.Fatal("monthly reset or timezone failed to round-trip")
	}
	d := Manager{Runtime: &core.Runtime{Ctx: t.Context()}}
	form := d.spendSheet("密钥消费上限", monthly, v.period, false)
	tt := balanceTester(form)
	if strings.Contains(strings.Join(tt.Texts(), " "), p.Keys[0].Key) || tt.HasText("Token") || tt.HasText("每周") {
		t.Fatal("unexpected key or provider-only option")
	}
	if err := tt.Click("统计周期 累计"); err != nil {
		t.Fatal(err)
	}
	if _, err := form.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	total := load()
	if len(total.limits) != 1 || total.limits[0].Period != provider.SpendTotal || total.limits[0].Since.IsZero() || total.limits[0].Monthly != nil {
		t.Fatal("cumulative budget inherited a monthly reset")
	}
	v = total.draft("", false)
	v.amount = "45"
	save(total, v)
	updated := load()
	if !updated.limits[0].Since.Equal(total.limits[0].Since) {
		t.Fatal("raising a cap restarted the cumulative period")
	}
	if err := monthly.save(t.Context(), provider.SpendMonth, false, nil); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale removal cleared the newer cap", err)
	}
	if err := updated.save(t.Context(), v.period, false, nil); err != nil {
		t.Fatal(err)
	}
	live := balanceProvider(t, p.ID)
	if len(live.KeySpendCaps) != 0 || live.Key != p.Key || len(live.Keys) != 1 || live.Keys[0].Key != p.Keys[0].Key {
		t.Fatal("removal changed key routing")
	}
}
