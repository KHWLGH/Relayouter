package allowance

import (
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
)

func TestPartialQuotaRefresh(t *testing.T) {
	last := time.Now().Add(-time.Hour)
	old := []provider.SubscriptionQuota{
		{Provider: "p", User: "a", Balance: "$10"},
		{Provider: "p", User: "b", Balance: "$5", ReadAt: &last, Actions: []plugin.UsageAction{{}}},
	}
	fresh := []provider.SubscriptionQuota{{Provider: "p", User: "a", Balance: "$9"}}
	cards := MergeQuotaRefresh(old, fresh, nil, true)
	if len(cards) != 2 || cards[0].Balance != "$9" || cards[1].Balance != "$5" || cards[1].ReadError == "" ||
		cards[1].AsOf != &last || len(cards[1].Actions) != 0 {
		t.Fatal("partial reply lost a reading or left outdated account actions enabled")
	}
	if len(old[1].Actions) == 0 || old[1].ReadError != "" {
		t.Fatal("mutated the published readings")
	}
	if cards := MergeQuotaRefresh(old, fresh, nil, false); len(cards) != 1 {
		t.Fatal("complete refresh kept a removed account")
	}
}
