package desktop

import (
	"testing"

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
