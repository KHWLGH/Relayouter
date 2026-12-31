package main

import (
	"os"

	_ "github.com/yetone/magpie/internal/dllguard"
	"github.com/yetone/magpie/relayouter/internal/backend"
	"github.com/yetone/magpie/relayouter/internal/desktop"
	"github.com/yetone/magpie/relayouter/internal/desktop/preferences"
	"github.com/yetone/magpie/relayouter/internal/indexworker"
)

func main() {
	backend.ConfigureProcess()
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
	if !backend.RunHelper(os.Args[1:], preferences.ClientVersion()) {
		desktop.Run()
	}
}
