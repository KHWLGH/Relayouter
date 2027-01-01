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
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type assignment struct {
	agent  widgets.Item
	on     bool
	shared []string
}

func (lib *ResourceLibrary) agentsFor(kind string) []widgets.Item {
	if kind == "技能" || kind == "MCP 服务" || kind == "指令集" || kind == "环境变量" || kind == "子 Agent" {
		return lib.Targets[kind]
	}
	var ids []string
	switch kind {
	case "命令":
		ids = library.CommandAgents
	case "规则":
		ids = library.RuleAgents
	}
	if len(ids) > 0 {
		return slices.DeleteFunc(slices.Clone(lib.Agents), func(a widgets.Item) bool {
			base, _, _ := strings.Cut(a.ID, "@wsl:")
			return !slices.Contains(ids, base)
		})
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
		out = append(out, assignment{agent: a, on: slices.Contains(current, a.ID)})
	}
	return out
}

// Magpie expands one global grant to every reader of the same file.
// A project is linked only if those readers also share the project path.
func (lib *ResourceLibrary) resourceAssignments(kind string, current []string, project bool) []assignment {
	targets := lib.agentsFor(kind)
	if project {
		targets = lib.projectTargets(kind)
	}
	options := assignments(targets, current)
	for i := range options {
		a := &options[i]
		peers := lib.shared[kind][a.agent.ID]
		if len(peers) == 0 {
			continue
		}
		if project {
			where := library.ProjectSkillsDir
			if kind == "MCP 服务" {
				where = library.ProjectMCPFile
			}
			path := where(a.agent.ID)
			if path == "" || slices.ContainsFunc(peers, func(id string) bool { return where(id) != path }) {
				continue
			}
		}
		a.shared = peers
		if slices.ContainsFunc(peers, func(id string) bool { return slices.Contains(current, id) }) {
			a.on = true
		}
	}
	return options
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
	agentChoices(c, options)
}

func agentChoices(c *ui.Context, options []assignment) {
	var shared []string
	ui.Row(c).FillWidth().Wrap().Gap(7).PaddingY(10).Children(func() {
		for i := range options {
			a := &options[i]
			toggle := func() {
				a.on = !a.on
				for j := range options {
					if slices.Contains(a.shared, options[j].agent.ID) {
						options[j].on = a.on
					}
				}
			}
			tip := a.agent.Name
			if len(a.shared) > 0 {
				group := append([]string{a.agent.ID}, a.shared...)
				slices.Sort(group)
				note := strings.Join(group, "、") + " 共用配置，选择会联动"
				tip += "  " + note
				if !slices.Contains(shared, note) {
					shared = append(shared, note)
				}
			}
			widgets.Tip(c, agentButton(c, "选择 "+a.agent.ID, a.agent, a.on, toggle).MaxWidth(210), tip)
		}
	})
	for _, note := range shared {
		widgets.Tip(c, widgets.Label(c, note, 13, widgets.Body).MarginBottom(6), note)
	}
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
	return agents[:min(len(agents), 7, max(1, int(room)/(targetSize+5)))]
}

