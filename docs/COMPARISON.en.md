[← Relayouter](../README.en.md) · [简体中文](COMPARISON.md) · [Benchmarks](BENCHMARKS.en.md)

# Relayouter and Magpie

Relayouter uses Magpie’s gateway, provider integrations, and routing logic. Both applications support model switching from the tray, failover, and usage tracking.

## Startup and memory

In the Windows x64 tray startup test, Relayouter used less private working set and CPU time and brought the gateway online sooner than either Magpie configuration. Forwarding throughput varied with concurrency and response type. [Tray memory, CPU, and gateway readiness](BENCHMARKS.en.md#tray-only-idle-memory-and-gateway-startup)

Magpie uses WebView2 on Windows. Light mode releases WebView2 after the window has been hidden for a while. Relayouter uses MyGo’s native Windows UI. Its gateway can start forwarding requests before the main window renders. Web plugins load WebView2 on demand.

Opening the main window initializes MyGo’s default hardware-accelerated renderer. After 20 seconds minimized or hidden in the tray, Relayouter releases rendering resources and keeps the current page and filters. UI state, font caches, and graphics drivers can keep memory use above the tray startup figures.

## Request history

With 100,000 gateway records, Relayouter retrieved older records, filtered by provider or model, and revisited pages faster. Magpie loaded data on demand and returned the first page sooner on initial import. [Initial import and subsequent queries](BENCHMARKS.en.md#request-history)

Relayouter uses a separate process to read the gateway ledger and authorized sessions, compute usage totals, and build a local SQLite index. Queries scan from the end closest to the requested page and reuse totals across pages with the same filters.

The test measures the pagination APIs. Magpie also prepares time series and rankings in the same call. Relayouter loads charts separately. The timings exclude rendering and conversation text search.

Both clients display time to first token and output speed. Relayouter combines thresholds for both metrics with model, provider, and session filters. You can chart the results, jump to a page, or export the matching requests as CSV. [Find slow requests](ACTIVITY.md#定位慢请求)

### Request index changes in 0.1.0

All three builds used Magpie v0.1.8124 and the same 100,000 synthetic records. The table shows median first visits in milliseconds across three rounds. All six queries passed checks for row order, record fields, matching counts, and token totals.

| Query | Relayouter before | Relayouter after | Magpie |
| --- | ---: | ---: | ---: |
| Empty cache to first page | 3,804.99 | 2,572.94 | 593.15 |
| All requests, page 801 | 2.35 | 1.66 | 253.49 |
| Provider, page 1 | 2.55 | 1.88 | 225.03 |
| Requests with a failed attempt | 25.41 | 2.83 | 215.72 |
| Provider and model, page 1 | 1.82 | 1.85 | 191.70 |
| Provider and model, page 41 | 1.07 | 1.71 | 63.17 |

The first import now builds common indexes in bulk. The failure filter reads usage totals directly from its index. Both first visits with the combined provider and model filter took slightly longer, with an increase of 0.64 ms on page 41.

<!-- github-only -->
[Earlier samples](https://github.com/KHWLGH/Relayouter/blob/a9b6d8c211408029b9cdb2a928e8a21816e0d67d/benchmarks/0.1.0/history.json) · [Samples after the change](../benchmarks/0.1.0/history.json)
<!-- /github-only -->

## Product telemetry

Magpie provides a setting to disable product analytics. Relayouter removes analytics reporting, installation IDs, partner requests, and the built-in OpenTelemetry exporter at build time. The build checks the final executable. Packaged tests also check for reporting during startup, request forwarding, and shutdown.

Usage logs and indexes stay on the device. Model calls, update checks, and third-party plugins use the network according to their settings. [Network activity and privacy](REFERENCE.md#联网与隐私)

## Switching from Magpie

| Task | Magpie | Relayouter |
| --- | --- | --- |
| Pause forwarding | Disconnects agents on pause and reconnects them on resume | A temporary stop keeps each client’s gateway address. You can preview and restore individual clients’ settings and reconnect them later |
| Find requests by session | Accepts part of a session ID | Enter a complete session ID. Relayouter computes its per-agent hash to match the value stored in the index |
| Archive request bodies | Supports local archives and archives in a configured S3 or Azure sync bucket | The embedded gateway archives locally. S3 and Azure sync settings apply to backups |

The first import honors a paused gateway. Select session routing and account affinity during import to carry over those bindings. Plugin pages follow the saved order, which you can change under Pages and panels. [Migration](MAINTENANCE.md#从-magpie-迁移) · [Stopping the gateway](REFERENCE.md#网关与进程) · [Plugins](WORKSPACE.md#检查插件权限)

<!-- github-only -->
[Release build](../internal/enginebuild/main.go) · [Packaged tests](../internal/backend/packaged_test.go) · [Query implementation](../internal/stats/index.go) · [Reproduce the benchmarks](../tools/benchmark/)
<!-- /github-only -->
