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
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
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
	remove, clear               bool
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
	hint := ""
	if len(*rows) > 0 {
		hint = "值默认隐藏，请填写完整内容。"
		if slices.ContainsFunc(*rows, func(f serverField) bool { return f.original != "" }) {
			hint = "值默认隐藏。已保存的值留空保留，填写新值即可替换。"
		}
	}
	widgets.FormSection(c, kind, hint)
	for i := range *rows {
		field := &(*rows)[i]
		label := fmt.Sprintf("%s %d", kind, i+1)
		if field.remove {
			widgets.SheetLink(c, "撤销移除"+label, field.name, func() { field.remove = false })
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
				if field.clear {
					hint = "保存为空值"
				}
				widgets.Input(c, "值", hint, &field.replacement).Password().Disabled(field.clear)
			})
			widgets.Quick(c, "trash", "移除"+label, func() { field.remove = true }).MarginBottom(5)
		})
		if field.original != "" && field.replacement == "" {
			ui.Checkbox(c.Key(label+"clear"), &field.clear, i18n.T("设为空值")).Label(i18n.T(label + "设为空值")).MarginTop(6)
		}
	}
	widgets.IconButton(c, "plus", "添加"+kind, false, func() {
		*rows = append(*rows, serverField{})
	}).MarginTop(12)
}

