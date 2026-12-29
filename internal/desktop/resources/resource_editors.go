package resources

import (
	"context"
	"crypto/rand"
	"fmt"
	"reflect"
	"slices"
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
		external := linkedSkill(name)
		canUpdate := !external && slices.ContainsFunc(saved.Skills, func(s *library.Skill) bool {
			return s.Name == name && s.Bundle == "" && remoteSkill(s)
		})
		value := f.Text
		return &core.Sheet{Title: name, Width: 815, Body: func(c *ui.Context) {
			widgets.Row(c, 36).Gap(8).Children(func() {
				if external {
					widgets.Label(c, "外部链接 · 保存将修改来源文件", 13, widgets.Body)
					return
				}
				widgets.IconButton(c, "export", "导出技能", false, func() { d.exportSkill(name) }).Disabled(value != f.Text)
				if canUpdate {
					widgets.IconButton(c, "refresh", "查看更新", false, func() {
						d.viewSkillUpdate(name)
					}).Disabled(value != f.Text)
				}
				if value != f.Text {
					widgets.Label(c, "请先保存编辑", 13, widgets.Body)
				}
			})
			widgets.Area(c, f.File, &value, 440)
			if len(f.Files) > 1 {
				widgets.SectionLabel(c, "其他文件")
				for _, path := range f.Files {
					if path == f.File {
						continue
					}
					widgets.LinkRow(c, path, "打开文件", func() { d.editSkill(name, path) })
				}
			}
		}, Apply: func(context.Context) (string, error) {
			return changeResult("已保存技能", libraryResult(library.SaveSkillFile(name, f.File, value, f.Text)))
		}, Success: d.Tell}, nil
	})
}

func (d *Library) newInstructionSet() {
	name, body := "", ""
	id := "s" + strings.ToLower(rand.Text())
	d.Host.PromptSheet(&core.Sheet{Title: "新建指令集", Submit: "创建", Body: func(c *ui.Context) {
		widgets.Input(c, "名称", "指令集名称", &name)
		widgets.Area(c, "指令内容", &body, 220)
		widgets.Paragraph(c, "创建后可在分配面板选择 Agent 并启用。")
	}, Apply: func(context.Context) (string, error) {
		if strings.TrimSpace(name) == "" {
			return "", fmt.Errorf("请填写指令集名称")
		}
		change := library.InstructionsChange{Create: &library.InstrSet{ID: id, Name: strings.TrimSpace(name)}, Texts: map[string]*string{id: &body}, On: map[string]bool{id: false}}
		return changeResult("已创建指令集", libraryResult(library.SaveInstructionsAPI(change)))
	}, Success: d.Tell})
}

// SetAgents with an empty slice can mean "every Agent" in Magpie.
// An explicit empty selection here must stay empty (Picked).
func (lib *ResourceLibrary) assignSet(id string, ids []string) error {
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
	in := &saved.Instructions
	normalizeSets(in)
	i := slices.IndexFunc(in.Sets, func(s library.InstrSet) bool { return s.ID == id })
	if i < 0 {
		return core.ErrChanged
	}
	s := &in.Sets[i]
	if sameAgents(setAgents(*s, in.Agents), ids) && (s.Picked || len(ids) > 0) {
		return nil
	}
	s.Agents, s.Picked = ids, true
	data, err := patchLibrary(raw, map[string]any{"instructions": in})
	if err != nil {
		return err
	}
	if err := lib.commit(data, nil, nil); err != nil {
		return err
	}
	return syncCommitted("指令集", "已更新分配")
}

