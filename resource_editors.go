package main

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
)

func (d *desktop) newSkill() {
	name, description := "", ""
	d.promptSheet(&sheet{title: "新建技能", submit: "创建", body: func(c *ui.Context) {
		input(c, "技能名称", "例如 code-review", &name)
		area(c, "说明", &description, 165)
	}, apply: func(context.Context) (string, error) {
		return "", libraryResult(library.CreateSkill(strings.TrimSpace(name), description, nil))
	}, success: func(string) { d.editSkill(strings.TrimSpace(name), "") }})
}
func (d *desktop) installSkill() {
	path, sub := "", ""
	d.promptSheet(&sheet{title: "安装技能", submit: "安装到资源库", body: func(c *ui.Context) {
		input(c, "技能来源", "仓库地址或本机目录", &path)
		area(c, "子目录   /   每行一个，选填", &sub, 132)
		paragraph(c, "安装后可从技能列表选择要分配的 Agent。")
	}, apply: func(ctx context.Context) (string, error) {
		if strings.TrimSpace(path) == "" {
			return "", fmt.Errorf("请填写技能来源")
		}
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		return "", libraryResult(library.InstallSkillsCtx(ctx, strings.TrimSpace(path), splitList(sub), nil))
	}})
}
func (d *desktop) editSkill(name, file string) {
	d.prepare("技能文件", func(context.Context) (*sheet, error) {
		f, err := library.ReadSkillFile(name, file)
		if err != nil {
			return nil, err
		}
		value := f.Text
		return &sheet{title: name, width: 815, body: func(c *ui.Context) {
			area(c, f.File, &value, 440)
			if len(f.Files) > 1 {
				sectionLabel(c, "其他文件")
				for _, path := range f.Files {
					if path == f.File {
						continue
					}
					linkRow(c, path, "打开文件", func() { d.editSkill(name, path) })
				}
			}
		}, apply: func(context.Context) (string, error) {
			return "", libraryResult(library.SaveSkillFile(name, f.File, value, f.Text))
		}}, nil
	})
}

func (d *desktop) editInstructions(id string) {
	d.prepare("指令集", func(context.Context) (*sheet, error) {
		v, err := library.ReadInstructions()
		if err != nil {
			return nil, err
		}
		name, current := "共享指令", v.Shared
		var assigned []string
		for _, a := range v.Agents {
			if a.On {
				assigned = append(assigned, a.Agent)
			}
		}
		if id != "" {
			j := slices.IndexFunc(v.Sets, func(s library.SetView) bool { return s.ID == id })
			if j < 0 {
				return nil, errChanged
			}
			set := v.Sets[j]
			if set.Managed {
				return nil, fmt.Errorf("这组指令已由外部文件管理")
			}
			name, current, assigned = set.Name, set.Text, set.Agents
		}
		opts := &resourceLibrary{}
		for _, a := range v.Agents {
			opts.agents = append(opts.agents, item{a.Agent, a.Name, ""})
		}
		options := assignments(opts, assigned)
		text := current
		return &sheet{title: name, width: 750, body: func(c *ui.Context) {
			area(c, "指令内容", &text, 335)
			pickAgents(c, options)
		}, apply: func(context.Context) (string, error) {
			fresh, err := library.ReadInstructions()
			if err != nil {
				return "", err
			}
			change := library.InstructionsChange{}
			if id == "" {
				if fresh.Shared != current {
					return "", errChanged
				}
				change.Shared = &text
				change.Agents = chosenAgents(options)
			} else {
				if !slices.ContainsFunc(fresh.Sets, func(s library.SetView) bool {
					return s.ID == id && s.Text == current && slices.Equal(s.Agents, assigned)
				}) {
					return "", errChanged
				}
				change.Texts = map[string]*string{id: &text}
				change.SetAgents = map[string][]string{id: chosenAgents(options)}
			}
			return "", libraryResult(library.SaveInstructions(change))
		}}, nil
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
	return nil, errChanged
}

func (d *desktop) editServer(old string) {
	d.prepare("MCP 服务", func(context.Context) (*sheet, error) {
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
		return &sheet{title: title, body: func(c *ui.Context) {
			input(c, "名称", "MCP 服务名称", &name)
			choice(c, "连接方式", &transport, []string{"stdio", "http", "sse"})
			if transport == "stdio" {
				input(c, "命令", "可执行文件或命令", &command)
				area(c, "启动参数   /   每行一个", &args, 156)
				keyValue(c, "已配置环境变量", number(len(current.Env)))
			} else {
				u := input(c, "地址", "https://…/mcp", &address)
				if !publicEndpoint(address) {
					u.Password()
				}
				keyValue(c, "已配置请求头", number(len(current.Headers)))
			}
			if old != "" {
				keyValue(c, "已分配给", strings.Join(current.Agents, "、"))
			}
		}, apply: func(context.Context) (string, error) {
			if old != "" {
				latest, err := storedServer(old)
				if err != nil {
					return "", err
				}
				if !reflect.DeepEqual(latest, current) {
					return "", errChanged
				}
			}
			s := *current
			s.Name, s.Transport = strings.TrimSpace(name), transport
			s.Command, s.URL = strings.TrimSpace(command), strings.TrimSpace(address)
			s.Args = nil
			if args != "" {
				s.Args = strings.Split(strings.ReplaceAll(args, "\r\n", "\n"), "\n")
			}
			return "", libraryResult(library.SaveServer(old, s))
		}}, nil
	})
}

func (d *desktop) checkServer(name string) {
	d.promptSheet(&sheet{title: "检查 MCP 服务", submit: "开始检查", body: func(c *ui.Context) {
		paragraph(c, "按现有配置连接或启动 "+name+"，读取服务可用工具。")
	}, apply: func(ctx context.Context) (string, error) {
		s, err := storedServer(name)
		if err != nil {
			return "", err
		}
		ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
		defer cancel()
		h := library.CheckServer(ctx, s)
		return fmt.Sprintf("%s   /   %d 个工具", h.State, h.Tools), nil
	}, success: d.tell})
}

func (d *desktop) editResource(kind, old string) {
	d.prepare(kind, func(context.Context) (*sheet, error) {
		saved, err := storedLibrary()
		if err != nil {
			return nil, err
		}
		title := "新建" + kind
		name := old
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
				v.Name, v.Body, v.Paths = name, content, splitList(extra)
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
			return nil, errChanged
		}
		return &sheet{title: title, body: func(c *ui.Context) {
			input(c, "名称", "", &name)
			if kind == "环境变量" {
				input(c, "新值", "必须填写，保存后替换原值", &content).Password()
				return
			}
			if kind != "规则" {
				input(c, "说明", "", &description)
			}
			switch kind {
			case "子 Agent":
				input(c, "模型", "供应商/模型", &extra)
			case "规则":
				input(c, "路径匹配", "多个路径用逗号分隔", &extra)
			case "Hooks":
				input(c, "事件", "例如 PreToolUse", &extra)
			}
			field := "内容"
			if kind == "Hooks" {
				field = "触发时执行的命令"
			}
			area(c, field, &content, 255)
		}, apply: func(context.Context) (string, error) {
			if name == "" || content == "" {
				return "", fmt.Errorf("名称和内容都需要填写")
			}
			return "", libraryResult(save())
		}}, nil
	})
}
