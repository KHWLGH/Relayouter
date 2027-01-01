package resources

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func (d *Library) ResourceFilters() (project, assignment string) {
	if d.Sub == trashKind {
		return "", d.resourceFilter
	}
	if d.ResourceMenu.Selected == memoryKind && d.memoryScope != "" {
		return d.projectFilter, d.resourceFilter + "|" + d.memoryScope
	}
	return d.projectFilter, d.resourceFilter
}

// SetResourceFilters restores the saved project path and assignment tab
// after navigation has selected the category and Agent.
func (d *Library) SetResourceFilters(project, assignment string) {
	d.projectFilter = project
	if !supportsProjectFilter(d.ResourceMenu.Selected) {
		d.projectFilter = ""
	}
	d.resourceFilter, d.memoryScope = "", ""
	if d.Sub == trashKind {
		d.resourceFilter = assignment
		return
	}
	if d.ResourceMenu.Selected == memoryKind {
		d.resourceFilter, d.memoryScope, _ = strings.Cut(assignment, "|")
		return
	}
	if assignment == "assigned" || assignment == "free" || assignment == "off" && supportsExceptions(d.ResourceMenu.Selected) {
		d.resourceFilter = assignment
	}
}

// A project can both grant a resource and suppress a global grant. Neither
// list belongs in the global Agents field when editing or restoring.
type projectUse struct {
	Dir         string
	Agents, Off []string
	ViaPlugin   []string
	Worktrees   int
	Identity    [3]uint32
}

func (u projectUse) configured() bool { return len(u.Agents)+len(u.Off)+len(u.ViaPlugin) > 0 }

func (u projectUse) note() string {
	var parts []string
	if len(u.Agents) > 0 {
		parts = append(parts, strings.Join(u.Agents, "、"))
	}
	if len(u.ViaPlugin) > 0 {
		parts = append(parts, i18n.F("随插件 %s", strings.Join(u.ViaPlugin, "、")))
	}
	if len(u.Off) > 0 {
		parts = append(parts, i18n.F("项目内禁用 %s", strings.Join(u.Off, "、")))
	}
	if u.configured() && u.Worktrees > 0 {
		parts = append(parts, i18n.F("另有 %d 个工作树", u.Worktrees))
	}
	return widgets.Fallback(strings.Join(parts, "  "), i18n.T("未分配"))
}

var projectKinds = []string{"技能", "MCP 服务", "子 Agent", "Hooks", "插件"}

func supportsProjectFilter(kind string) bool {
	return kind == "项目" || kind == memoryKind || isBundleKind(kind) || slices.Contains(projectKinds, kind)
}

func pluginHas(b *library.Plugin, kind, name string) bool {
	switch kind {
	case "技能":
		return slices.Contains(b.Skills, name)
	case "MCP 服务":
		return slices.Contains(b.MCP, name)
	case "子 Agent":
		return slices.Contains(b.Subagents, name)
	case "Hooks":
		return slices.Contains(b.Hooks, name)
	}
	return false
}

func projectFields(p *library.Project, kind string) (on, off *map[string][]string) {
	switch kind {
	case "技能":
		return &p.Skills, &p.SkillsOff
	case "MCP 服务":
		return &p.Servers, &p.ServersOff
	case "子 Agent":
		return &p.Subagents, nil
	case "Hooks":
		return &p.Hooks, nil
	case "插件":
		return &p.Plugins, nil
	}
	return nil, nil
}

func projectAssignment(p *library.Project, kind, name string) projectUse {
	u := projectUse{Dir: p.Dir}
	if !p.MainOnly {
		u.Worktrees = len(p.Trees)
	}
	on, off := projectFields(p, kind)
	if on != nil {
		u.Agents = (*on)[name]
	}
	if off != nil {
		u.Off = (*off)[name]
	}
	return u
}

func (r Resource) useIn(dir string) projectUse {
	for _, use := range r.projects {
		if use.Dir == dir {
			return use
		}
	}
	return projectUse{Dir: dir}
}

