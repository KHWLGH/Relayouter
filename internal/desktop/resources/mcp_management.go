package resources

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

func serverSearchTerms(s *library.Server) string {
	terms := []string{"MCP 工具统计 调用 失败"}
	if s.Plugin == "" && s.Bridge == "" {
		terms = append(terms, "扫描")
		if s.Remote() {
			terms = append(terms, "账号 登录 请求头")
			if s.Transport == "http" {
				terms = append(terms, "OAuth 授权")
			}
		}
	}
	terms = append(terms, s.DisabledTools...)
	terms = append(terms, s.ShownTools...)
	terms = append(terms, slices.Sorted(maps.Keys(s.ToolDefaults))...)
	return strings.Join(terms, " ")
}

// Resolve custom artwork and cached site icons during the catalog read.
func serverIcon(s *library.Server) ui.ImageSource {
	if s.OwnIcon != "" {
		if img, err := widgets.DecodeBrand(magpieapi.ServerIcon(s.OwnIcon)); err == nil {
			return img
		}
	}
	if s.Remote() && s.Plugin == "" && s.Bridge == "" {
		if id := provider.SiteIcon(provider.SiteHost(s.URL)); id != "" {
			img, _ := widgets.DecodeBrand(magpieapi.Icon(id))
			return img
		}
	}
	return nil
}

func (r Resource) serverMark(c *ui.Context, size float32) {
	if r.mark != nil {
		widgets.BrandImage(c, r.mark, size)
		return
	}
	widgets.Brand(c, r.Name, "", size)
}

func (d *Library) serverOverview(lib *ResourceLibrary, r Resource) {
	d.Host.Prepare(r.Name, func(ctx context.Context) (*core.Sheet, error) {
		return d.serverSheet(ctx, lib, r)
	})
}

func (d *Library) reopenServer(lib *ResourceLibrary, name string) func(string) {
	return d.reopen(lib, name, func(ctx context.Context, fresh *ResourceLibrary) (*core.Sheet, error) {
		for _, r := range fresh.Categories["MCP 服务"] {
			if r.Name == name {
				return d.serverSheet(ctx, fresh, r)
			}
		}
		return nil, core.ErrChanged
	})
}

