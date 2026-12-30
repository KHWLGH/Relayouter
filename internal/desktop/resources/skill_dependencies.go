package resources

import (
	"context"
	"crypto/sha256"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type dependencyRequest struct {
	name, project, agent string
}

type dependencyPlan struct {
	dependencyRequest
	source  library.Source
	version [32]byte
	blocked string
	scopes  []dependencyScope
}

type dependencyScope struct {
	dir      string
	identity [3]uint32
	agents   []string
	notes    []string
	changes  []dependencyChange
}

type dependencyChange struct {
	add          []library.SkillCall
	inherit      bool
	give         string
	agents, keep []string
}

func (r dependencyRequest) read(ctx context.Context, lib *ResourceLibrary) (*dependencyPlan, error) {
	saved, err := lib.skillCatalog(ctx)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(saved.Skills, func(s *library.Skill) bool { return s.Name == r.name })
	if i < 0 {
		return nil, core.ErrChanged
	}
	caller := saved.Skills[i]
	p := &dependencyPlan{dependencyRequest: r}
	if reason := dependencyUnavailable(caller); reason != "" {
		p.blocked = reason
		return p, nil
	}
	source, namespaces, ok := dependencySource(saved, caller)
	if !ok {
		p.blocked = "无法确定技能的原始仓库或导入目录。"
		return p, nil
	}
	p.source = source
	recorded := make(map[string]bool, len(caller.Calls))
	for _, c := range caller.Calls {
		key := strings.ToLower(c.Name)
		if !simpleName(c.Name) || !validDependencyPath(c.Path) || recorded[key] {
			p.blocked = "依赖名称重复或来源路径无效，请核对技能来源。"
			return p, nil
		}
		recorded[key] = true
	}
	file, err := library.ReadSkillFile(r.name, "")
	if err != nil {
		return nil, core.ErrChanged
	}
	p.version = sha256.Sum256([]byte(file.Text))
	var deps []skillDependency
	for _, name := range dependencyNames(file.Text, namespaces) {
		dep := resolveDependency(saved, caller, source, name)
		if dep.Name == "" || slices.ContainsFunc(deps, func(d skillDependency) bool { return d.Name == dep.Name }) {
			continue
		}
		deps = append(deps, dep)
	}
	if len(deps) == 0 {
		p.blocked = "当前 SKILL.md 中没有可识别的同源技能调用。"
		return p, nil
	}

	// Project-only callers never imply a global grant. In a project,
	// inherited globals and plugin grants may already cover a dependency.
	rows := make(map[string]Resource)
	for _, row := range lib.Categories["技能"] {
		rows[row.Name] = row
	}
	if r.project == "" && (len(caller.Agents) > 0 || len(rows[r.name].projects) == 0) {
		p.addScope("", caller.Agents, deps, rows)
	}
	for _, use := range rows[r.name].projects {
		if r.project != "" && r.project != use.Dir {
			continue
		}
		var ids []string
		for _, id := range slices.Concat(use.Agents, use.ViaPlugin) {
			if projectSupports("技能", id) && !slices.Contains(use.Off, id) && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
		if len(ids) > 0 && filepath.IsAbs(use.Dir) {
			p.addScope(use.Dir, ids, deps, rows)
		}
	}
	if len(p.scopes) == 0 {
		p.blocked = "当前范围内没有启用此技能的分配。"
	}
	return p, bundleCurrent(ctx, lib)
}

func (p *dependencyPlan) addScope(dir string, agents []string, deps []skillDependency, rows map[string]Resource) {
	if p.agent != "" {
		if !slices.Contains(agents, p.agent) {
			return
		}
		agents = []string{p.agent}
	}
	scope := dependencyScope{dir: dir, agents: agents}
	if dir != "" {
		var err error
		scope.identity, err = entryID(dir)
		if err != nil || plainDir(dir, false) != nil {
			scope.notes = append(scope.notes, "无法核对项目目录，请检查项目位置。")
			p.scopes = append(p.scopes, scope)
			return
		}
	}
	var add []library.SkillCall
	inherit := dir == "" && p.agent == ""
	for _, dep := range deps {
		if dep.blocked != "" {
			scope.notes = append(scope.notes, dep.Name+" · "+dep.blocked)
			if dep.have == nil {
				inherit = false
			}
			continue
		}
		if dep.have == nil {
			add = append(add, dep.SkillCall)
			continue
		}
		use := rows[dep.Name].useIn(dir)
		var lacks, off []string
		for _, id := range agents {
			switch {
			case slices.Contains(use.Off, id):
				off = append(off, id)
			case !slices.Contains(dep.have.Agents, id) && !slices.Contains(use.Agents, id) && !slices.Contains(use.ViaPlugin, id):
				lacks = append(lacks, id)
			}
		}
		if len(off) > 0 {
			scope.notes = append(scope.notes, dep.Name+" · 项目内禁用 "+strings.Join(off, "、"))
		}
		if len(lacks) > 0 {
			scope.changes = append(scope.changes, dependencyChange{give: dep.Name, agents: lacks, keep: use.Agents})
		} else if len(off) == 0 {
			scope.notes = append(scope.notes, dep.Name+" · 已有技能，分配齐全")
		}
	}
	if len(add) > 0 {
		if inherit {
			scope.changes = append(scope.changes, dependencyChange{add: add, agents: agents, inherit: true})
		} else {
			// InstallSkillsSeen treats a multi-pick as following a whole
			// folder for future updates. Scoped additions select one path.
			for _, call := range add {
				scope.changes = append(scope.changes, dependencyChange{add: []library.SkillCall{call}, agents: agents})
			}
		}
	}
	p.scopes = append(p.scopes, scope)
}

func (d *Library) OpenSkillDependencies(lib *ResourceLibrary, name string) {
	request := dependencyRequest{name: name, project: d.projectFilter, agent: d.AgentFilter}
	d.Host.Prepare("技能依赖", func(ctx context.Context) (*core.Sheet, error) {
		return d.dependencySheet(ctx, lib, request)
	})
}

func (d *Library) dependencySheet(ctx context.Context, lib *ResourceLibrary, request dependencyRequest) (*core.Sheet, error) {
	p, err := request.read(ctx, lib)
	if err != nil {
		return nil, err
	}
	return &core.Sheet{Title: "技能依赖", Back: true, Body: func(c *ui.Context) {
		widgets.KeyValue(c, "调用方", p.name)
		if p.blocked != "" {
			widgets.Paragraph(c, p.blocked)
			return
		}
		for _, scope := range p.scopes {
			key := c.Key(scope.dir)
			if scope.dir == "" {
				widgets.SectionLabel(key, "全局")
			} else {
				widgets.SectionLabel(key, "项目")
				widgets.Paragraph(key, scope.dir)
			}
			widgets.KeyValue(key, "调用方分配", widgets.Fallback(strings.Join(scope.agents, "、"), "仅在资源库"))
			for _, note := range scope.notes {
				widgets.Paragraph(key, note)
			}
			for _, change := range scope.changes {
				widgets.LinkRow(key.Key(change.names()), change.verb(), change.names()+" · "+change.targets(), func() {
					d.previewDependency(lib, dependencyPreview{plan: p, dir: scope.dir, change: change})
				})
			}
		}
	}}, nil
}

func (change dependencyChange) verb() string {
	if change.give != "" {
		return "补全分配"
	}
	return "添加缺失技能"
}

func (change dependencyChange) names() string {
	if change.give != "" {
		return change.give
	}
	var names []string
	for _, c := range change.add {
		names = append(names, c.Name)
	}
	return strings.Join(names, "、")
}

func (change dependencyChange) targets() string {
	return widgets.Fallback(strings.Join(change.agents, "、"), "仅添加到资源库")
}
