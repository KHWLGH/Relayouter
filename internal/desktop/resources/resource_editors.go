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
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (d *Library) newSkill(lib *ResourceLibrary) {
	name, description := "", ""
	options := assignments(lib.agentsFor("技能"), nil)
	d.Host.PromptSheet(&core.Sheet{Title: "新建技能", Submit: "创建", Body: func(c *ui.Context) {
		widgets.Input(c, "技能名称", "例如 code-review", &name)
		widgets.Area(c, "说明", &description, 165)
		pickAgents(c, options)
	}, Apply: func(context.Context) (string, error) {
		if strings.TrimSpace(name) == "" || strings.TrimSpace(description) == "" {
			return "", fmt.Errorf("请填写技能名称和说明")
		}
		return changeResult("", libraryResult(library.CreateSkill(strings.TrimSpace(name), description, chosenAgents(options))))
	}, Success: func(issue string) {
		if issue != "" {
			d.Tell(issue)
			return
		}
		d.editSkill(strings.TrimSpace(name), "")
	}})
}

func (d *Library) installSkill(lib *ResourceLibrary) {
	path, sub := "", ""
	options := assignments(lib.agentsFor("技能"), nil)
	d.Host.PromptSheet(&core.Sheet{Title: "安装技能", Submit: "安装到资源库", Body: func(c *ui.Context) {
		widgets.LinkRow(c, "技能市场", "搜索并安装 skills.sh 和推荐技能", func() { d.OpenResourceMarket(lib, "技能") })
		widgets.Input(c, "技能来源", "仓库地址或本机目录", &path)
		widgets.Area(c, "子目录   /   每行一个，选填", &sub, 132)
		pickAgents(c, options)
	}, Apply: func(ctx context.Context) (string, error) {
		if strings.TrimSpace(path) == "" {
			return "", fmt.Errorf("请填写技能来源")
		}
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		return changeResult("已安装技能", libraryResult(library.InstallSkillsCtx(ctx, strings.TrimSpace(path), widgets.SplitList(sub), chosenAgents(options))))
	}, Success: d.Tell})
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
		value := original
		return &core.Sheet{Title: name, Width: 815, Body: func(c *ui.Context) {
			widgets.Row(c, 36).Gap(8).Children(func() {
				if lib := d.Shelf.Data; lib != nil {
					widgets.Button(c, "技能设置", false, func() { d.skillSettings(lib, name) }).Disabled(value != original)
				}
				if external {
					widgets.Flex(widgets.Label(c, "外部链接 · 保存将修改来源文件", 13, widgets.Body))
					return
				}
				widgets.IconButton(c, "export", "导出技能", false, func() { d.exportSkill(name) }).Disabled(value != original)
				if canUpdate {
					widgets.IconButton(c, "refresh", "查看更新", false, func() {
						d.viewSkillUpdate(name)
					}).Disabled(value != original)
				}
			})
			widgets.Area(c, f.File, &value, 440)
			if value != original {
				widgets.Paragraph(c, "请先保存编辑，再切换文件、导出或查看更新。")
				return
			}
			if len(f.Files) > 1 {
				widgets.SectionLabel(c, "其他文件")
				for _, path := range f.Files {
					if path != f.File {
						widgets.LinkRow(c.Key(path), path, "打开文件", func() { d.editSkill(name, path) })
					}
				}
			}
		}, Apply: func(context.Context) (string, error) {
			if value == original {
				return "技能文件未修改", nil
			}
			if linkedSkill(name) != external {
				return "", core.ErrChanged
			}
			return changeResult("已保存技能", libraryResult(library.SaveSkillFile(name, f.File, value, f.Text)))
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
		var fields func(*ui.Context)
		var save func() (*library.Result, error)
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
			if v.Model == "" {
				v.TakeFrontModel()
			}
			name, description, content = v.Name, v.Description, v.Prompt
			skills, servers := strings.Join(v.Skills, "\n"), strings.Join(v.MCP, "\n")
			efforts := append([]widgets.NamedValue{{Name: "使用默认值"}}, widgets.Values(library.SubagentEfforts)...)
			fields = func(c *ui.Context) {
				if v.File != "" {
					widgets.Paragraph(c, "此子 Agent 关联外部文件，保存将同步到来源文件。")
				}
				widgets.Input(c, "模型", "供应商/模型", &v.Model)
				widgets.NamedChoice(c, "推理强度", &v.Effort, efforts)
				widgets.Area(c, "技能名称   /   每行一个", &skills, 94)
				widgets.Area(c, "MCP 服务名称   /   每行一个", &servers, 94)
			}
			save = func() (*library.Result, error) {
				if strings.TrimSpace(description) == "" {
					return nil, fmt.Errorf("请填写子 Agent 说明")
				}
				next := v
				next.Name, next.Prompt, next.Description = name, content, description
				// nil retains imported front matter without letting a legacy
				// model entry override the newly selected model.
				next.Front = nil
				next.Skills, next.MCP = widgets.SplitList(skills), widgets.SplitList(servers)
				if err := checkSubagentEdit(saved, v, next); err != nil {
					return nil, err
				}
				return library.SaveSubagent(old, next)
			}
		case "Hooks":
			v := editorCopy(saved.Hooks, func(r *library.Hook) bool { return r.Name == old })
			name, description, content = v.Name, v.Description, v.Command
			hook := newHookSettings(v)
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
		return &core.Sheet{Title: title, Body: func(c *ui.Context) {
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
		}, Apply: func(context.Context) (string, error) {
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
			return changeResult("已保存"+kind, libraryResult(save()))
		}, Success: d.Tell}, nil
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
