// Command benchmark compares isolated Windows desktop releases built on the
// same Magpie version. run.ps1 selects and verifies the upstream release.
package main

import (
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

type executable struct {
	path                      string
	Bytes                     int64
	SHA256, GoVersion, Commit string
	Modified                  bool
}

type report struct {
	AppVersion, Kernel, Arch, Windows, CPU string
	LogicalCPUs                            int
	Started                                time.Time
	Mode                                   string
	ObserveContent                         bool
	IsolatedAllUsersProfile                bool
	ExternalDesktop                        bool `json:",omitempty"`
	Seconds, Rows, Rounds                  int
	TodayRows                              int `json:",omitempty"`
	Relayouter, Magpie                     executable
	Runs                                   []trial
}

type trial struct {
	App     string
	Round   int
	ReadyMS float64
	Samples []sample
	Window  *windowRun  `json:",omitempty"`
	Startup *startupRun `json:",omitempty"`
	Gateway []gatewayResult
}

func inspect(path, kernel string, relay bool) (executable, error) {
	var binary executable
	info, err := buildinfo.ReadFile(path)
	if err != nil {
		return binary, err
	}
	const engine = "github.com/yetone/magpie"
	expected := engine
	version := info.Main.Version
	if relay {
		expected += "/relayouter"
		version = ""
		for _, dep := range info.Deps {
			if dep.Path == engine {
				version = dep.Version
			}
		}
	}
	if info.Path != expected || version != kernel {
		return binary, fmt.Errorf("expected %s using %s, got %s using %s", expected, kernel, info.Path, version)
	}
	binary.GoVersion = info.GoVersion
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			binary.Commit = setting.Value
		case "vcs.modified":
			binary.Modified = setting.Value == "true"
		case "GOARCH":
			if setting.Value != runtime.GOARCH {
				return binary, fmt.Errorf("expected native %s, got %s", runtime.GOARCH, setting.Value)
			}
		}
	}
	file, err := os.Open(path)
	if err != nil {
		return binary, err
	}
	defer file.Close()
	hash := sha256.New()
	binary.Bytes, err = io.Copy(hash, file)
	binary.SHA256 = fmt.Sprintf("%x", hash.Sum(nil))
	binary.path = path
	return binary, err
}

func (d *desktop) ready(ctx context.Context, base, app string, r *report) error {
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 500 * time.Millisecond,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := d.alive(); err != nil {
			return err
		}
		res, err := client.Get(base + "/")
		if err != nil {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		var status struct {
			PID                                  uint32
			Name, Version, Client, ClientVersion string
			Window                               bool
		}
		err = json.NewDecoder(res.Body).Decode(&status)
		res.Body.Close()
		// Official Magpie binaries omit the module tag's leading v.
		if err != nil || res.StatusCode != 200 || status.PID != d.pid || status.Name != "magpie" || !status.Window || "v"+strings.TrimPrefix(status.Version, "v") != r.Kernel {
			return fmt.Errorf("unexpected gateway on %s: PID %d (want %d), kernel %s, window %t, HTTP %d", base, status.PID, d.pid, status.Version, status.Window, res.StatusCode)
		}
		if (app == "relayouter" && (status.Client != "Relayouter" || status.ClientVersion != r.AppVersion)) || (app != "relayouter" && status.Client == "Relayouter") {
			return fmt.Errorf("unexpected client %s %s", status.Client, status.ClientVersion)
		}
		return nil
	}
	return errors.New("gateway readiness timed out")
}

