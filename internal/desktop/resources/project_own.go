package resources

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type projectSkill struct {
	dir     string
	row     library.OwnResource
	readers []string
	version skillLocation
	files   [32]byte
}

// The MCP view includes each project's own files, without a sweep of
// user-wide skill folders. Keep only the selected project's display data.
func (d *Library) projectOwn(lib *ResourceLibrary, p *library.Project, done func(string)) {
	d.Host.Prepare("项目自有资源", func(ctx context.Context) (*core.Sheet, error) {
		if err := bundleCurrent(ctx, lib); err != nil {
			return nil, err
		}
		view, err := library.ReadMCP(nil)
		if err != nil {
			return nil, errors.New("读取项目资源失败，请检查项目目录和资源库")
		}
		if err := bundleCurrent(ctx, lib); err != nil {
			return nil, err
		}
		for _, project := range view.Projects {
			if project.Dir != p.Dir {
				continue
			}
			if project.Missing {
				return nil, errors.New("项目目录已移动或无法访问")
			}
			return d.ownSheet(lib, p, project, view.Agents, done), ctx.Err()
		}
		return nil, core.ErrChanged
	})
}

func (d *Library) ownSheet(lib *ResourceLibrary, p *library.Project, project library.ProjectView, agents []library.AgentView, done func(string)) *core.Sheet {
	var skills []projectSkill
	for _, row := range project.Own["skills"] {
		if !filepath.IsLocal(filepath.FromSlash(row.Path)) || path.Clean(row.Path) != row.Path {
			continue
		}
		item := projectSkill{dir: p.Dir, row: row}
		for _, a := range agents {
			if a.ProjectSkills == path.Dir(row.Path) && a.Skills != "" && !a.Gone {
				item.readers = append(item.readers, a.Name)
			}
		}
		item.version = locateSkill(filepath.Join(p.Dir, filepath.FromSlash(row.Path)), row)
		skills = append(skills, item)
	}
	var rows []widgets.Item
	for _, section := range []struct{ key, title string }{{"servers", "MCP 服务"}, {"hooks", "Hooks"}, {"subagents", "子 Agent"}, {"pi", "Pi 包"}} {
		for i, row := range project.Own[section.key] {
			name := row.Name
			switch section.key {
			case "hooks":
				name = widgets.Fallback(row.Event, "项目 Hook") // Commands can contain credentials.
			case "pi":
				name = piProjectItem{source: row.Name}.title(i)
			}
			note := row.Path
			if row.Transport != "" {
				note += "  " + row.Transport
			}
			rows = append(rows, widgets.Item{ID: section.title, Name: name, Note: note})
		}
	}
	query := ""
	return &core.Sheet{Back: true, Title: "项目自有资源", Body: func(c *ui.Context) {
		widgets.RawParagraph(c, p.Dir)
		if len(skills)+len(rows) == 0 {
			widgets.Empty(c, "未发现项目自行维护的资源")
			return
		}
		widgets.SearchField(c, "查找项目文件", &query, "搜索名称、类型或路径").Label(i18n.T("查找项目文件"))
		group := ""
		heading := func(title string) {
			if group != title {
				widgets.SectionLabel(c, title)
				group = title
			}
		}
		for _, item := range skills {
			if !widgets.Matches(query, "技能", item.row.Name, item.row.Path, item.row.Description) {
				continue
			}
			heading("技能")
			widgets.LinkRow(c.Key(item.row.Path), item.row.Name, item.row.Path, func() { d.projectSkillDetails(lib, item, done) })
		}
		for i, row := range rows {
			if !widgets.Matches(query, row.ID, row.Name, row.Note) {
				continue
			}
			heading(row.ID)
			if row.ID == "Pi 包" {
				widgets.LinkRow(c.Key(i), row.Name, row.Note, func() { d.projectPi(lib, p) })
			} else {
				widgets.SettingRow(c.Key(i)).Gap(12).Children(func() {
					widgets.RawTip(c, widgets.RawLabel(c, row.Name, 14, widgets.Ink).Width(144), row.Name)
					widgets.RawTip(c, widgets.Flex(widgets.RawLabel(c, row.Note, 14, widgets.Body)), row.Note)
				})
				widgets.Rule(c)
			}
		}
		if group == "" {
			widgets.Empty(c, "没有匹配的资源")
		}
	}}
}

