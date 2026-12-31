package resources

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"golang.org/x/net/http/httpguts"
)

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

// The original key travels with its row, even through a rename or a key
// swap. Only replacements enter text controls, never the saved values.
type serverField struct {
	original, name, replacement string
	remove                      bool
}

type serverFields []serverField

func newServerFields(values map[string]string) serverFields {
	var rows serverFields
	for _, name := range slices.Sorted(maps.Keys(values)) {
		rows = append(rows, serverField{original: name, name: name})
	}
	return rows
}

func (rows *serverFields) edit(c *ui.Context, kind string) {
	widgets.SectionLabel(c, kind)
	for i := range *rows {
		field := &(*rows)[i]
		label := fmt.Sprintf("%s %d", kind, i+1)
		if field.remove {
			widgets.LinkRow(c, "撤销移除"+label, field.name, func() { field.remove = false })
			continue
		}
		ui.Row(c.Key(label)).FillWidth().AlignItems(ui.End).Gap(8).Children(func() {
			widgets.Flex(ui.Column(c)).Children(func() {
				widgets.Input(c, label, "名称", &field.name)
			})
			widgets.Flex(ui.Column(c)).Children(func() {
				hint := "输入值"
				if field.original != "" {
					hint = "留空保留原值"
				}
				widgets.Input(c, "值", hint, &field.replacement).Password()
			})
			widgets.Quick(c, "trash", "移除"+label, func() { field.remove = true }).MarginBottom(5)
		})
	}
	widgets.IconButton(c, "plus", "添加"+kind, false, func() {
		*rows = append(*rows, serverField{})
	}).MarginTop(12)
}

