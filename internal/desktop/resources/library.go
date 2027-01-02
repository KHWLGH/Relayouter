package resources

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"gopkg.in/yaml.v3"
)

type ResourceLibrary struct {
	Menu        []widgets.Item
	Categories  map[string][]Resource
	Agents      []widgets.Item
	Targets     map[string][]widgets.Item
	shared      map[string]map[string][]string
	projects    []*library.Project
	bundles     map[string]bundleDetails
	scopeAgents []widgets.NamedValue
	icons       map[string]string
	hub         bool
	remote      []string
	omp         *library.OmpPlugins
	canRegroup  bool
	skillTexts  translations
	skillOrder  string
	skillRows   []Resource
	revision    [32]byte
	dir         string
	trashError  string
	sourceIssue string
	sources     []watchedSource
	lastDigest  time.Time
	changes     core.Dataset[sourceChanges]
	memories    core.Dataset[memoryBook]
	native      core.Dataset[NativeCatalog]
}

type Resource struct {
	Name, Note            string
	Transport, Connection string
	Agents                []string
	disabled              bool
	bundle                string
	bundleKind            string
	native                *nativeItem
	group                 string
	origin                string
	originRank            int
	mark                  ui.ImageSource
	toolTerms             string
	model                 string
	projects              []projectUse
	written               int
	subRules              int
	external              bool
	returnable            bool
	trash                 *trashInfo
}

// Magpie's discovery pass also adopts folders and repairs broken links.
// Reading the saved format keeps navigation free of those side effects.
func libraryBytes() ([]byte, error) {
	return edit.Read(filepath.Join(settings.Dir(), "library.json"))
}

func skillDescription(data []byte) string {
	body := strings.ReplaceAll(string(edit.TrimBOM(data)), "\r\n", "\n")
	rest, ok := strings.CutPrefix(body, "---\n")
	if !ok {
		return ""
	}
	header, _, ok := strings.Cut(rest, "\n---")
	var meta struct{ Description string }
	if !ok || yaml.Unmarshal([]byte(header), &meta) != nil {
		return ""
	}
	return strings.Join(strings.Fields(meta.Description), " ")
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
	// Magpie dereferences these entries during a sync. Leave a malformed
	// catalog untouched, including when the damaged row is in another kind.
	if slices.Contains(saved.Skills, nil) || slices.Contains(saved.MCP, nil) || slices.Contains(saved.Away, nil) ||
		slices.Contains(saved.Plugins, nil) || slices.Contains(saved.SkillGroups, nil) || slices.Contains(saved.Hooks, nil) ||
		slices.Contains(saved.Subagents, nil) || slices.Contains(saved.Env, nil) || slices.Contains(saved.Rules, nil) ||
		slices.Contains(saved.Commands, nil) || slices.ContainsFunc(saved.Projects, func(p *library.Project) bool {
		return p == nil || slices.Contains(p.Trees, nil)
	}) {
		return nil, fmt.Errorf("资源库含有空记录，请先修复资源库")
	}
	for _, a := range saved.Applied {
		if a == nil {
			return nil, fmt.Errorf("资源库含有空的同步记录，请先修复资源库")
		}
	}
	return saved, nil
}

