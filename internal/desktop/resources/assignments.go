package resources

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type assignment struct {
	agent widgets.Item
	on    bool
}

func (lib *ResourceLibrary) agentsFor(kind string) []widgets.Item {
	if kind == "技能" || kind == "MCP 服务" {
		return lib.Targets[kind]
	}
	return lib.Agents
}

func assignments(agents []widgets.Item, current []string) []assignment {
	var out []assignment
	candidates := slices.Clone(agents)
	for _, id := range current {
		if !slices.ContainsFunc(candidates, func(a widgets.Item) bool { return a.ID == id }) {
			candidates = append(candidates, widgets.Item{ID: id, Name: id, Note: ""})
		}
	}
	for _, a := range candidates {
		out = append(out, assignment{a, slices.Contains(current, a.ID)})
	}
	return out
}

func chosenAgents(options []assignment) []string {
	out := []string{}
	for _, a := range options {
		if a.on {
			out = append(out, a.agent.ID)
		}
	}
	return out
}

func pickAgents(c *ui.Context, options []assignment) {
	widgets.SectionLabel(c, "分配给 Agent")
	if len(options) == 0 {
		widgets.Empty(c, "尚未检测到可分配的 Agent")
		return
	}
	ui.Row(c).FillWidth().Wrap().Gap(7).PaddingY(10).Children(func() {
		for i := range options {
			a := &options[i]
			widgets.Tip(c, agentButton(c, "选择 "+a.agent.ID, a.agent, a.on, func() { a.on = !a.on }).MaxWidth(210), a.agent.Name)
		}
	})
}

func agentButton(c *ui.Context, key string, agent widgets.Item, on bool, toggle func()) ui.Element {
	button := widgets.Action(c, key, toggle).Height(29).Gap(4).PaddingX(6)
	color, icon := widgets.Body, "plus"
	if on {
		button.Background(widgets.Ink)
		color, icon = widgets.Reverse, "ok"
	} else {
		button.Border(1, widgets.Line)
	}
	return button.Children(func() {
		widgets.Brand(c, agent.ID, "", 18)
		widgets.Label(c, agent.Name, 12, color).MinWidth(0)
		widgets.Icon(c, icon, 13, color)
	})
}

const targetSize = 30

func quickTargets(agents []widgets.Item, room float32) []widgets.Item {
	return agents[:min(len(agents), 7, max(0, int(room)/(targetSize+5)))]
}

func assignmentNote(kind string, r Resource, quick []widgets.Item) string {
	if r.Note == "" && len(quick) > 0 && len(r.Agents) > 0 {
		return fmt.Sprintf("已分配给 %d 个 Agent", len(r.Agents))
	}
	if kind == "指令集" || r.Note == "" {
		return widgets.Fallback(strings.Join(r.Agents, "、"), "未分配")
	}
	var others []string
	for _, id := range r.Agents {
		if !slices.ContainsFunc(quick, func(a widgets.Item) bool { return a.ID == id }) {
			others = append(others, id)
		}
	}
	if len(others) == 0 && len(quick) > 0 {
		return r.Note
	}
	return widgets.Fallback(strings.Join(others, "、"), "未分配") + "   /   " + r.Note
}

func (d *Library) quickAssignment(c *ui.Context, kind string, r Resource, agent widgets.Item, icon string) {
	on := slices.Contains(r.Agents, agent.ID)
	label := "将 " + r.Name + " 分配给 " + agent.Name
	if on {
		label = "从 " + agent.Name + " 取消分配 " + r.Name
	}
	button := widgets.Action(c, label, func() {
		d.Host.Change("已更新 "+agent.Name+" 的"+kind, func() error {
			return setAssignment(kind, r.Name, agent.ID, !on)
		})
	}).Size(targetSize, targetSize).Shrink(0).Radius(8).Disabled(d.Saving || d.Shelf.Busy)
	if on {
		button.Border(1.5, widgets.Ink)
	} else if !button.Hovered() {
		button.Opacity(.55).Border(1, widgets.Line)
	}
	widgets.Tip(c, button, label).Children(func() {
		widgets.Brand(c, agent.ID, icon, 21)
		if on {
			ui.Box(c).Absolute().Right(-2).Bottom(-2).Size(13, 13).Radius(7).Background(widgets.Ink).Center().IgnoreInput(true).Children(func() {
				widgets.Icon(c, "ok", 10, widgets.Reverse)
			})
		}
	})
}

