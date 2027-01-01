package resources

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
	clip "github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (d *Library) OpenHubOptions() {
	before := settings.Ref()
	previousCode := !before.RouterNoCode
	note, all, code := before.RouterNote, before.RouterAllTools, previousCode
	dir := settings.Dir()
	length := func() int {
		return utf8.RuneCountInString(strings.Join(strings.Fields(note), " "))
	}
	validate := func() string {
		if length() > settings.RouterNoteMost {
			return fmt.Sprintf("本机标识最多 %d 个字符", settings.RouterNoteMost)
		}
		return ""
	}
	d.Host.PromptSheet(&core.Sheet{Back: true, Resume: true, Title: "Hub 工具与说明", Width: 560, Validate: validate, Dirty: func() bool {
		return note != before.RouterNote || all != before.RouterAllTools || code != previousCode
	}, Body: func(c *ui.Context) {
		mode := "按需列出"
		if all {
			mode = "全部列出"
		}
		widgets.DetailHeader(c, "MCP 服务", "MCP Hub", "仅影响本机，下次连接时生效。", mode)
		widgets.FormSection(c, "工具列表", "关闭后，如果工具较多且 Agent 无法自行搜索，Hub 会提供查找和调用入口。常驻工具仍会直接列出。")
		widgets.SheetSwitch(c, "始终列出全部工具", all, false, func(on bool) { all = on })
		widgets.Rule(c)
		widgets.FormSection(c, "组合调用", "允许 Agent 通过 run_code 执行脚本，组合调用已分配的工具，只返回脚本结果。")
		widgets.SheetSwitch(c, "允许代码模式", code, false, func(on bool) { code = on })
		widgets.Rule(c)
		widgets.FormSection(c, "区分设备", "标识会显示在 Hub 说明和工具描述中。留空时，只有远程客户端会看到计算机名。")
		widgets.Input(c, "本机标识", "例如 办公电脑", &note)
		widgets.Label(c, fmt.Sprintf("%d / %d 字", length(), settings.RouterNoteMost), 13, widgets.Body).FillWidth().TextAlign(ui.End).MarginTop(5)
	}, Apply: func(ctx context.Context) (string, error) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if dir != settings.Dir() {
			return "", core.ErrChanged
		}
		if issue := validate(); issue != "" {
			return "", errors.New(issue)
		}
		err := settings.Edit(func(s *settings.Settings) error {
			if s.RouterNote != before.RouterNote || s.RouterAllTools != before.RouterAllTools || s.RouterNoCode != before.RouterNoCode {
				return core.ErrChanged
			}
			s.RouterNote, s.RouterAllTools, s.RouterNoCode = settings.CleanRouterNote(note), all, !code
			return nil
		})
		return "已更新 Hub，下次连接时生效", err
	}, Success: d.Tell})
}

func (d *Library) OpenHubClients() {
	app := "cursor"
	d.Host.PromptSheet(&core.Sheet{Back: true, Resume: true, Title: "接入 MCP Hub", Submit: "打开客户端", Transient: true, Body: func(c *ui.Context) {
		widgets.NamedChoice(c, "客户端", &app, []widgets.NamedValue{{Name: "Cursor", Value: "cursor"}, {Name: "VS Code", Value: "vscode"}})
		widgets.Paragraph(c, "将本机网关的 MCP 入口交给所选客户端，由你在客户端确认安装。本机要求鉴权时会一并传递网关密钥。")
	}, Apply: func(ctx context.Context) (string, error) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		link, err := library.HubLink(app)
		if err != nil || mygo.Shell.OpenExternal(link) != nil {
			return "", errors.New("无法打开客户端，请确认已安装并允许打开应用链接")
		}
		return "请在客户端确认添加 MCP Hub", nil
	}, Success: d.Tell})
}

func (d *Library) OpenServerConfig(lib *ResourceLibrary) {
	d.Host.Prepare("生成项目配置", func(ctx context.Context) (*core.Sheet, error) {
		if err := bundleCurrent(ctx, lib); err != nil {
			return nil, err
		}
		var formats []widgets.NamedValue
		for _, a := range agent.All() {
			if library.ProjectMCPFile(a.ID) != "" {
				formats = append(formats, widgets.NamedValue{Name: a.Name, Value: a.ID})
			}
		}
		if len(formats) == 0 {
			return nil, errors.New("没有可用的项目配置格式")
		}
		rows := lib.Categories["MCP 服务"]
		selected := make([]bool, len(rows))
		format, query := formats[0].Value, ""
		s := &core.Sheet{Back: true, Title: "生成项目配置", Submit: "生成配置"}
		s.Body = func(c *ui.Context) {
			widgets.NamedChoice(c, "Agent", &format, formats)
			widgets.KeyValue(c, "目标文件", library.ProjectMCPFile(format))
			widgets.Paragraph(c, "生成独立项目使用的配置，复制后请合并到已有文件。")
			resourcePicker(c, "服务", rows, selected, &query, true)
		}
		s.SubmitLocal = func() {
			var names []string
			for i, on := range selected {
				if on {
					names = append(names, rows[i].Name)
				}
			}
			if len(names) == 0 {
				s.Issue = "请至少选择一个服务"
				return
			}
			s.Issue = ""
			d.serverConfigPreview(lib, format, names)
		}
		return s, ctx.Err()
	})
}

func (d *Library) serverConfigPreview(lib *ResourceLibrary, format string, names []string) {
	d.Host.Prepare("MCP 项目配置", func(ctx context.Context) (*core.Sheet, error) {
		if err := bundleCurrent(ctx, lib); err != nil {
			return nil, err
		}
		cfg, err := library.ConfigOfServers(format, names)
		if err != nil {
			return nil, errors.New("生成失败，请检查所选服务和 Agent 格式")
		}
		if err := bundleCurrent(ctx, lib); err != nil {
			return nil, err
		}
		reveal := false
		s := &core.Sheet{Back: true, Resume: true, Transient: true, Title: "MCP 项目配置", Width: 660}
		s.Body = func(c *ui.Context) {
			widgets.KeyValue(c, "目标文件", cfg.File)
			if len(cfg.Skipped) > 0 {
				widgets.Paragraph(c, "此格式不支持，已跳过 "+strings.Join(cfg.Skipped, "、"))
			}
			if cfg.Text == "" {
				widgets.Empty(c, "所选服务均不支持此格式")
				return
			}
			widgets.Paragraph(c, fmt.Sprintf("已生成 %d 个服务的配置，可能包含请求头、环境变量或网关密钥。", len(names)-len(cfg.Skipped)))
			widgets.Checked(c, "显示完整配置", &reveal)
			if reveal {
				widgets.RawParagraph(c, cfg.Text)
			}
		}
		if cfg.Text != "" {
			s.Submit = "复制完整配置"
			s.Apply = func(ctx context.Context) (string, error) {
				if err := bundleCurrent(ctx, lib); err != nil {
					return "", err
				}
				if err := mygo.Clipboard.Write(clip.TextData(cfg.Text), mygo.ClipboardOptions{Concealed: true}); err != nil {
					return "", errors.New("写入剪贴板失败")
				}
				return "已复制项目配置", nil
			}
			s.Success = d.Tell
		}
		s.Dismiss = func() { cfg.Text = "" }
		return s, nil
	})
}