func ReadLibrary(ctx context.Context) (*ResourceLibrary, error) {
	trashMu.Lock()
	defer trashMu.Unlock()
	data, err := libraryBytes()
	if err != nil {
		return nil, err
	}
	saved, err := decodeLibrary(data)
	if err != nil {
		return nil, err
	}
	out := &ResourceLibrary{dir: settings.Dir(), revision: sha256.Sum256(data), Categories: map[string][]Resource{}}
	out.readTargets(saved)
	out.projects = saved.Projects
	out.hub = saved.MCPHub
	out.remote = slices.Clone(saved.RemoteAgents)
	out.omp = library.ReadOmpPlugins()
	add := func(kind string, row Resource) {
		for _, id := range row.Agents {
			if recorded(saved.Applied[id], kind, row.Name) {
				row.written++
			}
		}
		if slices.Contains(projectKinds, kind) {
			fromPlugin := row.bundle != "" && slices.ContainsFunc(saved.Plugins, func(b *library.Plugin) bool {
				return b.Name == row.bundle && !b.Off && pluginHas(b, kind, row.Name)
			})
			for _, p := range saved.Projects {
				use := projectAssignment(p, kind, row.Name)
				if fromPlugin {
					for _, id := range p.Plugins[row.bundle] {
						if projectSupports(kind, id) {
							use.ViaPlugin = append(use.ViaPlugin, id)
						}
					}
				}
				if use.configured() {
					row.projects = append(row.projects, use)
				}
			}
		}
		if kind == "插件" {
			kind = row.bundleKind
		}
		out.Categories[kind] = append(out.Categories[kind], row)
	}
	groups := map[string]int{}
	for index, group := range saved.SkillGroups {
		for _, name := range group.Skills {
			groups[name] = index
		}
	}
	for _, v := range saved.Skills {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		r := Resource{Name: v.Name, Note: v.Note, Agents: v.Agents, disabled: v.OffHere, bundle: v.Bundle, external: linkedSkill(v.Name)}
		r.origin, r.originRank = skillOrigin(v)
		if i, ok := groups[v.Name]; ok {
			r.group, r.originRank = saved.SkillGroups[i].Name, i-len(saved.SkillGroups)
		}
		r.returnable = v.Bundle == "" && v.Home != nil && (v.Home.Dir != "" || r.external && len(v.Home.Entries) > 0)
		if v.Bundle == "" && v.Source == nil {
			out.canRegroup = true
		}
		add("技能", r)
	}
	for _, v := range saved.MCP {
		agents := v.Agents
		if v.Hidden {
			agents = v.Paused
		}
		mode := ""
		if v.Hub == library.HubDirect {
			mode = "直连"
		} else if saved.MCPHub && !v.Hidden && len(v.Agents) > 0 {
			mode = "优先使用 Hub"
		}
		add("MCP 服务", Resource{Name: v.Name, Note: v.Note, Transport: v.Transport, Connection: mode, Agents: agents, disabled: v.Hidden, bundle: v.Bundle,
			mark: serverIcon(v), toolTerms: serverSearchTerms(v)})
	}
	for _, v := range saved.Commands {
		add("命令", Resource{Name: v.Name, Note: v.Description, Agents: v.Agents})
	}
	for _, v := range saved.Rules {
		add("规则", Resource{Name: v.Name, Note: strings.Join(v.Paths, ", "), Agents: v.Agents})
	}
	for _, v := range saved.Hooks {
		add("Hooks", Resource{Name: v.Name, Note: v.Event, Agents: v.Agents, bundle: v.Bundle})
	}
	for _, v := range saved.Subagents {
		model := subagentModelID(*v)
		add("子 Agent", Resource{Name: v.Name, Note: v.Description, model: model, Agents: v.Agents, external: v.File != "", bundle: v.Bundle})
	}
	for _, v := range saved.Env {
		add("环境变量", Resource{Name: v.Name, Note: "已隐藏变量值", Agents: v.Agents})
	}
	out.bundles = make(map[string]bundleDetails, len(saved.Plugins))
	for _, v := range saved.Plugins {
		info := describeBundle(v)
		out.bundles[v.Name] = info
		add("插件", Resource{Name: v.Name, Note: v.Version, Agents: v.Agents, bundleKind: info.kind, disabled: v.Off})
	}
	for _, v := range saved.Projects {
		add("项目", Resource{Name: filepath.Base(v.Dir), Note: v.Dir, Agents: projectAgents(v)})
	}
	if err := out.watchSources(ctx, saved, false); err != nil {
		return nil, err
	}
	for _, s := range saved.Instructions.Sets {
		add("指令集", Resource{
			Name: widgets.Fallback(s.Name, "默认指令集"), Note: s.ID, Agents: setAgents(s, saved.Instructions.Agents),
			disabled: !s.On, subRules: len(s.Subs), external: s.File != "",
		})
	}
	out.lastDigest = time.Now()
	out.readTrash(ctx)
	out.indexAgents()
	for _, kind := range libraryKinds {
		if isBundleKind(kind) && kind != claudeKind && kind != piKind && len(out.Categories[kind]) == 0 {
			continue
		}
		note := widgets.Number(len(out.Categories[kind]))
		if kind == memoryKind {
			note = ""
		}
		out.Menu = append(out.Menu, widgets.Item{ID: kind, Name: kind, Note: note})
		if kind == piKind && out.omp != nil {
			if item, visible := ompMenuItem(out.omp, settings.Ref().AgentsHidden); visible {
				out.Menu = append(out.Menu, item)
			}
		}
	}
	return out, ctx.Err()
}

