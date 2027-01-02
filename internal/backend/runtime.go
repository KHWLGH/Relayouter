// Package backend hosts the Magpie services used by the native client.
package backend

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync/atomic"

	"github.com/egoist/mygo"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/claudetui"
	"github.com/yetone/magpie/internal/cli"
	"github.com/yetone/magpie/internal/coderun"
	"github.com/yetone/magpie/internal/codexrelay"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/ownenv"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/pluginrt"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/skydive"
	"github.com/yetone/magpie/internal/tuihelper"
	"github.com/yetone/magpie/internal/tuitools"
	_ "github.com/yetone/magpie/plugins/budget"
	_ "github.com/yetone/magpie/plugins/gateway"
	_ "github.com/yetone/magpie/plugins/groups"
	_ "github.com/yetone/magpie/plugins/library"
	_ "github.com/yetone/magpie/plugins/middleware"
	_ "github.com/yetone/magpie/plugins/redact"
	_ "github.com/yetone/magpie/plugins/rotation"
	_ "github.com/yetone/magpie/plugins/routing"
	_ "github.com/yetone/magpie/plugins/search"
	_ "github.com/yetone/magpie/plugins/sessions"
	_ "github.com/yetone/magpie/plugins/skydive"
	_ "github.com/yetone/magpie/plugins/tools"
	_ "github.com/yetone/magpie/plugins/usage"
	_ "github.com/yetone/magpie/plugins/warmups"
	"github.com/yetone/magpie/relayouter/internal/datadir"
)

// ConfigureProcess runs before resolving any profile, including subprocesses.
func ConfigureProcess() {
	// The desktop starts the gateway without cli.Main. Keep Magpie-only
	// credentials out of every child process, including plugin hosts.
	ownenv.Take()
	ownenv.Drop(ownenv.OTelHeaders)
	os.Unsetenv("MAGPIE_OTEL_ENDPOINT")
	exe, _ := os.Executable()
	if root := datadir.UseExecutable(exe); root != "" {
		// MyGo opens crash.log as soon as App.Run starts, before WhenReady.
		mygo.App.SetPath(mygo.PathUserData, root)
		mygo.App.SetPath(mygo.PathLogs, root)
		mygo.App.SetPath(mygo.PathCache, filepath.Join(root, "cache"))
	}
	os.Setenv("MAGPIE_NO_STATS", "1")
	os.Setenv("MAGPIE_PARTNERS", "off")
	os.Setenv("MAGPIE_OTEL_ENABLED", "false")
}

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

func StartHelper() {
	if _, err := datadir.Start(false); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// Agents and the gateway launch helpers through os.Executable. Dispatch
// before taking the window lock, including when the window is in the tray.
func RunHelper(args []string, clientVersion string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "version", "-v", "--version":
		fmt.Printf("Relayouter %s (Magpie %s)\n", clientVersion, version())
		return true
	case agent.DryRunArg:
		// Resolve only the copied profile. The preview has no storage.json.
		if len(args) != 2 || datadir.StartAgentPreview() != nil {
			os.Exit(1)
		}
	case claudetui.Command, claudetui.StatusCommand, codexrelay.Command,
		coderun.Command, skydive.EngineCommand, tuihelper.Command, tuitools.Command,
		"claude-mcp-helper", "mcp", "fast-tools", "statusline", "tool", "tools", "healthcheck":
		StartHelper()
	default:
		return provider.TookOpenedURL(args)
	}
	cli.Main(version())
	return true
}

// Windows cannot distinguish app-servers by CODEX_HOME. Installing one
// callback before the gateway starts lets the UI change its policy without
// replacing a function that Magpie may be calling on another goroutine.
var allowCodexRestart atomic.Bool

func CodexRestartLocked() bool {
	return os.Getenv("RELAYOUTER_NO_CODEX_RESTART") == "1"
}

func AllowCodexRestart(enabled bool) {
	allowCodexRestart.Store(enabled && !CodexRestartLocked())
}

func installCodexRestartPolicy() {
	route := provider.CodexAppRoute
	if CodexRestartLocked() || route == nil {
		provider.CodexAppRoute = nil
		return
	}
	provider.CodexAppRoute = func() (string, bool, bool) {
		if !allowCodexRestart.Load() {
			// Unknown is distinct from disconnecting the Agent: Magpie
			// skips the restart check instead of seeing a route change.
			return "", false, false
		}
		return route()
	}
}

func Initialize() {
	installCodexRestartPolicy()
	build := version()
	gateway.Version, catalog.Build, plugin.MagpieVersion = build, build, build
	gateway.Window = true
	gateway.Serves = "relayouter"
	if !datadir.Independent() {
		gateway.TellOwner()
	}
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
	gateway.WhileServing = append(gateway.WhileServing, library.KeepSkillsCurrent, agent.KeepTelemetryAllOff,
		DshMaintenance.serve, OpenMausBotMaintenance.serve, ScienceMaintenance.serve)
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
