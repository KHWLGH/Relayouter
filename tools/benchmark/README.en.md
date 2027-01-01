[← Development](../../docs/DEVELOPMENT.en.md) · [简体中文](README.md)

# Windows desktop benchmarks

[0.1.0 raw data](../../benchmarks/0.1.0/README.md) · [Performance results](../../docs/PERFORMANCE.en.md) · [History API methodology](history/README.en.md)

Compare Relayouter with Magpie in default and lightweight modes. Use `Startup` for direct launches, `EarlyTray` for the first tray click, and `Standard` for memory and recovery. Window response, screen matches, API calls, and offscreen rendering use separate clocks. Their durations cannot be added together.

## Run

Use an interactive Windows x64 or ARM64 desktop with PowerShell 7.4+, the [project's Go version](../../go.mod), authenticated GitHub CLI, and WebView2. Memory sampling requires Windows support for `PROCESS_MEMORY_COUNTERS_EX2`. Run the desired commands from the repository root.

```powershell
./tools/benchmark/run.ps1 -Mode Quick
./tools/benchmark/run.ps1 -Mode Standard -ObserveContent
./tools/benchmark/run.ps1 -Mode Startup -ObserveContent -Rows 10000
./tools/benchmark/run.ps1 -Mode Startup -ObserveContent -Rows 100000
./tools/benchmark/run.ps1 -Mode EarlyTray -ObserveContent
./tools/benchmark/run.ps1 -Mode Soak -Hours 8
```

| Mode | Runs per configuration | Each run |
| --- | ---: | --- |
| `Quick` (default) | 1 | Tray 10 s → open 5 s → hidden 5 s → reopen 5 s. Use this to check the environment |
| `Standard` | 3 | Tray 75 s → open 10 s → hidden 70 s → reopen 5 s |
| `Startup` | 3 | Open Usage directly, attempt to switch to Requests after 5 s of visibility, then observe for 2.5 s |
| `EarlyTray` | 3 | Click as soon as the gateway and tray host are ready, then observe for 5 s of visibility |
| `Soak` | 1 | Stay in the tray for `-Hours` per configuration, 8 hours by default, running all three sequentially |

Launch order rotates each round. `-Rows` sets the desktop log size, defaulting to 10,000. Records are one second apart, ending one second before the overall test starts. Each process group gets a separate portable directory, the same synthetic records, mock credentials, and a local provider. The environment allowlist points `ALLUSERSPROFILE` and `ProgramData` to the same temporary folder. Automatic updates, account discovery, and analytics are disabled. OS, file, and GPU driver caches may be warm.

The script builds Relayouter by default, downloads Magpie for the same architecture at the version in `go.mod`, and checks the upstream release SHA-256, module version, gateway PID, and client version. `-Executable` selects the desktop and gateway binary only. Quick and Standard still build the history and offscreen tests from the current checkout. Check the executable digests and source revisions before comparing builds.

Magpie temporarily registers `magpie://` on startup. Normal cleanup restores the previous association. Force-stopping the test may interrupt restoration.

## Time to visible content

Startup and EarlyTray require `-ObserveContent` and at least one log entry. Quick and Standard optionally observe the screen. Soak keeps the window hidden. Leave the desktop unlocked, use the default Simplified Chinese layout, and keep the test windows untouched and unobstructed. The tool places them on top and compares pixels from the composed desktop in memory. Window order and screen readback can affect timing. Compare runs using the same options.

- **Startup** measures from just before process creation. The gateway and window are observed independently. Relayouter launches directly and Magpie uses `gui usage`. `TodayRows` counts records for the current local day. Rerun if there are none or the day changes during the test. Requests has a separate clock starting at the posted click. The tool checks the count region, geometry, window hierarchy, input control, and process tree before posting. It leaves the pointer alone and reports skipped clicks.
- **EarlyTray** opens each client's default landing page. Content differs. `Gateway`, `Event`, and `LaunchReference` include launch time. Other columns start at the tray click.
- **Quick and Standard** set the tray left click to open the main window. Visibility, response, and content share one click timestamp. Reopening starts a new clock. The observer samples within the first two seconds after each click and uses a reference captured at the end of that phase. Reopening may initially show the previous view.

| Report fields | Observation |
| --- | --- |
| `Visible`, `Response` | OS visibility flag and a reply to `WM_NULL` from the window thread |
| `FirstSample`, `Detail` | First valid screen sample and first of two consecutive samples with sufficient interior contrast. Placeholders may qualify |
| `Reference`, `Requests` | First of two consecutive matches to the main features of the final frame after opening or switching tabs |
| `CountRegion`, `FirstCount` | The first checks the final count location. The second also checks 42 logical pixels lower in both apps and takes the earlier match, allowing previews below a progress row |
| `RequestRegion` | First row's model and provider in Relayouter, request total in Magpie. Magpie's rows are below the fold. These targets differ |

The Usage regions cover today's request count in Relayouter and today's unpriced count in Magpie. All synthetic requests are unpriced. The regions assume a client area of approximately 647 × 593 logical pixels. Pixel matching cannot verify the actual number, index completion, or interactivity. If the first sample matches, the content may already have been visible. A missing measurement in any run suppresses that metric's median.

The timer interval is 16 ms. Readbacks and scheduling affect the actual interval. Whole-window and region samples are scaled to 80 × 60, ignoring the outer 10%. Horizontal or vertical neighbors differing by at least 48 in any color channel form a feature pair. A reference needs at least 32 pairs. At least 80% of pairs must match within 20 per channel at both endpoints. Two consecutive matches at the same location give the first sample's completion time. Resized and visibly obstructed samples are rejected. Small overlays can escape the nine-point obstruction check.

## Read the desktop results

`samples.csv` records roughly one sample per second by `app`, `round`, and `phase`. The `seconds` clock resets each phase. `tray` starts when the gateway returns the expected PID and version, `open` and `restored` when the window responds, and `hidden` when closing has returned it to the tray.

- Sum private working set and private commit separately across processes in the Windows Job, including WebView2 and the indexer. These metrics overlap. Take the median of each phase's final five samples, then the median across runs. Soak compares seconds 71–75 with the last five samples.
- Integrate each phase using trapezoids over actual sample intervals. Divide by total sampled time, excluding gaps between phases. Peaks are sampled maxima for each run. Take medians across runs for both measures.
- Phase CPU usage divides the increase in Job CPU time by elapsed time and logical processor count. Cycle CPU seconds cover process creation through the last reopened sample, including exited child processes.
- `GPU Process Memory` counters sum usage across processes and adapters. Shared allocations may count more than once. Report GPU memory separately from process memory and leave missing samples blank.

Quick's five-second hide normally retains rendering resources. Relayouter releases GPU resources after the first 20-second hide and can extend the grace period to 60 seconds after recent switches. Magpie lightweight normally releases WebView2 after two consecutive hidden checks 30 seconds apart. Use Standard to test recovery after release.

## Request list rendering

Quick and Standard also run the [Relayouter offscreen test](../../internal/desktop/bench_ui_test.go). With 100,000 synthetic requests already indexed, switch from Usage to Requests, turn to page 2, jump to page 801, filter failed attempts, then scroll one row 20 times. One warmup precedes 10 measured passes. Checks cover page numbers, row order, and visible records.

MyGo Tester draws to a 660 × 600 software canvas. Timing covers input through drawing the target records, including index reads where needed. Desktop composition and display refresh are excluded. Only Relayouter runs this test. The desktop application retains GPU rendering.

## API checks

- The [history API test](history/README.en.md) uses a separate log with 10,000 entries for Quick and 100,000 for Standard. It checks matching rows, totals, and model trends and measures initial indexing, restart, and query sequences. Diagnostics also retain pagination timings.
- After desktop sampling, Quick, Standard, and Soak send JSON and SSE requests to the local gateway at concurrency 1, 8, and 32. Each load gets a warmup followed by 32 requests for Quick or 128 for the other two modes. The mock replies immediately. Throughput uses the median across rounds. First-byte and full-response percentiles pool requests across rounds.

## Review and archive

Each run has its own folder under `dist/benchmark/`. `results.json` holds desktop data. Startup and EarlyTray also write `startup.md`. Other modes produce `samples.csv`, bilingual reports, a memory chart, and `diagnostics.md`. Quick and Standard add `history.json` and `ui.json`.

To regenerate reports from the [0.1.0 archive](../../benchmarks/0.1.0/README.md), copy the launch samples to the preview folder. `startup.ps1` writes beside its input.

```powershell
$archive = './benchmarks/0.1.0'
$preview = './dist/benchmark/0.1.0-preview'
./tools/benchmark/report.ps1 -InputFile "$archive/results.json"
foreach ($name in 'startup-10000', 'startup-100000', 'early-tray', 'startup-100000-repeat') {
    [void][IO.Directory]::CreateDirectory("$preview/$name")
    Copy-Item -LiteralPath "$archive/$name/results.json" -Destination "$preview/$name/results.json"
    ./tools/benchmark/startup.ps1 -InputFile "$preview/$name/results.json"
}
```

For a new version, build the desktop and history tests from the same clean commit. After reviewing Standard results, `report.ps1 -InputFile <local-output>/results.json -Publish` writes three JSON files and API diagnostics to the version directory. **This replaces existing files for that version.** Archive launch tests separately. Use only the preview commands above to review the frozen 0.1.0 samples.

[Windows Benchmark](../../.github/workflows/benchmark.yml) runs Quick on pushes to matching paths on the main branch and offers Standard on manual dispatch. Windows x64 artifacts are retained for 14 days.