// Committed changes invalidate the opener's revision. Rebuild the panel
// from disk so the next edit sees the new assignments and credentials.
func (d *Library) reopen(lib *ResourceLibrary, title string, build func(context.Context, *ResourceLibrary) (*core.Sheet, error)) func(string) {
	return func(message string) {
		d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
			fresh, err := ReadLibrary(ctx)
			if err != nil {
				return nil, err
			}
			if fresh.dir != lib.dir {
				return nil, core.ErrChanged
			}
			form, err := build(ctx, fresh)
			if err != nil {
				return nil, err
			}
			form.Opened = func() {
				form.Opened = nil
				d.Tell(message)
			}
			return form, nil
		})
	}
}

// Skill checks and browser sign-ins finish outside Sheet.Apply and
// therefore need to refresh the desktop's cached catalog themselves.
func (d *Library) refreshLibrary() {
	if host, ok := d.Host.(interface {
		InvalidateRelated()
		FetchSection(bool)
	}); ok {
		host.InvalidateRelated()
		host.FetchSection(true)
		return
	}
	d.Shelf.Stale = true
}

func (d *Library) OpenResourceKind(kind string) {
	d.ResourceMenu.Search = ""
	d.selectResourceKind(kind)
}

func (d *Library) selectResourceKind(kind string) {
	d.selection = nil
	d.ResourceMenu.Selected, d.Sub = kind, kind
	if !supportsProjectFilter(kind) {
		d.projectFilter = ""
	}
	d.ResourceQuery, d.resourceFilter, d.memoryScope = "", "", ""
	if kind == memoryKind && d.Shelf.Data != nil {
		d.Shelf.Data.memories.Stale = true
	}
}

func (d *Library) NewSubagent() { d.editResource("子 Agent", "") }

func (d *Library) OpenSharedInstructions() { d.editInstructions("") }

func (d *Library) OpenLibraryManager(lib *ResourceLibrary, kind string) {
	switch kind {
	case "技能":
		d.skillManagement(lib)
	case "MCP 服务":
		d.hubSettings(lib)
	}
}

