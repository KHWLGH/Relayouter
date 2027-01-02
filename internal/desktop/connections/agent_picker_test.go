package connections

import (
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestAgentPickerExplainsHiddenAndRespectsAuthorization(t *testing.T) {
	read := isolatedAgentCatalog(t)
	if err := provider.SetHiddenModels("codex", []string{"localtest/demo"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAgentsOff([]string{"localtest/other"}, true); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "restricted", Name: "Private", Key: "sample", Chat: "http://127.0.0.1:1/v1", OnlyAgents: []string{"claude"}, Models: []string{"secret-model"}, Delisted: []string{"secret-unlisted"}}); err != nil {
		t.Fatal(err)
	}
	cat := read()
	a := cat.Agents["codex"]
	for id, want := range map[string]string{"localtest/demo": "模型列表", "localtest/other": "网关", "restricted/secret-model": "", "secret-unlisted": ""} {
		got, ok := a.missingModel([]string{id})
		if ok != (want != "") || got.page != want {
			t.Fatalf("unexpected hint %q => %+v", id, got)
		}
	}
	widgets.LoadDesign()
	field := widgets.Item{ID: "model", Name: "主模型"}
	var picker AgentPicker
	var page, ref string
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() {
			picker.EmptyModelView(c, a, field, "localtest/other", false, func(target, id string) { page, ref = target, id }, func(AgentInfo, agent.Option) { t.Fatal("tried to set a hidden model") })
		})
	}, 360, 200)
	if err := tt.Click("网关"); err != nil || page != "网关" || ref != "localtest/other" {
		t.Fatal(page, ref, err)
	}
}

func TestAgentPickerTypedModelRequiresExplicitAction(t *testing.T) {
	testenv.IsolateAccounts(t)
	var writes []string
	live := &agent.Agent{ID: "fixture", Fields: []agent.Field{
		{Key: "model", Label: "model", Get: func() string { return "active" },
			Options: func(map[string]string) []agent.Option { return []agent.Option{{Value: "active", Label: "Active"}} },
			Rewire:  func(s string) error { writes = append(writes, s); return nil }},
	}}
	f := widgets.Item{ID: "model", Note: "active"}
	info := AgentInfo{ID: live.ID, Connected: live.Wired(), Fields: []widgets.Item{f}, Options: map[string][]agent.Option{"model": {{Value: "active"}}}, customFields: map[string]bool{"model": true}}
	if err := saveAgentChoice(live, info, f, "my-local-id"); !errors.Is(err, core.ErrChanged) {
		t.Fatal("made a stale selection writable", err)
	}
	for _, s := range []string{"my-local-id\nother", "name,other", "magpie/group/unknown", "group/unknown", "active"} {
		info.typedModel = s
		if err := saveAgentChoice(live, info, f, s); err == nil || len(writes) != 0 {
			t.Fatal("accepted unsupported typed value", s, writes)
		}
	}
	info.typedModel = "my-local-id"
	if err := saveAgentChoice(live, info, f, info.typedModel); err != nil || len(writes) != 1 || writes[0] != "my-local-id" {
		t.Fatal("explicit ID not applied", err, writes)
	}
}

func TestAgentPickerDistinctSourcesAndBadges(t *testing.T) {
	testenv.IsolateAccounts(t)
	a := AgentInfo{ID: "cli", modelLoads: map[string]any{"one/v4": float64(24)}}
	f := widgets.Item{ID: "model", Name: "主模型"}
	direct := a.modelOption(f, agent.Option{Value: "v4", Label: "V4", Direct: "One"}, 0, false)
	via := a.modelOption(f, agent.Option{Value: "one/v4", Ref: "one/v4", Label: "V4", Group: "One", Free: true, Whole: 128000, FastFor: "cli"}, 1, false)
	if direct.Key == via.Key || direct.Name != via.Name || direct.Source == via.Source || !strings.Contains(via.Badge, "128K") || !strings.Contains(via.Info, "24%") || !strings.Contains(via.Info, "额外费用") {
		t.Fatal(direct, via)
	}
}

func TestAgentPickerWideSearchShortcut(t *testing.T) {
	d, tt := connectionPage(t, "Agents")
	d.ContentWidth = 1140
	tt.SetSize(1140, 620)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	if !tt.Focused("查找 Agent 模型") {
		t.Fatal("wrong wide search focus", tt.Texts())
	}
}

func TestAgentPickerEffortFollowsModelAndRejectsStaleChoice(t *testing.T) {
	testenv.IsolateAccounts(t)
	model, override := "reasoning", ""
	live := &agent.Agent{ID: "fixture", Fields: []agent.Field{
		{Key: "model", Get: func() string { return model }},
		{Key: "effort", Get: func() string { return override },
			Options: func(cur map[string]string) []agent.Option {
				if cur["model"] == "reasoning" {
					return []agent.Option{{Value: "high"}}
				}
				return nil
			},
			Rewire: func(s string) error { override = s; return nil }},
	}}
	read := func() AgentInfo {
		options := agentPicks(live, live.Fields[1], live.Values())
		return AgentInfo{
			ID: live.ID, Connected: live.Wired(),
			Fields:  []widgets.Item{{ID: "model", Note: model}, {ID: "effort", Note: override}},
			Choices: map[string][]widgets.NamedValue{"effort": agentChoices(options, nil)},
			Options: map[string][]agent.Option{"effort": options},
		}
	}
	previous := read()
	if quick, _ := previous.SettingsFields(); len(quick) != 2 {
		t.Fatal("missing supported effort", quick)
	}
	model = "simple"
	if err := saveAgentChoice(live, previous, previous.Fields[1], "high"); !errors.Is(err, core.ErrChanged) || override != "" {
		t.Fatal("stale effort applied", err, override)
	}
	if quick, _ := read().SettingsFields(); len(quick) != 1 {
		t.Fatal("empty effort control", quick)
	}
	override = "high"
	if quick, _ := read().SettingsFields(); len(quick) != 2 || quick[1].Note != override {
		t.Fatal("lost saved override", quick)
	}
}
