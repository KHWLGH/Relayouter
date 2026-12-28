package main

import (
	"os"

	_ "github.com/yetone/magpie/internal/dllguard"
	"github.com/yetone/magpie/relayouter/internal/backend"
	"github.com/yetone/magpie/relayouter/internal/desktop"
	"github.com/yetone/magpie/relayouter/internal/indexworker"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == indexworker.Command {
		err := indexworker.Run(len(os.Args) > 2 && os.Args[2] == "--force")
		os.Exit(indexworker.ExitCode(err))
	}
	if !backend.RunHelper(os.Args[1:]) {
		desktop.Run()
	}
}