func (d *Library) LibraryView(c *ui.Context, lib *ResourceLibrary) {
	if d.Sub == trashKind {
		d.resourceTrashView(c, lib)
		return
	}
	d.NativeCatalog(lib)
	d.changeNotice(c, lib)
	d.ResourceMenu.CategoryIcons = true
	d.Split(c, &d.ResourceMenu, "资源类型", d.menuCounts(lib), d.OpenResourceKind, func(kind string) {
		// Split falls back to the first visible category after a search or
		// removal. Switch scopes with it, keeping the category search intact.
		if kind != widgets.Fallback(d.ResourceMenu.Selected, "技能") {
			d.selectResourceKind(kind)
		}
		if kind == ompKind {
			d.ompView(c, lib)
			return
		}
		if kind == memoryKind {
			d.memoryView(c, lib)
			return
		}
		if isBundleKind(kind) {
			d.bundleView(c, lib, kind)
			return
		}
		items := lib.Categories[kind]
		if kind == "技能" {
			items = lib.orderedSkills(d.skillOrder)
		}
		shown := d.filtered(kind, lib, items)
		summary := fmt.Sprintf("本机资源   /   %d 项", len(shown))
		if d.DetailWidth() < 492 {
			summary = fmt.Sprintf("%d 项", len(shown))
		}
		widgets.TitleRow(c, kind, summary, func() {
			switch kind {
			case "技能":
				install := "安装技能"
				if d.projectFilter != "" {
					install = "项目安装"
				}
				if widgets.FitsChoices(c, widgets.Values([]string{"检查更新", install}), d.DetailWidth()-164) {
					widgets.Button(c, "检查更新", false, d.CheckSkillUpdates).Disabled(d.Saving || d.Shelf.Busy)
				} else {
					widgets.Quick(c, "refresh", "检查更新", d.CheckSkillUpdates).Disabled(d.Saving || d.Shelf.Busy)
				}
				widgets.IconButton(c, "plus", install, true, func() { d.OpenResourceImport(lib, kind) })
				widgets.MoreMenu(c, "技能选项", func(m *ui.Menu) {
					if m.Item(i18n.T("新建技能")).Chosen() {
						d.newSkill(lib)
					}
					if m.Item(i18n.T("技能分组")).Subtitle(i18n.T("整个资源库")).Chosen() {
						d.skillGroups(lib)
					}
					if m.Item(i18n.T("技能管理")).Subtitle(i18n.T("整个资源库")).Chosen() {
						d.OpenLibraryManager(lib, kind)
					}
					if i18n.Lang() != "en" && m.Item(i18n.T("翻译简介")).Subtitle(i18n.T("当前筛选结果")).Disabled(len(shown) == 0).Chosen() {
						d.translateDescriptions(&lib.skillTexts, true, skillAbouts(shown))
					}
					if lib.skillTexts.available() && m.Item(i18n.T(lib.skillTexts.toggleLabel())).Chosen() {
						lib.skillTexts.original = !lib.skillTexts.original
					}
					if lib.canRegroup && m.Item(i18n.T("重新识别来源")).Subtitle(i18n.T("整个资源库")).Chosen() {
						d.regroupSkills(lib)
					}
				}).Disabled(d.Saving || d.Shelf.Busy)
			case "MCP 服务":
				widgets.Button(c, "管理", false, func() { d.OpenLibraryManager(lib, kind) }).Label(i18n.T("MCP 管理"))
				widgets.IconButton(c, "plus", "添加服务", true, func() { d.addServer(lib) })
			case "指令集":
				widgets.IconButton(c, "plus", "新建指令集", false, d.newInstructionSet)
				widgets.IconButton(c, "edit", "编辑共享指令", true, d.OpenSharedInstructions)
			case "项目":
				widgets.IconButton(c, "folder", "添加项目", true, func() {
					d.Host.EditText("添加项目", "本机项目目录", "", false, func(v string) error {
						if !filepath.IsAbs(v) {
							return fmt.Errorf("请填写完整的本机目录")
						}
						return libraryResult(library.AddProject(v))
					})
				})
			case "子 Agent":
				widgets.IconButton(c, "folder", "导入", false, func() { d.OpenResourceImport(lib, kind) }).Label(i18n.T("导入子 Agent"))
				widgets.IconButton(c, "plus", "新建子 Agent", true, d.NewSubagent)
			case "规则", "命令", "环境变量", "Hooks":
				widgets.IconButton(c, "plus", "新建"+kind, true, func() { d.editResource(kind, "") })
			}
		})
		widgets.Rule(c)
		hint := i18n.F("搜索%s或 Agent", i18n.T(kind))
		if kind == "子 Agent" {
			hint = "搜索子 Agent、模型或说明"
		}
		d.resourceSearch(c, lib, kind, hint, shown)
		if len(shown) == 0 {
			if d.filteredView() {
				widgets.Empty(c, i18n.F("暂无匹配的%s", i18n.T(kind)))
				widgets.IconButton(c, "close", "清除筛选", false, func() { d.SetAgentFilter("") })
			} else {
				widgets.Empty(c, i18n.F("暂无%s", i18n.T(kind)))
			}
			return
		}
		room := d.DetailWidth() - 300
		if kind == "MCP 服务" {
			room -= 74
		}
		var quick []widgets.Item
		if (kind == "技能" || kind == "MCP 服务") && d.projectFilter == "" {
			targets := lib.Targets[kind]
			if d.AgentFilter != "" {
				i := slices.IndexFunc(targets, func(a widgets.Item) bool { return a.ID == d.AgentFilter })
				if i >= 0 {
					quick = targets[i : i+1]
				}
			} else {
				quick = quickTargets(targets, room)
			}
		}
		listKey := d.listKey(kind)
		if kind == "技能" {
			listKey[0] += d.skillOrder
		}
		widgets.List(c.Key(listKey), nil, len(shown), func(i int) {
			d.resourceRow(c, lib, kind, shown[i], quick)
		})
	})
}

