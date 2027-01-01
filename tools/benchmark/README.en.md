[← Developer guide](../../docs/DEVELOPMENT.en.md) · [简体中文](README.md)

# Windows desktop benchmarks

See [Benchmarks](../../docs/PERFORMANCE.en.md) for the latest archived results. Run Quick to check the environment, Standard to compare the three configurations, or Soak to measure tray memory over an extended period.

On Windows x64 and ARM64 the suite records memory, CPU, GPU memory, and window response for Relayouter and Magpie in default and lightweight modes. The request list rendering test runs only in Relayouter.

## Run

Use PowerShell 7.4 or later, [the project’s Go version](../../go.mod), an authenticated GitHub CLI, WebView2, and Windows with `PROCESS_MEMORY_COUNTERS_EX2` support. Run from the repository root. Leave the benchmark windows alone during the test.

```powershell
./tools/benchmark/run.ps1
./tools/benchmark/run.ps1 -Mode Standard
./tools/benchmark/run.ps1 -Mode Standard -Rows 100000 -Executable ./dist/Relayouter.exe
./tools/benchmark/run.ps1 -Mode Soak -Hours 8
```

| Mode | Rounds per configuration | Tray | Open | Back in tray | Reopen |
| --- | ---: | ---: | ---: | ---: | ---: |
| Quick (default) | 1 | 10 s | 5 s | 5 s | 5 s |
| Standard | 3 | 75 s | 10 s | 70 s | 5 s |
| Soak | 1 | 8 hours each by default | — | — | — |

- **Quick** takes about two minutes. Both apps still hold rendering resources five seconds after closing.
- **Standard** takes about 25 minutes and rotates launch order. Relayouter frees rendering resources after 20 seconds. Magpie’s lightweight mode releases WebView2 after 30 to 60 seconds.
- **Soak** compares memory at 75 seconds and at the end. `-Hours` applies per configuration, so the default takes about 24 hours overall. It samples tray resources and checks gateway forwarding at the end.

The script builds Relayouter from source unless you pass an existing app with `-Executable`. It downloads the matching Magpie architecture and version from `go.mod` and checks the release SHA-256, Go module version, gateway PID, and app version.

## Read the desktop results

Both apps open the main window on a tray left click in this test. Relayouter normally opens the quick panel. The tool only sends tray and close events to processes it launched. It checks the window about every 2 ms until it is visible, restored, and responsive to `WM_NULL`. Charts and screen refresh may finish later.

`-Rows` sets the desktop history size, defaulting to 10,000. Each launch uses a fresh portable directory, identical records, a local mock, temporary user directories, and synthetic credentials. Updates, account discovery, and product analytics are off. The tool saves and restores the previous `magpie://` association that Magpie registers at startup.

Filter `samples.csv` by `app`, `round`, and `phase`. Rows are one second apart and `seconds` starts at the beginning of each phase.

| Phase | Start |
| --- | --- |
| `tray` | The gateway first returns the expected PID and version |
| `open` | The window first opens from the tray and can respond |
| `hidden` | The window hides after the close message |
| `restored` | The reopened window responds |

- Memory sums private working sets in the Windows Job, including WebView2 and index workers. Take the median of the last five samples in each phase, then the median across rounds.
- CPU divides the process tree’s increase in CPU time by elapsed time and logical processor count. This includes background indexing.
- GPU memory comes from Windows `GPU Process Memory` counters by process and adapter. Shared resources can count multiple times. Missing readings appear as empty CSV cells and dashes in the report. GPU memory is separate from private working set.

## Request list rendering

Quick and Standard also run the [Relayouter UI test](../../internal/desktop/bench_ui_test.go). It indexes 100,000 synthetic requests, opens the overview, switches to requests, pages to page 2, jumps to 801, filters failures, and scrolls down 20 rows. After one warmup, ten rounds check page number, order, and visible records.

MyGo draws on a 660 × 600 software canvas. Timing starts at the click or scroll event and ends when the target records are drawn. Paging and filtering include SQLite reads. The test uses its own message channel and excludes Windows composition and display refresh. Run it separately with the following commands.

```powershell
$previousUI = $env:RELAYOUTER_BENCH_UI
try {
    $env:RELAYOUTER_BENCH_UI = Join-Path $PWD 'dist/benchmark/ui-only/ui.json'
    go test -trimpath -tags nogui -count=1 -run '^TestRelayouterBenchUI$' ./internal/desktop
} finally {
    $env:RELAYOUTER_BENCH_UI = $previousUI
}
```

## API checks

- The [pagination benchmark](history/README.en.md) calls both Go APIs with 10,000 rows in Quick and 100,000 in Standard. First load includes opening and indexing. Magpie also prepares chart data and rankings.
- After desktop sampling, the script sends JSON and SSE requests at concurrency levels 1, 8, and 32. After warmup, each group sends 32 requests in Quick or 128 in other modes. The mock responds immediately. The tool checks every response and records time to first byte, total time, and throughput.

## Review and archive

Each run gets a directory under `dist/benchmark/`. Both desktop reports share `benchmark-memory.png`. Read `diagnostics.md` for API results or inspect the raw files.

| File | Contents |
| --- | --- |
| `results.json` | Versions, phase samples, window response, and gateway tests |
| `samples.csv` | Desktop readings in time order |
| `ui.json` | Relayouter UI actions and scroll samples |
| `history.json` | Query samples and validation results for both APIs |

Build Relayouter and the pagination benchmark from the same clean commit. After reviewing Standard results, archive them with `report.ps1 -InputFile <run>/results.json -Publish`. You can also include `-Publish` when starting a run.

```powershell
./tools/benchmark/run.ps1 -Mode Standard -Publish
./tools/benchmark/report.ps1 -InputFile ./benchmarks/0.1.0/results.json
```

The first command writes three JSON files and the API details to `benchmarks/<version>/`. The bilingual reports and chart stay in the run directory. Publishing the same version again replaces its archived data. The second command regenerates reports under `dist/benchmark/0.1.0-preview/`.

[Windows Benchmark](../../.github/workflows/benchmark.yml) runs Quick on main-branch changes to Go code, dependencies, or test tools. Standard is available manually. Cloud results stay available for 14 days and are best compared within a run.
