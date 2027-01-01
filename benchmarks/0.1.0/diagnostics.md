# 接口测试明细 / API measurements

Relayouter 0.1.0 · Magpie v0.1.8124 · Standard · 2027-01-01 08:02:56 UTC

## 网关启动 / Gateway startup

从创建进程到本机网关第一次返回正确的进程 ID 和版本。 / From process creation to the first local response with the expected PID and version.

| Client | Median (ms) |
|---|---:|
| Relayouter | 375.9 |
| Magpie (default) | 435.9 |
| Magpie (light) | 405.0 |

## 列表和模型图表 / Request pages with model charts

同一轮逐步计时，首步包含建库。六步总计使用同一轮的耗时之和，重复列为预热后的中位数和第 95 百分位。

The first step includes setup. Sequence samples sum all six operations within each pass. A restart uses a fresh process and the existing directory.

| Query | Page | Relayouter first p50 (ms) | Magpie first p50 (ms) | Relayouter repeat p50 / p95 (ms) | Magpie repeat p50 / p95 (ms) |
|---|---:|---:|---:|---:|---:|
| First page | 1 | 1,874.90 | 595.47 | 0.30 / 0.66 | 8.65 / 12.25 |
| All requests | 801 | 1.86 | 259.79 | 0.17 / 0.37 | 8.82 / 10.85 |
| Provider | 1 | 20.28 | 235.35 | 0.30 / 0.63 | 8.41 / 11.81 |
| Provider and model | 1 | 16.11 | 197.85 | 0.30 / 0.91 | 8.74 / 11.09 |
| Failed attempt | 1 | 36.16 | 216.41 | 0.30 / 0.65 | 6.22 / 10.09 |
| Provider and model | 41 | 1.63 | 68.86 | 0.31 / 0.74 | 6.17 / 10.83 |
| All six | — | 1,963.76 | 1,589.81 | 1.78 / 3.80 | 48.89 / 63.78 |
| Restart | 1 | 84.13 | 174.69 | — | — |

## 请求历史分页 / Request history API

100,000 条模拟记录，每页 100 条。首次加载包含初始化和建索引的时间。Magpie 同时生成图表数据和排行，Relayouter 另行加载图表。这里只计 Go 接口耗时。

100,000 synthetic requests, 100 per page. The first page includes initialization and indexing. Magpie also prepares series and rankings. Relayouter loads charts separately. These timings cover the Go APIs only.

| Query | Page | Relayouter first p50 (ms) | Magpie first p50 (ms) | Relayouter repeat p50 / p95 (ms) | Magpie repeat p50 / p95 (ms) |
|---|---:|---:|---:|---:|---:|
| First page | 1 | 1,781.63 | 601.14 | 0.25 / 0.30 | 9.08 / 11.27 |
| All requests | 801 | 1.86 | 263.13 | 0.26 / 0.36 | 9.15 / 12.27 |
| Provider | 1 | 2.14 | 231.72 | 0.25 / 0.40 | 9.06 / 12.66 |
| Provider and model | 1 | 1.97 | 202.81 | 0.25 / 0.37 | 8.40 / 11.74 |
| Failed attempt | 1 | 1.80 | 219.78 | 0.24 / 0.32 | 8.44 / 12.58 |
| Provider and model | 41 | 1.04 | 65.94 | 0.25 / 0.32 | 8.54 / 12.81 |

## 本机转发 / Loopback forwarding

每种负载预热后发送 128 个请求。模拟服务立即回复，耗时包含本机网络开销。吞吐量取各轮中位数，延迟合并各轮请求后计算。

128 requests per load per round after warmup. A local mock replies immediately. Throughput uses the median across rounds. Latency percentiles pool requests across rounds and include loopback overhead.

| Response | Concurrency | Client | req/s | Latency p50 / p95 (ms) | First byte p50 / p95 (ms) |
|---|---:|---|---:|---:|---:|
| JSON | 1 | Relayouter | 459.1 | 2.20 / 2.93 | 2.17 / 2.87 |
| JSON | 1 | Magpie (default) | 528.0 | 1.83 / 2.73 | 1.80 / 2.67 |
| JSON | 1 | Magpie (light) | 490.5 | 1.88 / 3.01 | 1.85 / 2.94 |
| JSON | 8 | Relayouter | 2,035.4 | 3.54 / 7.28 | 3.51 / 7.23 |
| JSON | 8 | Magpie (default) | 2,325.8 | 3.10 / 6.56 | 3.08 / 6.51 |
| JSON | 8 | Magpie (light) | 2,385.7 | 2.96 / 5.87 | 2.93 / 5.84 |
| JSON | 32 | Relayouter | 1,798.0 | 14.37 / 35.83 | 14.34 / 35.80 |
| JSON | 32 | Magpie (default) | 2,224.0 | 11.57 / 27.33 | 11.54 / 27.30 |
| JSON | 32 | Magpie (light) | 2,216.3 | 11.51 / 25.99 | 11.44 / 25.93 |
| SSE | 1 | Relayouter | 416.2 | 2.37 / 3.24 | 1.78 / 2.49 |
| SSE | 1 | Magpie (default) | 503.6 | 1.91 / 2.94 | 1.43 / 2.25 |
| SSE | 1 | Magpie (light) | 464.1 | 2.01 / 2.87 | 1.49 / 2.26 |
| SSE | 8 | Relayouter | 1,995.3 | 3.89 / 8.01 | 1.41 / 5.96 |
| SSE | 8 | Magpie (default) | 2,247.8 | 3.22 / 6.14 | 1.23 / 4.54 |
| SSE | 8 | Magpie (light) | 2,293.7 | 3.17 / 7.24 | 1.24 / 4.73 |
| SSE | 32 | Relayouter | 1,731.5 | 13.98 / 41.85 | 1.56 / 27.22 |
| SSE | 32 | Magpie (default) | 2,013.4 | 12.82 / 29.35 | 1.44 / 20.50 |
| SSE | 32 | Magpie (light) | 2,007.3 | 12.48 / 29.99 | 1.35 / 20.11 |
