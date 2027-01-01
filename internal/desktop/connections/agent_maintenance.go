package connections

import (
	"runtime"
	"strconv"
	"strings"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/relayouter/internal/backend"
	"github.com/yetone/magpie/relayouter/internal/datadir"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

type agentMaintenance struct {
	task               *backend.Maintenance
	name, hint, effect string
}

// DSH and OpenMausBot maintain local files only. Science also supports
// the already-running WSL distributions connected through Magpie.
func (a AgentInfo) maintenance() agentMaintenance {
	switch a.ID {
	case "dsh", "dsh-desktop", "ds-bot":
		return agentMaintenance{backend.DshMaintenance, "自动修复模型路由",
			"内置网关运行时，自动补回客户端刷新时丢失的模型路由。",
			"DeepSeek Harness、DSH Desktop 和 DS Bot 共用此设置。将更新已接入的本机配置及同目录下的新配置，保留会话的默认模型。"}
	case "openmausbot":
		effect := "请先退出 OpenMausBot。同步会保留当前模型，也可能将机器人的模型选择迁移到兼容 OpenAI 的引擎。"
		if runtime.GOOS == "windows" {
			effect = "请先退出 OpenMausBot，以免设置被覆盖。同步会保留当前模型，在 Windows 上不会自动迁移机器人的配置。"
		}
		return agentMaintenance{backend.OpenMausBotMaintenance, "自动同步模型列表",
			"内置网关运行时，自动恢复 OpenMausBot 覆盖的网关模型列表。", effect}
	}
	if a.ID == agent.ScienceID || strings.HasPrefix(a.ID, agent.ScienceID+"@wsl:") {
		return agentMaintenance{backend.ScienceMaintenance, "自动维护后台服务",
			"内置网关会自动启动已接入的 Claude Science 后台服务。关闭此项不会停止已启动的服务。",
			"这会影响本机和正在运行的 WSL 发行版。服务停止后会自动重启。旧版服务或由其他程序启动的服务会在空闲时被替换。"}
	}
	return agentMaintenance{}
}

func (m agentMaintenance) setting(a AgentInfo) agentSetting {
	enabled, update, err := m.task.Preference()
	if err != nil {
		return agentSetting{name: m.name, value: "无法读取", hint: err.Error()}
	}
	row := agentSetting{name: m.name, value: strconv.FormatBool(enabled), hint: m.hint}
	scope := "授权仅限当前数据目录，重新接入后仍然有效。"
	if datadir.Portable() {
		scope = "便携版重启后会自动关闭此项。"
		row.hint += scope
	}
	row.confirm = m.hint + "\n\n" + m.effect + "\n\n" + scope
	if !enabled && !a.Connected {
		row.hint = "接入网关后即可开启。" + row.hint
		return row
	}
	row.write = func(v string) error {
		if v != "true" && v != "false" {
			return core.ErrChanged
		}
		if v == "true" {
			if _, err := a.checkedConnection(); err != nil {
				return err
			}
		}
		return update(v == "true")
	}
	return row
}