func (d *Library) serverSheet(ctx context.Context, lib *ResourceLibrary, r Resource) (*core.Sheet, error) {
	if err := bundleCurrent(ctx, lib); err != nil {
		return nil, err
	}
	s, err := storedServer(r.Name)
	if err != nil {
		return nil, err
	}
	toolNote := fmt.Sprintf("%d 项已禁用  %d 个工具有默认值", len(s.DisabledTools), len(s.ToolDefaults))
	if len(s.DisabledTools)+len(s.ToolDefaults) == 0 {
		toolNote = "读取工具列表，设置权限和默认值"
	}
	if len(s.ShownTools) > 0 {
		toolNote = fmt.Sprintf("%d 项常驻  %d 项禁用  %d 项有默认值", len(s.ShownTools), len(s.DisabledTools), len(s.ToolDefaults))
	}
	own := ownMCPInfo(installedMCPID(s))
	connection := serverConnectionNote(s)
	return &core.Sheet{Back: true, Title: s.Name, Width: 560, Body: func(c *ui.Context) {
		widgets.Row(c, 62).Gap(12).Children(func() {
			r.serverMark(c, 40)
			widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
				widgets.Heading(c, serverState(s))
				widgets.Tip(c, widgets.Label(c, connection, 13, widgets.Body), connection)
			})
			widgets.Button(c, "检查连接", false, func() { d.checkServer(lib, s.Name) })
		})
		if s.Note != "" {
			widgets.Paragraph(c, s.Note)
		}
		d.showMCPInfo(c, own)
		widgets.FormSection(c, "连接与工具", "")
		widgets.SheetLink(c, "连接设置", "命令、地址、凭据与超时", func() { d.editServerIn(lib, s.Name) })
		widgets.SheetLink(c, "工具与参数", toolNote, func() { d.serverTools(lib, s.Name, nil) })
		widgets.SheetLink(c, "MCP 工具统计", "近 7 天的调用与失败记录", func() { d.Host.OpenMCPStats(s.Name) })
		if s.Remote() && s.Plugin == "" && s.Bridge == "" {
			note := fmt.Sprintf("%d 个附加账号", len(s.Accounts))
			if s.Transport == "http" {
				note = "OAuth  " + note
			}
			widgets.SheetLink(c, "登录与账号", note, func() { d.serverAccounts(lib, s.Name) })
		}
		if !s.Remote() {
			widgets.SheetLink(c, "重新连接", "刷新网关持有的连接", func() { d.reconnectServer(lib, s.Name) })
		}
		widgets.FormSection(c, "分配与路由", "")
		widgets.SheetLink(c, "分配与启停", impact(r), func() {
			if d.Section == "Library" && d.projectFilter != "" {
				d.manageResource(lib, "MCP 服务", r)
				return
			}
			form := d.assignmentSheet(lib, "MCP 服务", r)
			form.Success = d.reopenServer(lib, s.Name)
			d.Host.PromptSheet(form)
		})
		widgets.SheetSwitch(c, "始终直连此服务", s.Hub == library.HubDirect, false, func(direct bool) {
			text := "跟随全局 Hub 设置，允许支持的 Agent 共用服务。"
			if direct {
				text = "即使开启了 Hub，每个 Agent 也会保留自己的服务入口。"
			}
			d.confirmMCP(lib, s.Name, text, d.reopenServer(lib, s.Name), func() (*library.Result, error) { return library.ServerHub(s.Name, direct) })
		})
		widgets.Rule(c)
		widgets.SheetLink(c, "全局 MCP Hub", widgets.EnabledText(lib.hub), func() { d.hubSettings(lib) })
		if len(r.Agents) > 0 && !r.disabled {
			widgets.SheetLink(c, "查看 Agent 路由", "全局分配与直连原因", func() { d.agentRoutes(lib, false, r.Name) })
		}
		widgets.FormSection(c, "本机维护", "")
		if canOverrideStart(s) {
			note := "使用共享配置"
			if s.Shared != nil {
				note = "已单独设置，可恢复共享配置"
			}
			widgets.SheetLink(c, "本机启动命令", note, func() { d.serverStartHere(lib, s) })
		}
		if s.Plugin == "" && s.Bridge == "" {
			widgets.SheetLink(c, "本机扫描", "检查配置和本地程序", func() { d.scanResource(lib, "MCP 服务", s.Name) })
		}
		widgets.SheetLink(c, "服务图标", "从本机选择图片", func() { d.pickServerIcon(lib, r) })
		if s.OwnIcon != "" {
			widgets.SheetLink(c, "恢复默认图标", "移除自定义图片", func() {
				d.confirmMCP(lib, "恢复默认图标", s.Name+" 将使用默认图标。", d.reopenServer(lib, s.Name), func() (*library.Result, error) {
					return library.SetServerIcon(s.Name, nil)
				})
			})
		}
	}}, nil
}

func (d *Library) confirmMCP(lib *ResourceLibrary, title, note string, done func(string), apply func() (*library.Result, error)) {
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: title, Submit: "应用", Body: func(c *ui.Context) {
		widgets.Paragraph(c, note)
	}, Apply: func(ctx context.Context) (string, error) {
		if err := bundleCurrent(ctx, lib); err != nil {
			return "", err
		}
		return changeResult("已更新 MCP 设置", libraryResult(apply()))
	}, Success: done})
}

func (d *Library) OpenMCPPrivacy() {
	d.Host.Prepare("MCP 管理", func(ctx context.Context) (*core.Sheet, error) {
		lib, err := ReadLibrary(ctx)
		if err != nil {
			return nil, err
		}
		return d.hubSheet(lib), nil
	})
}

func (d *Library) hubSettings(lib *ResourceLibrary) {
	d.Host.PromptSheet(d.hubSheet(lib))
}

