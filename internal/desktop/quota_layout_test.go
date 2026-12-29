package desktop

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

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
