package indexworker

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

const Command = "--refresh-usage-index"

// The window and worker run the same executable. Pass only recognized
// failures across the process boundary. Raw errors can contain local paths.
var failures = []struct {
	code    int
	cause   error
	message string
}{
	{10, stats.ErrIndexBusy, "另一个窗口正在同步，请稍后重试"},
	{11, stats.ErrScopeChanged, "统计范围已变更，点击按新范围同步"},
	{12, os.ErrPermission, "访问受限，请检查账本和缓存目录的读写权限"},
	{13, stats.ErrLedgerRead, "网关日志读取失败，请检查日志文件后重试"},
}

func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	for _, f := range failures {
		if errors.Is(err, f.cause) {
			return f.code
		}
	}
	return 1
}

func FailureMessage(err error, fallback string) string {
	code := ExitCode(err)
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	}
	for _, f := range failures {
		if code == f.code {
			return f.message
		}
	}
	return fallback
}

// A full Magpie ledger can occupy several hundred MB. Keep its parsers,
// packed request cache and price tables out of the long-lived UI process.
func Run(force bool) error {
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

func Refresh(ctx context.Context, force bool, originalCache, path string, report func(stats.Update)) error {
	var err error
	if path == "" {
		path, err = os.Executable()
		if err != nil {
			return err
		}
	}
	args := []string{Command}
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