// Change only this pairing, preserving assignments made since the catalog
// was loaded. Magpie handles shared folders and MCP transport compatibility.
func setAssignment(kind, name, agent string, on bool) error {
	names, ids := []string{name}, []string{agent}
	switch kind {
	case "技能":
		return libraryResult(library.SomeSkillsAgents(names, ids, on))
	case "MCP 服务":
		if err := libraryResult(library.SomeServersAgents(names, ids, on)); err != nil {
			return err
		}
		// An unsupported transport can be skipped without a sync error.
		s, err := storedServer(name)
		if err != nil {
			return err
		}
		if slices.Contains(s.Agents, agent) != on {
			return fmt.Errorf("分配未生效，请检查 %s 是否支持该服务的连接方式", agent)
		}
		return nil
	default:
		return fmt.Errorf("此资源没有快捷分配")
	}
}

var assignResource = map[string]func(string, []string) (*library.Result, error){
	"技能": library.SkillAgents, "MCP 服务": library.ServerAgents, "Hooks": library.HookAgents,
	"规则": library.RuleAgentsSet, "子 Agent": library.SubagentAgentsSet,
	"环境变量": library.EnvAgents, "命令": library.CommandAgentsSet, "插件": library.PluginAgents,
}

func (d *Library) manageResource(lib *ResourceLibrary, kind string, r Resource) {
	options := assignments(lib.agentsFor(kind), r.Agents)
	d.Host.PromptSheet(&core.Sheet{Title: r.Name, Submit: "保存分配", Body: func(c *ui.Context) {
		widgets.KeyValue(c, "资源类型", kind)
		if r.Note != "" {
			widgets.Paragraph(c, r.Note)
		}
		pickAgents(c, options)
		if (kind == "技能" || kind == "MCP 服务") && len(lib.projects) > 0 {
			widgets.SectionLabel(c, "项目分配")
			for _, p := range lib.projects {
				widgets.LinkRow(c, filepath.Base(p.Dir), p.Dir, func() { d.assignProject(lib, p, kind, r.Name) })
			}
		}
		widgets.LinkRow(c, "移除"+kind, "从资源库和 Agent 移除", func() { d.confirmRemove(lib, kind, r) })
	}, Apply: func(context.Context) (string, error) {
		save, ok := assignResource[kind]
		if !ok {
			return "", fmt.Errorf("此资源没有可编辑的分配")
		}
		return "", libraryResult(save(r.Name, chosenAgents(options)))
	}})
}

func (d *Library) project(lib *ResourceLibrary, p *library.Project) {
	d.Host.PromptSheet(&core.Sheet{Title: filepath.Base(p.Dir), Body: func(c *ui.Context) {
		widgets.Paragraph(c, p.Dir)
		widgets.LinkRow(c, "项目指令", "编辑此项目的专用指令", func() {
			content := p.Instr
			opts := assignments(lib.Agents, p.InstrAgents)
			d.Host.PromptSheet(&core.Sheet{Title: "项目指令", Body: func(c *ui.Context) {
				widgets.Area(c, "指令正文", &content, 224)
				pickAgents(c, opts)
			}, Apply: func(context.Context) (string, error) {
				ids := chosenAgents(opts)
				return "", libraryResult(library.ProjectInstructions(p.Dir, library.ProjectInstr{Text: &content, Agents: &ids}))
			}})
		})
		for _, kind := range []string{"技能", "MCP 服务"} {
			widgets.SectionLabel(c, kind)
			for _, r := range lib.Categories[kind] {
				ids := p.Skills[r.Name]
				if kind == "MCP 服务" {
					ids = p.Servers[r.Name]
				}
				widgets.LinkRow(c.Key(kind+r.Name), r.Name, widgets.Fallback(strings.Join(ids, "、"), "未分配"), func() { d.assignProject(lib, p, kind, r.Name) })
			}
		}
	}})
}

func (d *Library) assignProject(lib *ResourceLibrary, p *library.Project, kind, name string) {
	ids := p.Skills[name]
	if kind == "MCP 服务" {
		ids = p.Servers[name]
	}
	opts := assignments(lib.agentsFor(kind), ids)
	d.Host.PromptSheet(&core.Sheet{Title: "项目分配", Submit: "应用到项目", Body: func(c *ui.Context) {
		widgets.KeyValue(c, kind, name)
		widgets.Paragraph(c, p.Dir)
		pickAgents(c, opts)
	}, Apply: func(context.Context) (string, error) {
		if kind == "技能" {
			return "", libraryResult(library.ProjectSkill(p.Dir, name, chosenAgents(opts)))
		}
		return "", libraryResult(library.ProjectServer(p.Dir, name, chosenAgents(opts)))
	}})
}
