[← Desktop benchmarks](../README.en.md) · [简体中文](README.md)

# Request history pagination

This benchmark compares the time to load the first page of a fresh ledger, jump to a later page, and filter requests. Timing stops when the Go API returns records. The [UI benchmark](../README.en.md#request-list-rendering) measures the time from a click until the rows are drawn.

Run from the repository root with the Go version in [go.mod](../../../go.mod). One binary includes both implementations and uses the same Magpie dependency.

```powershell
go run ./tools/benchmark/history -rows 100000 -out dist/history.json
go run ./tools/benchmark/history -rows 2345 -rounds 1 -warmup 0 -repeat 2
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `-rows` | `100000` | Synthetic gateway log entries, from 101 to 1,000,000 so there are at least two pages |
| `-rounds` | `3` | At least one round, each with a fresh process and folder for each implementation |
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

## Interpret timings

The programs run sequentially, starting with Relayouter and reversing order each round. Each starts with an empty application cache. File copies may already have warmed the OS cache. Timings exclude data generation, process startup, validation, and report output.

| JSON field | Timed work |
| --- | --- |
| `relayouter.open_and_index` | `stats.Open` and `Cache.Index`, including opening SQLite and creating tables |
| `relayouter.initial_refresh` | First `Index.Refresh(ctx, false, nil)`, including ledger reads, summaries, and index writes |
| `fresh_to_first_page` | Total time to the first page from an empty application cache. Relayouter adds the first `Index.Read` to both fields above. Magpie uses the first `usageapi.LedgerPageOf` with lazy initialization. |
| `pages.<scenario>.first_visit` | First call for that query in this round. Relayouter already has its index. Magpie’s `first` includes initialization. Later queries may reuse earlier state. |
| `pages.<scenario>.warm` | Repeat queries in the same order after the first pass and extra warmup, with caches retained. Each implementation controls cache hits. |

Magpie uses `usageapi.LedgerPageOf`, the Go entry point for `GET /api/usage/requests`. Without tags it reaches `usage.QueryPageContext` through `LedgerPageContext`. Calls include acquiring and releasing `provider.Hold`, `filememo.Hold`, and `sessions.Ask` as in `held` in upstream `internal/gui/api.go`. Magpie also prepares display names, chart series, and rankings. Relayouter refreshes and pages in the same process. Its first page can read a prepared snapshot. The desktop’s separate `ReadPlot` call is outside this test.

The ledger is static and synthetic. Timings exclude desktop startup, prefetching, GUI garbage collection scheduling, HTTP, tag and title lookups, serialization, rendering, concurrent writes, and local session merging. Compare `fresh_to_first_page` for initial access and the corresponding `first_visit` and `warm` for later navigation.

## Inspect the JSON

`options`, `round_order`, `runtime`, `magpie_version`, and `benchmark_exe_sha256` describe the run. Compare `usage_jsonl_sha256` and each query’s filters, offset, matches, token totals, page size, and ordered `rows_sha256` in `validated_pages`. Load and clock behavior affect timings.

Times are in nanoseconds. Windows uses `QueryPerformanceCounter`. Each series includes `n`, `min`, `mean`, `p50`, `p95`, `max`, and `raw` values in round and pass order. The percentile is the sorted sample at one-based position ⌈p × n⌉. Three first visits by default make P95 the maximum. The 30 repeat samples share a process and cache within each round.

```powershell
$historyReport = Get-Content -Raw -Encoding UTF8 dist/history.json | ConvertFrom-Json
$historyReport.engines.relayouter.fresh_to_first_page
$historyReport.engines.magpie.fresh_to_first_page
$historyReport.engines.relayouter.pages.deep
$historyReport.engines.magpie.pages.deep
```