func (d *Library) remoteClient(lib *ResourceLibrary, id string, done func(string)) {
	var names []string
	for _, row := range lib.Categories["MCP 服务"] {
		if !row.disabled && slices.Contains(row.Agents, id) {
			names = append(names, row.Name)
		}
	}
	note := "移除 " + id + " 的远程连接记录，撤下仅供远程使用的服务分配。本机同名 Agent 的分配保留。下次连接会按新客户端重新登记，可能重新获得所有已启用的 Hub 服务。\n当前分配　" + widgets.Fallback(strings.Join(names, "、"), "无")
	d.confirmMCP(lib, "移除远程 Agent", note, done, func() (*library.Result, error) { return library.ForgetRemote(id) })
}

func (d *Library) hubSheet(lib *ResourceLibrary) *core.Sheet {
	noTrack := !settings.Ref().MCPTelemetry
	done := d.reopen(lib, "MCP 管理", func(_ context.Context, fresh *ResourceLibrary) (*core.Sheet, error) { return d.hubSheet(fresh), nil })
	return &core.Sheet{Back: true, Title: "MCP 管理", Width: 560, Body: func(c *ui.Context) {
		widgets.DetailHeader(c, "MCP 服务", "MCP Hub", fmt.Sprintf("%d 个服务，%d 个远程 Agent", len(lib.Categories["MCP 服务"]), len(lib.remote)), widgets.EnabledText(lib.hub))
		widgets.FormSection(c, "共享入口", "支持 Hub 的 Agent 通过本机网关共用一个入口。需要独立会话或项目工作目录的服务，可在服务详情中设为直连。")
		widgets.SheetSwitch(c, "启用 MCP Hub", lib.hub, false, func(on bool) {
			title, note := "启用 MCP Hub", "将支持 Hub 的 Agent 切换到共享入口。使用时需要保持网关运行。"
			if !on {
				title, note = "关闭 MCP Hub", "恢复各服务的独立入口，并结束 Hub 已启动的服务。"
			}
			d.confirmMCP(lib, title, note+" 将同步更新已分配的 Agent 配置。", done, func() (*library.Result, error) {
				return library.SetMCPHub(on)
			})
		})
		widgets.Rule(c)
		widgets.SheetSwitch(c, "请求本机服务关闭遥测", noTrack, false, func(on bool) {
			note := "向支持的命令行服务传递关闭遥测的环境变量，保留自定义设置。"
			if !on {
				note = "移除自动添加的遥测退出选项，服务将按自身设置运行。"
			}
			d.confirmMCP(lib, "本机服务遥测", note, done, func() (*library.Result, error) {
				if settings.Ref().MCPTelemetry == noTrack {
					return nil, core.ErrChanged
				}
				return library.SetMCPNoTrack(on)
			})
		})
		widgets.Rule(c)
		widgets.SheetLink(c, "Hub 工具与说明", "工具列表、代码模式与本机标识", d.OpenHubOptions)
		widgets.SheetLink(c, "查看 Agent 路由", "共享入口、直连与配置冲突", func() { d.agentRoutes(lib, false, "") })
		widgets.SheetLink(c, "接入 MCP Hub", "Cursor、VS Code", d.OpenHubClients)
		if len(lib.remote) > 0 {
			widgets.FormSection(c, "远程 Agent", "")
			for _, id := range lib.remote {
				widgets.SheetLink(c, id, "查看分配与移除记录", func() { d.remoteClient(lib, id, done) })
			}
		}
		if len(lib.Categories["MCP 服务"]) > 0 {
			widgets.FormSection(c, "批量操作", "")
			widgets.SheetLink(c, "检查闲置服务", "查看至少 30 天无调用的 Hub 服务", func() { d.idleServers(lib) })
			widgets.SheetLink(c, "生成项目配置", "按 Agent 格式复制所选 MCP 服务", func() { d.OpenServerConfig(lib) })
			widgets.SheetLink(c, "检查连接", "选择服务，查看连接状态与工具", func() { d.serverBatch(lib, "检查连接") })
		}
	}}
}

