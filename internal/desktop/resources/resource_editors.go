package resources

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func (d *Library) newSkill(lib *ResourceLibrary) {
	name, description := "", ""
	dir := d.projectFilter
	options := installTargets(lib, "技能", dir)
	initial := chosenAgents(options)
	validate := func() string {
		return skillDraftIssue(lib, name, description, dir, chosenAgents(options))
	}
	d.Host.PromptSheet(&core.Sheet{Title: "新建技能", Submit: "创建", Dirty: func() bool {
		return name != "" || description != "" || !slices.Equal(initial, chosenAgents(options))
	}, Validate: validate, Body: func(c *ui.Context) {
		widgets.DetailHeader(c, "技能", "创建 SKILL.md", "创建后可继续编辑技能正文和使用步骤。", "")
		widgets.Input(c, "技能名称", "例如 code-review", &name)
		widgets.FormSection(c, "使用条件", "说明技能能做什么、什么时候使用。客户端会据此判断是否加载技能。")
		widgets.Area(c, "说明", &description, 118)
		widgets.Label(c, fmt.Sprintf("%d / 1024 字", skillDescriptionSize(description)), 13, widgets.Body).FillWidth().TextAlign(ui.End).MarginTop(5)
		pickAgents(c, options)
		installScope(c, dir, chosenAgents(options))
	}, Apply: func(ctx context.Context) (string, error) {
		if issue := validate(); issue != "" {
			return "", errors.New(issue)
		}
		ids := chosenAgents(options)
		key := strings.TrimSpace(name)
		create := func() (*library.Result, error) {
			global := ids
			if dir != "" {
				global = []string{}
			}
			return library.CreateSkill(key, description, global)
		}
		if dir != "" {
			return changeResult("", lib.createInProject(ctx, "技能", dir, key, ids, create))
		}
		if err := bundleCurrent(ctx, lib); err != nil {
			return "", err
		}
		return changeResult("", libraryResult(create()))
	}, Success: func(issue string) {
		if issue != "" {
			d.Tell(issue)
			return
		}
		d.editSkill(strings.TrimSpace(name), "")
	}})
}

func (lib *ResourceLibrary) createInProject(ctx context.Context, kind, dir, name string, ids []string, create func() (*library.Result, error)) error {
	trashMu.Lock()
	defer trashMu.Unlock()
	if err := bundleCurrent(ctx, lib); err != nil {
		return err
	}
	if err := checkInstallTargets(lib, kind, dir, ids); err != nil {
		return err
	}
	p, err := installProject(lib.projects, dir)
	if err != nil || p == nil {
		return core.ErrChanged
	}
	if projectAssignment(p, kind, name).configured() {
		return fmt.Errorf("项目已有同名分配或例外，请先核对")
	}
	res, err := create()
	if err != nil {
		if res != nil {
			return committedIssue(kind + "已入库，请在项目中核对分配")
		}
		return err
	}
	first := libraryResult(res, nil)
	switch kind {
	case "技能":
		res, err = library.ProjectSkill(dir, name, ids)
	case "子 Agent":
		res, err = library.ProjectSubagents(dir, []string{name}, ids)
	case "Hooks":
		res, err = library.ProjectHooks(dir, []string{name}, ids)
	}
	if err != nil {
		return committedIssue(kind + "已入库，项目分配未完成。" + core.ErrorText(err))
	}
	if err := libraryResult(res, nil); err != nil {
		return committedIssue(kind + "已入库。" + core.ErrorText(err))
	}
	return first
}

