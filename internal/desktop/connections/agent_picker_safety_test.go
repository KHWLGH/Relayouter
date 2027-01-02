package connections

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestAgentPickerLeavingGatewayRequiresConfirmation(t *testing.T) {
	read := isolatedAgentCatalog(t)
	path := catalog.CachePath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"anthropic":{"id":"anthropic","name":"Anthropic","models":{"claude-opus-4-5":{"id":"claude-opus-4-5","name":"Claude Opus 4.5"}}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	a := read().Agents["claude"]
	for _, o := range a.Options["model"] {
		if o.Ref == "localtest/demo" {
			if err := a.SaveChoice(a.Primary(), o.Value); err != nil {
				t.Fatal(err)
			}
		}
	}
	host := new(agentPageHost)
	d := Manager{Runtime: &core.Runtime{}, Host: host}
	d.Agents.Data = read()
	a = d.Agents.Data.Agents["claude"]
	if !a.Connected {
		t.Fatal("test Agent never connected")
	}
	const direct = "claude-opus-4-5"
	before, err := os.ReadFile(a.path)
	if err != nil {
		t.Fatal(err)
	}
	d.applyChoice(a, a.Primary(), direct)
	after, err := os.ReadFile(a.path)
	if err != nil || host.sheet == nil || host.err != nil || !slices.Equal(before, after) {
		t.Fatal("wrote before confirmation", err, host.err)
	}
	if _, err := host.sheet.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := read().Agents[a.ID]
	if got.Connected || got.Primary().Note != direct {
		t.Fatal("expected confirmed direct pick", got.Connected, got.Primary().Note)
	}
	a.joined = true
	if a.ChoiceWarning(a.Primary(), direct) != "" {
		t.Fatal("joined agent would not disconnect")
	}
}

func TestAgentPickerCompensatesOnlyOwnConnection(t *testing.T) {
	for _, external := range []bool{false, true} {
		testenv.IsolateAccounts(t)
		value := "original"
		failure := errors.New("second write failed")
		ops := []agent.Option{{Value: "test/first", Ref: "test/first"}, {Value: "test/second", Ref: "test/second"}}
		a := &agent.Agent{ID: "audit", Fields: []agent.Field{{Key: "model", Get: func() string { return value },
			Options: func(map[string]string) []agent.Option { return slices.Clone(ops) }, Set: func(next string) error {
				if next == "test/second" {
					if external {
						value = "user-change"
					}
					return failure
				}
				value = next
				return nil
			}}}}
		m := widgets.Item{ID: "model", Note: "original"}
		info := AgentInfo{ID: a.ID, Fields: []widgets.Item{m}, Options: map[string][]agent.Option{"model": ops}}
		err := saveAgentChoice(a, info, m, "test/second")
		want := "original"
		if external {
			want = "user-change"
		}
		if !errors.Is(err, failure) || value != want {
			t.Fatalf("external=%v after failure: %q, %v", external, value, err)
		}
	}
}

func TestAgentPickerFuzzyMatchAndCustomID(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	f := widgets.Item{ID: "model", Name: "主模型"}
	a := AgentInfo{ID: "test", customFields: map[string]bool{"model": true}, Options: map[string][]agent.Option{"model": {{Value: "abc/long-name", Ref: "abc/long-name"}}}}
	p := new(AgentPicker)
	p.BindAgent(&AgentCatalog{}, a, f, false, nil)
	p.Focus = true
	var typed string
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() {
			p.View(c, widgets.ModelView{Name: "主模型", Width: 420, Height: 230, Typed: p.TypedAction(a, f, func(info AgentInfo, opt agent.Option) {
				typed = opt.Value
				if info.typedModel != typed {
					t.Fatal("lost typed flag")
				}
			}), Choose: func(int) { t.Fatal("picked fuzzy match") }})
		})
	}, 420, 230)
	tt.Type("long")
	tt.Frame()
	if err := tt.Click("使用输入的模型 ID"); err != nil || typed != "long" {
		t.Fatal(err, typed, tt.Texts())
	}
}