func projectAgents(p *library.Project) []string {
	out := slices.Clone(p.InstrAgents)
	for _, kind := range projectKinds {
		on, off := projectFields(p, kind)
		for _, field := range []*map[string][]string{on, off} {
			if field != nil {
				for _, ids := range *field {
					out = append(out, ids...)
				}
			}
		}
	}
	if len(p.ClaudePlugins) > 0 {
		out = append(out, "claude")
	}
	if len(p.Pi) > 0 {
		out = append(out, "pi")
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (r Resource) allAgents() []string {
	if len(r.projects) == 0 {
		return r.Agents
	}
	out := slices.Clone(r.Agents)
	for _, p := range r.projects {
		out = append(out, p.Agents...)
		out = append(out, p.Off...)
		out = append(out, p.ViaPlugin...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Magpie used Active before individual switches. The default set exists
// even in libraries where it has never been saved explicitly.
func normalizeSets(in *library.Instructions) {
	if !slices.ContainsFunc(in.Sets, func(s library.InstrSet) bool { return s.ID == "default" }) {
		in.Sets = slices.Insert(in.Sets, 0, library.InstrSet{ID: "default"})
	}
	if in.Each {
		return
	}
	active := in.Active
	if !slices.ContainsFunc(in.Sets, func(s library.InstrSet) bool { return s.ID == active }) {
		active = "default"
	}
	for i := range in.Sets {
		s := &in.Sets[i]
		s.On, s.Agents, s.Picked = s.ID == active, nil, false
	}
	in.Each = true
}

func setAgents(s library.InstrSet, global []string) []string {
	if len(s.Agents) == 0 && !s.Picked {
		return global
	}
	return s.Agents
}

// Applied is Magpie's last write ledger. Router/shared-folder delivery and
// edits outside the app cannot be inferred from that ledger.
func recorded(a *library.Applied, kind, name string) bool {
	if a == nil {
		return false
	}
	var files []library.SubagentFile
	switch kind {
	case "技能":
		return slices.Contains(a.Skills, name)
	case "MCP 服务":
		return slices.Contains(a.MCP, name) || slices.Contains(a.Managed, name)
	case "环境变量":
		return slices.ContainsFunc(a.Env, func(v library.EnvEntry) bool { return v.Name == name })
	case "Hooks":
		return slices.ContainsFunc(a.Hooks, func(v library.HookEntry) bool { return v.Name == name })
	case "命令":
		files = a.Commands
	case "规则":
		files = a.Rules
	case "子 Agent":
		files = a.Subagents
	}
	return slices.ContainsFunc(files, func(v library.SubagentFile) bool { return v.Name == name })
}

func (r Resource) inScope(kind, agent, dir string) bool {
	if kind == "项目" {
		return (dir == "" || r.Note == dir) && (agent == "" || slices.Contains(r.Agents, agent))
	}
	if dir == "" && (agent == "" || slices.Contains(r.Agents, agent)) {
		return true
	}
	for _, p := range r.projects {
		if (dir == "" || p.Dir == dir) && (agent == "" || slices.Contains(p.Agents, agent) || slices.Contains(p.Off, agent) || slices.Contains(p.ViaPlugin, agent)) {
			return true
		}
	}
	return false
}

func supportsExceptions(kind string) bool {
	return kind == "技能" || kind == "MCP 服务"
}

func (r Resource) exceptionIn(agent, dir string) bool {
	return slices.ContainsFunc(r.projects, func(p projectUse) bool {
		return (dir == "" || p.Dir == dir) && len(p.Off) > 0 && (agent == "" || slices.Contains(p.Off, agent))
	})
}

func (d *Library) listKey(kind string) [5]string {
	return [5]string{kind, d.resourceFilter, d.ResourceQuery, d.AgentFilter, d.projectFilter}
}

func (d *Library) filteredView() bool {
	return d.resourceFilter != "" || d.ResourceQuery != "" || d.AgentFilter != "" || d.projectFilter != ""
}

func (d *Library) filtered(kind string, lib *ResourceLibrary, items []Resource) []Resource {
	if !d.filteredView() {
		return items
	}
	var shown []Resource
	for _, r := range items {
		inScope := r.inScope(kind, d.AgentFilter, d.projectFilter)
		// With a scope, an assignment elsewhere must not hide a resource
		// the selected Agent or project has yet to receive.
		configured := inScope && len(r.Agents)+len(r.projects) > 0
		switch d.resourceFilter {
		case "free":
			inScope = !configured
		case "assigned":
			inScope = configured
		case "off":
			inScope = r.exceptionIn(d.AgentFilter, d.projectFilter)
		}
		if inScope && (lib.matches(r, d.ResourceQuery) || kind == "技能" && !lib.skillTexts.original && lib.skillTexts.available() && widgets.Matches(d.ResourceQuery, lib.skillTexts.byText[r.Note])) {
			shown = append(shown, r)
		}
	}
	if q := strings.TrimSpace(d.ResourceQuery); q != "" {
		// A selected resource should precede matches in other descriptions.
		i := slices.IndexFunc(shown, func(r Resource) bool {
			return strings.EqualFold(r.Name, q) || kind == "项目" && r.Note == q
		})
		if i > 0 {
			match := shown[i]
			copy(shown[1:i+1], shown[:i])
			shown[0] = match
		}
	}
	return shown
}

func (d *Library) menuCounts(lib *ResourceLibrary) []widgets.Item {
	menu := lib.Menu
	if d.AgentFilter == "" && d.projectFilter == "" && lib.memories.Data == nil && lib.native.Data == nil {
		return menu
	}
	menu = slices.Clone(menu)
	for i, item := range menu {
		if item.ID == ompKind {
			continue
		}
		if item.ID == memoryKind {
			if b := lib.memories.Data; b != nil {
				menu[i].Note = widgets.Number(b.counts[d.selectedMemoryScope(b)])
			}
			continue
		}
		project := d.projectFilter
		if !supportsProjectFilter(item.ID) {
			project = ""
		}
		if d.AgentFilter == "" && project == "" && !isBundleKind(item.ID) {
			continue
		}
		n := 0
		for _, r := range lib.Categories[item.ID] {
			if r.inScope(item.ID, d.AgentFilter, project) {
				n++
			}
		}
		if native := lib.native.Data; native != nil {
			for _, r := range native.Items[item.ID] {
				if r.inScope(item.ID, d.AgentFilter, project) {
					n++
				}
			}
		}
		menu[i].Note = widgets.Number(n)
	}
	return menu
}

// An offline Agent may still have saved assignments or a trash record.
// It belongs in the filter, but not in the targets for a new assignment.
func (lib *ResourceLibrary) indexAgents() {
	seen := map[string]bool{"": true}
	lib.scopeAgents = []widgets.NamedValue{{Name: "全部 Agent"}}
	for _, a := range lib.Agents {
		lib.scopeAgents = append(lib.scopeAgents, widgets.NamedValue{Value: a.ID, Name: a.Name})
		seen[a.ID] = true
	}
	var offline []string
	for _, rows := range lib.Categories {
		for _, row := range rows {
			for _, id := range row.allAgents() {
				if !seen[id] {
					offline = append(offline, id)
					seen[id] = true
				}
			}
		}
	}
	slices.Sort(offline)
	for _, id := range offline {
		lib.scopeAgents = append(lib.scopeAgents, widgets.NamedValue{Value: id, Name: id + "（未检测到）"})
	}
}

func (d *Library) scopeBar(c *ui.Context, lib *ResourceLibrary, kind string, shown []Resource) {
	if lib.scopeAgents == nil {
		lib.indexAgents()
	}
	agents := lib.scopeAgents
	projects := []widgets.NamedValue{{Name: "全部项目"}}
	for _, p := range lib.projects {
		projects = append(projects, widgets.NamedValue{Value: p.Dir, Name: filepath.Base(p.Dir) + "  " + p.Dir})
	}
	widgets.Row(c, 36).Gap(6).Children(func() {
		widgets.Flex(widgets.PickValue(c, "按 Agent 筛选", "Agents", widgets.NameOf(agents, d.AgentFilter), d.AgentFilter, agents, func(id string) { d.AgentFilter = id }))
		if supportsProjectFilter(kind) && (len(projects) > 1 || d.projectFilter != "") {
			widgets.Flex(widgets.PickValue(c, "按项目筛选", "项目", widgets.NameOf(projects, d.projectFilter), d.projectFilter, projects, func(dir string) { d.projectFilter = dir }))
		}
		if nativeKinds[kind] != "" {
			open := func() { d.nativeParts(lib, kind) }
			if d.DetailWidth() < 480 && supportsProjectFilter(kind) && len(projects) > 1 {
				widgets.Quick(c, "插件", "来自插件", open)
			} else {
				widgets.Button(c, "来自插件", false, open)
			}
		}
		if d.AgentFilter != "" || d.projectFilter != "" {
			widgets.Quick(c, "close", "清除查看范围", func() { d.AgentFilter, d.projectFilter = "", "" })
		}
		if managedScanner(kind).all != nil {
			check := func() { d.checkContent(lib, kind) }
			if d.DetailWidth() < 560 {
				widgets.Quick(c, "内容检查", "内容检查  整个分类", check)
			} else {
				widgets.Tip(c, widgets.Button(c, "内容检查", false, check), "检查整个分类")
			}
		}
		if batchSupported(kind) && len(shown) > 0 {
			widgets.Button(c, "多选", false, func() {
				d.selection = &resourceSelection{key: d.listKey(kind), catalog: lib, checked: map[string]bool{}}
			}).Disabled(d.Saving || d.Shelf.Busy)
		}
	})
	widgets.Rule(c)
}

func (d *Library) rowNote(kind string, r Resource, quick []widgets.Item) string {
	if kind == "MCP 服务" && r.Transport != "" {
		note := r.Transport
		if r.Connection != "" {
			note = i18n.F("%s（%s）", note, i18n.T(r.Connection))
		}
		if r.Note != "" {
			note = i18n.F("%s，%s", note, r.Note)
		}
		r.Note = note
	}
	if kind == "项目" {
		return r.Note
	}
	var parts []string
	if r.disabled {
		parts = append(parts, i18n.T("已禁用"))
	} else if kind == "MCP 服务" && len(r.Agents)+len(r.projects) == 0 && d.projectFilter == "" {
		parts = append(parts, i18n.T("已启用，未分配"))
		if r.Note != "" {
			parts = append(parts, r.Note)
		}
		return strings.Join(parts, "  ")
	}
	if r.external {
		parts = append(parts, i18n.T("外部链接"))
	}
	if d.projectFilter != "" {
		use := r.useIn(d.projectFilter)
		if d.AgentFilter != "" && !r.inScope(kind, d.AgentFilter, d.projectFilter) {
			parts = append(parts, i18n.F("未分配给 %s", d.AgentFilter))
		} else {
			parts = append(parts, use.note())
		}
		if kind == "技能" && r.Note != "" {
			parts = append(parts, r.Note)
		}
		return strings.Join(parts, "  ")
	}
	if len(r.projects) > 0 {
		parts = append(parts, i18n.F("%d 个项目", len(r.projects)))
		if r.exceptionIn(d.AgentFilter, "") {
			parts = append(parts, i18n.T("有项目内禁用"))
		}
	}
	if r.subRules > 0 {
		parts = append(parts, i18n.F("%d 条子规则", r.subRules))
	}
	if kind == "技能" && r.Note != "" {
		parts = append(parts, r.Note)
	} else if len(r.projects) == 0 || len(r.Agents) > 0 {
		parts = append(parts, assignmentNote(kind, r, quick))
	}
	return strings.Join(parts, "  ")
}

func (r Resource) rowHint(kind, note string) string {
	if kind == "项目" {
		return note
	}
	lines := []string{note}
	if kind == "技能" && r.Note != "" {
		lines = append(lines, impact(r))
	}
	if !r.disabled && len(r.Agents) > 0 && kind != "指令集" && kind != "插件" {
		lines = append(lines, i18n.F("Magpie 直接写入记录 %d/%d", r.written, len(r.Agents)))
	}
	return strings.Join(lines, "\n")
}
