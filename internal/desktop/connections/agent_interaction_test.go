package connections

import (
	"strings"
	"testing"
	"time"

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

func TestAgentAssignmentLongNames(t *testing.T) {
	widgets.LoadDesign()
	const ref = "demo/first"
	const name = "Claude Code (WSL Ubuntu, extended work profile)"
	d := Manager{Runtime: &core.Runtime{}}
	for _, mode := range []string{"available", "active", "multiple"} {
		cat := &AgentCatalog{Agents: map[string]AgentInfo{"work": {ID: "work", Name: name, Connected: true}}}
		field := widgets.Item{ID: "model"}
		if mode != "available" {
			field.Note = ref
		}
		cat.AddTargets("work", field, []agent.Option{{Value: ref, Ref: ref}})
		if mode == "multiple" {
			cat.Agents["other"] = AgentInfo{ID: "other", Name: "Other"}
			cat.AddTargets("other", field, []agent.Option{{Value: ref, Ref: ref}})
		}
		d.Agents.Data = cat
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			widgets.Row(c, 46).Gap(4).Children(func() {
				widgets.Flex(widgets.Label(c, "Model", 14, widgets.Ink))
				d.assignModel(c, ref)
				widgets.Quick(c, "test", "测试此模型", func() {})
			})
		}, 296, 240)
		button, ok := tt.Access("设为主模型 " + ref)
		if !ok || button.Disabled != (mode == "active") || !strings.Contains(button.Description, name) {
			t.Fatal(mode, "missing target or full description", button)
		}
		r := button.Bounds
		if r.X < 90 || r.X+r.W > 296-28 {
			t.Fatal(mode, "assignment crowded out the adjacent controls", r)
		}
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		tt.Advance(widgets.TipDelay + time.Millisecond)
		if tip, ok := tt.AccessByRole(ui.RoleTooltip, ""); !ok || !strings.Contains(tip.Name, name) {
			t.Fatal(mode, "hover did not reveal the complete name", tt.Texts())
		}
		tt.SetSize(720, 300)
		if wide, ok := tt.Find("设为主模型 " + ref); !ok || wide.W < r.W+70 {
			t.Fatal(mode, "assignment did not grow with the row", r, wide)
		}
		if mode == "multiple" {
			if err := tt.Click("设为主模型 " + ref); err != nil {
				t.Fatal(err)
			}
			choice, ok := tt.Find("选择设为主模型 " + ref + " work")
			if !ok {
				t.Fatal("missing target in the menu")
			}
			tt.Move(choice.X+20, choice.Y+choice.H/2)
			tt.Advance(widgets.TipDelay + time.Millisecond)
			if tip, ok := tt.AccessByRole(ui.RoleTooltip, ""); !ok || !strings.Contains(tip.Name, name) {
				t.Fatal("menu did not reveal full target name", tt.Texts())
			}
			reloaded := *cat
			d.Agents.Data = &reloaded
			tt.Frame()
			if tt.HasText("选择设为主模型") {
				t.Fatal("an old assignment menu survived a catalog refresh")
			}
		}
	}
}
