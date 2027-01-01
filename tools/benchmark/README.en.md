[← Developer guide](../../docs/DEVELOPMENT.en.md) · [简体中文](README.md)

# Windows desktop benchmarks

The [benchmark summary](../../docs/PERFORMANCE.en.md) uses [three rounds of development measurements](../../benchmarks/development/2027-01-01/README.md). Use Quick to check the environment, Startup for a direct launch, EarlyTray to open as soon as the gateway is ready, Standard for memory and restore, and Soak for extended tray residency.

On Windows x64 and ARM64 the suite records memory, CPU, GPU memory, and window response for Relayouter and Magpie in default and lightweight modes. The request list rendering test runs only in Relayouter.

## Run

Use PowerShell 7.4 or later, [the project’s Go version](../../go.mod), an authenticated GitHub CLI, WebView2, and Windows with `PROCESS_MEMORY_COUNTERS_EX2` support. Run from the repository root. Leave the benchmark windows alone during the test.

```powershell
./tools/benchmark/run.ps1
./tools/benchmark/run.ps1 -Mode Startup -ObserveContent
./tools/benchmark/run.ps1 -Mode Startup -Rows 100000 -ObserveContent
./tools/benchmark/run.ps1 -Mode EarlyTray -ObserveContent
./tools/benchmark/run.ps1 -Mode Standard
./tools/benchmark/run.ps1 -Mode Standard -ObserveContent
./tools/benchmark/run.ps1 -Mode Standard -Rows 100000 -Executable ./dist/Relayouter.exe
./tools/benchmark/run.ps1 -Mode Soak -Hours 8
```

| Mode | Rounds per configuration | Tray | Open | Back in tray | Reopen |
| --- | ---: | ---: | ---: | ---: | ---: |
| Quick (default) | 1 | 10 s | 5 s | 5 s | 5 s |
| Standard | 3 | 75 s | 10 s | 70 s | 5 s |
| Soak | 1 | 8 hours each by default | — | — | — |

- **Quick** takes about two minutes. Both apps still hold rendering resources five seconds after closing.
- **Standard** takes about 25 minutes and rotates launch order. Relayouter keeps GPU resources for 20 seconds after the first close. Returning after 20 to 60 seconds can extend retention on the next quick close to at most 60 seconds. Magpie’s lightweight mode releases WebView2 after 30 to 60 seconds.
- **Soak** compares memory at 75 seconds and at the end. `-Hours` applies per configuration, so the default takes about 24 hours overall. It samples tray resources and checks gateway forwarding at the end.

The script builds Relayouter from source unless you pass an existing app with `-Executable`. Quick and Standard always build the offscreen UI and history tests from the current checkout. Reports flag a separately supplied desktop binary. Check the executable hashes and source revisions before comparing builds. The script downloads the matching Magpie architecture and version from `go.mod` and checks the release SHA-256, Go module version, gateway PID, and app version.

## Time to visible content

Both profiles require `-ObserveContent`, at least one row, and an unlocked, unobscured desktop with the default Simplified Chinese layout. Each rotates launch order for three rounds using fresh portable directories. OS, driver and file caches can still be warm. See `startup.md` and `results.json` for local diagnostics.

- **Startup** measures the window and gateway concurrently from just before creating the process. Relayouter opens directly and Magpie uses `gui usage` to open the same Usage section. Five seconds after visibility, the tool attempts a Requests tab click and starts a separate 2.5 s observation. It checks geometry, window ancestry, input class and job membership before sending messages directly to the test control. The system pointer stays in place. Missing calibration or a missing count match skips the click.
- **EarlyTray** posts a tray click as soon as the gateway and tray host are ready and samples for five seconds. Gateway, Event and LaunchReference start at process launch. Other columns start at the click. Default pages can differ. Quick and Standard allow additional time for preloading or resource disposal.

Startup counts all log rows in `-Rows`. They are spaced one second apart, ending one second before the run starts. `TodayRows` counts records for the current local date. Rerun if there are no records for today or if the run crosses midnight. Older data may lack this field.

Visible records the OS visibility flag, Response a reply to a null message, and FirstSample the first usable capture. Detail requires contrast in two consecutive interior samples and can include placeholders. Reference and Requests use the full-window rule below. If the first sample matches, the exact onset may have been earlier.

CountRegion uses the same pixel rule on today's request count in Relayouter and today's unpriced count in Magpie. All simulated requests are unpriced. FirstCount uses the same reference in both positions, at the final location and 42 logical pixels below it. The earlier match counts, including previews shifted down by a progress row. Each location independently requires two consecutive matches in both apps. RequestRegion tracks the first row's model and provider in Relayouter and the total in Magpie, where rows are below the fold. These regions assume a client size near 647 × 593 logical pixels. Layout changes, loading states and fixed labels can affect matches. The tool does no OCR and cannot verify the number, full data readiness or interactivity. A missing run suppresses that metric's median.

