[← User guide](README.en.md) · [简体中文](PERFORMANCE.md)

# Relayouter and Magpie benchmarks

On this Windows x64 machine, the Usage count first matched its final appearance after **0.58 seconds** in Relayouter and 1.30 seconds in default Magpie with 10,000 synthetic requests. Across a full tray, open, hide and reopen cycle, Relayouter averaged **53.1 MiB** of private working set, about 39% less than default Magpie.

Relayouter’s local index helps when paging through history and filtering requests. With a fresh profile and 100,000 records, Magpie returned the first complete list and chart sooner. Magpie lightweight had the smallest private working set 70 seconds after hiding the window.

These measurements are from a January 1, 2027 development build of Relayouter 0.1.0 based on `295fab8` with local changes. They predate the subsequent regression fixes. The comparison used the official Windows x64 release of Magpie v0.1.8124 with the same gateway version. Figures are medians across three rounds unless otherwise noted.

## Time to visible usage data

| Action and endpoint (ms) | Relayouter | Magpie default | Magpie lightweight |
| --- | ---: | ---: | ---: |
| Launch to first count match, 10,000 rows | **577.1** | 1,302.6 | 1,273.7 |
| Launch to count at its final position, 10,000 rows | 667.8 | 1,302.6 | 1,273.7 |
| Launch to first count match, 100,000 rows | **1,030.2** | 1,378.4 | 1,351.8 |
| Launch to count at its final position, 100,000 rows | 2,152.0 | 1,378.4 | 1,351.8 |
| Requests click to page match, 10,000 rows | **32.8** | 216.5 | 216.8 |
| Requests click to page match, 100,000 rows | **31.0** | 244.4 | 241.3 |

The launch clock starts just before process creation. Both apps open Usage, with Magpie launched via `gui usage`. The row count describes the entire log. The dashboard shows the subset for today. The start time, local time zone (UTC+8) and one-row-per-second spacing imply 52,530 rows for today in the 100,000-row run. All synthetic requests are unpriced, so the observer can use today's request count in Relayouter and today's unpriced count in Magpie.

**The preview can appear while the index is still building.** A progress row moves the count down by 42 logical pixels in Relayouter. For both apps, the observer checks the final location and the shifted location against the same end-of-phase count region. It records the end of the first of two consecutive matching samples at either location. With 100,000 records, Relayouter showed a preview at about 1.03 seconds and the count reached its final position at about 2.15 seconds.

Five seconds after the window becomes visible, the tool clicks Requests and starts a separate clock. It checks when the main features of that page appear. Relayouter shows individual rows above the fold. Magpie shows statistics and trends first, with the rows below the fold. This measures a page transition. It cannot establish when the same individual record appears in both apps. Pixel matching cannot verify text, data completeness or interactivity.

## Opening and restoring from the tray

| Time from tray click (ms) | Relayouter | Magpie default | Magpie lightweight |
| --- | ---: | ---: | ---: |
| Open as soon as ready, page match | **308.8** | 778.2 | 795.5 |
| Open after 75 s, message response | 19.8 | 10.2 | 435.7 |
| Open after 75 s, page match | **178.5** | 245.3 | 698.6 |
| Reopen after 70 s, page match | 28.9 | 42.4 | 650.5 |

These tests use 10,000 records and map a left click to the main window, skipping Relayouter’s default quick panel. Each app opens its own default page, Usage in Relayouter and Agents in Magpie on this machine. The early click waits for the gateway and tray host. The other measurements come from the same standard cycle.

A window can respond to messages while the page is still loading. After 75 seconds in the tray, default Magpie replied sooner and Relayouter had a shorter median time to a page match. Relayouter took 178.5, 153.5 and 387.2 ms across the three rounds. In the third round, default Magpie was faster at 248.0 ms. A restored window may initially show the previous frame. Three rounds cannot establish how often users will encounter stalls.

## Memory and CPU

