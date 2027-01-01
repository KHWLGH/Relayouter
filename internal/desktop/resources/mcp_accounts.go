package resources

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/mcpauth"
	"github.com/yetone/magpie/relayouter/internal/datadir"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Keep only display metadata in the sheet. In particular, a Server can
// contain credentials in its URL, OAuth app and every set of headers.
type mcpAccounts struct {
	lib       *ResourceLibrary
	name      string
	headers   []widgets.Item
	active    string
	http      bool
	signIns   []mcpauth.Account
	otherURL  bool
	retryAt   int64
	hasApp    bool
	hasSecret bool
	port      int
}

func mcpAccountServer(ctx context.Context, lib *ResourceLibrary, name string) (*library.Server, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if lib == nil || name == "" {
		return nil, core.ErrChanged
	}
	// Decode exactly the bytes whose revision was checked. A separate read
	// could pick up a replacement server with the same name.
	data, err := lib.current()
	if err != nil {
		return nil, core.ErrChanged
	}
	saved, err := decodeLibrary(data)
	if err != nil {
		return nil, errors.New("无法读取 MCP 服务，请检查资源库")
	}
	var server *library.Server
	for _, s := range saved.MCP {
		if s.Name == name {
			if server != nil {
				return nil, errors.New("存在同名 MCP 服务，请检查资源库")
			}
			server = s
		}
	}
	if server == nil {
		return nil, core.ErrChanged
	}
	return server, ctx.Err()
}

func readMCPAccounts(ctx context.Context, lib *ResourceLibrary, name string) (*mcpAccounts, error) {
	s, err := mcpAccountServer(ctx, lib, name)
	if err != nil {
		return nil, err
	}
	if !s.Remote() || s.Plugin != "" || s.Bridge != "" {
		return nil, errors.New("此服务的连接方式不支持管理账号")
	}
	p := &mcpAccounts{lib: lib, name: name, active: s.Account, http: s.Transport == "http"}
	for _, a := range s.Accounts {
		p.headers = append(p.headers, widgets.Item{ID: a.ID, Name: a.Name})
	}
	if p.http {
		// StatusOf checks the URL, but omits the single-account case.
		// Accounts alone is keyed by name, even after an address change.
		status := mcpauth.StatusOf(name, s.URL)
		p.signIns = status.Accounts
		if len(p.signIns) == 0 {
			p.signIns = mcpauth.Accounts(name)
		}
		p.otherURL = !status.SignedIn && len(p.signIns) != 0
		p.retryAt = status.RetryAt
		if s.OAuth != nil {
			p.hasApp, p.hasSecret, p.port = true, s.OAuth.ClientSecret != "", s.OAuth.CallbackPort
		}
	}
	return p, ctx.Err()
}

// OAuth lives outside library.json. An ID can be reused after removing
// the last account, so compare the active account, labels and times too.
func (p *mcpAccounts) current(ctx context.Context) error {
	now, err := readMCPAccounts(ctx, p.lib, p.name)
	if err != nil {
		return err
	}
	if now.otherURL != p.otherURL || !slices.Equal(now.signIns, p.signIns) {
		return core.ErrChanged
	}
	return nil
}

func (d *Library) serverAccounts(lib *ResourceLibrary, name string) {
	d.Host.Prepare("登录与账号", func(ctx context.Context) (*core.Sheet, error) {
		return d.accountSheet(ctx, lib, name)
	})
}

func (p *mcpAccounts) saved(d *Library) func(string) {
	return d.reopen(p.lib, "登录与账号", func(ctx context.Context, fresh *ResourceLibrary) (*core.Sheet, error) {
		return d.accountSheet(ctx, fresh, p.name)
	})
}

