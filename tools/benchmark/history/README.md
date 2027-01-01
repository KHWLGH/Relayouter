[← 桌面性能测试](../README.md) · [English](README.en.md)

# 请求历史分页接口测试

测试比较两款程序从新账本读取首页、建立索引或缓存后跳页和筛选的耗时。计时到 Go 接口返回记录为止。点击到绘制完成的耗时见[界面绘制测试](../README.md#请求列表的绘制时间)。

在 Relayouter 仓库根目录使用 [go.mod](../../../go.mod) 指定的 Go 版本运行。测试程序包含两套实现，使用同一版 Magpie。

```powershell
go run ./tools/benchmark/history -rows 100000 -out dist/history.json
go run ./tools/benchmark/history -rows 2345 -rounds 1 -warmup 0 -repeat 2
```

| 参数 | 默认值 | 含义 |
| --- | --- | --- |
| `-rows` | `100000` | 合成网关日志行数，当前支持 101～1,000,000，保证至少两页 |
| `-rounds` | `3` | 独立轮数，每轮两边各用一个新进程和新目录，至少 1 轮 |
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

## 如何解读时间

两个程序依次运行。第一轮先跑 Relayouter，之后每轮交换顺序。两个进程从各自的空应用缓存开始，文件复制可能已经预热操作系统缓存。数据生成、进程启动、结果校验和报告写入均在计时区间外。

| JSON 字段 | 计时范围 |
| --- | --- |
| `relayouter.open_and_index` | `stats.Open` 和 `Cache.Index`，含打开 SQLite 和建表 |
| `relayouter.initial_refresh` | 首次 `Index.Refresh(ctx, false, nil)`，含读取账本、生成汇总和写入索引 |
| `fresh_to_first_page` | 每轮从空应用缓存到取得首页的计时之和。Relayouter 为以上两项加首次 `Index.Read`。Magpie 为首次 `usageapi.LedgerPageOf`，包含按需初始化 |
| `pages.<场景>.first_visit` | 该查询在本轮首次调用分页 API。Relayouter 此时已建库，Magpie 的 `first` 包含初始化。后续场景可以复用前面产生的状态 |
| `pages.<场景>.warm` | 全部场景走完首遍和额外预热之后，保留各自缓存，按相同顺序重复查询。该值反映重复访问，缓存命中由各实现决定 |

Magpie 使用 `GET /api/usage/requests` 的 Go 入口 `usageapi.LedgerPageOf`，无标签时经 `LedgerPageContext` 调用 `usage.QueryPageContext`。每次调用按上游 `internal/gui/api.go` 的 `held` 启用并释放 `provider.Hold`、`filememo.Hold` 和 `sessions.Ask`，计时包含这些操作。Magpie 还会组织显示名称、序列和排行。Relayouter 在同一进程内完成刷新和分页，首页可读预生成快照，桌面端另行触发的 `ReadPlot` 在测量范围外。

这些结果来自固定的模拟网关账本。桌面启动、后台预读、GUI 的 GC 调度、HTTP、标签与标题补充、序列化、渲染、并发写入和本机会话合并均在范围外。评估首次取得首页用 `fresh_to_first_page`，评估翻页用对应场景的 `first_visit` 和 `warm`。

## 复核 JSON

`options`、`round_order`、`runtime`、`magpie_version` 和 `benchmark_exe_sha256` 标识参数、执行顺序和构建环境。复测可核对 `usage_jsonl_sha256` 及 `validated_pages` 中的条件、偏移、匹配数、Token 合计、页长和有序行摘要 `rows_sha256`。时钟与系统负载会影响耗时。

时间单位为纳秒，Windows 使用 `QueryPerformanceCounter`。每项保留 `n`、`min`、`mean`、`p50`、`p95`、`max` 和按轮次、遍次排列的 `raw`。分位数取排序后第 ⌈p × n⌉ 个样本，从 1 开始计数。默认每项首次访问有 3 个样本，此时 P95 等于最大值。每项重复访问有 30 个样本，同轮样本共享进程和缓存。

```powershell
$historyReport = Get-Content -Raw -Encoding UTF8 dist/history.json | ConvertFrom-Json
$historyReport.engines.relayouter.fresh_to_first_page
$historyReport.engines.magpie.fresh_to_first_page
$historyReport.engines.relayouter.pages.deep
$historyReport.engines.magpie.pages.deep
```
