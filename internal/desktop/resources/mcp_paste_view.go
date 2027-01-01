package resources

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (d *Library) pasteServerConfig(lib *ResourceLibrary, dir, input string, done func(string)) {
	reveal := false
	form := &core.Sheet{Title: "导入 MCP 配置", Submit: "读取并预览", Width: 570, Back: true}
	form.Validate = func() string {
		if strings.TrimSpace(input) == "" {
			return "请粘贴服务配置"
		}
		return ""
	}
	form.Body = func(c *ui.Context) {
		widgets.DetailHeader(c, "MCP 服务", "从 JSON 添加服务", "只在本机解析，确认添加前不会保存或启动服务。", "")
		widgets.FormSection(c, "粘贴配置", "支持单个服务、mcpServers、servers、mcp 和 context_servers。只读取连接信息，不导入账号、工具权限或客户端分配。")
		if reveal {
			widgets.Area(c, "配置原文", &input, 192)
		} else {
			widgets.Input(c, "MCP 配置", "在此粘贴 JSON", &input).Password()
		}
		widgets.Checked(c, "显示并编辑原文（可能包含密钥）", &reveal)
		if dir != "" {
			widgets.KeyValue(c, "分配给项目", dir)
		}
	}
	form.SubmitLocal = func() {
		servers, err := parseServerConfig(input)
		if err != nil {
			form.Issue = err.Error()
			return
		}
		reveal, form.Issue = false, ""
		p := &serverImport{servers: servers, dir: dir, done: done}
		if len(servers) == 1 {
			d.Host.PromptSheet(p.editor(d, lib, 0))
			return
		}
		p.added = make([]string, len(servers))
		d.Host.PromptSheet(p.picker(d, lib))
	}
	form.Dismiss = func() { input = "" }
	d.Host.PromptSheet(form)
}

// A document can contain unrelated programs and credentials. Review each
// one separately and keep the remaining choices after a successful save.
type serverImport struct {
	servers    []library.Server
	added      []string
	dir, query string
	done       func(string)
}

func (p *serverImport) picker(d *Library, lib *ResourceLibrary) *core.Sheet {
	known := make(map[string]bool)
	for _, r := range lib.Categories["MCP 服务"] {
		known[r.Name] = true
	}
	return &core.Sheet{Title: "选择要导入的服务", Back: true, Body: func(c *ui.Context) {
		widgets.DetailHeader(c, "MCP 服务", fmt.Sprintf("读取到 %d 个服务", len(p.servers)), "逐项检查并添加，已有服务不会被覆盖。", "")
		if p.dir != "" {
			widgets.KeyValue(c, "分配给项目", p.dir)
		}
		if len(p.servers) > 6 {
			widgets.SearchField(c, "筛选服务", &p.query, "搜索名称或连接方式").FillWidth()
		}
		shown := 0
		for i := range p.servers {
			s := &p.servers[i]
			if !widgets.Matches(p.query, s.Name, s.Transport, p.added[i]) {
				continue
			}
			shown++
			if p.added[i] != "" {
				title := fmt.Sprintf("%d. %s", i+1, p.added[i])
				widgets.Row(c, 36).Gap(10).Children(func() {
					widgets.Tip(c, widgets.Flex(widgets.Label(c, title, 14, widgets.Body)), title)
					widgets.Label(c, "已添加", 14, widgets.Ink).Shrink(0)
				})
				continue
			}
			title := fmt.Sprintf("%d. %s", i+1, widgets.Fallback(s.Name, "未命名"))
			note := serverConnectionNote(s)
			if known[s.Name] {
				note = "已有同名服务，请在预览中改名"
			}
			widgets.SheetLink(c, title, note, func() { d.Host.PromptSheet(p.editor(d, lib, i)) })
		}
		if shown == 0 {
			widgets.Empty(c, "没有匹配的服务")
		}
	}}
}

func (p *serverImport) editor(d *Library, lib *ResourceLibrary, i int) *core.Sheet {
	editor := pastedServerDraft(p.servers[i])
	form := serverDraftSheet(lib, editor, p.dir, p.done)
	form.Submit = "确认添加"
	if len(p.servers) > 1 {
		form.Success = func(message string) {
			p.added[i] = strings.TrimSpace(editor.name)
			if !slices.Contains(p.added, "") {
				p.done(message)
				return
			}
			d.reopen(lib, "选择要导入的服务", func(ctx context.Context, fresh *ResourceLibrary) (*core.Sheet, error) {
				if _, err := installProject(fresh.projects, p.dir); err != nil {
					return nil, err
				}
				return p.picker(d, fresh), ctx.Err()
			})(message)
		}
	}
	return form
}