func (d *Library) projectSkillDetails(lib *ResourceLibrary, item projectSkill, done func(string)) {
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: item.row.Name, Body: func(c *ui.Context) {
		widgets.Paragraph(c, filepath.Join(item.dir, filepath.FromSlash(item.row.Path)))
		if item.row.Description != "" {
			widgets.Paragraph(c, item.row.Description)
		}
		if item.version == (skillLocation{}) {
			widgets.Paragraph(c, "无法核对技能目录或 SKILL.md，请检查文件后重试。")
			return
		}
		if len(item.readers) == 0 {
			widgets.Paragraph(c, "本机没有读取此目录的 Agent。")
			return
		}
		widgets.KeyValue(c, "读取此目录", strings.Join(item.readers, "、"))
		if item.row.Library == "other" {
			widgets.Paragraph(c, "资源库已有同名技能。请核对来源，目录不同且内容冲突时需先改名。")
			return
		}
		if item.row.Library == "same" {
			widgets.Paragraph(c, "资源库有相同副本。接管时将备份项目副本，沿用库内文件。")
		}
		widgets.LinkRow(c, "仅在项目内接管", "交给资源库维护", func() { d.confirmProjectSkill(lib, item, false, done) })
		widgets.LinkRow(c, "全局使用", "保留项目目录作为来源", func() { d.confirmProjectSkill(lib, item, true, done) })
	}})
}

func (d *Library) confirmProjectSkill(lib *ResourceLibrary, item projectSkill, global bool, done func(string)) {
	title, verb := "仅在项目内接管", "接管技能"
	note := "将技能目录移入资源库，并按项目设置放回链接或副本。只分配给此项目，受 Git 跟踪的目录会保留原状并提示原因。"
	if global {
		title, verb = "全局使用", "启用全局分配"
		note = "将项目目录作为技能来源，分配给读取此目录的本机 Agent。以后在项目中修改此技能会影响其他项目。"
	}
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		var err error
		item.files, err = copyFingerprint(ctx, []string{filepath.Join(item.dir, filepath.FromSlash(item.row.Path))})
		if err != nil {
			return nil, errors.New("无法核对技能文件，请检查目录权限")
		}
		return &core.Sheet{Back: true, Title: title, Submit: verb, Body: func(c *ui.Context) {
			widgets.Paragraph(c, filepath.Join(item.dir, filepath.FromSlash(item.row.Path)))
			widgets.KeyValue(c, "技能", item.row.Name)
			widgets.KeyValue(c, "Agent", strings.Join(item.readers, "、"))
			widgets.Paragraph(c, note)
		}, Apply: func(ctx context.Context) (string, error) { return item.apply(ctx, lib, global) }, Success: done}, ctx.Err()
	})
}

func (s projectSkill) apply(ctx context.Context, lib *ResourceLibrary, global bool) (string, error) {
	trashMu.Lock()
	defer trashMu.Unlock()
	if err := bundleCurrent(ctx, lib); err != nil {
		return "", err
	}
	rel := filepath.FromSlash(s.row.Path)
	if !filepath.IsLocal(rel) || s.version == (skillLocation{}) || locateSkill(filepath.Join(s.dir, rel), s.row) != s.version {
		return "", core.ErrChanged
	}
	files, err := copyFingerprint(ctx, []string{filepath.Join(s.dir, rel)})
	if err != nil || files != s.files {
		return "", core.ErrChanged
	}
	if global {
		return changeResult("已全局分配技能", libraryResult(library.ProjectSkillEverywhere(ctx, s.dir, s.row.Path)))
	}
	result, err := library.ProjectSkillTakeOver(s.dir, s.row.Path)
	var refused *library.TakeOverRefused
	if errors.As(err, &refused) {
		switch {
		case strings.Contains(refused.Said, "git"):
			return "", errors.New("Git 正在跟踪此技能，请保留项目目录，可选择全局使用")
		case strings.Contains(refused.Said, "link"):
			return "", errors.New("此目录是链接，只能接管实际文件夹")
		default:
			return "", errors.New("资源库已有不同内容的同名技能，请先更改项目技能目录名")
		}
	}
	return changeResult("已接管项目技能", libraryResult(result, err))
}

func (lib *ResourceLibrary) projectBatchKinds() []string {
	var kinds []string
	for _, kind := range []string{"技能", "MCP 服务", "子 Agent", "Hooks"} {
		if len(lib.Categories[kind]) > 0 {
			kinds = append(kinds, kind)
		}
	}
	return kinds
}