func (d *Library) editSkill(name, file string) {
	d.Host.Prepare("技能文件", func(context.Context) (*core.Sheet, error) {
		f, err := library.ReadSkillFile(name, file)
		if err != nil {
			return nil, err
		}
		saved, err := storedLibrary()
		if err != nil {
			return nil, err
		}
		index := slices.IndexFunc(saved.Skills, func(s *library.Skill) bool { return s.Name == name })
		if index < 0 {
			return nil, core.ErrChanged
		}
		skill := saved.Skills[index]
		external := linkedSkill(name)
		canUpdate := !external && skill.Bundle == "" && remoteSkill(skill)
		original := strings.ReplaceAll(f.Text, "\r\n", "\n")
		value, draft := original, original
		source := "资源库技能"
		switch {
		case external:
			source = "外部链接"
		case skill.Bundle != "":
			source = "插件包技能"
		case canUpdate:
			source = "仓库技能"
		}
		subtitle := i18n.F("%d 个文本文件，%s", len(f.Files), skillAssignmentNote(skill))
		status := widgets.EnabledText(!skill.OffHere)
		files := widgets.Values(f.Files)
		return &core.Sheet{Back: true, Title: name, Width: 815, Dirty: func() bool { return value != original }, Validate: func() string {
			if len(value) > 1<<20 {
				return "技能文件不得超过 1 MB"
			}
			return ""
		}, Body: func(c *ui.Context) {
			state := status
			if value != original {
				state = "未保存"
			}
			widgets.DetailHeader(c, "技能", source, subtitle, state)
			if external {
				widgets.Paragraph(c, "保存会直接修改链接指向的来源文件。")
			}
			widgets.Row(c, 36).Gap(8).Children(func() {
				if value != original {
					widgets.Button(c, "还原原文", false, func() { draft, value = value, original })
					widgets.Flex(widgets.Label(c, "保存后可继续切换文件", 13, widgets.Body))
					return
				}
				if lib := d.Shelf.Data; lib != nil {
					widgets.Button(c, "技能设置", false, func() { d.skillSettings(lib, name) })
				}
				if external {
					return
				}
				widgets.Button(c, "导出技能", false, func() { d.exportSkill(name) })
				if canUpdate {
					widgets.Button(c, "查看更新", false, func() {
						d.viewSkillUpdate(name)
					})
				}
			})
			if len(files) > 5 && value == original {
				widgets.SelectValue(c, "切换技能文件", f.File, files, func(next string) {
					if next != f.File {
						d.editSkill(name, next)
					}
				}).FillWidth().MarginTop(12)
			}
			widgets.Area(c, f.File, &value, 380)
			if value == original && draft != original {
				widgets.Button(c, "恢复编辑", false, func() { value, draft = draft, original }).MarginTop(8)
			}
			if value == original && len(files) > 1 && len(files) <= 5 {
				widgets.SectionLabel(c, "其他文件")
				for _, path := range f.Files {
					if path != f.File {
						widgets.LinkRow(c.Key(path), path, "打开文件", func() { d.editSkill(name, path) })
					}
				}
			}
		}, Apply: func(ctx context.Context) (string, error) {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			if value == original {
				return "技能文件未修改", nil
			}
			if linkedSkill(name) != external {
				return "", core.ErrChanged
			}
			save := func() (*library.Result, error) {
				return library.SaveSkillFile(name, f.File, value, f.Text)
			}
			if strings.EqualFold(f.File, "SKILL.md") {
				return changeResult("已保存技能", libraryResult(saveSourceFiles(save, skillSourcePath(name))))
			}
			return changeResult("已保存技能", libraryResult(save()))
		}, Success: d.Tell}, nil
	})
}

