package resources

import (
	"context"
	"crypto/sha256"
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
	Targets    map[string][]widgets.Item
	projects   []*library.Project
	icons      map[string]string
	revision   [32]byte
}

type Resource struct {
	Name, Note string
	Agents     []string
}

// Magpie's discovery pass also adopts folders and repairs broken links.
// Reading the saved format keeps navigation free of those side effects.
func libraryBytes() ([]byte, error) {
	return edit.Read(filepath.Join(settings.Dir(), "library.json"))
}

func storedLibrary() (*library.Library, error) {
	data, err := libraryBytes()
	if err != nil {
		return nil, err
	}
	return decodeLibrary(data)
}

func decodeLibrary(data []byte) (*library.Library, error) {
	saved := &library.Library{}
	if len(data) > 0 {
		if err := json.Unmarshal(data, saved); err != nil {
			return nil, err
		}
	}
	return saved, nil
}

func ReadLibrary(ctx context.Context) (*ResourceLibrary, error) {
	data, err := libraryBytes()
	if err != nil {
		return nil, err
	}
	saved, err := decodeLibrary(data)
	if err != nil {
		return nil, err
	}
	out := &ResourceLibrary{revision: sha256.Sum256(data), icons: map[string]string{}, Categories: map[string][]Resource{}, Targets: map[string][]widgets.Item{}}
	hidden := settings.Ref().AgentsHidden
	for _, t := range library.Targets() {
		if t.Gone || t.Agent == nil {
			continue
		}
		agent := widgets.Item{ID: t.Agent.ID, Name: t.Agent.Name}
		out.Agents = append(out.Agents, agent)
		out.icons[agent.ID] = t.Agent.Icon
		view := library.AgentView{ID: agent.ID, Covers: t.Covers, SharedBy: t.SharedBy}
		if view.HiddenIn(hidden) || t.Unreached != nil {
			continue
		}
		if t.Skills != "" {
			out.Targets["技能"] = append(out.Targets["技能"], agent)
		}
		if t.MCP != nil {
			out.Targets["MCP 服务"] = append(out.Targets["MCP 服务"], agent)
		}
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
		note := widgets.Number(len(out.Categories[kind]))
		out.Menu = append(out.Menu, widgets.Item{ID: kind, Name: kind, Note: note})
	}
	return out, ctx.Err()
}

func (d *Library) OpenResourceKind(kind string) {
	d.ResourceMenu.Selected, d.Sub = kind, kind
	d.ResourceMenu.Search, d.ResourceQuery, d.resourceFilter = "", "", ""
}

