package resources

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Keep the exact source for Magpie. Only the display name reaches widgets.
type nativePackage struct {
	source, name, dir, pi            string
	on, missing, filtered, duplicate bool
}

var nativeClaudeID = regexp.MustCompile("^[a-zA-Z0-9._-]+@[a-zA-Z0-9._-]+$")
var nativeNPM = regexp.MustCompile("^npm:(@[a-zA-Z0-9._-]+/)?[a-zA-Z0-9._-]+(@[a-zA-Z0-9._-]+)?$")
var nativeBase = regexp.MustCompile("^[a-zA-Z0-9._-]+$")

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
		counts[pkg.Source]++
	}
	var rows []nativePackage
	for i, pkg := range pi.Packages {
		name := "来源隐藏"
		switch {
		case nativeNPM.MatchString(pkg.Source):
			name = strings.TrimPrefix(pkg.Source, "npm:")
		case (pkg.Kind == "git" || pkg.Kind == "local") && nativeBase.MatchString(pkg.Name):
			name = pkg.Name
		}
		rows = append(rows, nativePackage{
			source: pkg.Source, name: fmt.Sprintf("%d · %s", i+1, name), dir: pi.Dir, pi: pi.ID,
			on: pkg.On, missing: !pkg.Installed, filtered: pkg.Filtered, duplicate: counts[pkg.Source] > 1,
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
		if p.filtered {
			return state + " · 已筛选组件，使用 pi config 调整"
		}
		if p.duplicate {
			return state + " · 来源重复，只读"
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

func (d *Library) nativePackages(lib *ResourceLibrary, kind string) {
	if kind != "Claude 插件" && kind != "Pi 包" {
		return
	}
	title := kind + " · 本机安装"
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if lib == nil {
			data, err := libraryBytes()
			if err != nil {
				return nil, errors.New("无法读取资源库")
			}
			saved, err := decodeLibrary(data)
			if err != nil {
				return nil, errors.New("无法读取资源库")
			}
			lib = &ResourceLibrary{dir: settings.Dir(), revision: sha256.Sum256(data), projects: saved.Projects}
		}
		sheet := &core.Sheet{Title: title, Width: 580}
		if kind == "Claude 插件" {
			rows := nativeClaudePackages(lib.projects)
			sheet.Body = func(c *ui.Context) {
				if len(rows) == 0 {
					widgets.Empty(c, "未读到 Claude Code 安装记录或项目分配")
				}
				for _, p := range rows {
					d.nativePackageRow(c, lib, p)
				}
			}
		} else {
			type instance struct {
				id, notice string
				rows       []nativePackage
			}
			var instances []instance
			for _, pi := range library.ReadPiExtensions().Pis {
				notice := ""
				switch {
				case pi.Asleep:
					notice = "WSL 实例未运行"
				case pi.Err != "":
					notice = "无法读取该实例的设置"
				case len(pi.Packages) == 0:
					notice = "该实例没有配置包"
				}
				instances = append(instances, instance{pi.ID, notice, nativePiPackages(pi)})
			}
			sheet.Body = func(c *ui.Context) {
				if len(instances) == 0 {
					widgets.Empty(c, "未检测到 Pi 实例")
				}
				for _, pi := range instances {
					widgets.Row(c, 49).PaddingTop(6).Gap(7).Children(func() {
						widgets.Icon(c, piKind, 17, widgets.Ink)
						widgets.Heading(c, pi.id)
					})
					widgets.Rule(c)
					if pi.notice != "" {
						widgets.Paragraph(c, pi.notice)
					}
					for _, p := range pi.rows {
						d.nativePackageRow(c.Key(pi.id), lib, p)
					}
				}
			}
		}
		return sheet, ctx.Err()
	})
}

func (d *Library) nativePackageRow(c *ui.Context, lib *ResourceLibrary, p nativePackage) {
	note := p.status(lib.projects)
	if p.filtered || p.duplicate {
		widgets.KeyValue(c, "只读", p.name+" · "+note)
		return
	}
	widgets.LinkRow(c, p.name, note, func() {
		d.Host.PromptSheet(&core.Sheet{Title: p.name, Body: func(c *ui.Context) {
			if p.pi != "" {
				verb := "启用"
				if p.on {
					verb = "停用"
				}
				widgets.LinkRow(c, verb+"整个包", p.pi+" · "+note, func() { d.confirmNativePackage(lib, p, nil, verb) })
				if !nativeNPM.MatchString(p.source) {
					return
				}
			}
			widgets.SectionLabel(c, "项目分配")
			if len(lib.projects) == 0 {
				widgets.Empty(c, "请先在资源库添加项目")
			}
			for _, project := range lib.projects {
				verb := "在项目中启用"
				switch p.assigned(project) {
				case "off":
					verb = "撤下（已停用）"
				case "on":
					verb = "撤下分配"
				default:
					if p.pi == "" && p.missing {
						continue
					}
				}
				widgets.LinkRow(c.Key(project.Dir), verb, project.Dir, func() { d.confirmNativePackage(lib, p, project, verb) })
			}
		}})
	})
}

func (d *Library) confirmNativePackage(lib *ResourceLibrary, p nativePackage, project *library.Project, verb string) {
	kind := "Claude 插件"
	if p.pi != "" {
		kind = "Pi 包"
	}
	d.Host.PromptSheet(&core.Sheet{Title: verb + " · " + kind, Submit: verb, Body: func(c *ui.Context) {
		widgets.KeyValue(c, kind, p.name)
		if project == nil {
			widgets.Paragraph(c, "将修改实例 "+p.pi+" 的用户设置，影响使用该设置的所有项目。")
			if p.missing {
				widgets.Paragraph(c, "Pi 下次启动时可能安装此包。")
			}
			return
		}
		widgets.Paragraph(c, project.Dir)
		if !project.MainOnly {
			widgets.Paragraph(c, "范围包含此项目的关联工作树。")
		}
		if p.pi == "" {
			widgets.Paragraph(c, "Magpie 同步项目的 .claude/settings.local.json。撤下时仅移除 Magpie 写入的启用项，插件仍可能由用户设置启用。")
		} else {
			widgets.Paragraph(c, "Magpie 同步项目的 .pi/settings.json，项目中的 Pi 下次启动时可能安装此包。")
		}
	}, Apply: func(ctx context.Context) (string, error) { return p.save(ctx, lib, project) }, Success: func(msg string) {
		d.nativePackages(nil, kind)
		d.Tell(msg)
	}})
}

func (p nativePackage) save(ctx context.Context, lib *ResourceLibrary, project *library.Project) (string, error) {
	trashMu.Lock()
	defer trashMu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if p.duplicate || p.filtered || p.source == "" || project != nil && !slices.Contains(lib.projects, project) {
		return "", core.ErrChanged
	}
	if p.pi == "" {
		if project == nil || !slices.Contains(nativeClaudePackages(lib.projects), p) || p.missing && p.assigned(project) == "" {
			return "", core.ErrChanged
		}
	} else {
		found := slices.ContainsFunc(library.ReadPiExtensions().Pis, func(pi library.PiHere) bool {
			return pi.ID == p.pi && slices.Contains(nativePiPackages(pi), p)
		})
		if !found || project != nil && !nativeNPM.MatchString(p.source) {
			return "", core.ErrChanged
		}
	}
	if _, err := lib.current(); err != nil {
		return "", core.ErrChanged
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if project == nil {
		if _, err := library.SetPiPackage(p.pi, p.source, !p.on); err != nil {
			return "", errors.New("无法更新 Pi 包，请重新读取实例设置")
		}
		return "已更新 Pi 包", nil
	}
	var res *library.Result
	var err error
	if p.pi == "" {
		res, err = library.ProjectClaudePlugin(project.Dir, p.source, p.assigned(project) == "")
	} else {
		state := "on"
		if p.assigned(project) != "" {
			state = "removed"
		}
		res, err = library.ProjectPi(project.Dir, p.source, state)
	}
	if err != nil {
		return "", errors.New("项目分配保存失败，请刷新后核对")
	}
	if libraryResult(res, nil) != nil {
		return "已保存，部分设置未同步，请检查「同步分配」", nil
	}
	return "已更新项目分配", nil
}