func (d *Library) accountSheet(ctx context.Context, lib *ResourceLibrary, name string) (*core.Sheet, error) {
	p, err := readMCPAccounts(ctx, lib, name)
	if err != nil {
		return nil, err
	}
	return &core.Sheet{Back: true, Title: "登录与账号", Body: func(c *ui.Context) {
		widgets.KeyValue(c, "MCP 服务", name)
		if p.http {
			p.oauthRows(c, d)
		}
		widgets.SectionLabel(c, "请求头账号")
		widgets.Paragraph(c, "账号的同名请求头会覆盖服务默认值，并随分配写入 Agent 配置。")
		p.headerRow(c, d, widgets.Item{Name: "服务默认请求头"})
		for _, a := range p.headers {
			p.headerRow(c, d, a)
		}
		widgets.LinkRow(c, "添加请求头账号", "添加后立即使用", func() { p.addHeader(d) })
		widgets.LinkRow(c, "重新连接", "刷新网关持有的连接", func() { d.reconnectServer(lib, name) })
	}}, nil
}

func mcpAccountRow(c *ui.Context, label string, active, dead bool, use, remove func()) {
	widgets.Row(c, 48).Gap(8).Children(func() {
		widgets.Tip(c, widgets.Flex(widgets.Label(c, label, 14, widgets.Ink)), label)
		if dead {
			widgets.Label(c, "已失效", 13, widgets.Body)
		}
		if active {
			widgets.Label(c, "使用中", 13, widgets.Body)
		} else {
			widgets.Button(c, "切换", false, use)
		}
		if remove != nil {
			widgets.Quick(c, "trash", "移除 "+label, remove)
		}
	})
	widgets.Rule(c)
}

func (p *mcpAccounts) headerRow(c *ui.Context, d *Library, a widgets.Item) {
	use := func() {
		p.confirm(d, "切换请求头", "切换", "将使用「"+a.Name+"」。", func() error {
			return mcpAccountResult(library.UseServerAccount(p.name, a.ID))
		})
	}
	var remove func()
	if a.ID != "" {
		remove = func() {
			note := "将移除「" + a.Name + "」及其保存的请求头。"
			if a.ID == p.active {
				note += "服务将恢复默认请求头。"
			}
			p.confirm(d, "移除请求头账号", "移除", note, func() error {
				return mcpAccountResult(library.RemoveServerAccount(p.name, a.ID))
			})
		}
	}
	mcpAccountRow(c.Key("header"+a.ID), a.Name, a.ID == p.active, false, use, remove)
}

// changeLocked can return a result and an error after the first save.
// Avoid resubmitting an already committed change or displaying raw diagnostics.
func mcpAccountResult(res *library.Result, err error) error {
	if res != nil && libraryResult(res, err) != nil {
		return committedIssue("账号设置已保存，部分同步未完成，请检查「同步分配」")
	}
	if err != nil {
		return errors.New("无法保存账号设置，请刷新后重试")
	}
	return nil
}

func (p *mcpAccounts) confirm(d *Library, title, verb, note string, apply func() error) {
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: title, Submit: verb, Body: func(c *ui.Context) {
		widgets.KeyValue(c, "MCP 服务", p.name)
		widgets.Paragraph(c, note+" Magpie 将同步资源库分配。")
	}, Apply: func(ctx context.Context) (string, error) {
		if err := p.current(ctx); err != nil {
			return "", err
		}
		return changeResult("已更新服务账号", apply())
	}, Success: p.saved(d)})
}

func (p *mcpAccounts) checkLabel(label string, oauth bool) error {
	if !oauth && label == "" {
		return errors.New("请填写账号名称")
	}
	if utf8.RuneCountInString(label) > 60 || strings.ContainsFunc(label, unicode.IsControl) {
		return errors.New("账号名称限 60 个字符，请使用单行文本")
	}
	if label == "" {
		return nil
	}
	if oauth && slices.ContainsFunc(p.signIns, func(a mcpauth.Account) bool { return strings.EqualFold(a.Label, label) }) {
		return errors.New("此 OAuth 账号名称已使用")
	}
	if !oauth && slices.ContainsFunc(p.headers, func(a widgets.Item) bool { return strings.EqualFold(a.Name, label) }) {
		return errors.New("此请求头账号名称已使用")
	}
	return nil
}

