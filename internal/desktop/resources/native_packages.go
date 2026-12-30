package resources

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Keep the exact source for Magpie. Only the display name reaches widgets.
type nativePackage struct {
	source, name, dir, pi            string
	on, missing, filtered, duplicate bool
}

var nativeClaudeID = regexp.MustCompile("^[a-zA-Z0-9._-]+@[a-zA-Z0-9._-]+$")
var nativeNPM = regexp.MustCompile(`^npm:((@[a-z0-9][a-z0-9._~-]*/)?[a-z0-9_][a-z0-9._~-]*)(@[A-Za-z0-9._^~<>=*+][A-Za-z0-9._^~<>=*+-]*)?$`)
var nativeBase = regexp.MustCompile(`^[\pL\pN._+~-]+$`)

func nativeClaudePackages(projects []*library.Project) []nativePackage {
	dir := appdir.ClaudeDir()
	var rows []nativePackage
	seen := map[string]bool{}
	add := func(id string, on, missing bool) {
		if seen[id] {
			return
		}
		seen[id] = true
		name := id
		if !nativeClaudeID.MatchString(id) {
			name = fmt.Sprintf("插件 %d（标识隐藏）", len(rows)+1)
		}
		rows = append(rows, nativePackage{source: id, name: name, dir: dir, on: on, missing: missing})
	}
	for _, plugin := range library.ReadClaudeInstalled() {
		add(plugin.ID, plugin.On, false)
	}
	// An unreadable installed_plugins.json must not strand existing grants.
	for _, project := range projects {
		for _, id := range project.ClaudePlugins {
			add(id, false, true)
		}
	}
	return rows
}

func nativePiPackages(pi library.PiHere) []nativePackage {
	if pi.Asleep || pi.Err != "" || pi.ID == "" {
		return nil
	}
	counts := map[string]int{}
	for _, pkg := range pi.Packages {
		counts[piPackageID(pkg)]++
	}
	var rows []nativePackage
	for i, pkg := range pi.Packages {
		name := piPackageLabel(pkg)
		rows = append(rows, nativePackage{
			source: pkg.Source, name: fmt.Sprintf("%d · %s", i+1, name), dir: pi.Dir, pi: pi.ID,
			on: pkg.On, missing: !pkg.Installed, filtered: pkg.Filtered, duplicate: counts[piPackageID(pkg)] > 1,
		})
	}
	return rows
}

func (p nativePackage) assigned(project *library.Project) string {
	if p.pi != "" {
		return project.Pi[p.source]
	}
	if slices.Contains(project.ClaudePlugins, p.source) {
		return "on"
	}
	return ""
}

func (p nativePackage) status(projects []*library.Project) string {
	state := "已停用"
	if p.on {
		state = "已启用"
	}
	if p.pi == "" {
		state = "用户设置未显示启用"
		if p.on {
			state = "用户设置已启用"
		}
		if p.missing {
			state = "未读到安装记录"
		}
	} else {
		if p.missing {
			state += " · 待安装"
		}
		if p.duplicate {
			return state + " · 来源重复，只读"
		}
		if p.filtered {
			state += " · 已筛选组件，使用 pi config 调整"
		}
	}
	n := 0
	for _, project := range projects {
		if p.assigned(project) != "" {
			n++
		}
	}
	if n > 0 {
		state += fmt.Sprintf(" · 已分配 %d 个项目", n)
	}
	return state
}

// Consume the caller's row key before widgets.Action keys the button by its
// accessible title. Separate instances can load extensions with the same name.
func nativeActionRow(c *ui.Context, kind, title, note string, open func()) {
	ui.Column(c).FillWidth().Children(func() {
		widgets.Action(c, title, open).FillWidth().Height(56).PaddingX(9).Gap(8).Children(func() {
			switch kind {
			case claudeKind:
				widgets.Brand(c, "claude", "", 19)
			case piKind:
				widgets.Icon(c, piKind, 18, widgets.Body)
			}
			widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
				widgets.Tip(c, widgets.Label(c, title, 15, widgets.Ink).FontWeight(600), title)
				widgets.Tip(c, widgets.Label(c, note, 13, widgets.Body), note)
			})
			widgets.Icon(c, "next", 16, widgets.Body)
		})
		widgets.Rule(c)
	})
}