func sameAgents(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

func (d *Library) editInstructions(id string) {
	lib := d.Shelf.Data
	d.Host.Prepare("指令集", func(context.Context) (*core.Sheet, error) {
		v, err := library.ReadInstructionsAPI()
		if err != nil {
			return nil, err
		}
		name, current := "共享指令", v.Shared
		sharedManaged := false
		var assigned []string
		var set library.SetView
		for _, a := range v.Agents {
			if a.On {
				assigned = append(assigned, a.Agent)
			}
		}
		if id != "" {
			j := slices.IndexFunc(v.Sets, func(s library.SetView) bool { return s.ID == id })
			if j < 0 {
				return nil, core.ErrChanged
			}
			set = v.Sets[j]
			sharedManaged = set.Managed
			name, current = widgets.Fallback(set.Name, "默认指令集"), set.Text
			if set.Picked || len(set.Agents) > 0 {
				assigned = set.Agents
			}
		} else {
			for _, s := range v.Sets {
				if s.On || s.ID == "default" {
					sharedManaged = s.Managed
				}
				if s.On {
					break
				}
			}
		}
		var agents []widgets.Item
		for _, a := range v.Agents {
			if id == "" || a.On {
				agents = append(agents, widgets.Item{ID: a.Agent, Name: a.Name})
			}
		}
		options := assignments(agents, assigned)
		text := current
		subs := slices.Clone(set.Subs)
		return &core.Sheet{Title: name, Width: 750, Body: func(c *ui.Context) {
			if sharedManaged {
				widgets.Paragraph(c, "正文由外部文件管理。可在这里调整接收指令的 Agent。")
			} else {
				widgets.Area(c, "指令内容", &text, 335)
			}
			pickAgents(c, options)
			for i := range subs {
				sub := &subs[i]
				if sub.Locked {
					widgets.SectionLabel(c, sub.Name+" · 已锁定")
					widgets.Paragraph(c, sub.Text)
				} else {
					widgets.Area(c, sub.Name, &sub.Text, 150)
				}
			}
		}, Apply: func(context.Context) (string, error) {
			fresh, err := library.ReadInstructionsAPI()
			if err != nil {
				return "", err
			}
			change := library.InstructionsChange{}
			if id == "" {
				if fresh.Shared != current || !reflect.DeepEqual(fresh.Agents, v.Agents) || !reflect.DeepEqual(fresh.Sets, v.Sets) {
					return "", core.ErrChanged
				}
				if !sharedManaged && text != current {
					change.Shared = &text
				}
				if ids := chosenAgents(options); !sameAgents(ids, assigned) {
					change.Agents = ids
				}
			} else {
				if !reflect.DeepEqual(fresh.Agents, v.Agents) || !slices.ContainsFunc(fresh.Sets, func(s library.SetView) bool { return reflect.DeepEqual(s, set) }) {
					return "", core.ErrChanged
				}
				if text != current {
					change.Texts = map[string]*string{id: &text}
				}
				change.On = map[string]bool{id: set.On}
				ids := chosenAgents(options)
				if !sameAgents(ids, assigned) {
					if lib != nil && text == current && slices.Equal(subs, set.Subs) {
						return changeResult("已更新指令集分配", lib.assignSet(id, ids))
					}
					if len(ids) == 0 && !set.Picked {
						return "", fmt.Errorf("请先保存指令内容，再单独取消全部分配")
					}
					change.SetAgents = map[string][]string{id: ids}
				}
				changed := map[string]*string{}
				for i := range subs {
					if subs[i].Text != set.Subs[i].Text {
						changed[subs[i].Name] = &subs[i].Text
					}
				}
				if len(changed) > 0 {
					change.SubTexts = map[string]map[string]*string{id: changed}
				}
			}
			return changeResult("已保存指令", libraryResult(library.SaveInstructionsAPI(change)))
		}, Success: d.Tell}, nil
	})
}

func storedServer(name string) (*library.Server, error) {
	saved, err := storedLibrary()
	if err != nil {
		return nil, err
	}
	for _, s := range saved.MCP {
		if s != nil && s.Name == name {
			return s, nil
		}
	}
	return nil, core.ErrChanged
}

func (d *Library) editServer(old string) {
	d.Host.Prepare("MCP 服务", func(context.Context) (*core.Sheet, error) {
		current := &library.Server{Transport: "stdio"}
		title := "添加 MCP 服务"
		if old != "" {
			s, err := storedServer(old)
			if err != nil {
				return nil, err
			}
			current = s
			title = "编辑 MCP 服务"
		}
		name, transport, command, address := current.Name, current.Transport, current.Command, current.URL
		args := strings.Join(current.Args, "\n")
		showDetails := old == ""
		return &core.Sheet{Title: title, Body: func(c *ui.Context) {
			widgets.Input(c, "名称", "MCP 服务名称", &name)
			widgets.Choice(c, "连接方式", &transport, []string{"stdio", "http", "sse"})
			if old != "" {
				widgets.Checked(c, "显示并编辑连接详情", &showDetails)
			}
			if transport == "stdio" {
				if showDetails {
					widgets.Input(c, "命令", "可执行文件或命令", &command)
					widgets.Area(c, "启动参数   /   每行一个", &args, 156)
				}
				widgets.KeyValue(c, "已配置环境变量", widgets.Number(len(current.Env)))
			} else {
				if showDetails {
					u := widgets.Input(c, "地址", "https://…/mcp", &address)
					if !core.PublicEndpoint(address) {
						u.Password()
					}
				}
				widgets.KeyValue(c, "已配置请求头", widgets.Number(len(current.Headers)))
			}
			if old != "" {
				if current.Hidden {
					widgets.KeyValue(c, "已禁用 · 保留分配", strings.Join(current.Paused, "、"))
				} else {
					widgets.KeyValue(c, "已分配给", strings.Join(current.Agents, "、"))
				}
			}
		}, Apply: func(context.Context) (string, error) {
			if old != "" {
				latest, err := storedServer(old)
				if err != nil {
					return "", err
				}
				if !reflect.DeepEqual(latest, current) {
					return "", core.ErrChanged
				}
			}
			s := *current
			s.Name, s.Transport = strings.TrimSpace(name), transport
			if command != current.Command {
				s.Command = strings.TrimSpace(command)
			}
			if address != current.URL {
				s.URL = strings.TrimSpace(address)
			}
			if args != strings.Join(current.Args, "\n") {
				s.Args = nil
				if args != "" {
					s.Args = strings.Split(strings.ReplaceAll(args, "\r\n", "\n"), "\n")
				}
			}
			return changeResult("已保存服务", libraryResult(library.SaveServer(old, s)))
		}, Success: d.Tell}, nil
	})
}

func (d *Library) checkServer(name string) {
	d.Host.PromptSheet(&core.Sheet{Title: "检查 MCP 服务", Submit: "开始检查", Body: func(c *ui.Context) {
		widgets.Paragraph(c, "按现有配置连接或启动 "+name+"，读取服务可用工具。")
	}, Apply: func(ctx context.Context) (string, error) {
		s, err := storedServer(name)
		if err != nil {
			return "", err
		}
		ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
		defer cancel()
		h := library.CheckServer(ctx, s)
		return fmt.Sprintf("%s   /   %d 个工具", h.State, h.Tools), nil
	}, Success: d.Tell})
}

func (d *Library) editResource(kind, old string) {
	d.Host.Prepare(kind, func(context.Context) (*core.Sheet, error) {
		saved, err := storedLibrary()
		if err != nil {
			return nil, err
		}
		title := "新建" + kind
		name := old
		showCommand := old == ""
		if old != "" {
			title = "编辑" + kind
		}
		var content, description, extra, original string
		var save func() (*library.Result, error)
		switch kind {
		case "命令":
			var v library.Command
			for _, r := range saved.Commands {
				if r != nil && r.Name == old {
					v = *r
				}
			}
			original, content, description = v.Name, v.Prompt, v.Description
			save = func() (*library.Result, error) {
				v.Name, v.Description, v.Prompt = name, description, content
				return library.SaveCommand(old, v)
			}
		case "规则":
			var v library.Rule
			for _, r := range saved.Rules {
				if r != nil && r.Name == old {
					v = *r
				}
			}
			original, content, extra = v.Name, v.Body, strings.Join(v.Paths, ",")
			save = func() (*library.Result, error) {
				v.Name, v.Body, v.Paths = name, content, widgets.SplitList(extra)
				return library.SaveRule(old, v)
			}
		case "子 Agent":
			var v library.Subagent
			for _, r := range saved.Subagents {
				if r != nil && r.Name == old {
					v = *r
				}
			}
			original, content, description, extra = v.Name, v.Prompt, v.Description, v.Model
			save = func() (*library.Result, error) {
				v.Name, v.Prompt, v.Description, v.Model = name, content, description, extra
				return library.SaveSubagent(old, v)
			}
		case "Hooks":
			var v library.Hook
			for _, r := range saved.Hooks {
				if r != nil && r.Name == old {
					v = *r
				}
			}
			original, content, description, extra = v.Name, v.Command, v.Description, v.Event
			save = func() (*library.Result, error) {
				v.Name, v.Command, v.Description, v.Event = name, content, description, extra
				return library.SaveHook(old, v)
			}
		case "环境变量":
			var v library.EnvVar
			for _, r := range saved.Env {
				if r != nil && r.Name == old {
					v.Name, v.Agents = r.Name, r.Agents
				}
			}
			original = v.Name
			save = func() (*library.Result, error) { v.Name, v.Value = name, content; return library.SaveEnv(old, v) }
		}
		if original != old || save == nil {
			return nil, core.ErrChanged
		}
		return &core.Sheet{Title: title, Body: func(c *ui.Context) {
			widgets.Input(c, "名称", "", &name)
			if kind == "环境变量" {
				widgets.Input(c, "新值", "必须填写，保存后替换原值", &content).Password()
				return
			}
			if kind != "规则" {
				widgets.Input(c, "说明", "", &description)
			}
			switch kind {
			case "子 Agent":
				widgets.Input(c, "模型", "供应商/模型", &extra)
			case "规则":
				widgets.Input(c, "路径匹配", "多个路径用逗号分隔", &extra)
			case "Hooks":
				widgets.Input(c, "事件", "例如 PreToolUse", &extra)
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
			if name == "" || content == "" {
				return "", fmt.Errorf("名称和内容都需要填写")
			}
			fresh, err := storedLibrary()
			if err != nil {
				return "", err
			}
			if !reflect.DeepEqual(fresh, saved) {
				return "", core.ErrChanged
			}
			return changeResult("已保存"+kind, libraryResult(save()))
		}, Success: d.Tell}, nil
	})
}