func (p *mcpAccounts) addHeader(d *Library) {
	var label string
	fields := serverFields{{name: "Authorization"}}
	collect := func() (map[string]string, error) {
		if err := p.checkLabel(strings.TrimSpace(label), false); err != nil {
			return nil, err
		}
		headers, err := fields.values(nil, true)
		if err != nil {
			return nil, err
		}
		if len(headers) == 0 {
			return nil, errors.New("请至少添加一个请求头")
		}
		for _, value := range headers {
			if strings.TrimSpace(value) == "" {
				return nil, errors.New("请填写每个请求头的值")
			}
		}
		return headers, nil
	}
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: "添加请求头账号", Submit: "添加并使用", Dirty: func() bool {
		return label != "" || len(fields) != 1 || fields[0] != (serverField{name: "Authorization"})
	}, Validate: func() string {
		if _, err := collect(); err != nil {
			return err.Error()
		}
		return ""
	}, Body: func(c *ui.Context) {
		widgets.DetailHeader(c, "MCP 服务", p.name, "保存后将立即使用该账号并同步到已分配的 Agent。", "")
		widgets.Paragraph(c, "请填写完整的请求头值，例如 Bearer 加空格和令牌。")
		if len(p.signIns) > 0 && !p.otherURL {
			widgets.Paragraph(c, "OAuth 登录期间，网关优先使用 OAuth 的 Authorization。")
		}
		widgets.Input(c, "账号名称", "例如工作账号", &label)
		fields.edit(c, "请求头")
	}, Dismiss: func() { fields = nil }, Apply: func(ctx context.Context) (string, error) {
		headers, err := collect()
		if err != nil {
			return "", err
		}
		if err := p.current(ctx); err != nil {
			return "", err
		}
		return changeResult("已添加并启用请求头账号", mcpAccountResult(library.AddServerAccount(p.name, strings.TrimSpace(label), headers)))
	}, Success: p.saved(d)})
}

func (d *Library) reconnectServer(lib *ResourceLibrary, name string) {
	d.Host.PromptSheet(&core.Sheet{Back: true, Resume: true, Title: "重新连接 MCP 服务", Submit: "重连并检查", Transient: true, Body: func(c *ui.Context) {
		widgets.Paragraph(c, "将中断网关中 "+name+" 正在进行的调用，刷新托管连接，再按已保存配置连接或启动服务并检查工具。")
	}, Apply: func(ctx context.Context) (string, error) {
		s, err := mcpAccountServer(ctx, lib, name)
		if err != nil {
			return "", err
		}
		// The tray can change gateway ownership while the sheet is open.
		var local bool
		if d.Win != nil {
			mygo.RunOnMain(func() { local = d.Running != nil })
		} else {
			local = d.Running != nil
		}
		if !local && datadir.Independent() {
			return "", errors.New("请先启动当前目录的网关")
		}
		reconnect := gateway.OwnerReconnect
		if local {
			reconnect = library.ReconnectServer
		}
		run, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
		if err := reconnect(run, name); err != nil {
			if run.Err() != nil {
				return "", run.Err()
			}
			return "", errors.New("网关重连失败，请确认本机网关已运行并检查服务状态")
		}
		if err := bundleCurrent(ctx, lib); err != nil {
			return "", err
		}
		check, stop := context.WithTimeout(ctx, 35*time.Second)
		defer stop()
		health := library.CheckServer(check, s)
		if check.Err() != nil {
			return "", check.Err()
		}
		message, err := serverFeedback(health)
		if err != nil {
			message = err.Error()
		}
		return "已请求网关重连，" + message, nil
	}, Success: d.Tell})
}