| Process tree memory (MiB) | Relayouter | Magpie default | Magpie lightweight |
| --- | ---: | ---: | ---: |
| Tray after 75 s | 27.3 | 69.2 | 30.8 |
| Open after 10 s | 122.0 | 130.6 | 194.0 |
| Hidden after 70 s | 45.3 | 56.8 | **31.1** |
| Reopened after 5 s | 98.1 | 124.0 | 193.5 |
| Mean private working set | **53.1** | 87.4 | 88.9 |
| Mean private commit | 130.7 | 297.2 | 238.7 |

The first four rows show private working set across the entire process tree, including WebView2 and index workers. After gateway readiness, each run spent 75 seconds in the tray, 10 seconds open, 70 seconds hidden and 5 seconds reopened. We sampled once per second, taking the median of the last five readings in each phase. Cycle means weight actual sample intervals within each phase and exclude gaps. Private commit also includes nonresident memory and overlaps with working set. The 70-second interval covers resource release and one restore. It cannot establish trends over hours.

Through the end of the restore phase, Relayouter used **2.38 CPU seconds** across its process tree. Default and lightweight Magpie used 6.86 and 10.66 CPU seconds respectively. Totals include workers that already exited.

## Indexing, paging and filtering 100,000 requests

| Request list and model chart (ms) | Relayouter | Magpie |
| --- | ---: | ---: |
| First page and chart, fresh profile | 1,768.75 | **589.55** |
| First read after restart, existing profile | **83.44** | 182.32 |
| First jump to page 801 | 1.74 | 259.49 |
| First filter for failed attempts | 35.76 | 219.71 |
| All six actions, fresh profile | 1,845.49 | 1,579.11 |
| All six actions, warm median | **3.56** | 55.98 |
| All six actions, warm p95 | 5.00 | 60.01 |

This separate test times the Go APIs through return. It checks the same row order, totals and time buckets by model, with 100 rows per page. The first step includes log reading, initialization, indexing and the query. A restart uses a new process with the same version and directory. An upgrade that changes the index format needs a rebuild on first use, so the restart time does not apply. Process creation and drawing are outside the timer. Magpie also generates rankings. Relayouter keeps the current chart when only the page changes.

The sequence opens the first page, jumps to page 801, filters by provider, adds a model filter, selects requests with a failed attempt, then opens page 41 of the combined filter. Each round includes the initial pass, one extra warmup and 10 measured repeats. The warm median and p95 pool all 30 measured repeats across three rounds. The sequence reuses four chart selections. Workloads that rotate through many filters may see fewer cache hits.

**A separate UI regression test** used Relayouter’s 660 × 600 offscreen software canvas. Jumping to page 801 took a median of 3.8 ms and scrolling one row took 1.2 ms. These times exclude desktop composition and monitor refresh. The desktop runs above used GPU rendering.

## Test conditions and evidence

- Windows 10.0.26300 x64, Intel Core Ultra 9 285H, 192 DPI. Relayouter used Go 1.27.5 and Magpie used Go 1.26.12. Launch order rotated across three configurations. Each launch used a fresh portable directory and a local mock provider. OS and driver caches were left intact.
- During screen sampling the test window stayed on top. The timer targeted 16 ms intervals. Each direct launch produced about 200 valid full-window samples in the five seconds after visibility. Sampling and occlusion limit precision. Differences of a few milliseconds are inconclusive.
- This run set both `ALLUSERSPROFILE` and `ProgramData` to the trial directory. Omitting the former in the earlier harness affected first-frame latency and memory after hiding on this Intel GPU. The previous archive also stopped window timing at the system message reply. Use the same harness for both builds when comparing versions.

<!-- github-only -->
[Samples and verification](../benchmarks/development/2027-01-01/README.md) · [Desktop methodology](../tools/benchmark/README.en.md) · [History methodology](../tools/benchmark/history/README.en.md) · [Earlier 0.1.0 archive](../benchmarks/0.1.0/)
<!-- /github-only -->
