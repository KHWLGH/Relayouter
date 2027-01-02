//go:build packedassets

// Build the desktop with build.ps1. The unmodified gateway would expose
// upstream services and overwrite configuration fields we preserve.
package main

import (
	"os"

	_ "github.com/yetone/magpie/internal/dllguard"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/relayouter/internal/backend"
	"github.com/yetone/magpie/relayouter/internal/desktop"
	"github.com/yetone/magpie/relayouter/internal/desktop/preferences"
	"github.com/yetone/magpie/relayouter/internal/indexworker"
)

func main() {
	backend.ConfigureProcess()
	// Supplied by the engine overlay. Even an explicit "go build main.go"
	// must not silently link the stock upstream gateway.
	gateway.RelayouterVersion = preferences.ClientVersion()
	if len(os.Args) > 1 && os.Args[1] == "--review-uninstall" {
		if len(os.Args) == 2 {
			desktop.RunUninstallReview()
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == indexworker.Command {
		backend.StartHelper()
		err := indexworker.Run(len(os.Args) > 2 && os.Args[2] == "--force")
		os.Exit(indexworker.ExitCode(err))
	}
	if !backend.RunHelper(os.Args[1:], gateway.RelayouterVersion) {
		desktop.Run()
	}
}