// ProjectServer saves and syncs immediately. Validate all replacements
// against the same project and commit them together before one sync.
func (lib *ResourceLibrary) projectServers(ctx context.Context, dir string, changes map[string][]string) error {
	trashMu.Lock()
	defer trashMu.Unlock()
	raw, err := lib.current()
	if err != nil {
		return err
	}
	saved, err := decodeLibrary(raw)
	if err != nil {
		return err
	}
	p, err := installProject(saved.Projects, dir)
	if err != nil || p == nil || len(changes) == 0 {
		return core.ErrChanged
	}
	servers := make(map[string]*library.Server, len(saved.MCP))
	for _, s := range saved.MCP {
		servers[s.Name] = s
	}
	for name, ids := range changes {
		server := servers[name]
		if server == nil {
			return core.ErrChanged
		}
		if len(ids) == 0 {
			delete(p.Servers, name)
			continue
		}
		if err := checkInstallTargets(lib, "MCP 服务", dir, ids); err != nil {
			return err
		}
		if err := checkProjectServer(p, name, server.Transport, ids); err != nil {
			return err
		}
		if p.Servers == nil {
			p.Servers = map[string][]string{}
		}
		p.Servers[name] = ids
	}
	next, err := patchLibrary(raw, map[string]any{"projects": saved.Projects})
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := lib.commit(next, nil, nil); err != nil {
		return err
	}
	return syncCommitted("MCP 服务", "已保存项目分配")
}

func (d *Library) projectBatch(lib *ResourceLibrary, p *library.Project, done func(string)) {
	kinds := lib.projectBatchKinds()
	if len(kinds) == 0 {
		d.Tell("暂无可批量分配的项目资源")
		return
	}
	kind, query := kinds[0], ""
	var rows []Resource
	var selected []bool
	var options []assignment
	change := func(next string) {
		kind, query = next, ""
		rows = slices.Clone(lib.Categories[kind])
		for i, r := range rows {
			rows[i].Note = r.useIn(p.Dir).note()
		}
		selected = make([]bool, len(rows))
		options = lib.projectChoices(kind, p.Dir, nil)
	}
	change(kind)
	form := &core.Sheet{Back: true, Title: "批量分配", Submit: "核对分配"}
	form.Body = func(c *ui.Context) {
		widgets.RawParagraph(c, p.Dir)
		if len(kinds) > 1 {
			widgets.ChoiceBar(c, "资源类型", kind, widgets.Values(kinds), false, func(next string) {
				if next != kind {
					change(next)
					form.Issue = ""
				}
			})
		} else {
			widgets.SectionLabel(c, kind)
		}
		pickAgents(c, options)
		widgets.Paragraph(c, "所选资源的项目分配将统一替换为上方选择。清空 Agent 可撤下项目分配。")
		resourcePicker(c, kind, rows, selected, &query, true)
	}
	form.SubmitLocal = func() {
		ids := chosenAgents(options)
		var names []string
		for i, r := range rows {
			if !selected[i] {
				continue
			}
			use := r.useIn(p.Dir)
			if err := use.checkAgents(r.Name, ids); err != nil {
				form.Issue = err.Error()
				return
			}
			if !sameAgents(ids, use.Agents) {
				names = append(names, r.Name)
			}
		}
		if len(names) == 0 {
			form.Issue = "请选择要更改分配的资源"
			return
		}
		form.Issue = ""
		verb := "应用到项目"
		if len(ids) == 0 {
			verb = "撤下分配"
		}
		d.Host.PromptSheet(&core.Sheet{Back: true, Title: "核对分配", Submit: verb, Body: func(c *ui.Context) {
			widgets.RawParagraph(c, p.Dir)
			if !p.MainOnly && len(p.Trees) > 0 {
				widgets.KeyValue(c, "同步工作树", fmt.Sprint(len(p.Trees)))
			}
			widgets.KeyValue(c, "新分配", widgets.Fallback(strings.Join(ids, "、"), "撤下项目直接分配"))
			widgets.SectionLabel(c, i18n.F("%s  %d 项", kind, len(names)))
			for _, name := range names {
				widgets.KeyValue(c, name, projectAssignment(p, kind, name).note())
			}
		}, Apply: func(ctx context.Context) (string, error) {
			if err := bundleCurrent(ctx, lib); err != nil {
				return "", err
			}
			save := library.ProjectSkills
			switch kind {
			case "MCP 服务":
				changes := make(map[string][]string, len(names))
				for _, name := range names {
					changes[name] = ids
				}
				return changeResult(fmt.Sprintf("已更新 %d 项项目分配", len(names)), lib.projectServers(ctx, p.Dir, changes))
			case "子 Agent":
				if err := lib.checkSubagentAssignment(names, ids); err != nil {
					return "", err
				}
				save = library.ProjectSubagents
			case "Hooks":
				save = library.ProjectHooks
			}
			return changeResult(fmt.Sprintf("已更新 %d 项项目分配", len(names)), libraryResult(save(p.Dir, names, ids)))
		}, Success: done})
	}
	d.Host.PromptSheet(form)
}
