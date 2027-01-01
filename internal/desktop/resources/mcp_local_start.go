package resources

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func canOverrideStart(s *library.Server) bool {
	return s.Transport == "stdio" && !s.Local && s.Plugin == "" && s.Bridge == ""
}

// Some imports put an entire shell invocation, including a token, in
// command. Give it the same protection as separate argument values.
func privateCommand(cmd string) bool {
	return strings.Contains(cmd, "://") || strings.Contains(cmd, " -") || privateSearchTerm(cmd)
}

func (e *serverEditor) commandField(c *ui.Context, title string) {
	field := widgets.Input(c, title, "可执行文件路径或命令，例如 npx", &e.command)
	if privateCommand(e.command) {
		if !e.showCommand {
			field.Password()
		}
		widgets.Checked(c, "显示完整命令（可能包含密钥）", &e.showCommand)
	}
}

// ServerHere preserves the command other computers receive. It is distinct
// from Server.Local, which would exclude the whole server from sync.
func (d *Library) serverStartHere(lib *ResourceLibrary, s *library.Server) {
	if !canOverrideStart(s) {
		return
	}
	e := newServerEditor(s)
	restore, reveal := false, false
	status := "使用共享配置"
	if s.Shared != nil {
		status = "本机单独配置"
	}
	validate := func() string {
		if restore {
			return ""
		}
		if _, err := e.server(); err != nil {
			return err.Error()
		}
		return e.confirmationIssue()
	}
	d.Host.PromptSheet(&core.Sheet{Title: "本机启动命令", Back: true, Width: 565, Submit: "应用到本机",
		Dirty:    func() bool { return restore || e.command != s.Command || !slices.Equal(e.args(), s.Args) },
		Validate: validate, Body: func(c *ui.Context) {
			widgets.DetailHeader(c, "MCP 服务", s.Name, serverConnectionNote(s), status)
			widgets.FormSection(c, "仅更改这台电脑的启动方式", "共享的命令、参数和环境变量会保留。其他设备仍按共享配置启动，服务分配与工具设置继续同步。")
			if s.Shared != nil {
				widgets.Checked(c, "恢复共享启动配置", &restore)
			}
			if restore {
				widgets.Paragraph(c, "将替换本机专用的命令、参数和环境变量。请确认信任同步来源。")
				if privateCommand(s.Shared.Command) {
					widgets.Checked(c, "显示共享命令（可能包含密钥）", &reveal)
				}
				if !privateCommand(s.Shared.Command) || reveal {
					widgets.KeyValue(c, "共享命令", s.Shared.Command)
				}
				widgets.KeyValue(c, "启动参数", widgets.Number(len(s.Shared.Args)))
				widgets.KeyValue(c, "环境变量", widgets.Number(len(s.Shared.Env)))
				return
			}
			e.commandField(c, "本机命令")
			e.editArguments(c)
			e.showConnectionChange(c)
			widgets.FormSection(c, "环境变量", "首次设置会保留现有环境变量。此后可在「连接设置」中单独调整本机的值。")
		}, Apply: func(ctx context.Context) (string, error) {
			if issue := validate(); issue != "" {
				return "", errors.New(issue)
			}
			if err := bundleCurrent(ctx, lib); err != nil {
				return "", err
			}
			if restore {
				return changeResult("已恢复共享启动配置", libraryResult(library.ServerHere(s.Name, nil)))
			}
			cmd := append([]string{strings.TrimSpace(e.command)}, e.args()...)
			return changeResult("已设置本机启动命令", libraryResult(library.ServerHere(s.Name, cmd)))
		}, Success: d.reopenServer(lib, s.Name)})
}