func (rows serverFields) values(saved map[string]string, headers bool) (map[string]string, error) {
	// Preserve imported names and values exactly on unrelated edits.
	if len(rows) == len(saved) && !slices.ContainsFunc(rows, func(f serverField) bool {
		return f.remove || f.clear || f.name != f.original || f.replacement != ""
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
		if !field.clear && field.original != "" && value == "" {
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
	original                          *library.Server
	name, transport, command, address string
	env, headers                      serverFields
	arguments                         []serverArgument
	lines                             string
	showDetails, showArgs, batchArgs  bool
	showAddress, showCommand, pasted  bool
	advanced                          bool
	options                           serverOptions
	approved                          connectionChange
}

func newServerEditor(s *library.Server) *serverEditor {
	e := &serverEditor{
		original: s, name: s.Name, transport: s.Transport, command: s.Command,
		address: s.URL, showDetails: s.Name == "", batchArgs: s.Name == "",
		env: newServerFields(s.Env), headers: newServerFields(s.Headers),
		options: newServerOptions(s),
	}
	e.addArguments(s.Args...)
	return e
}

func (e *serverEditor) watchEdits(options []assignment) func() bool {
	before := *e
	before.env, before.headers = slices.Clone(e.env), slices.Clone(e.headers)
	before.arguments = slices.Clone(e.arguments)
	agents := chosenAgents(options)
	return func() bool {
		before.showDetails = e.showDetails
		before.showAddress = e.showAddress
		before.showCommand = e.showCommand
		before.showArgs, before.batchArgs, before.advanced = e.showArgs, e.batchArgs, e.advanced
		before.approved = e.approved
		return !reflect.DeepEqual(before, *e) || !slices.Equal(agents, chosenAgents(options))
	}
}

func (e *serverEditor) body(c *ui.Context) {
	s := e.original
	if s.Name != "" {
		widgets.DetailHeader(c, "MCP 服务", s.Name, serverConnectionNote(s), serverState(s))
	}
	widgets.Input(c, "名称", "MCP 服务名称", &e.name)
	widgets.Input(c, "备注", "服务用途（选填，最多 200 字）", &e.options.note)
	widgets.FormSection(c, "连接方式", serverTransportHint(e.transport))
	widgets.ChoiceTabs(c, "连接方式", e.transport, widgets.Values([]string{"stdio", "http", "sse"}), func(next string) {
		e.transport = next
		e.showAddress, e.showArgs, e.showCommand = false, false, false
		e.approved = connectionChange{}
	})
	local := e.transport == "stdio"
	switching := s.Name != "" && local != (s.Transport == "stdio")
	if !switching && s.Name != "" {
		widgets.Checked(c, "显示并编辑连接详情", &e.showDetails)
	}
	if e.showDetails || switching {
		if local {
			if s.Shared != nil {
				widgets.FormSection(c, "本机专用配置", "以下命令、参数和环境变量仅在本机生效。可在服务详情的「本机启动命令」中恢复共享配置。")
			}
			e.commandField(c, "命令")
			e.editArguments(c)
			e.env.edit(c, "环境变量")
		} else {
			u := widgets.Input(c, "地址", "https://…/mcp", &e.address)
			// A server may put its key in the path, even without a query.
			if e.pasted || s.URL != "" || !core.PublicEndpoint(e.address) {
				if !e.showAddress {
					u.Password()
				}
				widgets.Checked(c, "显示完整地址（可能包含密钥）", &e.showAddress)
			}
			if s.Account != "" {
				widgets.Paragraph(c, "当前账号的同名请求头会覆盖这里的值。")
			}
			e.headers.edit(c, "请求头")
		}
	}
	widgets.Rule(c)
	expand := "展开"
	if e.advanced {
		expand = "收起"
	}
	widgets.SheetLink(c, "超时与本机偏好", expand, func() { e.advanced = !e.advanced })
	if e.advanced {
		e.options.body(c)
	}
	e.showConnectionChange(c)
}

func (e *serverEditor) showConnectionChange(c *ui.Context) {
	if change := e.change(); change.note != "" {
		widgets.FormSection(c, "保存前确认", change.warning())
		on := e.approved == change
		widgets.Checked(c, "已确认连接变更", &on).OnChange(func() {
			e.approved = connectionChange{}
			if on {
				e.approved = change
			}
		})
	}
}

func (e *serverEditor) server() (library.Server, error) {
	s := *e.original
	s.Name, s.Transport = strings.TrimSpace(e.name), e.transport
	if issue := libraryNameIssue("MCP 服务", s.Name); issue != "" {
		return s, fmt.Errorf("%s", issue)
	}
	var err error
	switch s.Transport {
	case "stdio":
		s.Command = strings.TrimSpace(e.command)
		if s.Command == "" {
			return s, fmt.Errorf("请填写启动命令")
		}
		if strings.ContainsAny(s.Command, "\x00\r\n") {
			return s, fmt.Errorf("启动命令应为单行文本")
		}
		s.Args = e.args()
		for i, arg := range s.Args {
			if strings.ContainsRune(arg, 0) {
				return s, fmt.Errorf("第 %d 项参数含有空字符", i+1)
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
	d.editServerIn(nil, old)
}

func (d *Library) editServerIn(from *ResourceLibrary, old string) {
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
		if from != nil {
			if err := bundleCurrent(ctx, from); err != nil {
				return nil, err
			}
		}
		saved, err := storedLibrary()
		if err != nil {
			return nil, err
		}
		var current *library.Server
		other := make(map[string]bool)
		for _, s := range saved.MCP {
			if s.Name == old {
				current = s
			} else {
				other[s.Name] = true
			}
		}
		if current == nil {
			return nil, core.ErrChanged
		}
		editor := newServerEditor(current)
		catalogDir := settings.Dir()
		done := d.Tell
		if from != nil {
			done = func(message string) { d.reopenServer(from, strings.TrimSpace(editor.name))(message) }
		}
		return &core.Sheet{Back: true, Title: "编辑 MCP 服务", Width: 585, Dirty: editor.watchEdits(nil), Body: editor.body, Validate: func() string {
			if other[strings.TrimSpace(editor.name)] {
				return "资源库已有同名 MCP 服务，请修改名称"
			}
			if _, err := editor.server(); err != nil {
				return err.Error()
			}
			return editor.confirmationIssue()
		}, Apply: func(ctx context.Context) (string, error) {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			if catalogDir != settings.Dir() {
				return "", core.ErrChanged
			}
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
			if issue := editor.confirmationIssue(); issue != "" {
				return "", fmt.Errorf("%s", issue)
			}
			return changeResult("已保存服务", libraryResult(library.SaveServer(old, s)))
		}, Success: done}, nil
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
		editor.command = custom.Command
		editor.addArguments(custom.Args...)
		editor.batchArgs = len(custom.Args) == 0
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
	return serverDraftSheet(lib, serverDraft(custom), dir, done)
}

func serverDraftSheet(lib *ResourceLibrary, editor *serverEditor, dir string, done func(string)) *core.Sheet {
	options := installTargets(lib, "MCP 服务", dir)
	return &core.Sheet{Back: true, Title: "添加 MCP 服务", Width: 585, Dirty: editor.watchEdits(options), Validate: func() string {
		s, err := editor.server()
		if err != nil {
			return err.Error()
		}
		if slices.ContainsFunc(lib.Categories["MCP 服务"], func(r Resource) bool { return r.Name == s.Name }) {
			return "资源库已有同名 MCP 服务，请修改名称"
		}
		if dir != "" {
			ids := chosenAgents(options)
			if len(ids) == 0 {
				return "请选择项目 Agent"
			}
			if s.Transport == "sse" && slices.ContainsFunc(ids, library.ProjectNoSSE) {
				return "所选 Agent 的项目配置不支持 SSE"
			}
		}
		return ""
	}, Body: func(c *ui.Context) {
		if editor.pasted {
			widgets.DetailHeader(c, "MCP 服务", "已读取连接配置", "只导入连接方式和参数，需重新选择使用此服务的 Agent。", "待确认")
		}
		if dir != "" {
			widgets.KeyValue(c, "分配给项目", dir)
		}
		editor.body(c)
		pickAgents(c, options)
		if dir == "" {
			installScope(c, dir, chosenAgents(options))
		}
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
		if len(h.AgentSignIn) > 0 {
			return "", fmt.Errorf("检测到 %s 已自行登录。当前检查不使用这些凭据，无法读取工具列表", strings.Join(h.AgentSignIn, "、"))
		}
		if h.Why == "own" {
			return "", fmt.Errorf("此服务由 Agent 直连，请在对应客户端确认登录状态")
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
		ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
		defer cancel()
		// CheckServers adds direct-client authentication diagnostics that
		// are unavailable to CheckServer for a standalone configuration.
		checked, err := library.CheckServers(ctx, []string{name}, true)
		if ctx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("检查超时，请确认服务可启动或地址可访问")
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if err != nil {
			return "", fmt.Errorf("检查失败，请核对资源库配置")
		}
		health = checked[name]
		if health.State == "" {
			return "", core.ErrChanged
		}
		return serverFeedback(health)
	}, Success: func(string) { show(&health) }})
}