// Keep the saved record unchanged for the pre-save conflict check.
func editorCopy[T any](items []*T, match func(*T) bool) (draft T) {
	if i := slices.IndexFunc(items, match); i >= 0 {
		return *items[i]
	}
	return draft
}
func (d *Library) editResource(kind, old string) {
	lib, dir := d.Shelf.Data, d.projectFilter
	if d.Section != "Library" || kind != "子 Agent" && kind != "Hooks" {
		dir = ""
	}
	d.Host.Prepare(kind, func(context.Context) (*core.Sheet, error) {
		saved, err := storedLibrary()
		if err != nil {
			return nil, err
		}
		title := "新建" + kind
		if old != "" {
			title = "编辑" + kind
		}
		var name, description, content string
		form := &core.Sheet{Title: title, Back: true, Success: d.Tell}
		var fields func(*ui.Context)
		var fieldsChanged func() bool
		var save func() (*library.Result, error)
		var projectOptions []assignment
		if dir != "" && old == "" {
			if lib == nil {
				return nil, core.ErrChanged
			}
			projectOptions = installTargets(lib, kind, dir)
		}
		showCommand := old == ""
		clearValue := false
		switch kind {
		case "命令":
			v := editorCopy(saved.Commands, func(r *library.Command) bool { return r.Name == old })
			name, description, content = v.Name, v.Description, v.Prompt
			save = func() (*library.Result, error) {
				v.Name, v.Description, v.Prompt = name, description, content
				return library.SaveCommand(old, v)
			}
		case "规则":
			v := editorCopy(saved.Rules, func(r *library.Rule) bool { return r.Name == old })
			name, content = v.Name, v.Body
			paths := strings.Join(v.Paths, "\n")
			original := paths
			fieldsChanged = func() bool { return paths != original }
			fields = func(c *ui.Context) {
				widgets.Area(c, "路径匹配   /   每行一个，留空匹配全部", &paths, 112)
			}
			save = func() (*library.Result, error) {
				// SaveRule splits on newlines and keeps commas inside globs.
				v.Name, v.Body, v.Paths = name, content, []string{paths}
				return library.SaveRule(old, v)
			}
		case "子 Agent":
			v := editorCopy(saved.Subagents, func(r *library.Subagent) bool { return r.Name == old })
			if v.Name != old {
				return nil, core.ErrChanged
			}
			e := newSubagentEditor(saved, v, readSubagentModels())
			if dir != "" && old == "" {
				e.agents, e.projectOnly = projectOptions, true
			}
			name, description, content = v.Name, v.Description, v.Prompt
			fieldsChanged = e.watchEdits()
			fields = func(c *ui.Context) { e.fields(c, d, form) }
			save = func() (*library.Result, error) {
				next, err := e.build(name, description, content)
				if err != nil {
					return nil, err
				}
				// createInProject holds trashMu. New files get their first
				// stamp on the next catalog load.
				if old == "" || next.Bundle != "" {
					return library.SaveSubagent(old, next)
				}
				return saveSourceFiles(func() (*library.Result, error) {
					return library.SaveSubagent(old, next)
				}, subagentPath(&next))
			}
		case "Hooks":
			v := editorCopy(saved.Hooks, func(r *library.Hook) bool { return r.Name == old })
			name, description, content = v.Name, v.Description, v.Command
			hook := newHookSettings(v)
			before := *hook
			fieldsChanged = func() bool { return *hook != before }
			fields = hook.body
			save = func() (*library.Result, error) {
				v.Name, v.Command, v.Description = name, content, description
				if err := hook.apply(&v); err != nil {
					return nil, err
				}
				return library.SaveHook(old, v)
			}
		case "环境变量":
			v := editorCopy(saved.Env, func(r *library.EnvVar) bool { return r.Name == old })
			name = v.Name
			save = func() (*library.Result, error) {
				next := v
				next.Name = name
				switch {
				case clearValue:
					next.Value = ""
				case content != "":
					next.Value = content
				case old == "":
					return nil, fmt.Errorf("请填写变量值或选择设为空值")
				}
				return library.SaveEnv(old, next)
			}
		}
		if name != old || save == nil {
			return nil, core.ErrChanged
		}
		beforeDescription, beforeContent := description, content
		initialAgents := chosenAgents(projectOptions)
		form.Dirty = func() bool {
			return name != old || description != beforeDescription || content != beforeContent || clearValue ||
				!slices.Equal(initialAgents, chosenAgents(projectOptions)) || fieldsChanged != nil && fieldsChanged()
		}
		form.Body = func(c *ui.Context) {
			if dir != "" {
				if old == "" {
					installScope(c, dir, chosenAgents(projectOptions))
				} else {
					widgets.Paragraph(c, "正在编辑资源库共享定义，更改对所有已分配的 Agent 和项目生效。")
				}
			}
			widgets.Input(c, "名称", "", &name)
			if kind == "环境变量" {
				hint := "填写变量值"
				if old != "" {
					hint = "留空保留原值"
				}
				widgets.Input(c, "新值", hint, &content).Password().Disabled(clearValue)
				widgets.Checked(c, "设为空值", &clearValue)
				return
			}
			if kind != "规则" {
				widgets.Input(c, "说明", "", &description)
			}
			if fields != nil {
				fields(c)
			}
			if dir != "" && old == "" && kind == "Hooks" {
				pickAgents(c, projectOptions)
			}
			field := "内容"
			if kind == "Hooks" {
				field = "触发时执行的命令"
				if old != "" {
					widgets.Checked(c, "显示并编辑命令", &showCommand)
					if !showCommand {
						return
					}
				}
			}
			widgets.Area(c, field, &content, 255)
		}
		form.Apply = func(ctx context.Context) (string, error) {
			name = strings.TrimSpace(name)
			if name == "" || kind != "环境变量" && strings.TrimSpace(content) == "" {
				return "", fmt.Errorf("请填写名称和内容")
			}
			fresh, err := storedLibrary()
			if err != nil {
				return "", err
			}
			if !reflect.DeepEqual(fresh, saved) {
				return "", core.ErrChanged
			}
			if kind == "环境变量" && old == name && content == "" && !clearValue {
				return "环境变量未修改", nil
			}
			if dir != "" && old == "" {
				return changeResult("已添加到项目", lib.createInProject(ctx, kind, dir, name, chosenAgents(projectOptions), save))
			}
			return changeResult("已保存"+kind, libraryResult(save()))
		}
		return form, nil
	})
}

