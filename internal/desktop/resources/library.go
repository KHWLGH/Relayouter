package resources

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type ResourceLibrary struct {
	Menu       []widgets.Item
	Categories map[string][]Resource
	Agents     []widgets.Item
	projects   []*library.Project
}

type Resource struct {
	Name, Note string
	Agents     []string
}

// Magpie's discovery pass also adopts folders and repairs broken links.
// Reading the saved format keeps navigation free of those side effects.
func storedLibrary() (*library.Library, error) {
	data, err := edit.Read(filepath.Join(settings.Dir(), "library.json"))
	if err != nil {
		return nil, err
	}
	saved := &library.Library{}
	if len(data) > 0 {
		if err := json.Unmarshal(data, saved); err != nil {
			return nil, err
		}
	}
	return saved, nil
}

func ReadLibrary(ctx context.Context) (*ResourceLibrary, error) {
	saved, err := storedLibrary()
	if err != nil {
		return nil, err
	}
	out := &ResourceLibrary{Categories: map[string][]Resource{}}
	for _, t := range library.Targets() {
		if t.Gone || t.Agent == nil {
			continue
		}
		out.Agents = append(out.Agents, widgets.Item{ID: t.Agent.ID, Name: t.Agent.Name, Note: ""})
	}
	add := func(kind, name, note string, agents []string) {
		out.Categories[kind] = append(out.Categories[kind], Resource{name, note, agents})
	}
	for _, v := range saved.Skills {
		if v != nil {
			add("技能", v.Name, v.Note, v.Agents)
		}
	}
	for _, v := range saved.MCP {
		if v != nil {
			add("MCP 服务", v.Name, v.Transport, v.Agents)
		}
	}
	for _, v := range saved.Commands {
		if v != nil {
			add("命令", v.Name, v.Description, v.Agents)
		}
	}
	for _, v := range saved.Rules {
		if v != nil {
			add("规则", v.Name, strings.Join(v.Paths, ", "), v.Agents)
		}
	}
	for _, v := range saved.Hooks {
		if v != nil {
			add("Hooks", v.Name, v.Event, v.Agents)
		}
	}
	for _, v := range saved.Subagents {
		if v != nil {
			add("子 Agent", v.Name, v.Description, v.Agents)
		}
	}
	for _, v := range saved.Env {
		if v != nil {
			add("环境变量", v.Name, "已隐藏变量值", v.Agents)
		}
	}
	for _, v := range saved.Plugins {
		if v != nil {
			add("插件", v.Name, v.Version, v.Agents)
		}
	}
	for _, v := range saved.Projects {
		if v != nil {
			out.projects = append(out.projects, v)
			add("项目", filepath.Base(v.Dir), v.Dir, nil)
		}
	}
	for _, s := range saved.Instructions.Sets {
		add("指令集", s.Name, s.ID, s.Agents)
	}
	for _, kind := range []string{"技能", "指令集", "MCP 服务", "项目", "子 Agent", "命令", "规则", "Hooks", "环境变量", "插件"} {
		note := fmt.Sprintf("%d 项", len(out.Categories[kind]))
		if kind == "指令集" && len(out.Categories[kind]) == 0 {
			note = "共享指令"
		}
		out.Menu = append(out.Menu, widgets.Item{ID: kind, Name: kind, Note: note})
	}
	return out, ctx.Err()
}

