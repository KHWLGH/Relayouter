package resources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

var projectFiles = []mygo.FileFilter{{Name: "Magpie 项目配置", Extensions: []string{"json"}}}

func (d *Library) projectTransfer(lib *ResourceLibrary, p *library.Project) {
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: "项目配置迁移", Resume: true, Submit: "选择文件导入", Transient: true, Body: func(c *ui.Context) {
		widgets.RawParagraph(c, p.Dir)
		widgets.SheetLink(c, "导出当前配置", "预览并另存为 JSON", func() { d.exportProject(lib, p) })
		widgets.SectionLabel(c, "从文件导入")
		widgets.Paragraph(c, "选择 Magpie 项目 JSON 后可预览分配和随附定义。确认合并时会写入本项目及其同步范围内的工作树。")
	}, Apply: func(ctx context.Context) (string, error) {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: d.Win, Title: "导入项目配置", Filters: projectFiles})
		if err != nil {
			return "", err
		}
		if len(paths) == 0 {
			return "", core.ErrPickerCanceled
		}
		return paths[0], ctx.Err()
	}, Success: func(path string) {
		if path == "" {
			return
		}
		d.Host.Prepare("预览项目配置", func(ctx context.Context) (*core.Sheet, error) {
			if err := bundleCurrent(ctx, lib); err != nil {
				return nil, err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return nil, err
			}
			return d.importProject(lib, p, data)
		})
	}})
}

func projectSummary(c *ui.Context, e *library.ProjectExport) {
	if e.Dir != "" {
		widgets.KeyValue(c, "来源目录", e.Dir)
	}
	if e.Copy {
		widgets.KeyValue(c, "技能同步", "使用独立副本")
	}
	for _, g := range []struct {
		kind  string
		items map[string][]string
	}{
		{"技能", e.Skills}, {"项目内禁用技能", e.SkillsOff}, {"MCP 服务", e.Servers}, {"项目内禁用服务", e.ServersOff},
		{"Hooks", e.Hooks}, {"子 Agent", e.Subagents}, {"托管插件", e.Plugins},
	} {
		if len(g.items) == 0 {
			continue
		}
		widgets.SectionLabel(c, g.kind)
		for _, name := range slices.Sorted(maps.Keys(g.items)) {
			widgets.KeyValue(c, bundleText(name), strings.Join(g.items[name], "、"))
		}
	}
	if len(e.ClaudePlugins) > 0 {
		widgets.KeyValue(c, "Claude 插件", strings.Join(e.ClaudePlugins, "、"))
	}
	for _, name := range slices.Sorted(maps.Keys(e.Pi)) {
		widgets.KeyValue(c, "Pi 包", bundleText(name)+"  "+e.Pi[name])
	}
	if e.Instr != "" {
		widgets.KeyValue(c, "项目指令", widgets.Fallback(strings.Join(e.InstrAgents, "、"), "仅保存正文"))
	}
	if len(e.Need.Hooks)+len(e.Need.Subagents) > 0 {
		widgets.SectionLabel(c, "随附定义")
		for _, h := range e.Need.Hooks {
			widgets.KeyValue(c, "Hook", bundleText(h.Name+"  "+widgets.Fallback(h.Event, h.Bundle)))
		}
		for _, a := range e.Need.Subagents {
			widgets.KeyValue(c, "子 Agent", bundleText(a.Name))
		}
	}
}

func projectPreview(e *library.ProjectExport) (func(*ui.Context), []byte, error) {
	data, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return nil, nil, err
	}
	show := false
	return func(c *ui.Context) {
		projectSummary(c, e)
		widgets.Checked(c, "显示完整 JSON（含指令与命令原文）", &show)
		if show {
			widgets.Paragraph(c, string(data))
		}
	}, append(data, '\n'), nil
}

func (d *Library) exportProject(lib *ResourceLibrary, p *library.Project) {
	d.Host.Prepare("导出项目配置", func(ctx context.Context) (*core.Sheet, error) {
		if err := bundleCurrent(ctx, lib); err != nil {
			return nil, err
		}
		e, err := library.ExportProject(p.Dir)
		if err != nil {
			return nil, err
		}
		preview, data, err := projectPreview(e)
		if err != nil {
			return nil, err
		}
		return &core.Sheet{Back: true, Title: "导出项目配置", Resume: true, Submit: "另存为 JSON", Transient: true, Body: func(c *ui.Context) {
			widgets.Paragraph(c, "文件包含资源分配、项目指令、Hooks 和子 Agent 定义。MCP 服务只记录名称。")
			preview(c)
		}, Apply: func(ctx context.Context) (string, error) {
			path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: d.Win, Title: "导出项目配置", DefaultPath: filepath.Base(p.Dir) + ".magpie.json", Filters: projectFiles})
			if err != nil {
				return "", err
			}
			if path == "" {
				return "", core.ErrPickerCanceled
			}
			if err := bundleCurrent(ctx, lib); err != nil {
				return "", err
			}
			if filepath.Ext(path) == "" {
				path += ".json"
			}
			if err := saveProjectFile(path, data); err != nil {
				return "", err
			}
			return "已导出 " + filepath.Base(path), nil
		}, Success: func(msg string) {
			if msg != "" {
				d.Tell(msg)
			}
		}}, ctx.Err()
	})
}

func saveProjectFile(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".relayouter-project-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = moveExclusive(file.Name(), path); errors.Is(err, os.ErrExist) {
		return errors.New("文件已存在，请另选文件名")
	}
	return err
}

