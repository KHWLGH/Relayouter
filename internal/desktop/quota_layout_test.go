package desktop

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestQuotaHistoryAlwaysShowsRemaining(t *testing.T) {
	widgets.LoadDesign()
	d := mixedQuotaFixture()
	tt := ui.NewTester(d.view, 1004, 618)
	plot, ok := tt.Find("额度图 " + allowance.CardID(d.Quotas[0]))
	if !ok || !tt.HasText("44.0%") || !tt.HasText("剩余 56.0%") {
		t.Fatal("expected 44% spent and 56% left on the chart")
	}
	before := tt.Image()
	clickOn(t, tt, "剩余")
	if _, ok := tt.Find("56.0%"); !ok || !tt.HasText("剩余 56.0%") {
		t.Fatal("the meter did not switch to remaining allowance")
	}
	after := tt.Image()
	for y := int(plot.Y); y < int(plot.Y+plot.H); y++ {
		start := before.PixOffset(int(plot.X), y)
		end := before.PixOffset(int(plot.X+plot.W), y)
		if !bytes.Equal(before.Pix[start:end], after.Pix[start:end]) {
			t.Fatalf("switching the meter changed the curve or reference line at y=%d", y)
		}
	}
}

func TestBalanceCardsStackBesidePlan(t *testing.T) {
	widgets.LoadDesign()
	d := mixedQuotaFixture()
	for _, width := range []int{defaultWidth, 1004, 1440} {
		d.expandRail = width >= 1004
		tt := ui.NewTester(d.view, width, 760)
		find := func(prefix string, index int) ui.Rect {
			t.Helper()
			r, ok := tt.Find(prefix + allowance.CardID(d.Quotas[index]))
			if !ok {
				t.Fatalf("%s missing at width %d for card %d", prefix, width, index)
			}
			return r
		}
		first, second, third := find("展开额度 ", 0), find("展开额度 ", 1), find("展开额度 ", 2)
		footer := find("额度明细 ", 1)
		if first.Y != second.Y || second.X <= first.X || footer.Y-second.Y > 90 {
			t.Errorf("width %d: balance stretched: %v %v %v", width, first, second, footer)
		}
		if width == 1440 {
			if third.X <= second.X || third.Y != second.Y {
				t.Errorf("three-column layout: %v %v %v", first, second, third)
			}
			continue
		}
		if third.X != second.X || third.Y <= footer.Y+footer.H || third.Y >= find("额度明细 ", 0).Y {
			t.Errorf("width %d: expected balances stacked in second column: %v %v", width, second, third)
		}
		key := allowance.CardID(d.Quotas[1])
		clickOn(t, tt, "展开额度 "+key)
		if folded := find("展开额度 ", 2); folded.Y >= third.Y || folded.X != second.X {
			t.Errorf("width %d: did not reclaim folded space: %v", width, folded)
		}
		d.ToggleCard(key)
	}
	d.expandRail = false
	tt := ui.NewTester(d.view, minWidth, 1000)
	var previous ui.Rect
	for _, q := range d.Quotas {
		r, ok := tt.Find("展开额度 " + allowance.CardID(q))
		if !ok || r.Y <= previous.Y || previous.W != 0 && r.X != previous.X {
			t.Fatalf("single-column order: %v then %v", previous, r)
		}
		previous = r
	}
}

func TestMixedQuotaCards(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.Tab = "额度"
	d.Quotas[1].Plan = ""
	d.Quotas[1].Windows = d.Quotas[1].Windows[:1]
	d.Quotas[1].Name = "Very long account name with a custom subscription plan"
	d.Options.QuotaRange = "off"
	tt := ui.NewTester(d.view, 887, 620)
	for _, prefix := range []string{"展开额度 ", "切换额度口径 ", "额度明细 ", "查看账号请求 "} {
		first, second := prefix+allowance.CardID(d.Quotas[0]), prefix+allowance.CardID(d.Quotas[1])
		if prefix == "切换额度口径 " {
			first += " " + d.Quotas[0].Windows[0].LineName()
			second += " " + d.Quotas[1].Windows[0].LineName()
		}
		left, ok := tt.Find(first)
		right, found := tt.Find(second)
		if !ok || !found || left.Y != right.Y || left.X+left.W >= right.X {
			t.Fatalf("%s: %v vs %v", prefix, left, right)
		}
	}
}

func TestQuotaMeterAlignmentWithAdditionalDetails(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.Tab = "额度"
	d.Quotas[0].Windows[0].HeldBy = "额外限制"
	d.Quotas[0].Windows[0].CanPace = true
	d.Quotas[1].ReadError = "上次更新失败"
	tt := ui.NewTester(d.view, 887, 850)
	for _, field := range []string{"切换额度口径 %s 5 小时", "切换额度口径 %s 每周", "额度图 %s", "额度明细 %s"} {
		left, ok := tt.Find(fmt.Sprintf(field, allowance.CardID(d.Quotas[0])))
		right, found := tt.Find(fmt.Sprintf(field, allowance.CardID(d.Quotas[1])))
		if !ok || !found || left.Y != right.Y {
			t.Errorf("%s: %v vs %v", field, left, right)
		}
	}
}

func TestHistoricalAndCurrentQuotaCardsAlign(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.Tab = "额度"
	q := d.Quotas[0]
	leftKey, rightKey := allowance.CardID(q), allowance.CardID(d.Quotas[1])
	d.PickCycle(leftKey, d.QuotaPlot(q, time.Now()), 1)
	past := d.QuotaPlot(q, time.Now())
	if !past.Historical() || len(past.Lines) == 0 {
		t.Fatal("missing previous cycle")
	}
	for _, issue := range []string{"", "上次更新失败"} {
		d.Quotas[1].ReadError = issue
		tt := ui.NewTester(d.view, 887, 850)
		for _, pair := range [][2]string{
			{"切换额度口径 " + leftKey + " " + past.Lines[0].Name, "切换额度口径 " + rightKey + " " + d.Quotas[1].Windows[0].LineName()},
			{"额度图 " + leftKey, "额度图 " + rightKey},
			{"查看账号请求 " + leftKey, "查看账号请求 " + rightKey},
		} {
			left, ok := tt.Find(pair[0])
			right, found := tt.Find(pair[1])
			if !ok || !found || left.Y != right.Y {
				t.Errorf("%q %v: %v vs %v", issue, pair, left, right)
			}
		}
	}
}