func (d *Library) LibraryView(c *ui.Context, lib *ResourceLibrary) {
	d.Split(c, &d.ResourceMenu, "资源类型", lib.Menu, func(name string) { d.ResourceQuery = ""; d.Sub = name }, func(kind string) {
		items := lib.Categories[kind]
		widgets.TitleRow(c, kind, fmt.Sprintf("本机资源   /   %d 项", len(items)), func() {
			switch kind {
			case "技能":
				widgets.Button(c, "新建技能", false, d.newSkill)
				widgets.Button(c, "安装技能", true, d.installSkill)
			case "MCP 服务":
				widgets.Button(c, "＋  添加服务", true, func() { d.editServer("") })
			case "指令集":
				widgets.Button(c, "编辑共享指令", true, func() { d.editInstructions("") })
			case "项目":
				widgets.Button(c, "添加项目", true, func() {
					d.Host.EditText("添加项目", "本机项目目录", "", false, func(v string) error {
						if !filepath.IsAbs(v) {
							return fmt.Errorf("请填写完整的本机目录")
						}
						return libraryResult(library.AddProject(v))
					})
				})
			case "规则", "命令", "环境变量", "Hooks", "子 Agent":
				widgets.Button(c, "＋  新建"+kind, true, func() { d.editResource(kind, "") })
			}
		})
		widgets.Rule(c)
		widgets.Row(c, 71).Gap(12).Children(func() {
			widgets.Flex(widgets.SearchField(c, "本机资源查询", &d.ResourceQuery, "搜索"+kind+"或分配的 Agent"))
			if kind == "插件" {
				widgets.Button(c, "管理插件", false, func() { d.Host.Visit("Advanced", "插件") })
			}
		})
		shown := items
		if d.ResourceQuery != "" {
			shown = nil
			for _, v := range items {
				if widgets.Matches(d.ResourceQuery, v.Name, v.Note, strings.Join(v.Agents, " ")) {
					shown = append(shown, v)
				}
			}
		}
		if len(shown) == 0 {
			widgets.Empty(c, "暂无匹配的"+kind)
			if kind == "技能" || kind == "MCP 服务" {
				widgets.Button(c, "发现本机资源", false, d.Discover)
			}
			return
		}
		ui.List(c.Key(d.ResourceQuery), nil, len(shown), func(i int) {
			d.resourceRow(c, lib, kind, shown[i])
		}).FillWidth().MinHeight(0).Basis(0).Grow(1)
	})
}

func (d *Library) resourceRow(c *ui.Context, lib *ResourceLibrary, kind string, r Resource) {
	edit := func() {
		switch kind {
		case "技能":
			d.editSkill(r.Name, "")
		case "MCP 服务":
			d.editServer(r.Name)
		case "指令集":
			d.editInstructions(r.Note)
		case "项目":
			for _, p := range lib.projects {
				if p.Dir == r.Note {
					d.project(lib, p)
					return
				}
			}
		case "插件":
			d.Host.Visit("Advanced", "插件")
		default:
			d.editResource(kind, r.Name)
		}
	}
	widgets.Row(c.Key(kind+r.Name+r.Note), 62).Gap(7).Children(func() {
		widgets.Flex(widgets.Action(c, "打开 "+r.Name, edit)).Height(54).Justify(ui.Start).PaddingX(6).Children(func() {
			widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
				widgets.Label(c, r.Name, 15, widgets.Ink).FontWeight(600).Tooltip(r.Name)
				note := r.Note
				if kind != "项目" {
					assigned := widgets.Fallback(strings.Join(r.Agents, "、"), "未分配")
					if note == "" || kind == "指令集" {
						note = assigned
					} else {
						note = assigned + "   /   " + note
					}
				}
				widgets.Label(c, note, 13, widgets.Body).Tooltip(note)
			})
		})
		if kind == "MCP 服务" {
			widgets.Button(c, "检查", false, func() { d.checkServer(r.Name) })
		}
		verb := "编辑"
		if kind == "项目" || kind == "插件" {
			verb = "管理"
		}
		widgets.Button(c, verb, false, edit)
		if assignResource[kind] != nil {
			widgets.Button(c, "分配", false, func() { d.manageResource(lib, kind, r) })
		}
	})
	widgets.Rule(c)
}

func libraryResult(res *library.Result, err error) error {
	if err != nil {
		return err
	}
	if res == nil {
		return nil
	}
	if len(res.Problems) > 0 {
		p := res.Problems[0]
		return fmt.Errorf("已处理 %d 项，%d 个同步问题。%s %s %s", len(res.Changed), len(res.Problems), p.Agent, p.What, p.Error)
	}
	if len(res.Skipped) > 0 {
		return fmt.Errorf("已跳过 %d 项。%s", len(res.Skipped), res.Skipped[0].Error)
	}
	return nil
}