func (d *Library) pickServerIcon(lib *ResourceLibrary, r Resource) {
	d.Host.PromptSheet(&core.Sheet{Back: true, Title: "选择服务图标", Resume: true, Submit: "选择图片", Transient: true, Body: func(c *ui.Context) {
		widgets.Paragraph(c, "为 "+r.Name+" 选择本机图片。支持 PNG、JPEG、WebP 和 SVG，大小上限 1 MB。")
	}, Apply: func(ctx context.Context) (string, error) {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: d.Win, Title: "选择服务图标",
			Filters: []mygo.FileFilter{{Name: "图片", Extensions: []string{"png", "jpg", "jpeg", "webp", "svg"}}}})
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
		d.Host.Prepare("预览图标", func(ctx context.Context) (*core.Sheet, error) {
			f, err := os.Open(path)
			if err != nil {
				return nil, errors.New("无法打开图片")
			}
			defer f.Close()
			data, err := magpieapi.ReadIconImage(f)
			if err != nil {
				return nil, err
			}
			img, err := widgets.DecodeBrand(data)
			if err != nil {
				return nil, err
			}
			return &core.Sheet{Back: true, Title: "预览图标", Body: func(c *ui.Context) {
				widgets.Row(c, 64).Gap(12).Children(func() {
					widgets.BrandImage(c, img, 48)
					widgets.Flex(widgets.RawLabel(c, r.Name, 16, widgets.Ink))
				})
			}, Apply: func(ctx context.Context) (string, error) {
				if err := bundleCurrent(ctx, lib); err != nil {
					return "", err
				}
				return changeResult("已更新服务图标", libraryResult(library.SetServerIcon(r.Name, data)))
			}, Success: d.reopenServer(lib, r.Name)}, ctx.Err()
		})
	}})
}

type serverOptions struct {
	note, startup, call, idle string
	keep, local, passClient   bool
}

func newServerOptions(s *library.Server) serverOptions {
	return serverOptions{note: s.Note, startup: strconv.Itoa(s.StartupTimeout), call: strconv.Itoa(s.CallTimeout),
		idle: strconv.Itoa(s.IdleTimeout), keep: s.KeepAlive, local: s.Local, passClient: s.PassClient}
}

func (o *serverOptions) body(c *ui.Context) {
	widgets.FormSection(c, "超时（秒）", "填写 0 使用默认值。空闲回收只影响由网关托管的连接。")
	widgets.Row(c, 84).Gap(10).Children(func() {
		widgets.Flex(ui.Column(c)).Children(func() { widgets.Input(c, "启动", "0", &o.startup) })
		widgets.Flex(ui.Column(c)).Children(func() { widgets.Input(c, "工具调用", "0", &o.call) })
		if !o.keep {
			widgets.Flex(ui.Column(c)).Children(func() { widgets.Input(c, "空闲回收", "0", &o.idle) })
		}
	})
	widgets.Checked(c, "始终保持托管连接", &o.keep)
	widgets.Checked(c, "通过 Hub 调用时传递客户端名称", &o.passClient)
	widgets.Checked(c, "仅保留在本机，跳过备份和同步", &o.local)
}

func (o serverOptions) apply(s *library.Server) error {
	if utf8.RuneCountInString(strings.Join(strings.Fields(o.note), " ")) > 200 {
		return fmt.Errorf("服务备注最多 200 字")
	}
	for _, v := range []struct {
		label, text string
		target      *int
	}{
		{"启动", o.startup, &s.StartupTimeout}, {"工具调用", o.call, &s.CallTimeout}, {"空闲回收", o.idle, &s.IdleTimeout},
	} {
		if v.target == &s.IdleTimeout && o.keep {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(v.text))
		if err != nil || n < 0 || n > 86400 {
			return fmt.Errorf("%s时间应为 0 到 86400 之间的整数", v.label)
		}
		*v.target = n
	}
	s.Note, s.Local, s.KeepAlive, s.PassClient = strings.TrimSpace(o.note), o.local || s.Plugin != "", o.keep, o.passClient
	return nil
}