func (rows serverFields) values(saved map[string]string, headers bool) (map[string]string, error) {
	// Preserve imported names and values exactly on unrelated edits.
	if len(rows) == len(saved) && !slices.ContainsFunc(rows, func(f serverField) bool {
		return f.remove || f.name != f.original || f.replacement != ""
	}) {
		return maps.Clone(saved), nil
	}
	kind := "环境变量"
	if headers {
		kind = "请求头"
	}
	out := make(map[string]string)
	seen := make(map[string]bool)
	for i, field := range rows {
		if field.remove {
			continue
		}
		name := strings.TrimSpace(field.name)
		if name == "" || strings.ContainsAny(field.name, "\x00\r\n=") {
			return nil, fmt.Errorf("请检查第 %d 项%s的名称", i+1, kind)
		}
		key := name
		value := field.replacement
		if field.original != "" && value == "" {
			value = saved[field.original]
		}
		if headers {
			key = strings.ToLower(name)
			if !httpguts.ValidHeaderFieldName(name) || !httpguts.ValidHeaderFieldValue(value) {
				return nil, fmt.Errorf("请检查第 %d 项请求头的名称和值，值须为单行文本", i+1)
			}
		} else if strings.ContainsRune(value, 0) {
			return nil, fmt.Errorf("第 %d 项环境变量的值含有空字符", i+1)
		}
		if seen[key] {
			return nil, fmt.Errorf("第 %d 项%s名称重复", i+1, kind)
		}
		seen[key] = true
		out[name] = value
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

type serverEditor struct {
	original                                *library.Server
	name, transport, command, args, address string
	env, headers                            serverFields
	showDetails                             bool
	options                                 serverOptions
}

func newServerEditor(s *library.Server) *serverEditor {
	return &serverEditor{
		original: s, name: s.Name, transport: s.Transport, command: s.Command,
		args: strings.Join(s.Args, "\n"), address: s.URL, showDetails: s.Name == "",
		env: newServerFields(s.Env), headers: newServerFields(s.Headers),
		options: newServerOptions(s),
	}
}

func (e *serverEditor) watchEdits(options []assignment) func() bool {
	before := *e
	before.env, before.headers = slices.Clone(e.env), slices.Clone(e.headers)
	agents := chosenAgents(options)
	return func() bool {
		before.showDetails = e.showDetails
		return !reflect.DeepEqual(before, *e) || !slices.Equal(agents, chosenAgents(options))
	}
}

func (e *serverEditor) body(c *ui.Context) {
	s := e.original
	widgets.Input(c, "名称", "MCP 服务名称", &e.name)
	widgets.Choice(c, "连接方式", &e.transport, []string{"stdio", "http", "sse"})
	local := e.transport == "stdio"
	switching := s.Name != "" && local != (s.Transport == "stdio")
	if switching {
		if local {
			widgets.Paragraph(c, "保存后将移除原地址、请求头和远程认证配置。")
		} else {
			widgets.Paragraph(c, "保存后将移除原命令、启动参数和环境变量。")
		}
	} else if s.Name != "" {
		widgets.Checked(c, "显示并编辑连接详情", &e.showDetails)
		if s.OAuth != nil && e.transport == "sse" {
			widgets.Paragraph(c, "保存为 SSE 后将移除 HTTP 的 OAuth 应用配置。")
		}
	}
	if e.showDetails || switching {
		if local {
			widgets.Input(c, "命令", "可执行文件或命令", &e.command)
			widgets.Area(c, "启动参数   /   每行一个", &e.args, 156)
			e.env.edit(c, "环境变量")
		} else {
			u := widgets.Input(c, "地址", "https://…/mcp", &e.address)
			if !core.PublicEndpoint(e.address) {
				u.Password()
			}
			if s.Account != "" {
				widgets.Paragraph(c, "当前账号的同名请求头会覆盖这里的值。")
			}
			e.headers.edit(c, "请求头")
		}
	} else if local {
		widgets.KeyValue(c, "已配置环境变量", widgets.Number(len(s.Env)))
	} else {
		widgets.KeyValue(c, "已配置请求头", widgets.Number(len(s.Headers)))
	}
	if s.Hidden {
		widgets.KeyValue(c, "已禁用，保留分配", strings.Join(s.Paused, "、"))
	} else if s.Name != "" {
		widgets.KeyValue(c, "已分配给", strings.Join(s.Agents, "、"))
	}
	e.options.body(c)
}

func (e *serverEditor) server() (library.Server, error) {
	s := *e.original
	s.Name, s.Transport = strings.TrimSpace(e.name), e.transport
	if s.Name == "" {
		return s, fmt.Errorf("请填写 MCP 服务名称")
	}
	var err error
	switch s.Transport {
	case "stdio":
		s.Command = strings.TrimSpace(e.command)
		if s.Command == "" {
			return s, fmt.Errorf("请填写启动命令")
		}
		// A single original argument may itself contain a newline.
		if e.args != strings.Join(s.Args, "\n") {
			s.Args = nil
			if e.args != "" {
				s.Args = strings.Split(strings.ReplaceAll(e.args, "\r\n", "\n"), "\n")
			}
		}
		s.URL, s.Headers = "", nil
		s.Env, err = e.env.values(s.Env, false)
	case "http", "sse":
		s.URL = strings.TrimSpace(e.address)
		if s.URL == "" || s.URL != e.original.URL {
			u, parseErr := url.Parse(s.URL)
			if parseErr != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
				return s, fmt.Errorf("请填写完整的 HTTP 或 HTTPS 服务地址")
			}
		}
		s.Command, s.Args, s.Env = "", nil, nil
		s.Headers, err = e.headers.values(s.Headers, true)
	default:
		return s, fmt.Errorf("请选择连接方式")
	}
	if err == nil {
		err = e.options.apply(&s)
	}
	return s, err
}

func (d *Library) editServer(old string) {
	dir := d.projectFilter
	d.Host.Prepare("MCP 服务", func(ctx context.Context) (*core.Sheet, error) {
		if old == "" {
			lib, err := ReadLibrary(ctx)
			if err != nil {
				return nil, err
			}
			if _, err := installProject(lib.projects, dir); err != nil {
				return nil, err
			}
			return newServerSheet(lib, nil, dir, d.Tell), nil
		}
		current, err := storedServer(old)
		if err != nil {
			return nil, err
		}
		editor := newServerEditor(current)
		return &core.Sheet{Back: true, Title: "编辑 MCP 服务", Dirty: editor.watchEdits(nil), Body: editor.body, Apply: func(context.Context) (string, error) {
			s, err := editor.server()
			if err != nil {
				return "", err
			}
			latest, err := storedServer(old)
			if err != nil {
				return "", err
			}
			if !reflect.DeepEqual(latest, current) {
				return "", core.ErrChanged
			}
			return changeResult("已保存服务", libraryResult(library.SaveServer(old, s)))
		}, Success: d.Tell}, nil
	})
}

func (d *Library) addServer(lib *ResourceLibrary) {
	d.OpenResourceMarket(lib, "MCP 服务")
}

// Prefill the draft, keeping the original blank so that validation and
// the add operation never treat the proposed name as an existing server.
func serverDraft(custom *library.Custom) *serverEditor {
	editor := newServerEditor(&library.Server{Transport: "stdio"})
	if custom != nil {
		editor.name, editor.transport = custom.Name, custom.Transport
		editor.command, editor.args = custom.Command, strings.Join(custom.Args, "\n")
		editor.address = custom.URL
	}
	return editor
}

func (d *Library) newServerForm(lib *ResourceLibrary, custom *library.Custom, dir string, done func(string)) {
	if _, err := installProject(lib.projects, dir); err != nil {
		d.Tell(err.Error())
		return
	}
	form := newServerSheet(lib, custom, dir, done)
	form.Submit = "确认添加"
	d.Host.PromptSheet(form)
}

func newServerSheet(lib *ResourceLibrary, custom *library.Custom, dir string, done func(string)) *core.Sheet {
	editor := serverDraft(custom)
	options := installTargets(lib, "MCP 服务", dir)
	return &core.Sheet{Back: true, Title: "添加 MCP 服务", Dirty: editor.watchEdits(options), Body: func(c *ui.Context) {
		installScope(c, dir, chosenAgents(options))
		editor.body(c)
		pickAgents(c, options)
	}, Apply: func(ctx context.Context) (string, error) {
		s, err := editor.server()
		if err != nil {
			return "", err
		}
		return installServer(ctx, lib, dir, s.Name, s.Transport, chosenAgents(options), func(global []string) (*library.Result, error) {
			s.Agents = global
			return library.SaveServer("", s)
		})
	}, Success: done}
}

// Detail may contain stderr, the full URL or credentials. Only render
// structured protocol metadata from Magpie's check.
func serverFeedback(h library.ServerHealth) (string, error) {
	if h.State == "ok" {
		return fmt.Sprintf("已连接，发现 %d 个工具", h.Tools), nil
	}
	reason := map[string]string{
		"notfound": "找不到启动程序，请检查命令和路径", "start": "启动程序失败",
		"exited": "服务进程提前退出", "timeout": "服务响应超时",
		"http": "HTTP 请求失败", "refused": "服务拒绝连接", "unreachable": "无法连接服务",
		"protocol": "服务响应不符合 MCP 协议", "home": "服务需要从项目目录启动",
		"novar": "缺少配置中引用的环境变量", "wsldown": "服务所在的 WSL 发行版未运行",
		"nobrowser": "服务无法启动浏览器", "version": "MCP 协议版本不兼容",
		"version-direct": "请在直连的 Agent 中检查 MCP 协议版本",
	}[h.Why]
	if h.State == "auth" {
		reason = "服务需要认证，请检查登录状态和请求头"
		if h.Why == "own" || len(h.AgentSignIn) > 0 {
			reason = "检查需要认证，直连的 Agent 使用各自的登录状态"
		}
	}
	if h.Code != 0 {
		if h.Why == "exited" {
			reason += fmt.Sprintf("（退出码 %d）", h.Code)
		} else {
			reason += fmt.Sprintf("（HTTP %d）", h.Code)
		}
	}
	if h.Why == "timeout" {
		if stage := map[string]string{"connect": "连接", "initialize": "初始化", "notifications/initialized": "确认初始化", "tools/list": "读取工具列表"}[h.Step]; stage != "" {
			reason = stage + "超时"
		}
		if h.Waited > 0 {
			reason += fmt.Sprintf("（%s）", time.Duration(h.Waited)*time.Millisecond)
		}
	}
	return "", fmt.Errorf("检查失败，%s", widgets.Fallback(reason, "请检查连接配置"))
}

func (d *Library) checkServer(lib *ResourceLibrary, name string) {
	d.checkTools(lib, name, func(h *library.ServerHealth) { d.serverTools(lib, name, h) })
}

func (d *Library) checkTools(lib *ResourceLibrary, name string, show func(*library.ServerHealth)) {
	var health library.ServerHealth
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: "检查 MCP 服务", Resume: true, Submit: "开始检查", Transient: true, Body: func(c *ui.Context) {
		widgets.Paragraph(c, "按现有配置连接或启动 "+name+"，读取工具、权限及参数定义。")
	}, Apply: func(ctx context.Context) (string, error) {
		if err := bundleCurrent(ctx, lib); err != nil {
			return "", err
		}
		s, err := storedServer(name)
		if err != nil {
			return "", err
		}
		ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
		defer cancel()
		health = library.CheckServer(ctx, s)
		if ctx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("检查超时，请确认服务可启动或地址可访问")
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		return serverFeedback(health)
	}, Success: func(string) { show(&health) }})
}
