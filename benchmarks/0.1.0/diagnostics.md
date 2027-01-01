# 接口测试明细 / API measurements

Relayouter 0.1.0 · Magpie v0.1.8124 · Standard · 2026-12-31 16:48:47 UTC

## 网关启动 / Gateway startup

从创建进程到本机网关第一次返回正确的进程 ID 和版本。 / From process creation to the first local response with the expected PID and version.

| Client | Median (ms) |
|---|---:|
| Relayouter | 402.3 |
| Magpie (default) | 389.9 |
| Magpie (light) | 400.1 |

## 请求历史分页 / Request history API

100,000 条模拟记录，每页 100 条。首次加载包含初始化和建索引的时间。Magpie 同时生成图表数据和排行，Relayouter 另行加载图表。这里只计 Go 接口耗时。

100,000 synthetic requests, 100 per page. The first page includes initialization and indexing. Magpie also prepares series and rankings. Relayouter loads charts separately. These timings cover the Go APIs only.

| Query | Page | Relayouter first p50 (ms) | Magpie first p50 (ms) | Relayouter repeat p50 / p95 (ms) | Magpie repeat p50 / p95 (ms) |
|---|---:|---:|---:|---:|---:|
| First page | 1 | 2,528.76 | 583.95 | 0.13 / 0.34 | 9.18 / 11.16 |
| All requests | 801 | 1.66 | 251.73 | 0.12 / 0.28 | 8.92 / 10.69 |
| Provider | 1 | 1.89 | 224.89 | 0.13 / 0.28 | 8.68 / 12.49 |
| Provider and model | 1 | 1.89 | 194.65 | 0.13 / 0.27 | 8.81 / 11.14 |
| Failed attempt | 1 | 1.73 | 213.90 | 0.13 / 0.33 | 9.31 / 12.87 |
| Provider and model | 41 | 1.29 | 63.19 | 0.13 / 0.36 | 8.85 / 11.05 |

## 本机转发 / Loopback forwarding

每种负载预热后发送 128 个请求。模拟服务立即回复，耗时包含本机网络开销。吞吐量取各轮中位数，延迟合并各轮请求后计算。

128 requests per load per round after warmup. A local mock replies immediately. Throughput uses the median across rounds. Latency percentiles pool requests across rounds and include loopback overhead.

| Response | Concurrency | Client | req/s | Latency p50 / p95 (ms) | First byte p50 / p95 (ms) |
|---|---:|---|---:|---:|---:|
| JSON | 1 | Relayouter | 553.4 | 1.71 / 2.22 | 1.68 / 2.19 |
| JSON | 1 | Magpie (default) | 473.7 | 2.07 / 22.03 | 2.03 / 21.97 |
| JSON | 1 | Magpie (light) | 451.3 | 2.14 / 4.53 | 2.10 / 4.47 |
| JSON | 8 | Relayouter | 2,478.4 | 2.85 / 5.68 | 2.83 / 5.66 |
| JSON | 8 | Magpie (default) | 2,365.7 | 2.91 / 6.08 | 2.89 / 6.06 |
| JSON | 8 | Magpie (light) | 2,363.6 | 3.31 / 8.31 | 3.28 / 8.23 |
| JSON | 32 | Relayouter | 1,993.2 | 11.07 / 33.98 | 11.05 / 33.94 |
| JSON | 32 | Magpie (default) | 2,192.9 | 12.36 / 28.39 | 12.33 / 28.36 |
| JSON | 32 | Magpie (light) | 1,966.3 | 12.74 / 30.43 | 12.72 / 30.40 |
| SSE | 1 | Relayouter | 554.8 | 1.76 / 2.30 | 1.30 / 1.75 |
| SSE | 1 | Magpie (default) | 448.3 | 2.08 / 2.91 | 1.55 / 2.25 |
| SSE | 1 | Magpie (light) | 483.6 | 2.00 / 3.81 | 1.51 / 3.05 |
| SSE | 8 | Relayouter | 2,398.6 | 3.00 / 7.39 | 1.11 / 4.93 |
| SSE | 8 | Magpie (default) | 2,310.7 | 3.11 / 7.01 | 1.17 / 5.24 |
| SSE | 8 | Magpie (light) | 2,326.7 | 3.33 / 6.35 | 1.24 / 3.65 |
| SSE | 32 | Relayouter | 2,192.0 | 11.21 / 27.83 | 1.29 / 19.32 |
| SSE | 32 | Magpie (default) | 1,939.6 | 12.71 / 29.98 | 1.34 / 20.72 |
| SSE | 32 | Magpie (light) | 1,921.4 | 12.57 / 31.51 | 1.27 / 21.19 |