// SearchTerms indexes names of resources and their controls. Never index connection values.
func (lib *ResourceLibrary) SearchTerms(r Resource) string {
	if r.bundleKind != "" && r.trash == nil {
		info := lib.bundles[r.Name]
		return info.description + " " + info.components
	}
	return strings.Join([]string{r.group, r.bundle, r.toolTerms, r.model, r.origin}, " ")
}

func (lib *ResourceLibrary) matches(r Resource, query string) bool {
	if r.bundleKind != "" && r.trash == nil {
		info := lib.bundles[r.Name]
		if widgets.Matches(query, info.description, info.components, r.bundleKind) {
			return true
		}
	}
	if widgets.Matches(query, r.Name, r.Note, r.Transport, r.Connection, i18n.T(r.Connection), r.bundle, r.group, r.model, r.toolTerms, r.origin) {
		return true
	}
	for _, p := range r.projects {
		if widgets.Matches(query, p.Dir) {
			return true
		}
	}
	for _, id := range r.allAgents() {
		if widgets.Matches(query, id) || slices.ContainsFunc(lib.Agents, func(a widgets.Item) bool {
			return a.ID == id && widgets.Matches(query, a.Name)
		}) {
			return true
		}
	}
	return false
}

func (d *Library) OpenResourceDetails(lib *ResourceLibrary, kind string, r Resource) {
	switch kind {
	case "技能":
		d.editSkill(r.Name, "")
	case "MCP 服务":
		d.serverOverview(lib, r)
	case "指令集":
		d.editInstructions(r.Note)
	case "项目":
		for _, p := range lib.projects {
			if p.Dir == r.Note {
				d.project(lib, p)
				return
			}
		}
	default:
		d.editResource(kind, r.Name)
	}
}

// A refresh can replace a definition without changing its display fields.
// A press or open menu belongs to the snapshot that presented the row.
type resourceRowKey struct {
	catalog          *ResourceLibrary
	kind, name, note string
}

