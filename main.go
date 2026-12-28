package main

import (
	"os"

	"github.com/yetone/magpie/relayouter/internal/desktop"
	"github.com/yetone/magpie/relayouter/internal/indexworker"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == indexworker.Command {
		if err := indexworker.Run(len(os.Args) > 2 && os.Args[2] == "--force"); err != nil {
			os.Exit(1)
		}
		return
	}
	desktop.Run()
}
