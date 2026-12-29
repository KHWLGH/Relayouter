package allowance

import (
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

func TestTrayPinsAndWindowSelection(t *testing.T) {
	now := time.Now()
	cards := []provider.SubscriptionQuota{
		{Provider: "p", User: "one", Key: "fingerprint"},
		{Provider: "p", User: "two", LastServedAt: &now},
		{Provider: "p", User: "peer", From: "elsewhere"},
	}
	picks := []string{"p|*", "p|one", "p|two", "p|peer"}
	shown := PickTrayCards(cards, picks)
	if len(shown) != 2 || shown[0].User != "two" || shown[1].User != "one" {
		t.Fatal("legacy pin, duplicate or active-account selection")
	}
	card := provider.SubscriptionQuota{Windows: []provider.QuotaWindow{
		{Name: "week", Span: 7 * 24 * time.Hour},
		{Name: "short", Span: 5 * time.Hour},
		{Name: "extra", Span: 7 * 24 * time.Hour, Aside: true},
		{Name: "hidden", Span: time.Hour, ModelsOff: true},
	}}
	choices := TrayChoices(card)
	for id, want := range map[string]string{"7d": "week", "name:week": "week", "5h": "short", "7d:extra": "extra", "removed": "short"} {
		got := SelectTrayWindows(card, choices, []string{id})
		if len(got) == 0 || got[0].Name != want {
			t.Fatalf("incorrect window for %s", id)
		}
	}
	if card.Windows[0].TrayKind != "" || card.Windows[0].Name != "week" || len(SelectTrayWindows(card, choices, nil)) != 2 {
		t.Fatal("selection modified the source or included hidden windows")
	}
}