func (d *Library) SyncLibrary() {
	d.Host.Confirm("同步资源分配", "根据资源库当前分配，更新对应 Agent 的本机配置与项目文件。", "同步", func() error { return libraryResult(library.Sync()) })
}

func (d *Library) Discover() {
	var found []widgets.Item
	d.Host.PromptSheet(&core.Sheet{Title: "扫描本机资源", Submit: "开始扫描", Body: func(c *ui.Context) {
		widgets.Paragraph(c, "Magpie 会检查本机 Agent 的技能和 MCP 服务，接收手动放入资源库的目录，并修复已移动或删除的资源链接。")
	}, Apply: func(ctx context.Context) (string, error) {
		v, err := library.Read(nil)
		if err != nil {
			return "", err
		}
		for _, skill := range v.FoundSkills {
			found = append(found, widgets.Item{ID: "技能", Name: skill.Name, Note: strings.Join(skill.Agents, "、")})
		}
		for _, m := range v.FoundServers {
			if m.Server != nil {
				found = append(found, widgets.Item{ID: "MCP 服务", Name: m.Server.Name, Note: m.Server.Transport})
			}
		}
		return "", nil
	}, Success: func(string) {
		filter := ""
		d.Host.PromptSheet(&core.Sheet{Title: "发现的资源", Body: func(c *ui.Context) {
			if len(found) == 0 {
				widgets.Empty(c, "未发现可导入的本机资源")
				return
			}
			widgets.SearchField(c, "筛选发现", &filter, "搜索资源")
			for _, e := range found {
				if !widgets.Matches(filter, e.Name, e.ID, e.Note) {
					continue
				}
				widgets.LinkRow(c.Key(e.ID+e.Name), e.Name, e.ID+"   /   "+e.Note, func() {
					d.Host.Confirm("导入"+e.ID, "将 "+e.Name+" 加入资源库并交由 Magpie 管理。", "导入", func() error {
						if e.ID == "技能" {
							return libraryResult(library.ImportSkill(e.Name))
						}
						return libraryResult(library.ImportServer(e.Name))
					})
				})
			}
		}})
	}})
}

type assignment struct {
	agent widgets.Item
	on    bool
}

func assignments(lib *ResourceLibrary, current []string) []assignment {
	var out []assignment
	candidates := slices.Clone(lib.Agents)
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
	for i := range options {
		a := &options[i]
		widgets.Checked(c.Key(a.agent.ID), a.agent.Name, &a.on)
	}
	if len(options) == 0 {
		widgets.Empty(c, "尚未检测到可分配的 Agent")
	}
}

var assignResource = map[string]func(string, []string) (*library.Result, error){
	"技能": library.SkillAgents, "MCP 服务": library.ServerAgents, "Hooks": library.HookAgents,
	"规则": library.RuleAgentsSet, "子 Agent": library.SubagentAgentsSet,
	"环境变量": library.EnvAgents, "命令": library.CommandAgentsSet, "插件": library.PluginAgents,
}

func (d *Library) manageResource(lib *ResourceLibrary, kind string, r Resource) {
	options := assignments(lib, r.Agents)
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
		if kind == "技能" || kind == "MCP 服务" {
			widgets.SectionLabel(c, "移除资源")
			widgets.LinkRow(c, "移除"+kind, "从资源库和 Agent 移除", func() {
				d.Host.Confirm("移除"+kind, "移除 "+r.Name+" 的本机副本和分配。", "移除", func() error {
					if kind == "技能" {
						return libraryResult(library.RemoveSkill(r.Name))
					}
					return libraryResult(library.RemoveServer(r.Name))
				})
			})
		}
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
			opts := assignments(lib, p.InstrAgents)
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
	opts := assignments(lib, ids)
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
