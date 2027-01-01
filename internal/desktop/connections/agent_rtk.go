package connections

import (
	"context"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Keep the selected installation and the commands shown for confirmation
// together. A WSL hook never runs the host binary.
type rtkTarget struct {
	library.RTKAgent
	path, version, install string
	offPath                bool
	pathDir                string
	pathLink               bool
	upgrade, admin         string
}

func rtkFor(v *library.RTKView, id string) (rtkTarget, bool) {
	i := slices.IndexFunc(v.Agents, func(a library.RTKAgent) bool { return a.ID == id })
	if i < 0 {
		return rtkTarget{}, false
	}
	t := rtkTarget{RTKAgent: v.Agents[i]}
	if t.WSL == "" {
		t.path, t.version, t.install, t.offPath = v.Path, v.Version, v.Install, v.OffPath
		t.pathDir, t.pathLink, t.upgrade, t.admin = v.PathDir, v.PathLink, v.Upgrade, v.Admin
	} else {
		for _, distro := range v.WSL {
			if distro.Name == t.WSL {
				t.path, t.version, t.install, t.offPath = distro.Path, distro.Version, distro.Install, distro.OffPath
				t.Asleep = t.Asleep || distro.Asleep
				break
			}
		}
	}
	return t, true
}

func (d *Manager) agentRTK(c *ui.Context, a AgentInfo, t rtkTarget, v *library.RTKView) {
	switch {
	case t.NoHook:
		d.agentToolRow(c, "RTK", "暂无可用钩子", t.Blocked, nil)
		return
	case t.Asleep:
		d.agentToolRow(c, "RTK", "状态未知", "请先启动 WSL "+t.WSL+"，再刷新检测结果。", nil)
		return
	}
	status := toolStatus(t.On, t.version)
	var actions []agentToolAction
	change := func(verb string) {
		actions = append(actions, agentToolAction{verb, func() {
			d.Host.PromptSheet(d.rtkChange(a, t, verb, ""))
		}})
	}
	if t.On {
		change("停用")
	} else if t.path != "" && t.Blocked == "" {
		change("启用")
	}
	var hints []string
	switch {
	case t.WSL != "" && t.path == "" && t.install == "":
		hints = append(hints, "无法检测 WSL "+t.WSL+" 中的 RTK，请检查该发行版后刷新。")
	case t.path == "":
		status = "未安装"
		if t.On {
			status = "钩子已启用，程序缺失"
			hints = append(hints, "钩子找不到 RTK，命令可能执行失败。可停用钩子或重新安装 RTK。")
		}
		if t.install != "" {
			change("安装")
		} else {
			hints = append(hints, "请手动安装 RTK 后刷新。"+library.RTKURL)
		}
	case t.offPath:
		hints = append(hints, "请将 "+t.path+" 所在目录加入 PATH，重启终端和 Agent 后生效。")
		if t.pathDir != "" {
			change("修复 PATH")
		}
	}
	if t.Blocked != "" {
		hints = append(hints, t.Blocked)
	}
	if t.WSL != "" {
		status += "（WSL " + t.WSL + "）"
	} else if t.path != "" {
		if t.version != "" {
			actions = append(actions, agentToolAction{"检查更新", func() {
				d.checkRTK(a, t, v)
			}})
		}
		actions = append(actions, agentToolAction{"查看统计", func() { d.Host.PromptSheet(rtkStats(v)) }})
	}
	d.agentToolRow(c, "RTK", status, strings.Join(hints, "\n"), actions)
}

func (d *Manager) checkRTK(a AgentInfo, t rtkTarget, source *library.RTKView) {
	d.Host.Prepare("检查 RTK 更新", func(ctx context.Context) (*core.Sheet, error) {
		v := *source
		v.CheckLatest()
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// CheckLatest consults only the cached package manager result.
		if v.Upgrade != "" && v.Waiting == "" && library.RTKNewer(v.Latest, v.Version) {
			library.CheckChannel(&v)
			v.CheckLatest()
		}
		return d.rtkUpdate(a, t, &v), ctx.Err()
	})
}

func (d *Manager) rtkUpdate(a AgentInfo, t rtkTarget, v *library.RTKView) *core.Sheet {
	const title = "检查 RTK 更新"
	switch {
	case v.Latest == "":
		return toolMessage(title, "无法获取 RTK 发布版本，请检查网络后重试。")
	case !library.RTKNewer(v.Latest, t.version):
		return toolMessage(title, "当前 RTK "+t.version+" 已是最新版本。")
	case v.Waiting != "":
		return toolMessage(title, i18n.F("RTK %s 已发布，%s 目前提供 %s，请稍后再检查。", v.Latest, v.Waiting, widgets.Fallback(v.WaitingHas, t.version)))
	case v.NoUpgrade == "cargo":
		return toolMessage(title, "更新到 RTK "+v.Latest+" 需要 cargo。请先安装 Rust，再运行\n\n"+v.Manual)
	case t.upgrade == "":
		return toolMessage(title, "RTK "+v.Latest+" 已发布。请通过原安装渠道更新 "+t.path)
	}
	return d.rtkChange(a, t, "更新", v.Latest)
}

func (d *Manager) rtkChange(a AgentInfo, t rtkTarget, verb, latest string) *core.Sheet {
	scope := "本机"
	if t.WSL != "" {
		scope = "WSL " + t.WSL
	}
	var impact, command string
	var run func() (*library.RTKView, error)
	switch verb {
	case "安装":
		impact = "将在" + scope + "联网下载并安装 RTK，供该环境中的终端和 Agent 共用。已有钩子会调用新安装的程序。"
		command, run = t.install, library.InstallRTK
		if t.WSL != "" {
			run = func() (*library.RTKView, error) { return library.InstallRTKIn(t.WSL) }
		}
	case "更新":
		impact = "将联网更新本机 RTK，影响共用该程序的所有 Agent 和终端。\n\n" + t.path + "\n" + t.version + " → " + latest
		command, run = t.upgrade, library.UpgradeRTK
	case "修复 PATH":
		impact = "将把目录加入当前用户的 PATH"
		if t.pathLink {
			impact = "将在 PATH 目录中创建指向 " + t.path + " 的符号链接"
		}
		impact += "，影响此用户的所有终端和 Agent。请在完成后重启它们。\n\n" + t.pathDir
		run = library.PathRTK
	case "启用", "停用":
		on := verb == "启用"
		if on {
			impact = "将在" + scope + "运行 rtk init -g，写入此 Agent 的用户级钩子或插件及相关配置。所有项目的终端命令都可能经 RTK 改写并压缩输出。"
			if t.offPath {
				impact += "当前 PATH 找不到 RTK，启用后需要先修复 PATH 才能正常使用。"
			}
		} else {
			impact = "将移除" + scope + "中此 Agent 的 RTK 钩子或插件及相关指令，保留 RTK 程序。"
		}
		if a.ID == "codex" && runtime.GOOS != "windows" {
			impact += "同时将调整 Codex 沙箱对 RTK 数据目录的写入权限。"
		}
		impact += "请在完成后重启此 Agent。"
		run = func() (*library.RTKView, error) { return library.SetRTK(a.ID, on) }
	default:
		return toolMessage("RTK", "此操作不可用，请刷新后重试。")
	}
	if command != "" {
		if strings.HasPrefix(command, "winget ") {
			impact += "\n\nwinget 会接受软件包和源协议，可能请求管理员权限。"
		}
		if t.admin != "" {
			impact += "\n\n修改以下目录需要管理员权限\n" + t.admin
		}
		impact += "\n\n" + command
	}
	return d.toolConfirmation(a, "RTK", verb, impact, func(ctx context.Context) (string, error) {
		now, ok := rtkFor(library.ReadRTK(), a.ID)
		if !ok || now != t {
			return "", core.ErrChanged
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		v, err := run()
		if err != nil {
			return "", err
		}
		return toolResult("RTK "+verb+"完成", v.Backup, v.Note, v.Restart), nil
	})
}