func TestAgentPickerHiddenGroupRestoreAndSelect(t *testing.T) {
	read := isolatedAgentCatalog(t)
	if err := provider.SaveGroup(provider.Group{ID: "recover", Name: "Recovery", Members: []string{"localtest/demo", "localtest/other"}}); err != nil {
		t.Fatal(err)
	}
	const ref = "group/recover"
	if err := provider.SetHiddenModels("codex", []string{ref, "localtest/other"}); err != nil {
		t.Fatal(err)
	}
	cat := read()
	a := cat.Agents["codex"]
	f := a.Primary()
	p := new(AgentPicker)
	p.BindAgent(cat, a, f, true, nil)
	i := slices.IndexFunc(p.Rows, func(o widgets.ModelOption) bool { return o.Key == ref })
	next, opt, ok := p.Choice(a, f, i)
	if !ok || next.restoreGroup != ref || next.ChoiceWarning(f, opt.Value) == "" {
		t.Fatal("missing restorable group", a.pickerGroups)
	}
	if err := next.SaveChoice(f, opt.Value); err != nil {
		t.Fatal(err)
	}
	got := read().Agents[a.ID]
	if got.Primary().Note != opt.Value || slices.ContainsFunc(got.Options[f.ID], func(o agent.Option) bool { return o.Ref == "localtest/other" }) {
		t.Fatal("wrong group or unhid another model", got.Primary().Note)
	}
	if err := next.SaveChoice(f, opt.Value); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted stale restoration", err)
	}
}

func TestAgentPickerTierSources(t *testing.T) {
	a := AgentInfo{listID: "codex", codexTier: "ultrafast", modelTiers: map[string]string{"test/a": "priority"}}
	o := agent.Option{Ref: "test/a", UltraOK: true}
	if got := a.speedCaption(o); !strings.Contains(got, "Codex") || !strings.Contains(got, "极速") {
		t.Fatal(got)
	}
	a.codexTier = ""
	if got := a.speedCaption(o); !strings.Contains(got, "模型设置") {
		t.Fatal(got)
	}
	o.Fast = true
	if got := a.speedCaption(o); !strings.Contains(got, "Agent") {
		t.Fatal(got)
	}
}

func TestAgentPickerPrimarySpeedRequiresFeeConfirmation(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	f := widgets.Item{ID: "model", Name: "主模型", Note: "example/model"}
	o := agent.Option{Value: f.Note, Ref: f.Note, FastFor: "demo", FastExtra: true}
	a := AgentInfo{ID: "demo", Name: "Example", Fields: []widgets.Item{f}, Options: map[string][]agent.Option{"model": {o}}}
	host := new(agentPageHost)
	d := Manager{Runtime: &core.Runtime{}, Host: host}
	d.Agents.Data = &AgentCatalog{Agents: map[string]AgentInfo{a.ID: a}}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() {
			if host.sheet != nil {
				host.sheet.Body(c)
				return
			}
			d.agentSpeed(c, a)
		})
	}, 420, 310)
	tt.Press(204, 19)
	tt.Release(204, 19)
	tt.Frame()
	if err := tt.Click("选择主模型加速 priority"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	if host.err != nil || host.sheet == nil || !strings.Contains(strings.Join(tt.Texts(), " "), "Anthropic") {
		t.Fatal("primary speed bypassed fee confirmation", host.err, tt.Texts())
	}
}

func TestAgentPickerUnservedGroupCannotBeApplied(t *testing.T) {
	testenv.IsolateAccounts(t)
	a := AgentInfo{ID: "demo", Options: map[string][]agent.Option{"model": {{Value: "magpie/relay/model", Ref: "relay/model"}}},
		pickerGroups: []provider.UnservedGroup{
			{Ref: "group/off", Name: "Disabled", Why: provider.WhyGroupOff},
			{Ref: "group/other", Name: "Other", Why: provider.WhyGroupKept},
			{Ref: "group/selected", Name: "Selected", Why: provider.WhyGroupNotPicked},
		},
	}
	f := widgets.Item{ID: "model"}
	p := new(AgentPicker)
	p.BindAgent(&AgentCatalog{}, a, f, false, nil)
	if len(p.Rows) != 3 || p.Rows[1].Source != "路由组已停用" {
		t.Fatal("missing reason or exposed forbidden row", p.Rows)
	}
	if _, _, ok := p.Choice(a, f, 1); ok {
		t.Fatal("disabled group was writable")
	}
	if next, option, ok := p.Choice(a, f, 2); !ok || next.restoreGroup != "group/selected" || option.Value != "magpie/group/selected" {
		t.Fatal("restoration lost the field prefix")
	}
}
