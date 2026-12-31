package connections

import (
	"context"
	"errors"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type ctxModeTarget struct {
	library.CtxModeAgent
	node, minimum string
	nodeOK        bool
}

func ctxModeFor(v *library.CtxModeView, id string) (ctxModeTarget, bool) {
	i := slices.IndexFunc(v.Agents, func(a library.CtxModeAgent) bool { return a.ID == id })
	if i < 0 {
		return ctxModeTarget{}, false
	}
	return ctxModeTarget{
		CtxModeAgent: v.Agents[i], node: v.Node, nodeOK: v.NodeOK,
		minimum: widgets.Fallback(v.NodeMin, library.CtxModeNode),
	}, true
}

func (d *Manager) agentCtxMode(c *ui.Context, a AgentInfo, t ctxModeTarget, v *library.CtxModeView) {
	const name = "Context Mode"
	switch {
	case t.WSL != "":
		d.agentToolRow(c, name, "状态未知", "请在 WSL "+t.WSL+" 内使用该 Agent 的命令行管理插件。", nil)
		return
	case t.NoCLI:
		d.agentToolRow(c, name, "未找到命令行", "请安装 "+a.Name+" 的命令行工具后刷新。", nil)
		return
	case t.Err != "":
		d.agentToolRow(c, name, "无法读取配置", core.ErrorText(errors.New(t.Err)), nil)
		return
	}

	status := toolStatus(t.On, t.Version)
	hint := ""
	switch {
	case t.OldNode != "":
		hint = "终端使用 Node.js " + t.OldNode + "，此 Agent 需要 " + t.minimum + " 或更高版本。"
	case !t.nodeOK:
		hint = "需要 Node.js " + t.minimum + " 或更高版本。当前版本：" + widgets.Fallback(t.node, "未检测到") + "。"
	case t.node != "":
		status += "（Node.js " + t.node + "）"
	}
	var actions []agentToolAction
	change := func(verb string) {
		actions = append(actions, agentToolAction{verb, func() {
			d.Host.PromptSheet(d.ctxModeChange(a, t, verb, ""))
		}})
	}
	if t.On {
		change("停用")
	} else if t.nodeOK && t.OldNode == "" {
		change("启用")
	}
	if t.On && t.nodeOK {
		if t.Version == "" {
			// Some hosts can update a plugin but cannot report its version.
			change("更新")
		} else {
			actions = append(actions, agentToolAction{"检查更新", func() {
				d.Host.Prepare("检查 Context Mode 更新", func(ctx context.Context) (*core.Sheet, error) {
					check := *v
					check.CheckLatest()
					return d.ctxModeUpdate(a, t, check.Latest), ctx.Err()
				})
			}})
		}
	}
	actions = append(actions, agentToolAction{"查看统计", func() { d.Host.PromptSheet(ctxModeStats(a.ID, v)) }})
	d.agentToolRow(c, name, status, hint, actions)
}

func (d *Manager) ctxModeUpdate(a AgentInfo, t ctxModeTarget, latest string) *core.Sheet {
	const title = "检查 Context Mode 更新"
	if latest == "" {
		return toolMessage(title, "无法获取 npm 发布版本，请检查网络后重试。")
	}
	if !agent.Newer(latest, t.Version) {
		return toolMessage(title, "当前 Context Mode "+t.Version+" 已是最新版本。")
	}
	return d.ctxModeChange(a, t, "更新", latest)
}

func (d *Manager) ctxModeChange(a AgentInfo, t ctxModeTarget, verb, latest string) *core.Sheet {
	var impact string
	switch verb {
	case "启用":
		impact = "将通过此 Agent 的插件或扩展机制联网安装或启用 Context Mode，可能添加插件源并写入钩子。工具在沙箱中运行，模型按需读取输出。"
	case "停用":
		impact = "将从此 Agent 卸载 Context Mode 插件、扩展或移除对应配置。再次启用可能需要重新下载。"
	case "更新":
		impact = "将通过此 Agent 的更新命令联网更新 Context Mode 及其钩子。"
		if latest != "" {
			impact += "\n当前版本 " + t.Version + "，npm 发布版本 " + latest + "。"
		}
	default:
		return toolMessage("Context Mode", "此操作不可用，请刷新后重试。")
	}
	if t.Get {
		impact += "\n\n本机缺少 claude 命令，将先从 Anthropic 下载 Claude Code 到 Magpie 缓存。"
	}
	if verb != "停用" {
		impact += "\n\n可能在插件文件中写入 Node.js 的路径。"
		if a.listID == "gemini" || a.listID == "qwen" {
			impact += "此操作会自动确认扩展的安装或更新授权。"
		}
	}
	impact += "\n\n使用这份配置的所有项目都会受到影响。请在完成后重启此 Agent。"
	return d.toolConfirmation(a, "Context Mode", verb, impact, func(ctx context.Context) (string, error) {
		now, ok := ctxModeFor(library.ReadCtxMode(), a.ID)
		if !ok || now != t {
			return "", core.ErrChanged
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		var v *library.CtxModeView
		var err error
		if verb == "更新" {
			v, err = library.UpdateCtxMode(a.ID)
		} else {
			v, err = library.SetCtxMode(a.ID, verb == "启用")
		}
		if err != nil {
			return "", err
		}
		return toolResult("Context Mode "+verb+"完成", v.Backup, "", v.Restart), nil
	})
}