func (r *report) measure(ctx context.Context, t *trial, requests int) (err error) {
	root, err := os.MkdirTemp("", "relay-bench-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, cleanup(root)) }()
	provider := newProvider()
	defer provider.Close()
	binary := r.Magpie
	if t.App == "relayouter" {
		binary = r.Relayouter
	}
	exe, err := prepare(root, t.App, binary, provider.URL, r)
	if err != nil {
		return err
	}
	var scheme schemeState
	if t.App != "relayouter" {
		scheme, err = saveScheme(exe)
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, scheme.restore()) }()
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	addr := listener.Addr().String()
	env := environment(root, addr)
	if err = listener.Close(); err != nil {
		return err
	}

	class := "WailsWebviewWindow"
	var args []string
	if t.App == "relayouter" {
		class = "MyGoWindow"
	} else if r.Mode == "Startup" {
		// A pristine Magpie profile would otherwise open Agents.
		args = []string{"gui", "usage"}
	}
	start := time.Now()
	counter := readCounter(gatewayCounter)
	d, err := launch(exe, env, args...)
	if err != nil {
		return err
	}
	defer d.close()
	base := "http://" + addr
	if r.startupMode() {
		return r.measureStartup(ctx, d, t, class, base, counter, scheme)
	}
	if err = d.ready(ctx, base, t.App, r); err != nil {
		return err
	}
	ready := time.Now()
	t.ReadyMS = float64(ready.Sub(start).Microseconds()) / 1000
	fmt.Printf("gateway %.1f ms, sampling for %ds\n", t.ReadyMS, r.Seconds)
	if err = scheme.restore(); err != nil {
		return err
	}
	t.Samples, err = d.samplePhase(ctx, class, false, ready, r.Seconds)
	if err != nil {
		return err
	}
	if r.Mode != "Soak" {
		t.Window = new(windowRun)
		if err := d.windowCycle(ctx, class, r.Mode, r.ObserveContent, t.Window); err != nil {
			return err
		}
	}
	if err = d.ready(ctx, base, t.App, r); err != nil {
		return err
	}
	t.Gateway, err = measureGateway(base, requests)
	if err != nil {
		return err
	}
	return d.alive()
}

func (d *desktop) samplePhase(ctx context.Context, class string, visible bool, start time.Time, seconds int) ([]sample, error) {
	samples := make([]sample, 0, seconds+1)
	for i := 0; i <= seconds; i++ {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Until(start.Add(time.Duration(i) * time.Second))):
		}
		if (d.find(0, class, true) != 0) != visible {
			return nil, fmt.Errorf("unexpected %s visibility at second %d, expected visible=%t", class, i, visible)
		}
		s, err := d.snapshot(start)
		// A renderer may exit between listing the job and querying its memory.
		for retry := 0; err != nil && retry < 3; retry++ {
			time.Sleep(20 * time.Millisecond)
			s, err = d.snapshot(start)
		}
		if err != nil {
			return nil, err
		}
		samples = append(samples, s)
	}
	last := samples[len(samples)-1]
	fmt.Printf("  after %ds: %.1f MiB private working set, %d processes\n", seconds, float64(last.PrivateWS)/(1<<20), last.Processes)
	return samples, nil
}

func (r *report) writeSamples(path string) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	writer := csv.NewWriter(file)
	writer.Write([]string{"round", "app", "phase", "seconds", "private_ws_bytes", "private_bytes", "working_set_bytes", "processes", "cpu_100ns", "read_bytes", "write_bytes", "gpu_dedicated_bytes", "gpu_shared_bytes"})
	optional := func(value *uint64) string {
		if value == nil {
			return ""
		}
		return fmt.Sprint(*value)
	}
	for _, trial := range r.Runs {
		write := func(phase string, samples []sample) {
			for _, s := range samples {
				writer.Write([]string{fmt.Sprint(trial.Round), trial.App, phase, fmt.Sprint(s.Seconds), fmt.Sprint(s.PrivateWS), fmt.Sprint(s.PrivateBytes),
					fmt.Sprint(s.WorkingSet), fmt.Sprint(s.Processes), fmt.Sprint(s.CPU100ns), fmt.Sprint(s.ReadBytes), fmt.Sprint(s.WriteBytes),
					optional(s.GPUDedicatedBytes), optional(s.GPUSharedBytes)})
			}
		}
		write("tray", trial.Samples)
		if w := trial.Window; w != nil {
			write("open", w.Open)
			write("hidden", w.Hidden)
			write("restored", w.Restored)
		}
	}
	writer.Flush()
	return errors.Join(writer.Error(), file.Close())
}

