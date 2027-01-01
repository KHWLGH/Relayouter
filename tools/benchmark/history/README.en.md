[← Desktop benchmarks](../README.en.md) · [简体中文](README.md)

# Request history pagination and charts

Use `engines.<engine>.page_and_chart` for comparisons across programs. Both engines must return matching request rows, totals, and usage trends grouped by model. The benchmark covers initial setup, pagination, filters, repeat visits, and a restart. Timing stops when the required Go calls return. The [UI benchmark](../README.en.md#request-list-rendering) measures the time from a click until the rows are drawn.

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

The parent generates one deterministic `usage.jsonl` and copies it into isolated portable directories. Child processes inherit an allowlist of environment variables. Home, XDG, AppData, Codex, and Claude paths point to temporary locations. The test checks configuration, cache, and ledger paths on startup. Synthetic settings disable local session reads, account discovery, and updates. Four fictional providers contain only IDs and names. Temporary data is removed on exit.

Records are 30 seconds apart, ending at 2026-06-01 00:00:00 UTC. The file is chronological. Queries use `usage.All`, UTC, newest first, and `stats.PageSize` (currently 100). Timestamps and route IDs are unique. Each pass follows the order below. Deep queries take 80% of the matching count, round down to a page boundary, and start at least on page two.

| Scenario | Filter | Offset at 100,000 rows | Matches |
| --- | --- | ---: | ---: |
| `first` | All | 0 | 100,000 |
| `deep` | All | 80,000 | 100,000 |
| `provider` | `bench-a` | 0 | 25,000 |
| `provider_model` | `bench-a` and `demo-small` | 0 | 5,000 |
| `failed` | Any failed attempt, including successful retries | 0 | 9,383 |
| `provider_model_deep` | Same pair when more than one page matches | 4,000 | 5,000 |

The parent calculates expected pages directly from the generator rules in reverse time order. It checks the period, offset, total rows, calls, token totals, page size, and row order. Each row is checked for timestamp, route ID, agent, provider, model, status, attempts, input, output, cache reads and writes, duration, and time to first token. Failed attempts correspond to Relayouter’s `Outcome="failed"` and Magpie’s `Failed=true`. Warmup uses the same checks. Read errors or mismatches cause a nonzero exit.

The chart covers all matching records regardless of the page offset. The parent calculates expected counts in UTC days, switching to Monday-aligned weeks when the time span from the first record through the test date exceeds 60 days. Workers check calls and tokens for each model in each nonempty bucket, ignoring all-zero padding. Wrong buckets, swapped models, duplicate points, and missing points fail the run even if totals match.

## Interpret timings

Each round runs the original pagination workload followed by the page and chart workload. Each workload starts in separate processes with empty application caches. Programs run sequentially, starting with Relayouter and reversing order each round. File copies may already have warmed the OS cache. Timings exclude data generation, process startup, validation, and report output.

For the chart workload Relayouter follows the desktop path after `Index.Read`. It builds a `PlotSpec` grouped by `model`, keeps the displayed chart when only the page offset changes, and calls `Index.ReadPlot` when the specification changes. Further caching belongs to the product. Magpie's `usageapi.LedgerPageOf` returns both rows and multidimensional chart data in one call. Both engines must provide the same required results. Timings include any extra work done by their APIs.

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

The original pagination workload retains the schema 1 fields `engines.<engine>.pages`, `fresh_to_first_page`, and Relayouter's initialization fields for comparisons across versions of the same program. Relayouter reads the list and totals and can use a prepared first-page snapshot. Magpie still produces chart series and rankings. In both workloads Magpie calls include acquiring and releasing `provider.Hold`, `filememo.Hold`, and `sessions.Ask` as in `held` in upstream `internal/gui/api.go`.

The ledger is static and synthetic. Timings exclude desktop startup, prefetching, GUI garbage collection scheduling, HTTP, tag and title lookups, response serialization, rendering, concurrent writes, and local session merging.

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
