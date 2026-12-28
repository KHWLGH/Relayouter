package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime/debug"

	"github.com/yetone/magpie/relayouter/internal/stats"
)

const indexCommand = "--refresh-usage-index"

// A full Magpie ledger can occupy several hundred MB. Keep its parsers,
// packed request cache and price tables out of the long-lived UI process.
func indexWorker(force bool) error {
	debug.SetMemoryLimit(340 << 20)
	cache, err := stats.Open()
	if err != nil {
		return err
	}
	idx, err := cache.Index()
	if err != nil {
		return err
	}
	defer idx.Close()
	output := json.NewEncoder(os.Stdout)
	return idx.Refresh(context.Background(), force, func(event stats.Update) {
		_ = output.Encode(event)
	})
}

func runIndex(ctx context.Context, force bool, originalCache string, report func(stats.Update)) error {
	path, err := os.Executable()
	if err != nil {
		return err
	}
	args := []string{indexCommand}
	if force {
		args = append(args, "--force")
	}
	cmd := exec.CommandContext(ctx, path, args...)
	// Open redirects Magpie's derived data into our private cache.
	// The child resolves the original installation and price feed afresh.
	cmd.Env = append(os.Environ(), "XDG_CACHE_HOME="+originalCache)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	decoder := json.NewDecoder(out)
	for {
		var event stats.Update
		if err = decoder.Decode(&event); err != nil {
			if !errors.Is(err, io.EOF) {
				// A preview is optional. Drain the pipe to let a valid
				// publication finish even if a dependency logged to stdout.
				_, _ = io.Copy(io.Discard, out)
			}
			break
		}
		if ctx.Err() == nil && event.Stage != "" && (event.Page == nil || event.Page.Current()) {
			report(event)
		}
	}
	return cmd.Wait()
}