## Read the desktop results

Quick and Standard use a tray left click to open both main windows. Relayouter normally opens the quick panel. In these modes the tool only sends tray and close events to processes it launched. It checks the window about every 2 ms until it is visible, restored, and responsive to `WM_NULL`. Charts and screen refresh may finish later.

Visibility, response and content times start at the same tray event. Use `-ObserveContent` on an unlocked interactive desktop to estimate when content appears. The observer keeps the test window on top and samples its client rectangle from the composed desktop with a 16 ms timer for up to two seconds. It compares 80 × 60 samples in memory without saving images. Keep the window unobscured. Sampling and window placement can affect composition costs, so compare runs with the same setting.

The reference is the same window at the end of that phase. Excluding a 10% border, the observer looks for at least 32 adjacent horizontal or vertical pixel pairs with contrast of at least 48 in any color channel. It reports the end of the first of two consecutive samples matching at least 80% of those pairs within 20 levels per channel at both pixels. Frames must have the same dimensions and pass nine occlusion checks. Small overlays can escape detection. Readback and scheduling affect the actual sample interval. Animation, occlusion and driver behavior can prevent a match. This estimate cannot confirm data readiness. Missing or disabled measurements and fields absent in older archives appear as dashes.

`-Rows` sets the desktop history size, defaulting to 10,000. Each launch uses a fresh portable directory, identical records, a local mock, temporary user directories, and synthetic credentials. Updates, account discovery, and product analytics are off. The tool saves and restores the previous `magpie://` association that Magpie registers at startup. Forcibly terminating the tool can interrupt restoration.

Each trial points both `ALLUSERSPROFILE` and `ProgramData` to its own temporary directory. Results label this setup with `IsolatedAllUsersProfile`. Earlier benchmarks omitted `ALLUSERSPROFILE`. This changed first paint and memory after hiding on the tested Intel GPU. Rerun both binaries with the same harness for comparisons. OS and driver caches are left intact.

Filter `samples.csv` by `app`, `round`, and `phase`. Rows are one second apart and `seconds` starts at the beginning of each phase.

| Phase | Start |
| --- | --- |
| `tray` | The gateway first returns the expected PID and version |
| `open` | The window first opens from the tray and can respond |
| `hidden` | The window hides after the close message |
| `restored` | The reopened window responds |

- Sum private working sets and private commit separately across the Windows Job, including WebView2 and index workers. These metrics overlap. Take the median of the last five samples in each phase, then the median across rounds.
- Cycle means integrate memory by the trapezoid rule within each phase using actual intervals, divided by total sampled time. Exclude gaps across phases. Peaks use the largest one-second sample. Cumulative job CPU seconds at the last sample include startup and exited processes. Compute each metric per run before taking the median.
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

- The [history benchmark](history/README.en.md) runs two independent suites with 10,000 rows in Quick and 100,000 in Standard. The main comparison requires both a page and model series, verifies row order and calls and tokens per model and bucket, and separates setup, restart, first sequence and repeat sequence. Magpie also prepares rankings. The diagnostics retain the original API timings. Both suites exclude UI rendering.
- After desktop sampling, the script sends JSON and SSE requests at concurrency levels 1, 8, and 32. After warmup, each group sends 32 requests in Quick or 128 in other modes. The mock responds immediately. The tool checks every response and records time to first byte, total time, and throughput.

## Review and archive

Each run gets a directory under `dist/benchmark/`. Both desktop reports share `benchmark-memory.png`. Read `diagnostics.md` for API results or inspect the raw files.

| File | Contents |
| --- | --- |
| `results.json` | Executable versions and raw measurements per round for this mode |
| `startup.md` | Window and content milestones in Startup or EarlyTray |
| `samples.csv` | Desktop readings in time order |
| `ui.json` | Relayouter UI actions and scroll samples |
| `history.json` | Query samples and validation results for both APIs |

Development measurements live separately from version archives. The [sample notes](../../benchmarks/development/2027-01-01/README.md) show how to regenerate reports from JSON.

Build Relayouter and the pagination benchmark from the same clean commit. After reviewing Standard results, archive them with `report.ps1 -InputFile <run>/results.json -Publish`. You can also include `-Publish` when starting a run.

```powershell
./tools/benchmark/run.ps1 -Mode Standard -Publish
./tools/benchmark/report.ps1 -InputFile ./benchmarks/0.1.0/results.json
```

The first command writes three JSON files and the API details to `benchmarks/<version>/`. The bilingual reports and chart stay in the run directory. Publishing the same version again replaces its archived data. The second command regenerates reports under `dist/benchmark/0.1.0-preview/`.

[Windows Benchmark](../../.github/workflows/benchmark.yml) runs Quick on main-branch changes to Go code, dependencies, or test tools. Standard is available manually. Cloud results stay available for 14 days and are best compared within a run.
