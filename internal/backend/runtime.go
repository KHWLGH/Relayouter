// Package backend hosts the Magpie services used by the native client.
package backend

import (
	"os"
	"runtime/debug"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/claudetui"
	"github.com/yetone/magpie/internal/cli"
	"github.com/yetone/magpie/internal/coderun"
	"github.com/yetone/magpie/internal/codexrelay"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/pluginrt"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/skydive"
	"github.com/yetone/magpie/internal/tuihelper"
	"github.com/yetone/magpie/internal/tuitools"
	_ "github.com/yetone/magpie/plugins/all"
)

func version() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, mod := range info.Deps {
			if mod.Path == "github.com/yetone/magpie" {
				return mod.Version
			}
		}
	}
	return "dev"
}

// Agents and the gateway launch helpers through os.Executable. Dispatch
// before taking the window lock, including when the window is in the tray.
func RunHelper(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case agent.DryRunArg, claudetui.Command, claudetui.StatusCommand, codexrelay.Command,
		coderun.Command, skydive.EngineCommand, tuihelper.Command, tuitools.Command,
		"claude-mcp-helper", "mcp", "fast-tools", "statusline", "tool", "tools", "healthcheck", "version":
		cli.Main(version())
		return true
	}
	return provider.TookOpenedURL(args)
}

func Initialize() {
	// On Windows Magpie cannot distinguish app-servers by CODEX_HOME.
	// An isolated gateway must never ask the desktop app to restart.
	if os.Getenv("RELAYOUTER_NO_CODEX_RESTART") == "1" {
		provider.CodexAppRoute = nil
	}
	build := version()
	gateway.Version, catalog.Build, plugin.MagpieVersion = build, build, build
	gateway.Window = true
	gateway.TellOwner()
	catalog.Changed = agent.SyncCatalogSoon
	// The desktop starts gateway.Server directly. Mirror the Agent routing
	// hooks normally installed by cli.Main before the first request.
	gateway.StandIn = agent.StandIn
	gateway.SetToGroup = agent.SetToGroup
	gateway.ClassifierStandIn = agent.ClassifierStandIn
	gateway.ClaudeCalled = agent.ClaudeCalled
	gateway.ClaudeSubagent = agent.ClaudeSubagent
	gateway.DesktopListCheck = agent.SyncCatalogSoon
	gateway.DesktopListApplied = agent.DesktopListApplied
	gateway.CodexOwnOnly = agent.CodexOwnOnly
	gateway.CodexSideModel = agent.CodexSideModel
	gateway.CodexModelNow = agent.CodexModelNow
	gateway.CodexSideSet = agent.CodexSideSet
	agent.CodexDesktopList = gateway.CodexDesktopCatalog
	gateway.CodexDesktopChanged = agent.SyncCatalogSoon
	gateway.DoctorAgents, gateway.DoctorAgentModels = agent.Doctor, agent.DoctorModels
	gateway.HubSearchOff = agent.HubSearchOff
	gateway.HubFindsFrom = agent.HubFindsFrom
	netproxy.Install()
}

// Load after the desktop has established its cache directory.
func LoadPlugins() error {
	if _, err := pluginrt.Settle(); err != nil {
		return err
	}
	_, err := pluginrt.Refresh()
	return err
}

func Shutdown() {
	proc.EndProbes()
	agent.SyncCatalogSettled()
	plugin.EndHosts()
	provider.FlushQuotaHistory()
	provider.FlushServed()
	provider.FlushClientShapes()
}
