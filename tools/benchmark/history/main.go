// Command history compares the two request history APIs on a synthetic gateway log.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/yetone/magpie/relayouter/internal/stats"
)

type options struct {
	Rows   int `json:"rows"`
	Rounds int `json:"rounds"`
	Warmup int `json:"warmup"`
	Repeat int `json:"repeat"`
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "history:", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) == 2 && os.Args[1] == "worker" {
		return worker()
	}
	var opt options
	flag.IntVar(&opt.Rows, "rows", 100000, fmt.Sprintf("synthetic gateway records (%d to 1000000)", stats.PageSize+1))
	flag.IntVar(&opt.Rounds, "rounds", 3, "independent profile pairs per workload")
	flag.IntVar(&opt.Warmup, "warmup", 1, "extra untimed passes after first visits per profile")
	flag.IntVar(&opt.Repeat, "repeat", 10, "measured warm passes per profile")
	out := flag.String("out", "-", "JSON destination (- for stdout)")
	flag.Parse()
	if flag.NArg() != 0 || *out == "" {
		return errors.New("expected flags and a nonempty -out path, see -h")
	}
	if opt.Rows <= stats.PageSize || opt.Rows > 1000000 {
		return fmt.Errorf("-rows must be between %d and 1000000", stats.PageSize+1)
	}
	if opt.Rounds < 1 || opt.Repeat < 1 || opt.Warmup < 0 {
		return errors.New("-rounds and -repeat must be positive, -warmup must be nonnegative")
	}
	if opt.Warmup >= math.MaxInt-opt.Repeat {
		return errors.New("too many passes")
	}
	report, err := benchmark(opt)
	if err != nil {
		return err
	}
	return writeReport(*out, report)
}

func benchmark(opt options) (result report, err error) {
	exe, err := os.Executable()
	if err != nil {
		return result, err
	}
	root, err := os.MkdirTemp("", "relayouter-history-*")
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(root)) }()
	seed := filepath.Join(root, "seed")
	hash, err := writeFixture(seed, opt.Rows)
	if err != nil {
		return result, err
	}
	cases := scenarios(opt.Rows, time.Now().UTC())
	result = newReport(opt, hash, cases)
	result.ExecutableHash, err = executableHash(exe)
	if err != nil {
		return result, err
	}
	order := [2]string{relayouter, magpie}
	for round := range opt.Rounds {
		result.Order = append(result.Order, order)
		for _, withChart := range []bool{false, true} {
			for _, engine := range order {
				job := task{Engine: engine, WithChart: withChart, Warmup: opt.Warmup, Repeat: opt.Repeat, Cases: cases}
				raw, err := runTrial(exe, root, seed, job)
				if err != nil {
					return result, fmt.Errorf("round %d %s chart=%t: %w", round+1, engine, withChart, err)
				}
				result.add(job, raw)
			}
		}
		order[0], order[1] = order[1], order[0]
	}
	return result, nil
}

// Separate processes also isolate Magpie's package-level caches and the
// lifetime of background work. No engine can reuse the other's cache files.
func runTrial(exe, root, seed string, job task) (trial, error) {
	var raw trial
	dir, err := os.MkdirTemp(root, job.Engine+"-*")
	if err != nil {
		return raw, err
	}
	if err := os.CopyFS(dir, os.DirFS(seed)); err != nil {
		return raw, err
	}
	raw, err = runWorker(exe, dir, job)
	if err != nil {
		return raw, err
	}
	if job.WithChart {
		// Restart both engines with just their own on-disk state. The worker
		// refreshes before reading exactly as it did with the empty profile.
		restart, err := runWorker(exe, dir, task{Engine: job.Engine, WithChart: true, Cases: job.Cases[:1]})
		if err != nil {
			return raw, fmt.Errorf("restart: %w", err)
		}
		raw.Restart = restart.timeToFirst()
	}
	return raw, os.RemoveAll(dir)
}

func runWorker(exe, dir string, job task) (trial, error) {
	var raw trial
	b, err := json.Marshal(job)
	if err != nil {
		return raw, err
	}
	cmd := exec.Command(exe, "worker")
	cmd.Dir = dir
	cmd.Env = environment(dir)
	cmd.Stdin = bytes.NewReader(b)
	cmd.Stderr = os.Stderr
	reply, err := cmd.Output()
	if err != nil {
		return raw, err
	}
	if err := json.Unmarshal(reply, &raw); err != nil {
		return raw, err
	}
	return raw, nil
}

// Allow-list the worker environment before package initialization.
func environment(dir string) []string {
	env := []string{
		"TZ=UTC", "MAGPIE_NO_KEYCHAIN=1", "MAGPIE_NO_ACCOUNTS=1", "MAGPIE_NO_STATS=1",
		"MAGPIE_NO_INSTALL=1", "MAGPIE_NO_SHORTCUT=1", "MAGPIE_PARTNERS=off",
		"DO_NOT_TRACK=1", "OTEL_SDK_DISABLED=true",
		"CODEX_HOME=" + filepath.Join(dir, ".codex"),
		"CLAUDE_CONFIG_DIR=" + filepath.Join(dir, ".claude"),
	}
	for _, name := range []string{"SystemRoot", "WINDIR", "GOMAXPROCS", "GOGC", "GOMEMLIMIT"} {
		if value := os.Getenv(name); value != "" {
			env = append(env, name+"="+value)
		}
	}
	for _, name := range []string{
		"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "ProgramData", "PUBLIC",
		"XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR",
		"TMPDIR", "TMP", "TEMP",
	} {
		env = append(env, name+"="+dir)
	}
	return env
}

func writeReport(path string, r report) error {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if path == "-" {
		_, err = os.Stdout.Write(b)
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".history-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
