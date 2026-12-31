# Relayouter and Magpie benchmarks

[简体中文](BENCHMARKS.md)

Windows NT 10.0.26300 (x64) · Intel(R) Core(TM) Ultra 9 285H · 16 logical CPUs · 2026-12-31 15:00:28 UTC

Relayouter 0.1.0 (EXE 125.4 MiB, go1.27.5, 228a87c) · Magpie v0.1.8124 (EXE 133.5 MiB, go1.26.12)

## Tray-only idle memory and gateway startup

**Standard** · 3 × 75 s per configuration · 10,000 synthetic ledger entries

![Median idle private working set in MiB](benchmark-memory.png)

| Configuration | Private WS (MiB) | Private bytes (MiB) | Total WS (MiB) | Processes | Mean CPU | Ready (ms) |
|---|---:|---:|---:|---:|---:|---:|
| Relayouter | **27.1** | 83.9 | 74.8 | 1 | 0.053% | 351.5 |
| Magpie (default) | **69.0** | 275.2 | 188.7 | 7 | 0.354% | 378.1 |
| Magpie (light) | **31.1** | 95.8 | 91.2 | 1 | 0.311% | 384.4 |

- The test rotates run order each round. Each app starts in the tray from a fresh portable directory with the same ledger. Automatic updates and account discovery are off. Proxies point to loopback.
- The test samples each Windows Job process tree, including WebView2 and indexers, once a second. Memory and process counts use the median of the last five samples, then the median across rounds. Total WS counts shared pages in each process. Use private WS to compare resident memory.
- CPU covers the entire sampling window after gateway readiness, including any initial indexing. It is the increase in process tree CPU time divided by elapsed time and logical CPU count. Gateway startup spans process creation to the first valid `GET /` response with matching PID and version (polling every ~10 ms). Both figures are medians across rounds.

The main window stays closed throughout the test. Memory use changes after the first window opens. Magpie light mode releases hidden WebView2 windows after 30–60 seconds, after Quick sampling ends. Each desktop build uses its own Go toolchain and build flags.

## Request history

100,000 synthetic requests · 100 per page · 3 rounds · go1.27.5

Starting with an empty cache, Relayouter took **3,804.99 ms** to open SQLite, build the index and read the first page. The page read itself took 1.58 ms. Magpie took **598.61 ms** to initialize on demand and return the same page.

Each round starts with the first page, then visits the remaining pages in table order. Only the first visit to page one includes initialization. Times are in milliseconds.

| Query | Page | Relayouter first p50 | Magpie first p50 | Relayouter repeat p50 / p95 | Magpie repeat p50 / p95 |
|---|---:|---:|---:|---:|---:|
| First page | 1 | 3,804.99 | 598.61 | 0.12 / 0.28 | 9.20 / 11.89 |
| Unfiltered | 801 | 2.35 | 260.38 | 0.12 / 0.31 | 9.13 / 11.02 |
| Provider | 1 | 2.55 | 240.73 | 0.12 / 0.25 | 8.90 / 10.73 |
| Provider and model | 1 | 1.82 | 200.97 | 0.12 / 0.17 | 8.67 / 11.27 |
| Failed attempt | 1 | 25.41 | 220.25 | 0.12 / 0.28 | 9.07 / 10.31 |
| Provider and model | 41 | 1.07 | 64.25 | 0.12 / 0.28 | 4.61 / 10.93 |

Each round uses fresh processes and identical UTC ledgers. The test checks row order, field values, matching counts, and token totals. After the first visit, each round includes 1 warmup and 10 measured passes. Repeat percentiles pool all rounds.

The benchmark calls both Go APIs from the same checkout. Magpie also prepares display names, series, and rankings. Relayouter loads charts separately. The timings exclude the UI, HTTP, model inference, and local conversation search.

## HTTP gateway

Each load sends 128 requests per round after warmup. The local mock provider replies immediately. Rates are medians across rounds. Latency and time to the first HTTP response byte use pooled requests for each configuration and load. These figures include loopback and mock service overhead and exclude model inference.

| Response | Concurrency | Configuration | req/s | Latency p50 / p95 (ms) | First byte p50 / p95 (ms) |
|---|---:|---|---:|---:|---:|
| JSON | 1 | Relayouter | 567.7 | 1.73 / 2.90 | 1.70 / 2.86 |
| JSON | 1 | Magpie (default) | 547.0 | 1.71 / 2.93 | 1.68 / 2.89 |
| JSON | 1 | Magpie (light) | 550.9 | 1.67 / 2.74 | 1.64 / 2.72 |
| JSON | 8 | Relayouter | 2,134.8 | 3.29 / 6.66 | 3.26 / 6.63 |
| JSON | 8 | Magpie (default) | 2,350.8 | 3.10 / 5.53 | 3.07 / 5.51 |
| JSON | 8 | Magpie (light) | 2,320.8 | 3.18 / 5.69 | 3.16 / 5.67 |
| JSON | 32 | Relayouter | 1,724.1 | 13.67 / 34.10 | 13.65 / 34.07 |
| JSON | 32 | Magpie (default) | 1,748.8 | 13.00 / 33.25 | 12.97 / 33.23 |
| JSON | 32 | Magpie (light) | 1,759.8 | 13.34 / 34.59 | 13.29 / 34.56 |
| SSE | 1 | Relayouter | 489.5 | 1.91 / 2.93 | 1.41 / 2.31 |
| SSE | 1 | Magpie (default) | 463.0 | 1.98 / 3.21 | 1.46 / 2.46 |
| SSE | 1 | Magpie (light) | 497.8 | 1.83 / 2.88 | 1.36 / 2.27 |
| SSE | 8 | Relayouter | 2,260.5 | 3.24 / 6.01 | 1.12 / 4.26 |
| SSE | 8 | Magpie (default) | 2,190.3 | 3.32 / 6.00 | 1.24 / 4.54 |
| SSE | 8 | Magpie (light) | 2,208.5 | 3.24 / 5.68 | 1.18 / 4.70 |
| SSE | 32 | Relayouter | 1,826.5 | 13.85 / 37.71 | 1.43 / 30.24 |
| SSE | 32 | Magpie (default) | 1,659.2 | 15.15 / 37.51 | 1.85 / 27.66 |
| SSE | 32 | Magpie (light) | 1,750.8 | 13.12 / 33.18 | 1.42 / 23.92 |

<!-- github-only -->
[Desktop and gateway data](../benchmarks/0.1.0/results.json) · [Request history data](../benchmarks/0.1.0/history.json) · [Benchmark source](../tools/benchmark/) · [Upstream release](https://github.com/yetone/magpie/releases/tag/v0.1.8124)
<!-- /github-only -->