func assignmentNote(kind string, r Resource, quick []widgets.Item) string {
	if r.Note == "" && len(quick) > 0 && len(r.Agents) > 0 {
		return i18n.F("已分配给 %d 个 Agent", len(r.Agents))
	}
	if kind == "指令集" || r.Note == "" {
		return widgets.Fallback(strings.Join(r.Agents, i18n.T("、")), i18n.T("未分配"))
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
	return widgets.Fallback(strings.Join(others, i18n.T("、")), i18n.T("未分配")) + "   /   " + r.Note
}

func (d *Library) quickAssignment(c *ui.Context, kind string, r Resource, agent widgets.Item, icon string, peers []string) {
	on := slices.Contains(r.Agents, agent.ID) || slices.ContainsFunc(peers, func(id string) bool { return slices.Contains(r.Agents, id) })
	label := i18n.F("将 %s 分配给 %s", r.Name, agent.Name)
	if on {
		label = i18n.F("从 %s 取消分配 %s", agent.Name, r.Name)
	}
	button := widgets.Action(c, label, func() {
		d.Host.Change("已更新 "+agent.Name+" 的"+kind, func() error {
			return setAssignment(kind, r.Name, agent.ID, !on)
		})
	}).Size(targetSize, targetSize).Shrink(0).Radius(6).Disabled(d.Saving || d.Shelf.Busy)
	if on {
		button.Border(1, widgets.Ink)
	} else if !button.Hovered() {
		button.Opacity(.55)
	}
	if len(peers) > 0 {
		label += "，同时影响 " + strings.Join(peers, "、")
	}
	widgets.Tip(c, button, label).Children(func() {
		widgets.Brand(c, agent.ID, icon, 18)
		if on {
			ui.Box(c).Absolute().Right(-1).Bottom(-1).Size(11, 11).Radius(6).Background(widgets.Ink).Center().IgnoreInput(true).Children(func() {
				widgets.Icon(c, "ok", 9, widgets.Reverse)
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
		current, err := storedServer(name)
		if err != nil {
			return err
		}
		if current.Hidden {
			return core.ErrChanged
		}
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
	if d.Section == "Library" && d.projectFilter != "" && slices.Contains(projectKinds, kind) {
		for _, p := range lib.projects {
			if p.Dir == d.projectFilter {
				d.assignProject(lib, p, kind, r, d.Tell)
				return
			}
		}
		d.Tell("项目已移除，请刷新并重新选择项目")
		return
	}
	d.Host.PromptSheet(d.assignmentSheet(lib, kind, r))
}

func (d *Library) assignmentSheet(lib *ResourceLibrary, kind string, r Resource) *core.Sheet {
	options := lib.resourceAssignments(kind, r.Agents, false)
	initial := chosenAgents(options)
	return &core.Sheet{Back: true, Title: r.Name, Submit: "保存分配", Dirty: func() bool {
		return !slices.Equal(initial, chosenAgents(options))
	}, Body: func(c *ui.Context) {
		widgets.KeyValue(c, "资源类型", r.kindLabel(kind))
		if kind == "插件" {
			widgets.Paragraph(c, "更改插件包的全局分配会覆盖其组件的单独分配。")
		}
		selected := chosenAgents(options)
		changed := !sameAgents(selected, r.Agents)
		if r.Note != "" && kind != "指令集" {
			widgets.RawParagraph(c, r.Note)
		}
		if !changed && (kind == "技能" || kind == "MCP 服务" || kind == "插件" || kind == "指令集") {
			label, note := "禁用", "暂停使用并保留分配"
			if kind == "技能" {
				label = "在本机禁用"
			}
			if r.disabled {
				label, note = "启用", "按已保存的分配恢复使用"
			}
			widgets.LinkRow(c, label, note, func() { d.confirmEnabled(lib, kind, r) })
		}
		if !changed && kind == "技能" {
			widgets.LinkRow(c, "技能设置", "备注、独立入口与本机扫描", func() { d.skillSettings(lib, r.Name) })
		}
		if !changed && kind == "指令集" {
			widgets.LinkRow(c, "编辑共享指令", "管理接收指令的 Agent", func() { d.editInstructions("") })
		}
		pickAgents(c, options)
		if len(selected) > 0 {
			widgets.LinkRow(c, "取消全部分配", "保存后撤下全局分配", func() {
				for i := range options {
					options[i].on = false
				}
			})
		}
		if changed {
			widgets.LinkRow(c, "撤销选择", "恢复上次保存的全局分配", func() { options = lib.resourceAssignments(kind, r.Agents, false) })
			widgets.Paragraph(c, "请先保存或撤销选择，再进行其他操作。")
			return
		}
		if slices.Contains(projectKinds, kind) && len(lib.projects) > 0 {
			widgets.SectionLabel(c, "项目分配")
			for _, p := range lib.projects {
				use := r.useIn(p.Dir)
				widgets.LinkRow(c.Key(p.Dir), filepath.Base(p.Dir), use.note()+"  "+p.Dir, func() { d.assignProject(lib, p, kind, r, d.Tell) })
			}
		}
	}, Apply: func(context.Context) (string, error) {
		if _, err := lib.current(); err != nil {
			return "", err
		}
		ids := chosenAgents(options)
		if sameAgents(ids, r.Agents) && kind != "指令集" {
			return "分配未修改", nil
		}
		if kind == "指令集" {
			return changeResult("已更新指令集分配", lib.assignSet(r.Note, ids))
		}
		if kind == "MCP 服务" && r.disabled {
			server, err := storedServer(r.Name)
			if err != nil {
				return "", err
			}
			server.Paused = ids
			return changeResult("已更新禁用期间的分配", libraryResult(library.SaveServer(r.Name, *server)))
		}
		if kind == "子 Agent" {
			if err := lib.checkSubagentAssignment([]string{r.Name}, ids); err != nil {
				return "", err
			}
		}
		save, ok := assignResource[kind]
		if !ok {
			return "", fmt.Errorf("此资源没有可编辑的分配")
		}
		return changeResult("已更新分配", libraryResult(save(r.Name, ids)))
	}, Success: d.Tell}
}

func (d *Library) confirmEnabled(lib *ResourceLibrary, kind string, r Resource) {
	verb := "禁用"
	if r.disabled {
		verb = "启用"
	}
	note := i18n.F(verb+"「%s」，保留资源和原分配。", r.Name)
	if kind == "技能" {
		note += " " + i18n.T("此开关仅对本机生效。")
	} else if kind == "MCP 服务" && r.disabled && len(r.Agents) == 0 {
		note += " " + i18n.T("没有原全局分配，启用后可手动选择 Agent。")
	}
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: verb + r.kindLabel(kind), Submit: verb, Body: func(c *ui.Context) {
		widgets.Paragraph(c, note)
		widgets.Paragraph(c, lib.removalImpact(kind, r))
	}, Apply: func(context.Context) (string, error) {
		if _, err := lib.current(); err != nil {
			return "", err
		}
		var err error
		on := r.disabled
		switch kind {
		case "技能":
			err = libraryResult(library.SkillHere(r.Name, on))
		case "MCP 服务":
			err = libraryResult(library.ServerOn(r.Name, on))
		case "插件":
			err = libraryResult(library.PluginOn(r.Name, on))
		case "指令集":
			change := library.InstructionsChange{On: map[string]bool{r.Note: on}}
			if on && len(r.Agents) > 0 {
				change.SetAgents = map[string][]string{r.Note: r.Agents}
			}
			err = libraryResult(library.SaveInstructions(change))
		}
		return changeResult("已"+verb, err)
	}, Success: d.Tell})
}

func (d *Library) project(lib *ResourceLibrary, p *library.Project) {
	d.Host.PromptSheet(d.projectSheet(lib, p, projectSearch{}))
}

type projectSearch struct {
	query    string
	assigned bool
}

func (d *Library) projectSheet(lib *ResourceLibrary, p *library.Project, search projectSearch) *core.Sheet {
	form := &core.Sheet{Title: filepath.Base(p.Dir)}
	done := d.reopen(lib, form.Title, func(_ context.Context, fresh *ResourceLibrary) (*core.Sheet, error) {
		for _, current := range fresh.projects {
			if current.Dir == p.Dir {
				reloaded := d.projectSheet(fresh, current, search)
				reloaded.Scroll.Y = form.Scroll.Y
				return reloaded, nil
			}
		}
		return nil, core.ErrChanged
	})
	form.Body = func(c *ui.Context) {
		widgets.Paragraph(c, p.Dir)
		d.projectOptions(c, lib, p, done)
		widgets.LinkRow(c, "安装项目技能", "从技能市场、本机目录或仓库添加到此项目", func() { d.importSource(lib, "技能", p.Dir, done) })
		widgets.LinkRow(c, "项目自有资源", "查看项目文件，接管或共享技能", func() { d.projectOwn(lib, p, done) })
		widgets.LinkRow(c, "项目 Pi 包", "添加、暂停或接管", func() { d.projectPi(lib, p) })
		widgets.LinkRow(c, "项目 Claude 插件", "分配已安装的插件", func() { d.projectClaude(lib, p) })
		widgets.LinkRow(c, "项目指令", "编辑此项目的专用指令", func() {
			content := p.Instr
			opts := assignments(lib.projectTargets("指令集"), p.InstrAgents)
			d.Host.PromptSheet(&core.Sheet{Back: true, Title: "项目指令", Dirty: func() bool {
				return content != p.Instr || !sameAgents(p.InstrAgents, chosenAgents(opts))
			}, Body: func(c *ui.Context) {
				if p.InstrWith != "" {
					for _, other := range lib.projects {
						if other != p && other.InstrWith == p.InstrWith {
							widgets.Paragraph(c, "正文同时更新到 "+other.Dir)
						}
					}
				}
				widgets.Area(c, "指令正文", &content, 224)
				pickAgents(c, opts)
			}, Apply: func(context.Context) (string, error) {
				if _, err := lib.current(); err != nil {
					return "", err
				}
				ids := chosenAgents(opts)
				return changeResult("已保存项目指令", libraryResult(library.ProjectInstructions(p.Dir, library.ProjectInstr{Text: &content, Agents: &ids})))
			}, Success: done})
		})
		widgets.SectionLabel(c, "资源分配")
		widgets.Row(c, 46).Gap(8).Children(func() {
			widgets.Flex(widgets.SearchField(c, "筛选项目资源", &search.query, "搜索名称、说明或 Agent")).Label(i18n.T("筛选项目资源"))
			ui.Checkbox(c, &search.assigned, i18n.T("已配置"))
			widgets.Button(c, "批量分配", false, func() { d.projectBatch(lib, p, done) }).Disabled(len(lib.projectBatchKinds()) == 0)
		})
		found := false
		for _, kind := range libraryKinds {
			if !slices.Contains(projectKinds, kind) && !isBundleKind(kind) || len(lib.Categories[kind]) == 0 {
				continue
			}
			started := false
			for _, r := range lib.Categories[kind] {
				use := r.useIn(p.Dir)
				if search.assigned && !use.configured() || !widgets.Matches(search.query, r.Name, r.Note, r.model, kind, use.note()) {
					continue
				}
				if !started {
					started, found = true, true
					widgets.SectionLabel(c, kind)
				}
				key := kind
				if isBundleKind(kind) {
					key = "插件"
				}
				widgets.LinkRow(c.Key(kind+r.Name), r.Name, use.note(), func() { d.assignProject(lib, p, key, r, done) })
			}
		}
		if !found {
			widgets.Empty(c, "没有符合条件的项目资源")
		}
	}
	return form
}

func projectSupports(kind, id string) bool {
	switch kind {
	case "技能":
		return library.ProjectSkillsDir(id) != ""
	case "MCP 服务":
		return library.ProjectMCPFile(id) != ""
	case "子 Agent":
		return library.ProjectSubagentsDir(id) != ""
	case "Hooks":
		return library.ProjectHooksFile(id) != ""
	case "指令集":
		return library.ProjectInstrFile(id) != ""
	case "插件":
		return library.ProjectSkillsDir(id) != "" || library.ProjectMCPFile(id) != "" || library.ProjectSubagentsDir(id) != "" || library.ProjectHooksFile(id) != ""
	}
	return false
}

func (lib *ResourceLibrary) projectTargets(kind string) []widgets.Item {
	return slices.DeleteFunc(slices.Clone(lib.Agents), func(a widgets.Item) bool { return !projectSupports(kind, a.ID) })
}

func (u projectUse) checkAgents(name string, ids []string) error {
	for _, id := range u.Off {
		if slices.Contains(ids, id) {
			return fmt.Errorf("%s", i18n.F("请先解除 %s 对 %s 的项目内禁用", name, id))
		}
	}
	return nil
}

func (lib *ResourceLibrary) projectChoices(kind, dir string, current []string) []assignment {
	if kind != "MCP 服务" && kind != "子 Agent" {
		return lib.resourceAssignments(kind, current, true)
	}
	options := installTargets(lib, kind, dir)
	for i := range options {
		a := &options[i]
		a.on = slices.Contains(current, a.agent.ID) || slices.ContainsFunc(a.shared, func(id string) bool { return slices.Contains(current, id) })
	}
	for _, id := range current {
		if !slices.ContainsFunc(options, func(a assignment) bool { return a.agent.ID == id }) {
			options = append(options, assignment{agent: widgets.Item{ID: id, Name: id}, on: true})
		}
	}
	return options
}

func (d *Library) assignProject(lib *ResourceLibrary, p *library.Project, kind string, r Resource, done func(string)) {
	name := r.Name
	use := r.useIn(p.Dir)
	opts := lib.projectChoices(kind, p.Dir, use.Agents)
	initial := chosenAgents(opts)
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: "项目分配", Submit: "应用到项目", Dirty: func() bool {
		return !slices.Equal(initial, chosenAgents(opts))
	}, Body: func(c *ui.Context) {
		widgets.KeyValue(c, r.kindLabel(kind), name)
		widgets.Paragraph(c, p.Dir)
		if len(r.Agents) > 0 {
			widgets.KeyValue(c, "全局分配", strings.Join(r.Agents, i18n.T("、")))
		}
		if len(use.ViaPlugin) > 0 {
			widgets.KeyValue(c, "随插件 "+r.bundle, strings.Join(use.ViaPlugin, "、"))
		}
		if (kind == "技能" || kind == "MCP 服务") && len(r.Agents)+len(use.Off) > 0 && sameAgents(chosenAgents(opts), use.Agents) {
			widgets.LinkRow(c, "项目内禁用", widgets.Fallback(strings.Join(use.Off, "、"), "管理全局分配的例外"), func() { d.projectOff(lib, kind, r, use, done) })
		}
		pickAgents(c, opts)
	}, Apply: func(context.Context) (string, error) {
		if _, err := lib.current(); err != nil {
			return "", err
		}
		ids := chosenAgents(opts)
		if err := use.checkAgents(name, ids); err != nil {
			return "", err
		}
		var err error
		switch kind {
		case "技能":
			err = libraryResult(library.ProjectSkill(p.Dir, name, ids))
		case "MCP 服务":
			server, readErr := storedServer(name)
			if readErr != nil {
				return "", readErr
			}
			if checkErr := checkProjectServer(p, name, server.Transport, ids); checkErr != nil {
				return "", checkErr
			}
			err = libraryResult(library.ProjectServer(p.Dir, name, ids))
		case "子 Agent":
			if err := lib.checkSubagentAssignment([]string{name}, ids); err != nil {
				return "", err
			}
			err = libraryResult(library.ProjectSubagents(p.Dir, []string{name}, ids))
		case "Hooks":
			err = libraryResult(library.ProjectHooks(p.Dir, []string{name}, ids))
		case "插件":
			err = libraryResult(library.ProjectPlugin(p.Dir, name, ids))
		default:
			return "", core.ErrChanged
		}
		return changeResult("已更新项目分配", err)
	}, Success: done})
}

func (d *Library) projectOff(lib *ResourceLibrary, kind string, r Resource, use projectUse, done func(string)) {
	supported := library.ProjectOffAgents()
	if kind == "技能" {
		supported = library.ProjectSkillOffAgents()
	}
	var targets []widgets.Item
	for _, id := range supported {
		if slices.Contains(r.Agents, id) {
			targets = append(targets, widgets.Item{ID: id, Name: id})
		}
	}
	options := assignments(targets, use.Off)
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: "项目内禁用", Submit: "保存例外", Dirty: func() bool {
		return !sameAgents(use.Off, chosenAgents(options))
	}, Body: func(c *ui.Context) {
		widgets.Paragraph(c, use.Dir+"\n在此项目内禁用「"+r.Name+"」的全局分配，取消选择即可恢复。")
		for i := range options {
			a := &options[i]
			widgets.Checked(c, "禁用 "+a.agent.Name, &a.on)
		}
		if len(options) == 0 {
			widgets.Empty(c, "当前全局分配不支持项目内禁用")
		}
	}, Apply: func(context.Context) (string, error) {
		if _, err := lib.current(); err != nil {
			return "", err
		}
		ids := chosenAgents(options)
		for _, id := range ids {
			if slices.Contains(use.Agents, id) {
				return "", fmt.Errorf("请先取消 %s 的项目分配", id)
			}
		}
		if kind == "技能" {
			return changeResult("已更新项目例外", libraryResult(library.ProjectSkillsOff(use.Dir, []string{r.Name}, ids)))
		}
		return changeResult("已更新项目例外", libraryResult(library.ProjectServerOff(use.Dir, r.Name, ids)))
	}, Success: done})
}
