package main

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
)

type resourceLibrary struct {
	menu       []item
	categories map[string][]resource
	agents     []item
	projects   []*library.Project
}
type resource struct {
	name, note string
	agents     []string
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

func readLibrary(ctx context.Context) (*resourceLibrary, error) {
	saved, err := storedLibrary()
	if err != nil {
		return nil, err
	}
	out := &resourceLibrary{categories: map[string][]resource{}}
	for _, t := range library.Targets() {
		if t.Gone || t.Agent == nil {
			continue
		}
		out.agents = append(out.agents, item{t.Agent.ID, t.Agent.Name, ""})
	}
	add := func(kind, name, note string, agents []string) {
		out.categories[kind] = append(out.categories[kind], resource{name, note, agents})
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
		note := fmt.Sprintf("%d 项", len(out.categories[kind]))
		if kind == "指令集" && len(out.categories[kind]) == 0 {
			note = "共享指令"
		}
		out.menu = append(out.menu, item{kind, kind, note})
	}
	return out, ctx.Err()
}

func (d *desktop) libraryView(c *ui.Context, lib *resourceLibrary) {
	d.split(c, &d.resourceMenu, "资源类型", lib.menu, func(name string) { d.resourceQuery = ""; d.sub = name }, func(kind string) {
		items := lib.categories[kind]
		titleRow(c, kind, fmt.Sprintf("本机资源   /   %d 项", len(items)), func() {
			switch kind {
			case "技能":
				button(c, "新建技能", false, d.newSkill)
				button(c, "安装技能", true, d.installSkill)
			case "MCP 服务":
				button(c, "＋  添加服务", true, func() { d.editServer("") })
			case "指令集":
				button(c, "编辑共享指令", true, func() { d.editInstructions("") })
			case "项目":
				button(c, "添加项目", true, func() {
					d.editText("添加项目", "本机项目目录", "", false, func(v string) error {
						if !filepath.IsAbs(v) {
							return fmt.Errorf("请填写完整的本机目录")
						}
						return libraryResult(library.AddProject(v))
					})
				})
			case "规则", "命令", "环境变量", "Hooks", "子 Agent":
				button(c, "＋  新建"+kind, true, func() { d.editResource(kind, "") })
			}
		})
		rule(c)
		row(c, 71).Gap(12).Children(func() {
			flex(searchField(c, "本机资源查询", &d.resourceQuery, "搜索"+kind+"或分配的 Agent"))
			if kind == "插件" {
				button(c, "管理插件", false, func() { d.visit("Advanced", "插件") })
			}
		})
		shown := items
		if d.resourceQuery != "" {
			shown = nil
			for _, v := range items {
				if matches(d.resourceQuery, v.name, v.note, strings.Join(v.agents, " ")) {
					shown = append(shown, v)
				}
			}
		}
		if len(shown) == 0 {
			empty(c, "暂无匹配的"+kind)
			if kind == "技能" || kind == "MCP 服务" {
				button(c, "发现本机资源", false, d.discover)
			}
			return
		}
		ui.List(c.Key(d.resourceQuery), nil, len(shown), func(i int) {
			d.resourceRow(c, lib, kind, shown[i])
		}).FillWidth().MinHeight(0).Basis(0).Grow(1)
	})
}

func (d *desktop) resourceRow(c *ui.Context, lib *resourceLibrary, kind string, r resource) {
	edit := func() {
		switch kind {
		case "技能":
			d.editSkill(r.name, "")
		case "MCP 服务":
			d.editServer(r.name)
		case "指令集":
			d.editInstructions(r.note)
		case "项目":
			for _, p := range lib.projects {
				if p.Dir == r.note {
					d.project(lib, p)
					return
				}
			}
		case "插件":
			d.visit("Advanced", "插件")
		default:
			d.editResource(kind, r.name)
		}
	}
	row(c.Key(kind+r.name+r.note), 62).Gap(7).Children(func() {
		flex(action(c, "打开 "+r.name, edit)).Height(54).Justify(ui.Start).PaddingX(6).Children(func() {
			flex(ui.Column(c)).Gap(4).Children(func() {
				label(c, r.name, 15, ink).FontWeight(600).Tooltip(r.name)
				note := r.note
				if kind != "项目" {
					assigned := fallback(strings.Join(r.agents, "、"), "未分配")
					if note == "" || kind == "指令集" {
						note = assigned
					} else {
						note = assigned + "   /   " + note
					}
				}
				label(c, note, 13, body).Tooltip(note)
			})
		})
		if kind == "MCP 服务" {
			button(c, "检查", false, func() { d.checkServer(r.name) })
		}
		verb := "编辑"
		if kind == "项目" || kind == "插件" {
			verb = "管理"
		}
		button(c, verb, false, edit)
		if assignResource[kind] != nil {
			button(c, "分配", false, func() { d.manageResource(lib, kind, r) })
		}
	})
	rule(c)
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
func (d *desktop) syncLibrary() {
	d.confirm("同步资源分配", "根据资源库当前分配，更新对应 Agent 的本机配置与项目文件。", "同步", func() error { return libraryResult(library.Sync()) })
}
func (d *desktop) discover() {
	var found []item
	d.promptSheet(&sheet{title: "扫描本机资源", submit: "开始扫描", body: func(c *ui.Context) {
		paragraph(c, "Magpie 会检查本机 Agent 的技能和 MCP 服务，接收手动放入资源库的目录，并修复已移动或删除的资源链接。")
	}, apply: func(ctx context.Context) (string, error) {
		v, err := library.Read(nil)
		if err != nil {
			return "", err
		}
		for _, skill := range v.FoundSkills {
			found = append(found, item{"技能", skill.Name, strings.Join(skill.Agents, "、")})
		}
		for _, m := range v.FoundServers {
			if m.Server != nil {
				found = append(found, item{"MCP 服务", m.Server.Name, m.Server.Transport})
			}
		}
		return "", nil
	}, success: func(string) {
		filter := ""
		d.promptSheet(&sheet{title: "发现的资源", body: func(c *ui.Context) {
			if len(found) == 0 {
				empty(c, "未发现可导入的本机资源")
				return
			}
			searchField(c, "筛选发现", &filter, "搜索资源")
			for _, e := range found {
				if !matches(filter, e.name, e.id, e.note) {
					continue
				}
				linkRow(c.Key(e.id+e.name), e.name, e.id+"   /   "+e.note, func() {
					d.confirm("导入"+e.id, "将 "+e.name+" 加入资源库并交由 Magpie 管理。", "导入", func() error {
						if e.id == "技能" {
							return libraryResult(library.ImportSkill(e.name))
						}
						return libraryResult(library.ImportServer(e.name))
					})
				})
			}
		}})
	}})
}

type assignment struct {
	agent item
	on    bool
}

func assignments(lib *resourceLibrary, current []string) []assignment {
	var out []assignment
	candidates := slices.Clone(lib.agents)
	for _, id := range current {
		if !slices.ContainsFunc(candidates, func(a item) bool { return a.id == id }) {
			candidates = append(candidates, item{id, id, ""})
		}
	}
	for _, a := range candidates {
		out = append(out, assignment{a, slices.Contains(current, a.id)})
	}
	return out
}
func chosenAgents(options []assignment) []string {
	out := []string{}
	for _, a := range options {
		if a.on {
			out = append(out, a.agent.id)
		}
	}
	return out
}
func pickAgents(c *ui.Context, options []assignment) {
	sectionLabel(c, "分配给 Agent")
	for i := range options {
		a := &options[i]
		checked(c.Key(a.agent.id), a.agent.name, &a.on)
	}
	if len(options) == 0 {
		empty(c, "尚未检测到可分配的 Agent")
	}
}

var assignResource = map[string]func(string, []string) (*library.Result, error){
	"技能": library.SkillAgents, "MCP 服务": library.ServerAgents, "Hooks": library.HookAgents,
	"规则": library.RuleAgentsSet, "子 Agent": library.SubagentAgentsSet,
	"环境变量": library.EnvAgents, "命令": library.CommandAgentsSet, "插件": library.PluginAgents,
}

func (d *desktop) manageResource(lib *resourceLibrary, kind string, r resource) {
	options := assignments(lib, r.agents)
	d.promptSheet(&sheet{title: r.name, submit: "保存分配", body: func(c *ui.Context) {
		keyValue(c, "资源类型", kind)
		if r.note != "" {
			paragraph(c, r.note)
		}
		pickAgents(c, options)
		if (kind == "技能" || kind == "MCP 服务") && len(lib.projects) > 0 {
			sectionLabel(c, "项目分配")
			for _, p := range lib.projects {
				linkRow(c, filepath.Base(p.Dir), p.Dir, func() { d.assignProject(lib, p, kind, r.name) })
			}
		}
		if kind == "技能" || kind == "MCP 服务" {
			sectionLabel(c, "移除资源")
			linkRow(c, "移除"+kind, "从资源库和 Agent 移除", func() {
				d.confirm("移除"+kind, "移除 "+r.name+" 的本机副本和分配。", "移除", func() error {
					if kind == "技能" {
						return libraryResult(library.RemoveSkill(r.name))
					}
					return libraryResult(library.RemoveServer(r.name))
				})
			})
		}
	}, apply: func(context.Context) (string, error) {
		save, ok := assignResource[kind]
		if !ok {
			return "", fmt.Errorf("此资源没有可编辑的分配")
		}
		return "", libraryResult(save(r.name, chosenAgents(options)))
	}})
}

func (d *desktop) project(lib *resourceLibrary, p *library.Project) {
	d.promptSheet(&sheet{title: filepath.Base(p.Dir), body: func(c *ui.Context) {
		paragraph(c, p.Dir)
		linkRow(c, "项目指令", "编辑此项目的专用指令", func() {
			content := p.Instr
			opts := assignments(lib, p.InstrAgents)
			d.promptSheet(&sheet{title: "项目指令", body: func(c *ui.Context) {
				area(c, "指令正文", &content, 224)
				pickAgents(c, opts)
			}, apply: func(context.Context) (string, error) {
				ids := chosenAgents(opts)
				return "", libraryResult(library.ProjectInstructions(p.Dir, library.ProjectInstr{Text: &content, Agents: &ids}))
			}})
		})
		for _, kind := range []string{"技能", "MCP 服务"} {
			sectionLabel(c, kind)
			for _, r := range lib.categories[kind] {
				ids := p.Skills[r.name]
				if kind == "MCP 服务" {
					ids = p.Servers[r.name]
				}
				linkRow(c.Key(kind+r.name), r.name, fallback(strings.Join(ids, "、"), "未分配"), func() { d.assignProject(lib, p, kind, r.name) })
			}
		}
	}})
}
func (d *desktop) assignProject(lib *resourceLibrary, p *library.Project, kind, name string) {
	ids := p.Skills[name]
	if kind == "MCP 服务" {
		ids = p.Servers[name]
	}
	opts := assignments(lib, ids)
	d.promptSheet(&sheet{title: "项目分配", submit: "应用到项目", body: func(c *ui.Context) {
		keyValue(c, kind, name)
		paragraph(c, p.Dir)
		pickAgents(c, opts)
	}, apply: func(context.Context) (string, error) {
		if kind == "技能" {
			return "", libraryResult(library.ProjectSkill(p.Dir, name, chosenAgents(opts)))
		}
		return "", libraryResult(library.ProjectServer(p.Dir, name, chosenAgents(opts)))
	}})
}
