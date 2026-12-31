# Relayouter and Magpie benchmarks

[简体中文](BENCHMARKS.md)

Windows NT 10.0.26300 (x64) · Intel(R) Core(TM) Ultra 9 285H · 16 logical CPUs · 2026-12-31 14:02:45 UTC

Relayouter 0.1.0 (EXE 125.4 MiB, go1.27.5) · Magpie v0.1.8124 (EXE 133.5 MiB, go1.26.12)

## Tray-only idle memory and gateway startup

**Standard** · 3 × 75 s per configuration · 10,000 synthetic ledger entries

![Median idle private working set in MiB](benchmark-memory.png)

| Configuration | Private WS (MiB) | Private bytes (MiB) | Total WS (MiB) | Processes | Mean CPU | Ready (ms) |
|---|---:|---:|---:|---:|---:|---:|
| Relayouter | **193.9** | 376.5 | 272.9 | 1 | 0.046% | 837.6 |
| Magpie (default) | **70.4** | 276.9 | 188.4 | 7 | 0.314% | 388.5 |
| Magpie (light) | **31.3** | 95.2 | 91.6 | 1 | 0.316% | 403.8 |

- The test rotates run order each round. Each app starts in the tray from a fresh portable directory with the same ledger. Automatic updates and account discovery are off. Proxies point to loopback.
- The test samples each Windows Job process tree, including WebView2 and indexers, once a second. Memory and process counts use the median of the last five samples, then the median across rounds. Total WS counts shared pages in each process. Use private WS to compare resident memory.
- CPU covers the entire sampling window after gateway readiness, including any initial indexing. It is the increase in process tree CPU time divided by elapsed time and logical CPU count. Gateway startup spans process creation to the first valid `GET /` response with matching PID and version (polling every ~10 ms). Both figures are medians across rounds.

Magpie light mode releases hidden WebView2 windows after 30–60 seconds. Quick runs end before that happens. Results cover the desktop builds above, with their own Go toolchains and build flags. The test measures gateway readiness only. Opening the UI and interacting with it takes a separate measurement.

## HTTP gateway

Each load sends 128 requests per round after warmup. The local mock provider replies immediately. Rates are medians across rounds. Latency and time to the first HTTP response byte use pooled requests for each configuration and load. These figures include loopback and mock service overhead and exclude model inference.

| Response | Concurrency | Configuration | req/s | Latency p50 / p95 (ms) | First byte p50 / p95 (ms) |
|---|---:|---|---:|---:|---:|
| JSON | 1 | Relayouter | 497.0 | 1.80 / 2.85 | 1.78 / 2.78 |
| JSON | 1 | Magpie (default) | 497.0 | 1.78 / 2.87 | 1.76 / 2.84 |
| JSON | 1 | Magpie (light) | 546.5 | 1.76 / 4.28 | 1.74 / 4.22 |
| JSON | 8 | Relayouter | 2,447.3 | 3.02 / 6.00 | 3.00 / 5.97 |
| JSON | 8 | Magpie (default) | 2,354.5 | 3.03 / 5.57 | 2.99 / 5.55 |
| JSON | 8 | Magpie (light) | 2,348.0 | 3.12 / 5.71 | 3.09 / 5.69 |
| JSON | 32 | Relayouter | 1,587.4 | 13.68 / 37.86 | 13.65 / 37.80 |
| JSON | 32 | Magpie (default) | 1,851.9 | 12.66 / 34.23 | 12.63 / 34.18 |
| JSON | 32 | Magpie (light) | 1,631.2 | 13.90 / 39.90 | 13.88 / 39.83 |
| SSE | 1 | Relayouter | 472.4 | 1.99 / 3.36 | 1.47 / 2.61 |
| SSE | 1 | Magpie (default) | 516.2 | 1.79 / 2.58 | 1.32 / 2.07 |
| SSE | 1 | Magpie (light) | 506.2 | 2.02 / 3.38 | 1.49 / 2.61 |
| SSE | 8 | Relayouter | 2,184.3 | 3.50 / 9.33 | 1.26 / 5.42 |
| SSE | 8 | Magpie (default) | 2,272.2 | 3.17 / 6.52 | 1.12 / 4.31 |
| SSE | 8 | Magpie (light) | 2,202.1 | 3.35 / 6.24 | 1.27 / 4.79 |
| SSE | 32 | Relayouter | 1,654.6 | 14.86 / 85.94 | 1.98 / 76.14 |
| SSE | 32 | Magpie (default) | 1,792.2 | 12.88 / 33.64 | 1.57 / 24.60 |
| SSE | 32 | Magpie (light) | 1,735.5 | 12.92 / 35.87 | 1.50 / 26.89 |

<!-- github-only -->
[Raw results](../benchmarks/0.1.0/results.json) · [Benchmark source](../tools/benchmark/) · [Upstream release](https://github.com/yetone/magpie/releases/tag/v0.1.8124)
<!-- /github-only -->
