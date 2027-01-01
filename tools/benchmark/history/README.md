[← 桌面性能测试](../README.md) · [English](README.en.md)

# 请求历史分页和图表接口测试

横向比较请看 `engines.<程序>.page_and_chart`。两边都要返回相同的请求列表、汇总和按模型分组的用量趋势，依次测量首次建库、翻页、筛选、重复访问和重启后读取。计时到所需 Go 接口返回为止。点击到绘制完成的耗时见[界面绘制测试](../README.md#请求列表的绘制时间)。

在 Relayouter 仓库根目录使用 [go.mod](../../../go.mod) 指定的 Go 版本运行。测试程序包含两套实现，使用同一版 Magpie。

```powershell
go run -trimpath -tags nogui ./tools/benchmark/history -rows 100000 -out dist/history.json
go run -trimpath -tags nogui ./tools/benchmark/history -rows 2345 -rounds 1 -warmup 0 -repeat 2
```

| 参数 | 默认值 | 含义 |
| --- | --- | --- |
| `-rows` | `100000` | 合成网关日志行数，当前支持 101～1,000,000，保证至少两页 |
| `-rounds` | `3` | 独立轮数，每轮两套测试各用一对新目录，至少 1 轮 |
| `-warmup` | `1` | 首遍访问之后，每轮额外预热的遍数，可设为 0 |
| `-repeat` | `10` | 预热后每轮重复测量的遍数，至少 1 遍 |
| `-out` | `-` | 默认把 JSON 写到标准输出。指定文件时自动创建父目录，全部通过后才替换目标文件 |

## 数据和校验

主进程生成一份固定的 `usage.jsonl`，每次测量复制到独立的临时便携目录。子进程使用环境变量白名单，主目录、XDG、AppData、Codex 和 Claude 路径都指向临时空间。启动时检查配置、缓存和账本路径。合成配置关闭本机会话读取、账号发现和自动更新，四家虚构供应商只含 ID 和名称。程序结束时清理临时数据。

记录每 30 秒一条，最新一条固定在 2026-06-01 00:00:00 UTC。文件按时间递增，查询使用 `usage.All`、UTC、时间降序和 `stats.PageSize`（当前 100）。时间戳和路由 ID 唯一。每一轮都按下表的顺序查询。跳到靠后的页面时，先计算匹配数的 80%，再向下取整到页首偏移，至少从第二页开始。

| 场景 | 条件 | 10 万行时的 offset | 匹配数 |
| --- | --- | ---: | ---: |
| `first` | 全部 | 0 | 100,000 |
| `deep` | 全部 | 80,000 | 100,000 |
| `provider` | `bench-a` | 0 | 25,000 |
| `provider_model` | `bench-a` 且 `demo-small` | 0 | 5,000 |
| `failed` | 有失败尝试，含重试成功 | 0 | 9,383 |
| `provider_model_deep` | 同一组合筛选，匹配数超过一页时执行 | 4,000 | 5,000 |

主进程按生成规则从新到旧算出每页应该有哪些记录。两端每次返回后都校验时段、偏移、总行数、调用数、Token 合计、页长和每行所在位置。逐行比对时间、路由 ID、Agent、供应商、模型、状态码、尝试次数、输入、输出、缓存读写、耗时和首 Token 时间。失败筛选对应 Relayouter 的 `Outcome="failed"` 和 Magpie 的 `Failed=true`。预热也做同样校验。读取错误或结果不符时程序返回非零退出码。

图表覆盖符合筛选条件的全部记录，与翻到哪一页无关。主进程按 UTC 自然日计算期望值，从首条记录到测试当天超过 60 天时按周一零点分桶。子进程逐一校验每个非空时间桶内每个模型的调用数和 Token 数，忽略全零占位点。即使总数相同，分桶错误、模型错位、重复或遗漏数据点也会导致测试失败。

## 如何解读时间

每轮先跑原分页测试，再跑列表加图表测试。两套测试各用新进程和空应用缓存，程序依次运行，第一轮先跑 Relayouter，之后每轮交换顺序。文件复制可能已经预热操作系统缓存。数据生成、进程启动、结果校验和报告写入均在计时区间外。

列表加图表测试在 Relayouter 的 `Index.Read` 后按桌面端逻辑生成 `PlotSpec`，按 `model` 分组。仅翻页时保留当前图表，条件变化后调用 `Index.ReadPlot`，由产品决定是否命中缓存。Magpie 的 `usageapi.LedgerPageOf` 一次返回列表和多维图表等数据。两端对齐了所需结果，各自接口附带的其他计算仍计时。

下表字段均相对于 `engines.<程序>.page_and_chart`。

| JSON 字段 | 计时范围 |
| --- | --- |
| `open_and_index` | Relayouter 的 `stats.Open` 和 `Cache.Index`，含打开 SQLite 和建表 |
| `initial_refresh` | Relayouter 首次 `Index.Refresh(ctx, false, nil)`，含读取账本、生成汇总和写入索引 |
| `fresh_to_first_page` | 从空应用缓存到取得首页及图表。Relayouter 为以上两项加首次 `Index.Read` 和 `Index.ReadPlot`。Magpie 为首次 `usageapi.LedgerPageOf`，包含按需初始化 |
| `restart_to_first_page` | 每轮图表测试结束后，新进程沿用该程序本轮的数据目录，按相同流程取得首页及图表。包括 Relayouter 重新打开已有索引和刷新所用的时间 |
| `pages.<场景>.first_visit` | 该查询在本轮首次调用分页 API。Relayouter 此时已建库，Magpie 的 `first` 包含初始化。后续场景可以复用前面产生的状态 |
| `pages.<场景>.warm` | 全部场景走完首遍和额外预热之后，保留各自缓存，按相同顺序重复查询。该值反映重复访问，缓存命中由各实现决定 |
| `fresh_sequence` | 每轮从空应用缓存开始，合计初始化和首遍全部场景的时间，首页只计一次 |
| `warm_sequence` | 每遍先将全部场景的耗时相加，再对各遍总耗时求分位数，排除额外预热 |

原分页测试保留 schema 1 的 `engines.<程序>.pages`、`fresh_to_first_page` 和 Relayouter 的建库字段，供同一程序跨版本对照。这里 Relayouter 只读取列表及汇总，首页可读预生成快照。Magpie 的接口仍会生成图表和排行。两套测试中 Magpie 均按上游 `internal/gui/api.go` 的 `held` 启用并释放 `provider.Hold`、`filememo.Hold` 和 `sessions.Ask`，计时包含这些操作。

这些结果来自固定的模拟网关账本。桌面启动、后台预读、GUI 的 GC 调度、HTTP、标签与标题补充、响应序列化、渲染、并发写入和本机会话合并均在范围外。

## 复核 JSON

`options`、`round_order`、`runtime`、`magpie_version` 和 `benchmark_exe_sha256` 标识参数、执行顺序和构建环境。复测可核对 `usage_jsonl_sha256` 及 `validated_pages` 中的条件、偏移、匹配数、Token 合计、页长和有序行摘要 `rows_sha256`。图表还记录分桶单位 `model_bucket`、非空点数 `model_points` 和按时间桶与模型归一化后的摘要 `model_series_sha256`。时钟与系统负载会影响耗时。

时间单位为纳秒，Windows 使用 `QueryPerformanceCounter`。每项保留 `n`、`min`、`mean`、`p50`、`p95`、`max` 和按轮次、遍次排列的 `raw`。分位数取排序后第 ⌈p × n⌉ 个样本，从 1 开始计数。默认每项首次访问有 3 个样本，此时 P95 等于最大值。每项重复访问有 30 个样本，同轮样本共享进程和缓存。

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
