[← User guide](README.en.md) · [简体中文](PERFORMANCE.md)

# Relayouter and Magpie benchmarks

We tested Relayouter 0.1.0 alongside Magpie v0.1.8124 in its default and lightweight modes on the same Windows x64 computer. Both apps use the same gateway version. All results are medians.

## Memory use in the tray and main window

Relayouter used 27.9 MiB when launched directly into the tray. Seventy seconds after opening and closing the main window, it held 159.1 MiB, compared with 56.0 MiB for Magpie in default mode and 31.6 MiB in lightweight mode.

| Measurement point | Relayouter | Magpie default | Magpie lightweight |
| --- | ---: | ---: | ---: |
| In the tray, 75 s after gateway readiness | 27.9 MiB | 68.4 MiB | 31.6 MiB |
| 10 s after first opening the main window | 219.0 MiB | 152.3 MiB | 214.3 MiB |
| 70 s after closing to the tray | 159.1 MiB | 56.0 MiB | 31.6 MiB |
| 5 s after reopening the main window | 235.3 MiB | 120.2 MiB | 210.9 MiB |

Relayouter initializes the renderer when the main window first opens. It releases rendering resources 20 seconds after the window closes and keeps the page, filters, and edits. Magpie’s lightweight mode releases WebView2 after about 30 to 60 seconds.

## Gateway startup and window response times

For all three configurations, a left click on the tray icon opened the main window. Timing stopped when the window was visible and responded to system messages. Charts and request data could still be loading. The test excluded the quick panel that Relayouter normally opens on a left click.

| Action | Relayouter | Magpie default | Magpie lightweight |
| --- | ---: | ---: | ---: |
| Process start to gateway readiness | 402.3 ms | 389.9 ms | 400.1 ms |
| Open the main window from the tray | 19.6 ms | 7.5 ms | 439.4 ms |
| Reopen the main window from the tray | 3.4 ms | 3.5 ms | 398.0 ms |

## Request history indexing and pagination

The test sorted 100,000 synthetic requests newest first, 100 per page. With an empty application cache, Relayouter took about 2.53 seconds to open the database, build the index, and return page one. With the index ready, the first jump to page 801 took 1.66 ms.

| Pagination API operation | Relayouter | Magpie |
| --- | ---: | ---: |
| First page from an empty application cache | 2,528.76 ms | 583.95 ms |
| First jump to page 801 | 1.66 ms | 251.73 ms |
| Repeat query for page 801 | 0.12 ms | 8.92 ms |
| First filter for requests with a failed attempt | 1.73 ms | 213.90 ms |

Timing stopped when the Go API returned data. Magpie prepares charts and rankings in the same call. Relayouter loads charts separately. The test applied the same checks to records and totals from both APIs. A failed attempt counts even if a later retry succeeded.

## Request list rendering latency

This test measured Relayouter alone, from the click until the target rows were drawn. Jumping to page 801 took 4.1 ms. Filtering for failed requests took 5.0 ms.

The test used a prebuilt index and a 660 × 600 offscreen software canvas. Each result covers ten runs after warmup. Timings include reading the index and exclude desktop composition and display refresh.

## Test conditions

- December 31, 2026 UTC, Windows 10.0.26300 x64, Intel Core Ultra 9 285H. Relayouter commit `02493cb` used Go 1.27.5. The Magpie release used Go 1.26.12.
- The Standard desktop test rotated launch order over three rounds per configuration. Each launch used a fresh portable directory, the same 10,000 synthetic requests, and a local mock provider.
- Memory is the private working set of the whole process tree, including WebView2 and index workers. We sampled once a second, took the median of the final five readings in each phase, then the median across three rounds.
- The separate pagination benchmark used 100,000 records, with three first visits and 30 repeat samples per query.

<!-- github-only -->
[Reproduce these tests](../tools/benchmark/README.en.md) · [API measurements](../benchmarks/0.1.0/diagnostics.md) · [Desktop data](../benchmarks/0.1.0/results.json) · [Pagination samples](../benchmarks/0.1.0/history.json) · [Rendering samples](../benchmarks/0.1.0/ui.json)
<!-- /github-only -->
