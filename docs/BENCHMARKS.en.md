# Relayouter and Magpie benchmarks

[简体中文](BENCHMARKS.md)

Windows NT 10.0.26300 (x64) · Intel(R) Core(TM) Ultra 9 285H · 16 logical CPUs · 2026-12-31 16:16:02 UTC

Relayouter 0.1.0 (EXE 125.4 MiB, go1.27.5, 02493cb) · Magpie v0.1.8124 (EXE 133.5 MiB, go1.26.12)

## Tray-only idle memory and gateway startup

**Standard** · 3 × 75 s per configuration · 10,000 synthetic ledger entries

![Median idle private working set in MiB](benchmark-memory.png)

| Configuration | Private WS (MiB) | Private bytes (MiB) | Total WS (MiB) | Processes | Mean CPU | Ready (ms) |
|---|---:|---:|---:|---:|---:|---:|
| Relayouter | **27.5** | 85.0 | 75.1 | 1 | 0.052% | 346.9 |
| Magpie (default) | **69.3** | 276.6 | 188.2 | 7 | 0.327% | 378.1 |
| Magpie (light) | **31.6** | 97.1 | 91.9 | 1 | 0.318% | 390.6 |

- The test rotates run order each round. Each app starts in the tray from a fresh portable directory with the same ledger. Automatic updates and account discovery are off. Proxies point to loopback.
- The test samples each Windows Job process tree, including WebView2 and indexers, once a second. Memory and process counts use the median of the last five samples, then the median across rounds. Total WS counts shared pages in each process. Use private WS to compare resident memory.
- CPU covers the entire sampling window after gateway readiness, including any initial indexing. It is the increase in process tree CPU time divided by elapsed time and logical CPU count. Gateway startup spans process creation to the first valid `GET /` response with matching PID and version (polling every ~10 ms). Both figures are medians across rounds.

The main window stays closed throughout the test. Memory use changes after the first window opens. Magpie light mode releases hidden WebView2 windows after 30–60 seconds, after Quick sampling ends. Each desktop build uses its own Go toolchain and build flags.

## Request history

100,000 synthetic requests · 100 per page · 3 rounds · go1.27.5

Starting with an empty cache, Relayouter took **2,572.94 ms** to open SQLite, build the index and read the first page. The page read itself took 1.67 ms. Magpie took **593.15 ms** to initialize on demand and return the same page.

Each round starts with the first page, then visits the remaining pages in table order. Only the first visit to page one includes initialization. Times are in milliseconds.

| Query | Page | Relayouter first p50 | Magpie first p50 | Relayouter repeat p50 / p95 | Magpie repeat p50 / p95 |
|---|---:|---:|---:|---:|---:|
| First page | 1 | 2,572.94 | 593.15 | 0.14 / 0.19 | 8.82 / 12.88 |
| Unfiltered | 801 | 1.66 | 253.49 | 0.13 / 0.24 | 8.76 / 13.13 |
| Provider | 1 | 1.88 | 225.03 | 0.13 / 0.20 | 9.19 / 12.18 |
| Provider and model | 1 | 1.85 | 191.70 | 0.12 / 0.22 | 8.62 / 11.32 |
| Failed attempt | 1 | 2.83 | 215.72 | 0.13 / 0.21 | 8.76 / 12.16 |
| Provider and model | 41 | 1.71 | 63.17 | 0.13 / 0.20 | 8.65 / 11.21 |

Each round uses fresh processes and identical UTC ledgers. The test checks row order, field values, matching counts, and token totals. After the first visit, each round includes 1 warmup and 10 measured passes. Repeat percentiles pool all rounds.

The benchmark calls both Go APIs from the same checkout. Magpie also prepares display names, series, and rankings. Relayouter loads charts separately. The timings exclude the UI, HTTP, model inference, and local conversation search.

## HTTP gateway

Each load sends 128 requests per round after warmup. The local mock provider replies immediately. Rates are medians across rounds. Latency and time to the first HTTP response byte use pooled requests for each configuration and load. These figures include loopback and mock service overhead and exclude model inference.

| Response | Concurrency | Configuration | req/s | Latency p50 / p95 (ms) | First byte p50 / p95 (ms) |
|---|---:|---|---:|---:|---:|
| JSON | 1 | Relayouter | 496.5 | 1.82 / 3.60 | 1.78 / 3.57 |
| JSON | 1 | Magpie (default) | 435.9 | 2.09 / 3.13 | 2.06 / 3.08 |
| JSON | 1 | Magpie (light) | 477.4 | 1.96 / 3.46 | 1.94 / 3.42 |
| JSON | 8 | Relayouter | 2,282.7 | 3.21 / 6.52 | 3.19 / 6.49 |
| JSON | 8 | Magpie (default) | 2,108.9 | 3.29 / 6.59 | 3.25 / 6.57 |
| JSON | 8 | Magpie (light) | 2,298.1 | 3.15 / 6.45 | 3.12 / 6.42 |
| JSON | 32 | Relayouter | 1,897.2 | 12.94 / 30.25 | 12.90 / 30.21 |
| JSON | 32 | Magpie (default) | 1,833.6 | 13.09 / 31.16 | 13.07 / 31.13 |
| JSON | 32 | Magpie (light) | 1,913.3 | 12.66 / 29.38 | 12.63 / 29.36 |
| SSE | 1 | Relayouter | 390.6 | 2.30 / 3.37 | 1.70 / 2.64 |
| SSE | 1 | Magpie (default) | 397.6 | 2.32 / 3.41 | 1.72 / 2.60 |
| SSE | 1 | Magpie (light) | 400.7 | 2.30 / 3.79 | 1.76 / 3.03 |
| SSE | 8 | Relayouter | 2,138.9 | 3.29 / 6.13 | 1.18 / 4.17 |
| SSE | 8 | Magpie (default) | 2,043.9 | 3.39 / 6.97 | 1.25 / 5.73 |
| SSE | 8 | Magpie (light) | 2,254.8 | 3.17 / 6.32 | 1.14 / 4.64 |
| SSE | 32 | Relayouter | 1,868.9 | 13.15 / 31.57 | 1.55 / 23.41 |
| SSE | 32 | Magpie (default) | 1,675.7 | 14.23 / 32.35 | 1.62 / 23.54 |
| SSE | 32 | Magpie (light) | 1,756.3 | 14.64 / 32.34 | 1.52 / 23.81 |

<!-- github-only -->
[Desktop and gateway data](../benchmarks/0.1.0/results.json) · [Request history data](../benchmarks/0.1.0/history.json) · [Benchmark source](../tools/benchmark/) · [Upstream release](https://github.com/yetone/magpie/releases/tag/v0.1.8124)
<!-- /github-only -->
