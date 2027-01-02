package connections

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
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
	via := a.modelOption(f, agent.Option{Value: "one/v4", Ref: "one/v4", Label: "V4", Group: "One", Free: true, RateWas: 0.004, Tag: "beta", Whole: 128000, FastFor: "cli"}, 1, false)
	if via.Load != "24%" || via.Tag != "beta" || !strings.Contains(via.Badge, "0.004× → ") || direct.Key == via.Key || direct.Name != via.Name || direct.Source == via.Source || !strings.Contains(via.Badge, "128K") || !strings.Contains(via.Info, "24%") || !strings.Contains(via.Info, "额外费用") {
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

func TestAgentPickerSourceOrderAndDisambiguation(t *testing.T) {
	testenv.IsolateAccounts(t)
	options := []agent.Option{
		{Value: "local", Label: "Basic", Direct: "Local"},
		{Value: "v/one/base", Ref: "v/one/base", Label: "Basic"},
		{Value: "v/two/base", Ref: "v/two/base", Label: "Basic"},
		{Value: "group/test", Ref: "group/test", Label: "Balance"},
		{Value: "", Label: "Default"},
	}
	a := AgentInfo{ID: "demo", Options: map[string][]agent.Option{"model": options}}
	pg := &stats.Page{ModelsAt: []stats.Group{
		{Provider: "v", ID: "one/base", Metrics: stats.Metrics{TTFT: 500, TPS: 50, Measured: 2}},
		{Provider: "v", ID: "two/base", Metrics: stats.Metrics{TTFT: 300, TPS: 100, Measured: 2}},
	}}
	var picker AgentPicker
	picker.BindAgent(&AgentCatalog{}, a, widgets.Item{ID: "model", Note: "v/two/base"}, true, pg)
	if !slices.Equal(picker.Visible, []int{2, 4, 3, 1, 0}) || picker.Rows[1].Detail != "one" || picker.Rows[2].Detail != "two" || picker.Rows[0].Detail != "" {
		t.Fatal("source order or duplicate labels", picker.Visible, picker.Rows)
	}
	if picker.Rows[1].ReplyTime != 4.5 || picker.Rows[2].ReplyTime != 2.3 || picker.Rows[0].ReplyTime != 0 {
		t.Fatal("reply time estimate leaked across providers", picker.Rows)
	}
}

func TestAgentPickerOffersListAlongsideDirectOptions(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	a := AgentInfo{ID: "demo", Options: map[string][]agent.Option{"model": {{Value: "local", Direct: "Example"}}}, pickerNotes: []pickerNote{{page: "模型列表", ref: "v/base"}}}
	field := widgets.Item{ID: "model", Name: "主模型"}
	var picker AgentPicker
	picker.BindAgent(&AgentCatalog{}, a, field, false, nil)
	got := ""
	open := func(page, ref string) { got = page + ref }
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() {
			picker.View(c, widgets.ModelView{Width: 326, Height: 235, Name: field.Name, ManageList: picker.ModelListShortcut(open), Choose: func(int) { t.Fatal("navigation changed the model") }})
		})
	}, 326, 235)
	if err := tt.Click("模型列表设置"); err != nil || got != "模型列表" || len(picker.Visible) != 1 {
		t.Fatal("hidden models not explained beside the direct option", err, got, tt.Texts())
	}
	a.Options["model"] = append(a.Options["model"], agent.Option{Value: "v/other", Ref: "v/other"})
	picker.BindAgent(&AgentCatalog{}, a, field, false, nil)
	if picker.ModelListShortcut(open) != nil {
		t.Fatal("shortcut left behind after restoring gateway models")
	}
}

func TestAgentPickerEffortOrderKeepsUnknownPositions(t *testing.T) {
	src := []agent.Option{{Value: ""}, {Value: "high"}, {Value: "auto"}, {Value: "low"}, {Value: "persistent"}, {Value: "none"}}
	got := orderedEfforts(src)
	for i, want := range []string{"", "none", "auto", "low", "high", "persistent"} {
		if got[i].Value != want {
			t.Fatal("wrong order", got)
		}
	}
	if src[1].Value != "high" {
		t.Fatal("mutated shared catalog")
	}
}

func TestAgentHeaderKeepsTabAndActionsOnResize(t *testing.T) {
	d, tt := connectionPage(t, "Agents")
	clickModelControl(t, tt, "模型列表")
	for _, width := range []int{466, 536, 764, 1140, 536} {
		d.ContentWidth = float32(width)
		tt.SetSize(width, 303)
		tt.Frame()
		if !d.visibility.agentPanel {
			t.Fatalf("tab reset at width %d", width)
		}
		if width >= 536 {
			heading, _ := tt.Find("插件操作")
			for _, label := range []string{"技能", "MCP 服务", "指令集", "网关", "请求路由", "接入网关", "查看会话"} {
				r, ok := tt.Find(label)
				if !ok || r.Y+r.H/2 != heading.Y+heading.H/2 || r.X+r.W > float32(width) {
					t.Fatalf("missing or misplaced shortcut at width %d: %s %+v", width, label, r)
				}
			}
		}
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
