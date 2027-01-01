package inspector

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestTraceDecisionPrivacyAndDisplay(t *testing.T) {
	widgets.LoadDesign()
	const secret = "private input"
	r := gateway.Route{ID: 47, Model: "group/agent", Served: "actual", Dynamic: &gateway.DynamicDecision{
		Task: secret, Goal: "speed", Phase: "main", TargetTier: "fast", PickedTier: "workhorse", PickedModel: "vendor/chosen", PickedEffort: "medium",
		Escalated: true, EscalateWhy: "retry", ClassifierBy: "vendor/judge", ClassifierVia: "chat", ClassifierMs: 25,
		ClassifierError: secret, ClassifierFallback: true, CacheKept: true, CacheTokens: 250,
		Top: []gateway.DynamicCandidate{
			{Model: "vendor/chosen", Tier: "workhorse", Total: 1.2, Health: .5},
			{Model: strings.Repeat("long-name", 10), Tier: "fast", Total: 1.1, Health: .6, Cache: .1},
		},
	}}
	c := gateway.Route{ID: 48, Rule: &gateway.RuleHit{Classified: &gateway.Classified{
		By: "vendor/second", Via: secret, Cached: true, Fallback: "previous", Intent: secret, Intents: []string{secret}, Said: secret, After: secret, Effort: secret, Error: secret, EffortError: secret,
	}}}
	v := MergeTrace(nil, gateway.TraceState{Routes: []gateway.Route{r, c}})
	if len(v.filtered("classifier", "")) != 2 || len(v.filtered("dynamic", "vendor/judge")) != 1 || len(v.filtered("", secret)) != 0 {
		t.Fatal("wrong filter results")
	}
	if v.Rows["48"].rule != "" || v.Rows["48"].decision.result != "沿用上一轮意图" {
		t.Fatal("fabricated rule zero or missing fallback")
	}
	r.Dynamic.Top[0].Model = "other"
	for _, id := range []string{"47", "48"} {
		row := v.Rows[id]
		if strings.Contains(fmt.Sprintf("%+v", row.decision), secret) {
			t.Fatal("retained raw classification")
		}
		s := row.decisionSheet()
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			ui.Column(c).Width(338).Font(widgets.Tokens.Font.En).Children(func() { s.Body(c) })
		}, 338, 1460)
		tt.SetScale(1.5)
		tt.Frame()
		text := strings.Join(tt.Texts(), " ")
		if strings.ContainsAny(text, "·") || strings.Contains(text, secret) || !strings.Contains(text, "分类过程") {
			t.Fatal(text)
		}
		if id == "47" {
			for _, want := range []string{"失败重试", "主力", "vendor/chosen", "候选评分", "actual", "采用本地估算"} {
				if !strings.Contains(text, want) {
					t.Errorf("missing %s in %s", want, text)
				}
			}
			if strings.Contains(text, "other") {
				t.Fatal("shared gateway candidates in view")
			}
			first, ok1 := tt.Find("0.50")
			second, ok2 := tt.Find("0.60")
			cache, ok3 := tt.Find("0.10")
			if !ok1 || !ok2 || !ok3 || first.X != second.X || first.Y >= second.Y || second.X+second.W > cache.X || cache.X+cache.W > 338 {
				t.Fatalf("misaligned score columns: %v %v %v", first, second, cache)
			}
		}
	}
}