func (d *Library) LibraryView(c *ui.Context, lib *ResourceLibrary) {
	d.ResourceMenu.CategoryIcons = true
	d.Split(c, &d.ResourceMenu, "资源类型", lib.Menu, d.OpenResourceKind, func(kind string) {
		items := lib.Categories[kind]
		widgets.TitleRow(c, kind, fmt.Sprintf("本机资源   /   %d 项", len(items)), func() {
			switch kind {
			case "技能":
				widgets.IconButton(c, "plus", "新建技能", false, func() { d.newSkill(lib) })
				widgets.IconButton(c, "export", "安装技能", true, func() { d.installSkill(lib) })
			case "MCP 服务":
				widgets.IconButton(c, "plus", "添加服务", true, func() { d.editServer("") })
			case "指令集":
				widgets.IconButton(c, "edit", "编辑共享指令", true, func() { d.editInstructions("") })
			case "项目":
				widgets.IconButton(c, "folder", "添加项目", true, func() {
					d.Host.EditText("添加项目", "本机项目目录", "", false, func(v string) error {
						if !filepath.IsAbs(v) {
							return fmt.Errorf("请填写完整的本机目录")
						}
						return libraryResult(library.AddProject(v))
					})
				})
			case "规则", "命令", "环境变量", "Hooks", "子 Agent":
				widgets.IconButton(c, "plus", "新建"+kind, true, func() { d.editResource(kind, "") })
			case "插件":
				widgets.IconButton(c, "插件", "管理插件", false, func() { d.Host.Visit("Advanced", "插件") })
			}
		})
		widgets.Rule(c)
		filter := ""
		widgets.Row(c, 51).Gap(8).Children(func() {
			search := widgets.Tip(c, widgets.Flex(widgets.SearchField(c, "本机资源查询", &d.ResourceQuery, "搜索"+kind+"或 Agent")), "搜索资源   Ctrl F")
			if d.FocusResource {
				d.FocusResource = false
				search.Focus()
			}
			if kind != "项目" {
				widgets.ChoiceBar(c, "资源分配", d.resourceFilter, resourceFilters, false, func(value string) { d.resourceFilter = value })
				filter = d.resourceFilter
			}
		})
		shown := items
		if d.ResourceQuery != "" || filter != "" {
			shown = nil
			for _, v := range items {
				if filter == "assigned" && len(v.Agents) == 0 || filter == "free" && len(v.Agents) > 0 {
					continue
				}
				if lib.matches(v, d.ResourceQuery) {
					shown = append(shown, v)
				}
			}
		}
		if len(shown) == 0 {
			widgets.Empty(c, "暂无匹配的"+kind)
			if len(items) > 0 {
				widgets.IconButton(c, "close", "清除筛选", false, func() { d.ResourceQuery, d.resourceFilter = "", "" })
			} else if kind == "技能" || kind == "MCP 服务" {
				widgets.IconButton(c, "folder", "发现本机资源", false, d.Discover)
			}
			return
		}
		room := d.DetailWidth() - 220
		if kind == "MCP 服务" {
			room -= 35
		}
		quick := quickTargets(lib.Targets[kind], room)
		ui.List(c.Key(filter).Key(d.ResourceQuery), nil, len(shown), func(i int) {
			d.resourceRow(c, lib, kind, shown[i], quick)
		}).FillWidth().MinHeight(0).Basis(0).Grow(1)
	})
}

var resourceFilters = []widgets.NamedValue{{Name: "全部"}, {Value: "assigned", Name: "已分配"}, {Value: "free", Name: "未分配"}}

func (lib *ResourceLibrary) matches(r Resource, query string) bool {
	if widgets.Matches(query, r.Name, r.Note) {
		return true
	}
	for _, id := range r.Agents {
		if widgets.Matches(query, id) || slices.ContainsFunc(lib.Agents, func(a widgets.Item) bool {
			return a.ID == id && widgets.Matches(query, a.Name)
		}) {
			return true
		}
	}
	return false
}

func (d *Library) resourceRow(c *ui.Context, lib *ResourceLibrary, kind string, r Resource, quick []widgets.Item) {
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
	c = c.Key(kind + "\x00" + r.Name + "\x00" + r.Note)
	widgets.Row(c, 56).Gap(5).Children(func() {
		widgets.Flex(widgets.Action(c, "打开 "+r.Name, edit)).Height(49).Justify(ui.Start).PaddingX(5).Children(func() {
			widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
				widgets.Tip(c, widgets.Label(c, r.Name, 15, widgets.Ink).FontWeight(600), r.Name)
				note := r.Note
				if kind != "项目" {
					note = assignmentNote(kind, r, quick)
				}
				widgets.Tip(c, widgets.Label(c, note, 13, widgets.Body), note)
			})
		})
		for _, target := range quick {
			d.quickAssignment(c, kind, r, target, lib.icons[target.ID])
		}
		if kind == "MCP 服务" {
			widgets.Quick(c, "test", "检查 "+r.Name, func() { d.checkServer(r.Name) })
		}
		widgets.Quick(c, "edit", "编辑 "+r.Name, edit)
		if assignResource[kind] != nil {
			widgets.Tip(c, widgets.IconAction(c, "路由组", "分配 "+r.Name, func() { d.manageResource(lib, kind, r) }), "管理 Agent 与项目分配").Disabled(d.Saving || d.Shelf.Busy)
		}
		if kind != "指令集" || r.Note != "default" {
			label := "删除 " + r.Name
			if kind == "项目" {
				label = "移除项目 " + r.Name
			}
			widgets.Quick(c, "trash", label, func() { d.confirmRemove(lib, kind, r) }).Disabled(d.Saving || d.Shelf.Busy)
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
	if len(res.Unremoved) > 0 {
		return fmt.Errorf("未能移除 %d 项。%s", len(res.Unremoved), res.Unremoved[0].Error)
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