// Only the selected local project is a write target. The source directory
// is metadata, and the bytes parsed for the preview are the ones applied.
func (d *Library) importProject(lib *ResourceLibrary, p *library.Project, data []byte) (*core.Sheet, error) {
	var e library.ProjectExport
	if json.Unmarshal(edit.TrimBOM(data), &e) != nil || e.Kind != library.ProjectExportKind || e.Version != 1 {
		return nil, errors.New("请选择 Magpie 项目配置文件（magpie-project，版本 1）")
	}
	if !slices.Contains(lib.projects, p) {
		return nil, core.ErrChanged
	}
	target, err := os.Stat(p.Dir)
	if err != nil || !target.IsDir() {
		return nil, errors.New("目标项目目录不可用")
	}
	preview, _, err := projectPreview(&e)
	if err != nil {
		return nil, err
	}
	// ApplyProject computes the additions against the live library. Stop
	// before any write and show those exact additions on the UI thread.
	var result *library.ProjectApplied
	var pending *library.ExportBrings
	review := errors.New("review project additions")
	apply := func(approved *library.ExportBrings) func(context.Context) (string, error) {
		return func(ctx context.Context) (string, error) {
			if err := bundleCurrent(ctx, lib); err != nil {
				return "", err
			}
			now, statErr := os.Stat(p.Dir)
			if statErr != nil || !os.SameFile(target, now) {
				return "", core.ErrChanged
			}
			var applyErr error
			result, applyErr = library.ApplyProject(p.Dir, &e, func(add *library.ExportBrings) error {
				if approved == nil {
					pending = add
					return review
				}
				if !reflect.DeepEqual(approved, add) {
					return core.ErrChanged
				}
				return ctx.Err()
			})
			if errors.Is(applyErr, review) {
				return "", nil
			}
			if applyErr != nil {
				if _, err := lib.current(); err != nil {
					return "导入中断，部分配置可能已经保存。请刷新并核对目标项目。", nil
				}
				return "", applyErr
			}
			return "", nil
		}
	}
	done := func(msg string) {
		if msg != "" {
			d.Tell(msg)
			return
		}
		d.projectResult(p.Dir, result)
	}
	return &core.Sheet{Back: true, Title: "合并项目配置", Submit: "确认合并", Body: func(c *ui.Context) {
		widgets.KeyValue(c, "目标项目", p.Dir)
		widgets.Paragraph(c, "保留现有分配并合并所选配置。缺失的独立 Hooks 和子 Agent 定义会写入资源库，其他缺失资源将在结果中列出。")
		if e.Instr != "" && p.Instr != "" {
			widgets.Paragraph(c, "目标项目已有指令，将沿用其正文和分配。")
		} else if e.Instr != "" && p.InstrWith != "" {
			widgets.Paragraph(c, "目标项目共享指令，关联项目也会更新正文。")
		}
		if len(e.Need.Hooks) > 0 {
			widgets.Paragraph(c, "已分配的 Hook 可在对应 Agent 事件中运行命令。可展开完整 JSON 查看。")
		}
		preview(c)
	}, Apply: apply(nil), Success: func(msg string) {
		if pending == nil {
			done(msg)
			return
		}
		add := pending
		pending = nil
		d.Host.PromptSheet(&core.Sheet{Back: true, Title: "确认新增内容", Submit: "信任并合并", Apply: apply(add), Success: done, Body: func(c *ui.Context) {
			widgets.KeyValue(c, "目标项目", p.Dir)
			widgets.Paragraph(c, "以下内容可能运行命令、安装软件包或改变 Agent 的行为。请仅合并来自可信来源的内容。")
			for _, h := range add.Hooks {
				widgets.RawKeyValue(c, "Hook", h.Name+"  "+h.Event)
				widgets.RawParagraph(c, h.Command)
			}
			for _, a := range add.Subagents {
				widgets.RawKeyValue(c, "子 Agent", a.Name)
				widgets.RawParagraph(c, a.Prompt)
			}
			for _, name := range add.Pi {
				widgets.KeyValue(c, "Pi 包", name)
			}
			for _, name := range add.ClaudePlugins {
				widgets.KeyValue(c, "Claude 插件", name)
			}
			if add.Instr != "" {
				widgets.SectionLabel(c, "项目指令")
				widgets.RawParagraph(c, add.Instr)
			}
		}})
	}}, nil
}

func (d *Library) projectResult(dir string, out *library.ProjectApplied) {
	var issues []string
	for _, m := range out.Missing {
		issues = append(issues, bundleText(m))
	}
	for _, res := range out.Res {
		if err := libraryResult(res, nil); err != nil {
			issues = append(issues, bundleText(core.ErrorText(err)))
		}
	}
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: "项目合并结果", Body: func(c *ui.Context) {
		widgets.Paragraph(c, dir)
		widgets.KeyValue(c, "新增资源定义", widgets.Number(len(out.Saved)))
		for _, name := range out.Saved {
			widgets.Paragraph(c, bundleText(name))
		}
		if len(issues) == 0 {
			widgets.Paragraph(c, "配置合并完成。")
			return
		}
		widgets.SectionLabel(c, fmt.Sprintf("跳过或同步异常（%d 项）", len(issues)))
		for _, s := range issues {
			widgets.Paragraph(c, s)
		}
	}})
}
