package tray

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/relayouter/internal/desktop/connections"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestTrayModelTierDoesNotSelectOrDismiss(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	defer i18n.Set(i18n.Lang())
	for _, lang := range []string{"zh", "en", "zh-TW", "ja", "de", "ko"} {
		t.Run(lang, func(t *testing.T) {
			i18n.Set(lang)
			main := widgets.Item{ID: "model", Name: "主模型", Note: "direct"}
			opts := []agent.Option{
				{Value: "direct", Label: "Sonnet", Direct: "Anthropic"},
				{Value: "cloud/sonnet", Label: "Sonnet", Group: "Anthropic", Ref: "cloud/sonnet", Note: "user@example.com · via magpie", Same: true},
				{Value: "cloud/opus", Label: "Opus", Group: "Anthropic", Ref: "cloud/opus", Same: true},
				{Value: "openai/sol", Label: "GPT Sol", Group: "OpenAI", Ref: "openai/sol", FastFor: "demo", Fast: true, UltraOK: true},
			}
			a := connections.AgentInfo{ID: "demo", Name: "Example Agent", Fields: []widgets.Item{main}, Options: map[string][]agent.Option{"model": opts}}
			cat := &connections.AgentCatalog{Quick: []string{a.ID}, Agents: map[string]connections.AgentInfo{a.ID: a}}
			var s Switcher
			s.Select(a.ID, main.ID)
			calls := 0
			blocked := ""
			save := func(connections.AgentInfo, widgets.Item, agent.Option) { t.Fatal("changed the model") }
			change := func(got connections.AgentInfo, f widgets.Item, o agent.Option, tier string) {
				calls++
				if got.ID != a.ID || f.ID != "model" || o.Ref != "openai/sol" || tier != "ultrafast" {
					t.Fatal(got.ID, f.ID, o.Ref, tier)
				}
			}
			tt := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(widgets.WindowTheme)
				s.Navigate(c)
				if s.Open() {
					ui.Column(c).Fill().Background(widgets.Paper).PaddingX(16).PaddingY(8).Children(func() {
						s.ViewWithModels(c, cat, blocked, save, func() {}, nil, nil, change)
					})
				}
			}, 358, 465)
			preview := func(step string) {
				t.Helper()
				if dir := os.Getenv("RELAYOUTER_PREVIEWS"); dir != "" {
					if err := os.MkdirAll(dir, 0700); err != nil {
						t.Fatal(err)
					}
					f, err := os.Create(filepath.Join(dir, "tier-tray-"+step+"-"+lang+".png"))
					if err != nil {
						t.Fatal(err)
					}
					defer f.Close()
					if err := png.Encode(f, tt.Image()); err != nil {
						t.Fatal(err)
					}
				}
			}
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(label, err, tt.Texts())
				}
				tt.Frame()
			}
			tt.Frame()
			if !tt.HasText("user@example.com") {
				t.Fatal("missing account", tt.Texts())
			}
			preview("fold")
			click(i18n.F("同一账号的网关模型（%d）", 2))
			if len(s.visible) != 4 {
				t.Fatal("missing unfolded rows", s.visible)
			}
			action := i18n.T("开启极速")
			click(action + " openai/sol")
			if !tt.HasText(i18n.T("极速可能产生额外费用。不支持极速的账号将使用快速模式。")) || calls != 0 {
				t.Fatal("missing explicit confirmation", tt.Texts())
			}
			preview("confirm")
			if r, ok := tt.Find(action); !ok || r.X+r.W > 342 {
				t.Fatalf("tier action outside the tray: %+v", r)
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if s.AgentID() != a.ID || len(s.visible) != 4 || calls != 0 {
				t.Fatal("Esc dismissed the picker, lost the fold or saved", tt.Texts())
			}
			click(action + " openai/sol")
			blocked = "busy"
			tt.Frame()
			_ = tt.Click(action)
			if calls != 0 {
				t.Fatal("submitted while blocked")
			}
			blocked = ""
			tt.Frame()
			click(action)
			s.TierResult(a.ID, main.ID, "updated")
			s.TierResult("other", main.ID, "late")
			tt.Frame()
			if calls != 1 || s.AgentID() != a.ID || !tt.HasText("updated") {
				t.Fatal("confirmation dismissed picker or lost feedback", calls, tt.Texts())
			}
		})
	}
}
