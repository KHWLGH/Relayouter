package connections

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestAgentDirectoryKeyboard(t *testing.T) {
	widgets.LoadDesign()
	d := Manager{Runtime: &core.Runtime{Section: "Agents", ContentWidth: 536}, Host: new(agentPageHost)}
	cat := &AgentCatalog{Agents: map[string]AgentInfo{}}
	for _, id := range []string{"codex", "claude", "claude@wsl:Ubuntu"} {
		name := id
		if id == "claude@wsl:Ubuntu" {
			name = "Claude Code · WSL Ubuntu"
		}
		option := agent.Option{Value: "local", Label: "Work · Model", Ref: id + "/fast-v2"}
		cat.Items = append(cat.Items, widgets.Item{ID: id, Name: name})
		cat.Agents[id] = AgentInfo{ID: id, Name: name, Connected: true,
			Fields:  []widgets.Item{{ID: "model", Name: "主模型", Note: option.Value}},
			Options: map[string][]agent.Option{"model": {option}},
			Choices: map[string][]widgets.NamedValue{"model": agentChoices([]agent.Option{option}, nil)},
		}
	}
	d.Agents.Data = cat
	d.agentMenu.Selected = "codex"
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		d.ConnectionShortcuts(c)
		ui.Column(c).Fill().Children(func() { d.AgentView(c, cat) })
	}, 536, 303)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("claude fastv2")
	if !tt.HasText("选择 claude") || tt.HasText("选择 codex") {
		t.Fatal("model reference did not narrow the directory", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if d.agentMenu.Search != "" || d.agentMenu.Selected != "codex" || !tt.Focused("搜索本机 Agent") {
		t.Fatal("escape lost search focus or changed the selection")
	}
	tt.Type("claude")
	tt.Key(0, ui.KeyDown)
	if d.agentMenu.Selected != "claude@wsl:Ubuntu" {
		t.Fatal("down did not follow filtered order", d.agentMenu.Selected)
	}
	tt.Key(0, ui.KeyUp)
	if d.agentMenu.Selected != "claude" {
		t.Fatal("up did not return to the first result", d.agentMenu.Selected)
	}
	tt.Type(" Ubuntu")
	tt.Key(0, ui.KeyEnter)
	if d.agentMenu.Search != "" || d.agentMenu.Selected != "claude@wsl:Ubuntu" || !tt.HasText("选择 codex") {
		t.Fatal("enter lost the filtered installation", tt.Texts())
	}
	if tt.HasText("配置路由") || tt.HasText(" · ") || !tt.HasText("WSL Ubuntu") {
		t.Fatal("duplicate route or unformatted qualifier", tt.Texts())
	}
	if err := tt.Click("主模型"); err != nil || tt.HasText(" · ") {
		t.Fatal("model popup", err, tt.Texts())
	}
}

func TestAgentModelSearchReturnsToSelection(t *testing.T) {
	widgets.LoadDesign()
	d := Manager{Runtime: &core.Runtime{ContentWidth: 1140}, Host: new(agentPageHost)}
	var options []agent.Option
	for i := range 35 {
		options = append(options, agent.Option{Value: "model-" + widgets.Number(i)})
	}
	main := widgets.Item{ID: "model", Name: "主模型", Note: "model-30"}
	a := AgentInfo{ID: "demo", Name: "Demo", Connected: true, Fields: []widgets.Item{main},
		Options: map[string][]agent.Option{"model": options},
		Choices: map[string][]widgets.NamedValue{"model": agentChoices(options, nil)},
	}
	d.Agents.Data = &AgentCatalog{Items: []widgets.Item{{ID: a.ID}}, Agents: map[string]AgentInfo{a.ID: a}}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { d.AgentView(c, d.Agents.Data) })
	}, 1140, 390)
	check := func() {
		t.Helper()
		if r, ok := tt.Find("使用模型 " + main.Note); !ok || r.Y < 0 || r.Y+r.H > 390 {
			t.Fatal("selected model outside list", r, tt.Texts())
		}
	}
	check()
	if err := tt.Click("查找 Agent 模型"); err != nil {
		t.Fatal(err)
	}
	tt.Type("model-1")
	if first, ok := tt.Find("使用模型 model-1"); !ok || first.Y < 0 || first.Y+first.H > 390 || tt.HasText("使用模型 model-30") {
		t.Fatal("model search kept the previous scroll offset", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	check()
	tt.Type("missing")
	if err := tt.Click("清除 Agent 模型搜索"); err != nil || !tt.Focused("查找 Agent 模型") {
		t.Fatal("clear did not return focus to search", err)
	}
	check()
}