func run() error {
	var r report
	flag.StringVar(&r.Mode, "mode", "Quick", "test profile")
	flag.BoolVar(&r.ObserveContent, "observe-content", false, "keep the test window on top and sample its visible area")
	flag.BoolVar(&r.ExternalDesktop, "external-desktop", false, "desktop executable supplied separately from the UI and history builds")
	flag.StringVar(&r.AppVersion, "version", "", "Relayouter release")
	flag.StringVar(&r.Kernel, "kernel", "", "Magpie module version")
	flag.IntVar(&r.Rows, "rows", 10000, "synthetic ledger entries")
	flag.IntVar(&r.Rounds, "rounds", 1, "complete rotations")
	flag.IntVar(&r.Seconds, "seconds", 10, "time in tray per client")
	requests := flag.Int("requests", 32, "requests per load")
	relay := flag.String("relayouter", "", "Relayouter binary")
	magpie := flag.String("magpie", "", "Magpie binary")
	digest := flag.String("sha256", "", "expected Magpie SHA-256")
	output := flag.String("out", "", "new JSON file")
	flag.Parse()
	if r.Rounds < 1 || r.Seconds < 5 || r.Rows < 0 || *requests < 1 || r.Kernel == "" || r.AppVersion == "" || *output == "" {
		return errors.New("invalid benchmark parameters")
	}

	if r.startupMode() && (!r.ObserveContent || r.Rows < 1) {
		return errors.New("startup runs require -observe-content and a populated ledger")
	}
	r.Started = time.Now().UTC().Truncate(time.Second)
	if r.Mode == "Startup" {
		r.TodayRows = startupTodayRows(r.Rows, r.Started, time.Now())
		if r.TodayRows == 0 {
			return errors.New("no fixture rows for today, rerun Startup after local midnight")
		}
	}
	r.IsolatedAllUsersProfile = true
	r.Arch = runtime.GOARCH
	r.LogicalCPUs = runtime.NumCPU()
	v := windows.RtlGetVersion()
	r.Windows = fmt.Sprintf("%d.%d.%d", v.MajorVersion, v.MinorVersion, v.BuildNumber)
	cpu, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\CentralProcessor\0`, registry.QUERY_VALUE)
	if err != nil {
		return err
	}
	r.CPU, _, err = cpu.GetStringValue("ProcessorNameString")
	cpu.Close()
	if err != nil {
		return err
	}
	r.Magpie, err = inspect(*magpie, r.Kernel, false)
	if err != nil {
		return err
	}
	if r.Magpie.SHA256 != *digest {
		return errors.New("upstream release hash mismatch")
	}
	r.Relayouter, err = inspect(*relay, r.Kernel, true)
	if err != nil {
		return err
	}

	lock, err := windows.CreateMutex(nil, false, windows.StringToUTF16Ptr("RelayouterBenchmark"))
	if lock != 0 {
		defer windows.CloseHandle(lock)
	}
	if err != nil {
		return fmt.Errorf("benchmark already running or unavailable: %w", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	apps := []string{"magpie", "light", "relayouter"}
	for round := range r.Rounds {
		for i := range apps {
			t := trial{App: apps[(i+round)%len(apps)], Round: round + 1}
			fmt.Printf("Round %d, %s: ", t.Round, t.App)
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := r.measure(ctx, &t, *requests); err != nil {
				return fmt.Errorf("%s: %w", t.App, err)
			}
			if r.Mode == "Startup" && !sameStartupDay(r.Started, time.Now()) {
				return errors.New("local day changed during Startup, rerun to compare the same daily counts")
			}
			r.Runs = append(r.Runs, t)
		}
	}
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(*output), 0755); err != nil {
		return err
	}
	if !r.startupMode() {
		if err := r.writeSamples(filepath.Join(filepath.Dir(*output), "samples.csv")); err != nil {
			return err
		}
	}
	file, err := os.OpenFile(*output, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	_, err = file.Write(append(data, '\n'))
	return errors.Join(err, file.Close())
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
