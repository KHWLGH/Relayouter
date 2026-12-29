package quota

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestQuotaSearchVisibleAccount(t *testing.T) {
	q := provider.SubscriptionQuota{
		Provider: "vendor-id", Name: "Studio", Plan: "Plus", From: "Office",
		User: "hidden@example.test", Seat: "internal-seat", Alias: "Work", Named: true,
	}
	d := &Dashboard{Runtime: &core.Runtime{}, Quotas: []provider.SubscriptionQuota{q}}
	d.Tab = "额度"
	check := func(query string, want bool) {
		t.Helper()
		d.QuotaQuery = query
		if got := len(d.VisibleCards()) > 0; got != want {
			t.Errorf("query %q matched = %v, want %v", query, got, want)
		}
	}
	for _, text := range []string{"vendor-id", "studio", "plus", "office", "work"} {
		check(text, true)
	}
	check("hidden@", false)
	check(q.Seat, false)
	d.Quotas[0].Named = false
	check(q.Alias, false)
	check(widgets.OpaqueName(allowance.CardID(q)), true)
	d.Quotas[0].Named, d.Quotas[0].Alias = true, ""
	check("hidden@", false)
	d.Quotas[0] = q
	d.Options.RevealAccounts = true
	check(q.User, true)
	check(q.Seat, true)
	check(q.Alias, true)
}

func quotaBox(t *testing.T, tt *ui.Tester, text string) ui.Rect {
	t.Helper()
	box, ok := tt.Find(text)
	if !ok {
		t.Fatalf("missing %q in %v", text, tt.Texts())
	}
	return box
}

func TestQuotaMixedTableColumns(t *testing.T) {
	widgets.LoadDesign()
	now := time.Now().In(widgets.DisplayZone())
	planAt := time.Date(now.Year(), now.Month(), now.Day(), 9, 13, 0, 0, now.Location())
	keyAt, cached := planAt.Add(-time.Hour), planAt.Add(-2*time.Hour)
	plan := provider.SubscriptionQuota{Provider: "openai", User: "first", Name: "ChatGPT", Plan: "Plus", ReadAt: &planAt}
	windows := []provider.QuotaWindow{{Name: "5 小时", Period: 18000, Used: 40}, {Name: "每周", Period: 604800, Used: 70}}
	for _, tc := range []struct{ width, periods int }{{536, 0}, {536, 1}, {536, 2}, {626, 2}, {1100, 2}} {
		plan.Windows = windows[:tc.periods]
		cards := []provider.SubscriptionQuota{
			{Provider: "openai", User: "first", Balance: "$25.13", ReadAt: &keyAt},
			{Provider: "studio", User: "a", Alias: "研发", Named: true, SharedBalance: "a", Balance: "$1,062.50", ReadAt: &planAt},
			{Provider: "studio", User: "b", SharedBalance: "a", Balance: "$1,062.50", ReadAt: &planAt},
			{Provider: "studio", User: "c", Balance: "$20.00", ReadAt: &planAt},
			{Provider: "lab", Balance: "¥12.34", AsOf: &cached, ReadAt: &planAt},
		}
		if tc.periods > 0 {
			cards = append(cards, plan)
		}
		d := &Dashboard{Runtime: &core.Runtime{}, Quotas: cards, QuotaDisplay: allowance.PrepareQuotaCards(cards)}
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			ui.Column(c).Fill().Font(widgets.Tokens.Font.En).Children(func() {
				d.quotaTable(c, d.VisibleCards(), float32(tc.width))
			})
		}, tc.width, 600)
		box := func(label string) ui.Rect { return quotaBox(t, tt, label) }
		balance, last := box("余额"), box("上次读取")
		for _, value := range []string{"$25.13", "$1,062.50", "$1,082.5", "¥12.34"} {
			if b := box(value); b.X != balance.X || b.X+b.W > box("操作").X {
				t.Fatalf("%+v: %s at %v outside balance column %v", tc, value, b, balance)
			}
		}
		for _, at := range []time.Time{cached, keyAt, planAt} {
			if b := box(widgets.SessionLast(at)); b.X != last.X {
				t.Fatalf("%+v: timestamp at %v, header at %v", tc, b, last)
			}
		}
		if box("2 个密钥共享").W < 75 {
			t.Fatalf("%+v: shared key count clipped", tc)
		}
		if tc.periods == 0 {
			continue
		}
		box("Plus")
		box(d.cardAccount(plan))
		for _, w := range plan.Windows {
			header := box("按" + allowance.WindowColumn(w) + "排序")
			cell := box("额度窗口 " + allowance.CardID(plan) + " " + w.LineName())
			if cell.X != header.X || cell.X+cell.W >= balance.X {
				t.Fatalf("%+v: window at %v, header %v, balance %v", tc, cell, header, balance)
			}
		}
		for _, arrow := range []string{"↓", "↑", ""} {
			if err := tt.Click("按5 小时排序"); err != nil {
				t.Fatal(err)
			}
			if arrow == "" {
				if d.QuotaSort != "" {
					t.Fatal("third click did not restore the original order")
				}
			} else if !tt.HasText(arrow) || box("ChatGPT").Y >= box("$1,062.50").Y {
				t.Fatal("missing period readings must stay last in both directions")
			}
		}
	}
}

func TestQuotaBudgetColumns(t *testing.T) {
	widgets.LoadDesign()
	caps := []SpendCap{
		{ID: "spend:a|budget|month", Provider: "a", Name: "Studio", SpendCap: provider.SpendCap{USD: 120, Period: "month"}, Spent: 68.4},
		{ID: "spend:b|key|k", Provider: "b", Name: "Lab", Key: "Test", SpendCap: provider.SpendCap{Tokens: 400000, Period: "day"}, Used: 80000},
	}
	d := &Dashboard{Runtime: &core.Runtime{}}
	d.Budgets.Data, d.Options.RevealAccounts = &caps, true
	for _, width := range []int{536, 626, 1100} {
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			ui.Column(c).Fill().Font(widgets.Tokens.Font.En).Children(func() { d.budgetRows(c) })
		}, width, 320)
		box := func(label string) ui.Rect { return quotaBox(t, tt, label) }
		for i, name := range []string{"Studio", "Lab · Test"} {
			value, _ := caps[i].amount()
			edit := box([]string{"编辑供应商预算", "编辑密钥消费上限"}[i])
			action := box("操作")
			if box(name).X != box("预算与密钥限额").X || box(value).X != box("已用 / 上限").X ||
				edit.X < action.X || edit.X+edit.W != action.X+action.W {
				t.Fatalf("width %d, %s: name %v, value %v, edit %v, headers %v %v %v", width, name,
					box(name), box(value), edit, box("预算与密钥限额"), box("已用 / 上限"), action)
			}
		}
	}
}