func (d *Library) resourceRow(c *ui.Context, lib *ResourceLibrary, kind string, r Resource, quick []widgets.Item) {
	if r.disabled {
		quick = nil
	}
	open := func() { d.OpenResourceDetails(lib, kind, r) }
	label := "编辑 " + r.Name
	if kind == "MCP 服务" || kind == "项目" {
		label = "打开 " + r.Name
	}
	c = c.Key(resourceRowKey{lib, kind, r.Name, r.Note})
	widgets.Row(c, 56).Gap(5).Children(func() {
		if d.selection != nil {
			d.selectionRow(c, kind, r)
			return
		}
		item := widgets.Flex(widgets.Action(c, label, open)).Height(49).Justify(ui.Start).PaddingX(10).Gap(10)
		if d.ResourceQuery != "" && (strings.EqualFold(r.Name, d.ResourceQuery) || kind == "项目" && r.Note == d.ResourceQuery) {
			item.Background(widgets.SelectedFill)
		}
		item.Children(func() {
			if kind == "MCP 服务" {
				r.serverMark(c, 30)
			}
			widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
				widgets.RawTip(c, widgets.RawLabel(c, r.Name, 15, widgets.Ink).FontWeight(600), r.Name)
				display := r
				if kind == "技能" {
					display.Note = lib.skillTexts.show(r.Note)
				}
				note := d.rowNote(kind, display, quick)
				if kind == "子 Agent" {
					note = i18n.F("%s，%s", widgets.Fallback(r.model, i18n.T("模型由 Agent 选择")), note)
				}
				if r.group != "" {
					note = i18n.F("分组「%s」，%s", r.group, note)
				} else if kind == "技能" && d.skillOrder == "source" && r.bundle == "" && r.origin != "" {
					note = i18n.F("来自「%s」，%s", r.origin, note)
				}
				if r.bundle != "" {
					note = i18n.F("%s「%s」，%s", i18n.T(widgets.Fallback(lib.bundles[r.bundle].kind, "扩展")), r.bundle, note)
				}
				widgets.RawTip(c, widgets.RawLabel(c, note, 13, widgets.Body), r.rowHint(kind, note))
			})
		})
		for _, target := range quick {
			d.quickAssignment(c, kind, r, target, lib.icons[target.ID], lib.shared[kind][target.ID])
		}
		if kind == "MCP 服务" {
			widgets.Quick(c, "test", "检查连接 "+r.Name, func() { d.checkServer(lib, r.Name) })
			widgets.Quick(c, "edit", "编辑 "+r.Name, func() { d.editServer(r.Name) })
		}
		if assignResource[kind] != nil || kind == "指令集" {
			widgets.Tip(c, widgets.IconAction(c, "路由组", "分配 "+r.Name, func() { d.manageResource(lib, kind, r) }), "管理 Agent 与项目分配").Disabled(d.Saving || d.Shelf.Busy)
		}
		if kind == "项目" {
			widgets.Quick(c, "trash", "移除项目 "+r.Name, func() { d.confirmRemove(lib, kind, r) }).Disabled(d.Saving || d.Shelf.Busy)
		} else {
			d.resourceActions(c, lib, kind, r)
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
	if len(res.Unimported) > 0 {
		return committedIssue(fmt.Sprintf("%d 项未能导入，请重新扫描并检查导入结果", len(res.Unimported)))
	}
	if len(res.Unremoved) > 0 {
		return fmt.Errorf("未能移除 %d 项。%s", len(res.Unremoved), res.Unremoved[0].Error)
	}
	if len(res.Problems) > 0 {
		p := res.Problems[0]
		return committedIssue(i18n.F("已保存，%d 个同步问题。%s %s，请检查「同步分配」", len(res.Problems), p.Agent, p.What))
	}
	if len(res.Skipped) > 0 {
		return fmt.Errorf("已跳过 %d 项。%s", len(res.Skipped), res.Skipped[0].Error)
	}
	return nil
}

func (d *Library) SyncLibrary() {
	lib := d.Shelf.Data
	if lib == nil {
		return
	}
	d.Host.Prepare("同步资源分配", func(ctx context.Context) (*core.Sheet, error) {
		reviewed, err := lib.sourceChanges(ctx)
		if err != nil {
			return nil, err
		}
		if reviewed.catalog {
			return &core.Sheet{Title: "资源库配置有变化", Submit: "重新加载资源库", Body: func(c *ui.Context) {
				widgets.Paragraph(c, "请重新加载资源库，核对最新的分配后再同步。")
			}, SubmitLocal: func() {
				d.Host.PromptSheet(nil)
				d.reloadCatalog()
			}}, nil
		}
		trees, err := worktreeChanges(ctx, lib.projects)
		if err != nil {
			return nil, err
		}
		var report syncReport
		return &core.Sheet{Title: "同步资源分配", Submit: "同步", Body: func(c *ui.Context) {
			widgets.Paragraph(c, "按整个资源库的当前分配同步本机 Agent 与项目，包括筛选范围外的资源。Magpie 在修改 Agent 配置前保留备份。")
			widgets.KeyValue(c, "本机 Agent", widgets.Number(len(lib.Agents)))
			widgets.KeyValue(c, "项目", widgets.Number(len(lib.projects)))
			d.backgroundStatus(c)
			if lib.sourceIssue != "" {
				widgets.Paragraph(c, lib.sourceIssue+"，确认同步后将重新保存核对记录。")
			}
			if len(trees) > 0 {
				widgets.SectionLabel(c, "关联工作树变化")
				for _, tree := range trees {
					action := "撤下"
					if tree.add {
						action = "跟随"
					}
					widgets.KeyValue(c, action, tree.path)
				}
			}
			if len(reviewed.files) > 0 {
				widgets.SectionLabel(c, "外部文件变化")
				for _, source := range reviewed.files {
					widgets.KeyValue(c, source.label, source.stamp.State)
					widgets.RawParagraph(c, source.path)
				}
			}
			widgets.LinkRow(c, "重新检查", "更新文件和工作树预览", d.SyncLibrary)
		}, Apply: func(ctx context.Context) (string, error) {
			trashMu.Lock()
			defer trashMu.Unlock()
			if err := lib.checkSyncSources(ctx, reviewed); err != nil {
				return "", err
			}
			current, err := worktreeChanges(ctx, lib.projects)
			if err != nil {
				return "", err
			}
			if !slices.Equal(current, trees) {
				return "", core.ErrChanged
			}
			res, err := library.Sync()
			if err != nil {
				return "", err
			}
			report = newSyncReport(res)
			if err := lib.acceptSources(reviewed.files); err != nil {
				report.details = strings.TrimSpace(report.details + "\n" + core.ErrorText(err) + "，请重新核对资源文件。")
			}
			return "", nil
		}, Success: func(string) {
			d.observed.CompareAndSwap(lib, nil)
			d.lastBackground.issues = nil
			d.showSyncReport(report)
		}}, nil
	})
}

func (out *ResourceLibrary) readTargets(saved *library.Library) {
	out.shared = map[string]map[string][]string{"技能": {}, "MCP 服务": {}}
	out.icons = map[string]string{}
	out.Targets = map[string][]widgets.Item{}
	hidden := settings.Ref().AgentsHidden
	for _, t := range library.Targets() {
		if t.Gone || t.Agent == nil {
			continue
		}
		agent := widgets.Item{ID: t.Agent.ID, Name: t.Agent.Name}
		out.Agents = append(out.Agents, agent)
		out.icons[agent.ID] = t.Agent.Icon
		if len(t.SameSkills) > 0 {
			out.shared["技能"][agent.ID] = t.SameSkills
		}
		if len(t.SameMCP) > 0 {
			out.shared["MCP 服务"][agent.ID] = t.SameMCP
		}
		view := library.AgentView{ID: agent.ID, Covers: t.Covers, SharedBy: t.SharedBy}
		if view.HiddenIn(hidden) || t.Unreached != nil {
			continue
		}
		base, _, _ := strings.Cut(agent.ID, "@")
		if slices.Contains(library.SubagentAgents, base) {
			out.Targets["子 Agent"] = append(out.Targets["子 Agent"], agent)
		}
		if t.Skills != "" {
			out.Targets["技能"] = append(out.Targets["技能"], agent)
		}
		if t.MCP != nil {
			out.Targets["MCP 服务"] = append(out.Targets["MCP 服务"], agent)
		}
		if t.Instructions != "" && slices.Contains(saved.Instructions.Agents, agent.ID) {
			out.Targets["指令集"] = append(out.Targets["指令集"], agent)
		}
		if library.GivesEnv(t.Agent) {
			out.Targets["环境变量"] = append(out.Targets["环境变量"], agent)
		}
	}
	for _, id := range saved.RemoteAgents {
		if id == "" || slices.Contains(hidden, id) || slices.ContainsFunc(out.Agents, func(a widgets.Item) bool { return a.ID == id }) {
			continue
		}
		out.Targets["MCP 服务"] = append(out.Targets["MCP 服务"], widgets.Item{ID: id, Name: id + "（远程）"})
	}
}
