package connections

import (
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestAgentPickerTierWritesOnlyRequestedModel(t *testing.T) {
	read := isolatedAgentCatalog(t)
	if err := provider.Save(provider.Provider{ID: "relayfast", Name: "Relay", Chat: "http://127.0.0.1:1/v1", Key: "example", NoBalanceProbe: true, Models: []string{"gpt-6.1-sol", "glm-5"}}); err != nil {
		t.Fatal(err)
	}
	const ref = "relayfast/gpt-6.1-sol"
	fetch := func() (AgentInfo, widgets.Item, agent.Option) {
		t.Helper()
		a := read().Agents["codex"]
		field := a.Primary()
		for _, opt := range a.Options[field.ID] {
			if opt.Ref == ref && opt.FastFor == "codex" && opt.UltraOK {
				return a, field, opt
			}
		}
		t.Fatal("missing isolated tiered model")
		return AgentInfo{}, widgets.Item{}, agent.Option{}
	}
	a, field, o := fetch()
	before, err := os.ReadFile(a.path)
	if err != nil {
		t.Fatal(err)
	}
	if err := settings.Edit(func(s *settings.Settings) error {
		s.FastPicks = map[string][]string{"codex": {"offline/old"}, "claude": {ref}}
		s.UltraPicks = map[string][]string{"codex": {"offline/old"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	forged := o
	forged.FastFor = "claude"
	if err := a.SaveModelTier(field, forged, "priority"); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted different target", err)
	}
	if err := a.SaveModelTier(field, o, "priority"); err != nil {
		t.Fatal(err)
	}
	if err := a.SaveModelTier(field, o, "ultrafast"); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale tier accepted", err)
	}
	a, field, o = fetch()
	if !o.Fast || o.Ultra {
		t.Fatal("fast flag not recognized after read", o)
	}
	if err := a.SaveModelTier(field, o, "ultrafast"); err != nil {
		t.Fatal(err)
	}
	a, field, o = fetch()
	if !o.Fast || !o.Ultra {
		t.Fatal("ultrafast not recognized after read", o)
	}
	if err := a.SaveModelTier(field, o, ""); err != nil {
		t.Fatal(err)
	}
	got := settings.Ref()
	if !slices.Equal(got.FastPicks["codex"], []string{"offline/old"}) || !slices.Equal(got.UltraPicks["codex"], []string{"offline/old"}) || !slices.Equal(got.FastPicks["claude"], []string{ref}) {
		t.Fatal("unrelated model tiers changed", got.FastPicks, got.UltraPicks)
	}
	if after, err := os.ReadFile(a.path); err != nil || !slices.Equal(before, after) {
		t.Fatal("modified Agent configuration", err)
	}
	a, field, o = fetch()
	if err := provider.SetHiddenModels("codex", []string{ref}); err != nil {
		t.Fatal(err)
	}
	if err := a.SaveModelTier(field, o, "priority"); !errors.Is(err, core.ErrChanged) || provider.IsFastPick("codex", ref) {
		t.Fatal("hidden model changed", err)
	}
}

func TestAgentPickerTierCompetingWrites(t *testing.T) {
	testenv.IsolateAccounts(t)
	original := agent.Option{Ref: "relay/model", FastFor: "codex", UltraOK: true}
	results := make(chan error, 2)
	for _, tier := range []string{"priority", "ultrafast"} {
		go func() { results <- editModelTier(original, tier) }()
	}
	a, b := <-results, <-results
	if a != nil {
		a, b = b, a
	}
	if a != nil || !errors.Is(b, core.ErrChanged) || !provider.IsFastPick("codex", original.Ref) {
		t.Fatal("concurrent edits were not serialized", a, b)
	}
}

func TestAgentPickerTierPreservesUnreadableSettings(t *testing.T) {
	testenv.IsolateAccounts(t)
	path := settings.Path()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	truncated := []byte(`{"fastPicks":{"codex":["relay/incomplete"]`)
	if err := os.WriteFile(path, truncated, 0600); err != nil {
		t.Fatal(err)
	}
	if err := editModelTier(agent.Option{Ref: "relay/model", FastFor: "codex"}, "priority"); err == nil {
		t.Fatal("accepted unreadable settings")
	}
	if b, err := os.ReadFile(path); err != nil || !slices.Equal(b, truncated) {
		t.Fatal("replaced unreadable settings", err)
	}
}

func TestAgentPickerTierDisableWhenUltraNoLongerOffered(t *testing.T) {
	testenv.IsolateAccounts(t)
	o := agent.Option{Ref: "relay/model", FastFor: "codex", Fast: true}
	if err := settings.Edit(func(s *settings.Settings) error {
		s.FastPicks = map[string][]string{"codex": {o.Ref}}
		s.UltraPicks = map[string][]string{"codex": {o.Ref}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := editModelTier(o, ""); err != nil || provider.IsFastPick("codex", o.Ref) || provider.IsUltraPick("codex", o.Ref) {
		t.Fatal("could not disable a previously available tier", err)
	}
}

func TestAgentPickerTierInlineAndPopup(t *testing.T) {
	for _, inline := range []bool{false, true} {
		testenv.IsolateAccounts(t)
		widgets.LoadDesign()
		host := new(agentPageHost)
		d := Manager{Runtime: &core.Runtime{ContentWidth: 536}, Host: host}
		main := widgets.Item{ID: "model", Name: "主模型", Note: "direct"}
		opts := []agent.Option{
			{Value: "direct", Label: "Sonnet", Direct: "Anthropic"},
			{Value: "cloud/sonnet", Label: "Sonnet", Group: "Anthropic", Ref: "cloud/sonnet", Note: "user@example.com · via magpie", Same: true},
			{Value: "cloud/opus", Label: "Opus", Group: "Anthropic", Ref: "cloud/opus", Same: true},
			{Value: "openai/sol", Label: "GPT Sol", Group: "OpenAI", Ref: "openai/sol", FastFor: "demo", Fast: true, UltraOK: true},
		}
		a := AgentInfo{ID: "demo", Name: "Example Agent", Fields: []widgets.Item{main}, Options: map[string][]agent.Option{"model": opts}, Choices: map[string][]widgets.NamedValue{"model": agentChoices(opts, nil)}}
		d.Agents.Data = &AgentCatalog{Agents: map[string]AgentInfo{a.ID: a}}
		p := AgentPicker{ModelPicker: widgets.ModelPicker{Open: true, Focus: true}}
		width, height, name := 560, 420, "popup"
		if inline {
			width, height, name = 590, 375, "inline"
		}
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			ui.Column(c).Fill().Padding(8).Background(widgets.Paper).Children(func() {
				if inline {
					view := d.modelView(&p, a, main, true)
					view.Width = float32(width) - 16
					p.View(c, view)
				} else {
					b := widgets.Button(c, "主模型", false, nil)
					p.Popup(c, b, d.modelView(&p, a, main, false), nil)
				}
			})
		}, width, height)
		preview := func(kind string) {
			t.Helper()
			if path := os.Getenv("RELAYOUTER_PREVIEWS"); path != "" {
				if err := os.MkdirAll(path, 0700); err != nil {
					t.Fatal(err)
				}
				f, err := os.Create(filepath.Join(path, "tier-"+name+"-"+kind+".png"))
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				if err := png.Encode(f, tt.Image()); err != nil {
					t.Fatal(err)
				}
			}
		}
		tt.Frame()
		if !tt.HasText("同一账号的网关模型（2）") {
			t.Fatal(tt.Texts())
		}
		preview("fold")
		if err := tt.Click("开启极速 openai/sol"); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
		if !tt.HasText("极速可能产生额外费用。不支持极速的账号将使用快速模式。") {
			t.Fatal("missing price notice", tt.Texts())
		}
		preview("confirm")
		if err := tt.Click("取消"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.HasText("开启极速 openai/sol") || !p.Open || host.err != nil {
			t.Fatal("cancel lost popup", p.Open, host.err, tt.Texts())
		}
		if err := tt.Click("开启极速 openai/sol"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if p.ConfirmingTier() || !p.Open || !tt.HasText("开启极速 openai/sol") {
			t.Fatal("Escape should only dismiss the price confirmation", p.Open, tt.Texts())
		}
	}
}
