package connections

import (
	"context"
	"errors"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Both probes can run external commands. Load them only on the context tab,
// once per catalog, and share their results across Agent selections.
type agentTools struct {
	rtk  core.Dataset[library.RTKView]
	mode core.Dataset[library.CtxModeView]
}

func (d *Manager) agentTools(c *ui.Context, a AgentInfo) {
	if d.DisabledPages.Library {
		if d.agentTarget.name == "RTK" || d.agentTarget.name == "Context Mode" {
			d.Tell("请先启用「资源库与作品」插件，再管理 " + d.agentTarget.name)
			d.agentTarget = fieldTarget{}
		}
		return
	}
	tools := &d.Agents.Data.tools
	core.LoadData(d.Runtime, &tools.rtk, false, func(ctx context.Context) (*library.RTKView, error) {
		return library.ReadRTK(), ctx.Err()
	})
	core.LoadData(d.Runtime, &tools.mode, false, func(ctx context.Context) (*library.CtxModeView, error) {
		return library.ReadCtxMode(), ctx.Err()
	})
	if v := tools.rtk.Data; v != nil {
		if t, ok := rtkFor(v, a.ID); ok {
			d.agentRTK(c, a, t, v)
		} else {
			d.missingAgentTool(a, "RTK")
		}
	}
	if v := tools.mode.Data; v != nil {
		if t, ok := ctxModeFor(v, a.ID); ok {
			d.agentCtxMode(c, a, t, v)
		} else {
			d.missingAgentTool(a, "Context Mode")
		}
	}
	if tools.rtk.Busy || tools.mode.Busy {
		widgets.Row(c, 34).Children(func() { widgets.Label(c, "正在检测上下文工具…", 13, widgets.Body) })
	}
}

// Quick find can target a tool before the library knows which Agents have it.
func (d *Manager) missingAgentTool(a AgentInfo, name string) {
	if d.agentTarget.name == name {
		d.agentTarget = fieldTarget{}
		d.Tell(a.Name + " 暂不支持 " + name)
	}
}

type agentToolAction struct {
	label string
	open  func()
}

func (d *Manager) agentToolRow(c *ui.Context, name, status, hint string, actions []agentToolAction) {
	group := ui.Column(c.Key(name)).FillWidth().Shrink(0).PaddingX(widgets.SettingInset).PaddingY(9).Gap(5)
	if d.agentTarget.name == name {
		// A slower RTK probe can insert its row above a highlighted tool.
		waiting := ui.Local(group, "等待 RTK", func() bool { return false })
		if *waiting && !d.Agents.Data.tools.rtk.Busy {
			d.agentTarget = fieldTarget{name: name}
		}
		*waiting = d.Agents.Data.tools.rtk.Busy
		d.agentTarget.reveal(c, name, group)
	}
	narrow := d.DetailWidth() < 550
	buttons := func() {
		for _, action := range actions {
			widgets.Button(c, action.label, false, action.open).Label(i18n.T(name + " " + action.label)).
				Shrink(0).Disabled(d.Saving || d.Agents.Busy)
		}
	}
	group.Children(func() {
		widgets.Row(c, 32).Gap(8).Children(func() {
			widgets.Label(c, name, 14, widgets.Ink).FontWeight(650).Shrink(0)
			widgets.Tip(c, widgets.Flex(widgets.Label(c, status, 13, widgets.Body)), status)
			if !narrow {
				buttons()
			}
		})
		if hint != "" {
			ui.Text(c, i18n.T(hint)).FillWidth().Font(c.Theme().Font).FontSize(13).LineHeight(1.45).TextColor(widgets.Body)
		}
		if narrow && len(actions) != 0 {
			ui.Row(c).FillWidth().Wrap().Gap(6).Children(buttons)
		}
	})
	widgets.Rule(c)
}

func toolStatus(on bool, version string) string {
	status := "未启用"
	if on {
		status = "已启用"
	}
	if version != "" {
		status += " " + version
	}
	return status
}

func toolMessage(title, message string) *core.Sheet {
	return &core.Sheet{Title: title, Back: true, Body: func(c *ui.Context) {
		widgets.Paragraph(c, message)
	}}
}

// The library reports changes to files and the need to restart separately.
// Keep long results (in particular a backup path) available for copying.
func toolResult(message, backup, note string, restart []string) string {
	if len(restart) > 0 {
		message += "，请重启 " + strings.Join(restart, "、")
	}
	if note != "" {
		message += "\n\n" + core.ErrorText(errors.New(note))
	}
	if backup != "" {
		message += "\n\n配置备份\n" + backup
	}
	return message
}

func (d *Manager) toolConfirmation(a AgentInfo, name, verb, impact string, run func(context.Context) (string, error)) *core.Sheet {
	s := toolMessage(verb+" "+name, a.Name+"（"+a.ID+"）\n\n"+impact)
	s.Submit = verb
	s.Apply = func(ctx context.Context) (string, error) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if _, err := a.liveAgent(); err != nil {
			return "", err
		}
		return run(ctx)
	}
	s.Success = func(message string) {
		if strings.Contains(message, "\n") {
			d.Host.PromptSheet(toolMessage(name+" 操作结果", message))
		} else {
			d.Tell(message)
		}
	}
	s.Dismiss = func() {
		// An installer can fail after changing the Agent's files.
		if s.Issue != "" {
			d.Host.Reload()
		}
	}
	return s
}
