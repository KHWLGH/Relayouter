[← Desktop benchmarks](../README.en.md) · [简体中文](README.md)

# Request history pagination and charts

To compare the two clients, open `history.json` in the [0.1.0 archive](../../../benchmarks/0.1.0/README.md) and use `engines.<engine>.page_and_chart`. Both engines must supply matching rows, totals, and model trends. Timing stops when the required Go calls return. See [offscreen rendering](../README.en.md#request-list-rendering) for input-to-draw measurements.

Run from the repository root with the Go version in [go.mod](../../../go.mod). One binary includes both implementations and uses the same Magpie dependency.

```powershell
go run -trimpath -tags nogui ./tools/benchmark/history -rows 100000 -out dist/history.json
go run -trimpath -tags nogui ./tools/benchmark/history -rows 2345 -rounds 1 -warmup 0 -repeat 2
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `-rows` | `100000` | Synthetic gateway log entries, from 101 to 1,000,000 so there are at least two pages |
| `-rounds` | `3` | At least one round, each with a fresh pair of directories per workload |
| `-warmup` | `1` | Extra passes after the initial visit, can be zero |
| `-repeat` | `10` | Timed passes per round after warmup, at least one |
| `-out` | `-` | JSON on stdout by default. For a file, create parent directories and replace the destination only after all checks pass. |

## Data and validation

The parent copies one deterministic `usage.jsonl` into isolated portable directories. Workers check the paths for settings, caches, and logs. The fixture disables local session reads, account discovery, and updates. Workers use temporary home, XDG, AppData, Codex, and Claude directories.

Records are 30 seconds apart, ending at 2026-06-01 00:00:00 UTC. The file is chronological. Queries use `usage.All`, UTC, newest first, and `stats.PageSize` (currently 100). Timestamps and route IDs are unique. Each pass follows the order below. Deep queries take 80% of the matching count, round down to a page boundary, and start at least on page two.

| Scenario | Filter | Offset at 100,000 rows | Matches |
| --- | --- | ---: | ---: |
| `first` | All | 0 | 100,000 |
| `deep` | All | 80,000 | 100,000 |
| `provider` | `bench-a` | 0 | 25,000 |
| `provider_model` | `bench-a` and `demo-small` | 0 | 5,000 |
| `failed` | Any failed attempt, including successful retries | 0 | 9,383 |
| `provider_model_deep` | Same pair when more than one page matches | 4,000 | 5,000 |

The [generator](fixture.go) computes expected pages independently. Each call, including warmup, checks the period, offset, row count, calls, tokens, page size, and row order. Checks cover each row’s timestamp, route ID, agent, provider, model, status, attempts, input, output, cache reads and writes, duration, and time to first token. A mismatch fails the run.

The [chart check](chart.go) covers all matching records across pages. Buckets follow UTC days, switching to Monday-aligned weeks when the first record through the test date spans over 60 days. Every nonempty bucket and model pair must occur once with the expected call and token counts. All-zero padding is ignored.

## Interpret timings

Each round runs pagination first, then the page and chart workload. Each starts with separate processes and empty application caches. Relayouter runs first in round one, then the order reverses each round. File copies may warm the OS cache. Data generation, process startup, validation, rendering, and report output are excluded.

Relayouter builds a `PlotSpec` grouped by `model` after `Index.Read`. As on the desktop, an offset change keeps the displayed plot. Other changes go through `Index.ReadPlot` and its own cache. Magpie’s `usageapi.LedgerPageOf` returns the page, multidimensional chart, and rankings in one call. Both paths include their normal API overhead.

All fields below are relative to `engines.<engine>.page_and_chart`.

| JSON field | Timed work |
| --- | --- |
| `open_and_index` | Relayouter's `stats.Open` and `Cache.Index`, including opening SQLite and creating tables |
| `initial_refresh` | Relayouter's first `Index.Refresh(ctx, false, nil)`, including ledger reads, summaries, and index writes |
| `fresh_to_first_page` | Total time to the first page and chart from an empty application cache. Relayouter adds the first `Index.Read` and `Index.ReadPlot` to both fields above. Magpie uses the first `usageapi.LedgerPageOf` with lazy initialization. |
| `restart_to_first_page` | Same path in a new process using the engine's own directory after this round's chart workload. Includes reopening and refreshing the existing index for Relayouter. |
| `pages.<scenario>.first_visit` | First call for that query in this round. Relayouter already has its index. Magpie’s `first` includes initialization. Later queries may reuse earlier state. |
| `pages.<scenario>.warm` | Repeat queries in the same order after the first pass and extra warmup, with caches retained. Each implementation controls cache hits. |
| `fresh_sequence` | Initialization plus every query in the first pass, starting from an empty application cache and counting the first page once |
| `warm_sequence` | Sum all scenario timings within each measured repeat, then compute percentiles across those sums. Extra warmup passes are excluded. |

At 100,000 rows the six queries use four chart selections. The repeat results measure reuse for this fixed sequence on a static log. The separate `engines.<engine>.pages` workload omits Relayouter’s chart call while Magpie still prepares charts. Use those figures to track the same implementation across revisions.

[Workers](worker.go) include Magpie’s `provider.Hold`, `filememo.Hold`, and `sessions.Ask` on every call. Neither workload includes HTTP, serialization of the response, concurrent writes, or local session merging.

## Inspect the JSON

`options`, `round_order`, `runtime`, `magpie_version`, and `benchmark_exe_sha256` describe the run. Compare `usage_jsonl_sha256` and each query’s filters, offset, matches, token totals, page size, and ordered `rows_sha256` in `validated_pages`. Chart checks record the bucket unit in `model_bucket`, the nonempty point count in `model_points`, and a digest of the normalized bucket and model data in `model_series_sha256`. Load and clock behavior affect timings.

Times are in nanoseconds. Windows uses `QueryPerformanceCounter`. Each series includes `n`, `min`, `mean`, `p50`, `p95`, `max`, and `raw` values in round and pass order. The percentile is the sorted sample at one-based position ⌈p × n⌉. Three first visits by default make P95 the maximum. The 30 repeat samples share a process and cache within each round.

```powershell
$historyReport = Get-Content -Raw -Encoding UTF8 dist/history.json | ConvertFrom-Json
foreach ($engine in 'relayouter', 'magpie') {
    $chart = $historyReport.engines.$engine.page_and_chart
    $engine
    $chart.fresh_to_first_page
    $chart.restart_to_first_page
    $chart.pages.deep
    $chart.fresh_sequence
    $chart.warm_sequence
}
```