func (d *Library) nativePiRow(c *ui.Context, lib *ResourceLibrary, pi library.PiHere, extension *library.PiExt, pkg *library.PiPackage) {
	if lib == nil || piUnavailable(pi) != "" || (extension == nil) == (pkg == nil) {
		return
	}
	if extension != nil {
		x := *extension
		name := piSafeName(x.Name, "独立扩展")
		note := "独立扩展 · " + widgets.EnabledText(x.On)
		if x.Listed {
			note += " · 设置中指定"
		}
		nativeActionRow(c, piKind, name, note, func() { d.piExtension(lib, pi, x, name, note) })
		return
	}
	k := *pkg
	kind := "Pi 包"
	switch k.Kind {
	case "npm":
		kind = "npm"
	case "git":
		kind = "Git"
	case "local":
		kind = "本地包"
	}
	note := kind + " · " + widgets.EnabledText(k.On)
	if !k.Installed {
		note += " · 待安装"
	} else if version := piSafeName(k.Version, ""); version != "" {
		note += " · " + version
	}
	if k.Filtered {
		note += " · 已筛选组件"
	}
	if n := k.Scan.Warns(); n > 0 {
		note += fmt.Sprintf(" · %d 条警告", n)
	}
	nativeActionRow(c, piKind, piPackageLabel(k), note, func() {
		for i, p := range nativePiPackages(pi) {
			if p.source == k.Source {
				d.piPackage(lib, pi, pi.Packages[i], p)
				return
			}
		}
		d.Tell(core.ErrChanged.Error())
	})
}

func (d *Library) nativePackageRow(c *ui.Context, lib *ResourceLibrary, p nativePackage) {
	nativeActionRow(c, claudeKind, p.name, p.status(lib.projects), func() {
		d.Host.PromptSheet(&core.Sheet{Title: "Claude 插件", Body: func(c *ui.Context) {
			widgets.Paragraph(c, p.name)
			widgets.SectionLabel(c, "项目分配")
			if len(lib.projects) == 0 {
				widgets.Empty(c, "请先在资源库添加项目")
			}
			for i, project := range lib.projects {
				verb := "在项目中启用"
				if p.assigned(project) == "on" {
					verb = "撤下分配"
				} else if p.missing {
					continue
				}
				nativeActionRow(c.Key(i), "", verb, project.Dir, func() {
					d.confirmClaude(lib, p, project, verb)
				})
			}
		}})
	})
}

func (d *Library) confirmClaude(lib *ResourceLibrary, p nativePackage, project *library.Project, verb string) {
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: verb + " · Claude 插件", Submit: verb, Body: func(c *ui.Context) {
		widgets.KeyValue(c, "Claude 插件", p.name)
		widgets.Paragraph(c, project.Dir)
		if !project.MainOnly {
			widgets.Paragraph(c, "范围包含此项目的关联工作树。")
		}
		widgets.Paragraph(c, "Magpie 同步项目的 .claude/settings.local.json。撤下时仅移除 Magpie 写入的启用项，插件仍可能由用户设置启用。")
	}, Apply: func(ctx context.Context) (string, error) {
		return p.save(ctx, lib, project)
	}, Success: d.Tell})
}

func (p nativePackage) save(ctx context.Context, lib *ResourceLibrary, project *library.Project) (string, error) {
	trashMu.Lock()
	defer trashMu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if p.pi != "" || p.source == "" || project == nil || !slices.Contains(lib.projects, project) {
		return "", core.ErrChanged
	}
	if !slices.Contains(nativeClaudePackages(lib.projects), p) || p.missing && p.assigned(project) == "" {
		return "", core.ErrChanged
	}
	if _, err := lib.current(); err != nil {
		return "", core.ErrChanged
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	res, err := library.ProjectClaudePlugin(project.Dir, p.source, p.assigned(project) == "")
	if err != nil {
		return "", errors.New("项目分配保存失败，请刷新后核对")
	}
	if libraryResult(res, nil) != nil {
		return "已保存，部分设置未同步，请检查「同步分配」", nil
	}
	return "已更新项目分配", nil
}