// SaveSubagent follows edits to the backing file before applying the form.
// A catalog-only comparison would let the older form replace that edit.
func checkSubagentEdit(saved *library.Library, before, next library.Subagent) error {
	for _, name := range next.Skills {
		if !slices.Contains(before.Skills, name) && !slices.ContainsFunc(saved.Skills, func(s *library.Skill) bool { return s.Name == name }) {
			return fmt.Errorf("资源库中找不到技能「%s」", name)
		}
	}
	for _, name := range next.MCP {
		if !slices.Contains(before.MCP, name) && !slices.ContainsFunc(saved.MCP, func(s *library.Server) bool { return s.Name == name }) {
			return fmt.Errorf("资源库中找不到 MCP 服务「%s」", name)
		}
	}
	if before.Name == "" || before.Bundle != "" {
		return nil
	}
	path := before.File
	if path == "" {
		if !filepath.IsLocal(before.Name) || filepath.Base(before.Name) != before.Name {
			return core.ErrChanged
		}
		path = filepath.Join(library.Dir(), "subagents", before.Name+".md")
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) && before.FileHash == "" {
		return nil
	}
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != before.FileHash {
		return fmt.Errorf("子 Agent 文件已更改或无法读取，请先同步分配再重新打开")
	}
	return nil
}

// Portable event families have distinct matcher syntax. Keep each draft
// when changing events, but send only the applicable matcher.
type hookSettings struct {
	event, custom, tool, starts, matcher, timeout string
}

func newHookSettings(h library.Hook) *hookSettings {
	e := &hookSettings{event: h.Event, timeout: strconv.Itoa(h.Timeout)}
	switch h.Event {
	case "":
		e.event = library.HookEvents[0]
	case "before-tool", "after-tool":
		e.tool = h.Matcher
	case "session-start":
		e.starts = h.Matcher
	default:
		if !slices.Contains(library.HookEvents, h.Event) {
			e.event, e.custom, e.matcher = "", h.Event, h.Matcher
		}
	}
	return e
}

func (e *hookSettings) body(c *ui.Context) {
	events := append(widgets.Values(library.HookEvents), widgets.NamedValue{Name: "Agent 专属事件"})
	widgets.NamedChoice(c, "事件", &e.event, events)
	switch e.event {
	case "":
		widgets.Input(c, "Agent 专属事件", "例如 claude:PreToolUse", &e.custom)
		widgets.Input(c, "匹配器", "使用该 Agent 的匹配语法", &e.matcher)
	case "before-tool", "after-tool":
		tools := append([]widgets.NamedValue{{Name: "全部工具"}}, widgets.Values(library.HookTools)...)
		widgets.NamedChoice(c, "匹配器", &e.tool, tools)
	case "session-start":
		widgets.Input(c, "启动条件   /   用 | 分隔，留空匹配全部", strings.Join(library.HookStarts, "|"), &e.starts)
	}
	widgets.Input(c, "超时秒数", "0 使用 Agent 默认值", &e.timeout)
}

func (e *hookSettings) apply(h *library.Hook) error {
	seconds, err := strconv.Atoi(widgets.Fallback(strings.TrimSpace(e.timeout), "0"))
	if err != nil || seconds < 0 || seconds > 86400 {
		return fmt.Errorf("超时秒数须为 0 到 86400 的整数")
	}
	h.Event, h.Matcher, h.Timeout = e.event, "", seconds
	switch e.event {
	case "":
		h.Event, h.Matcher = strings.TrimSpace(e.custom), e.matcher
		if !strings.Contains(h.Event, ":") {
			return fmt.Errorf("请按 Agent:事件名 填写专属事件")
		}
	case "before-tool", "after-tool":
		h.Matcher = e.tool
	case "session-start":
		h.Matcher = strings.TrimSpace(e.starts)
	}
	return nil
}
