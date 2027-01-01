[← 开发指南](../../docs/DEVELOPMENT.md) · [English](README.en.md)

# Windows 桌面性能测试

[0.1.0 原始数据](../../benchmarks/0.1.0/README.md) · [性能实测](../../docs/PERFORMANCE.md) · [历史接口方法](history/README.md)

对比 Relayouter、Magpie 默认模式和轻量模式。看启动用 `Startup`，看托盘首次唤起用 `EarlyTray`，看内存与恢复用 `Standard`。窗口响应、屏幕画面、历史接口和离屏绘制各自计时，不能相加。

## 运行

在 Windows x64 或 ARM64 的交互桌面上使用 PowerShell 7.4+、[项目指定的 Go](../../go.mod)、已登录的 GitHub CLI 和 WebView2。内存采样需要系统支持 `PROCESS_MEMORY_COUNTERS_EX2`。从仓库根目录运行所需命令。

```powershell
./tools/benchmark/run.ps1 -Mode Quick
./tools/benchmark/run.ps1 -Mode Standard -ObserveContent
./tools/benchmark/run.ps1 -Mode Startup -ObserveContent -Rows 10000
./tools/benchmark/run.ps1 -Mode Startup -ObserveContent -Rows 100000
./tools/benchmark/run.ps1 -Mode EarlyTray -ObserveContent
./tools/benchmark/run.ps1 -Mode Soak -Hours 8
```

| 模式 | 每种配置的轮数 | 每轮操作 |
| --- | ---: | --- |
| `Quick`（默认） | 1 | 托盘 10 秒 → 显示 5 秒 → 隐藏 5 秒 → 重开 5 秒。适合检查环境 |
| `Standard` | 3 | 托盘 75 秒 → 显示 10 秒 → 隐藏 70 秒 → 重开 5 秒 |
| `Startup` | 3 | 直接启动到用量概览，可见 5 秒后尝试切到请求页，再观察 2.5 秒 |
| `EarlyTray` | 3 | 网关和托盘宿主就绪后立即点击，窗口可见后观察 5 秒 |
| `Soak` | 1 | 每种配置在托盘运行 `-Hours` 小时，默认 8 小时，三组依次执行 |

每轮轮换程序顺序。`-Rows` 设置桌面日志总行数，默认 10,000。每条间隔一秒，最后一条在整次测试开始前一秒。每个进程组使用独立便携目录、相同的合成日志、模拟凭据和本机供应商。工具采用环境变量白名单，将 `ALLUSERSPROFILE` 和 `ProgramData` 指向同一临时目录，关闭自动更新、账号发现和产品统计。系统、文件和显卡驱动缓存可能已预热。

脚本默认构建 Relayouter，按 `go.mod` 下载同架构的 Magpie，核对上游发行文件 SHA-256、模块版本、网关 PID 和客户端版本。`-Executable` 只替换桌面及网关程序。Quick 和 Standard 的历史接口和离屏测试仍从工作区独立构建。对比前检查可执行文件摘要和源码版本。

Magpie 启动时会临时注册 `magpie://`。工具在正常清理时恢复原关联，强行结束进程可能中断恢复。

## 从打开到看见内容

Startup 和 EarlyTray 均要求 `-ObserveContent` 和至少一条日志。Quick 和 Standard 可选画面观测，Soak 不打开窗口。保持桌面解锁，使用简体中文默认布局，避免遮挡或操作测试窗。工具将测试窗置顶，读取系统合成后的客户区像素，仅在内存中比对。置顶和读回会影响测量，只比较相同选项的结果。

- **Startup** 从创建进程前开始，独立观察网关与窗口。Relayouter 直接启动，Magpie 使用 `gui usage`。`TodayRows` 是按本地日期计入今天的行数。当天无记录或测试跨日时需重跑。请求页从投递点击事件重新计时。只有读数区域匹配且尺寸、窗口层级、输入控件和所属进程树均符合预期时才点击。工具不移动鼠标，跳过时报告原因。
- **EarlyTray** 保留各自的默认首页，页面内容有差异。`Gateway`、`Event` 和 `LaunchReference` 从创建进程前计时，其余列从发送托盘左键事件计时。
- **Quick 和 Standard** 统一托盘左键打开主窗口。可见、响应与画面时间从同一次托盘点击开始，重开时重新计时。启用观测后，在点击后前 2 秒采样，以本阶段结束时的画面为参考。恢复时可能先看到上次的画面。

| 报告字段 | 观测内容 |
| --- | --- |
| `Visible`、`Response` | 系统报告窗口可见、窗口线程回复 `WM_NULL` |
| `FirstSample`、`Detail` | 首次有效画面采样、连续两个样本的内部区域均有足够对比度。占位画面也可能符合条件 |
| `Reference`、`Requests` | 打开后或切页后，画面主要特征连续两次匹配阶段末参考图 |
| `CountRegion`、`FirstCount` | 前者匹配概览读数最终位置。后者在两端额外检查下移 42 个逻辑像素的位置，取较早匹配，覆盖有进度条时的预览 |
| `RequestRegion` | Relayouter 首行模型与供应商，Magpie 请求合计。Magpie 明细在首屏下方，两端目标不同 |

概览分别取 Relayouter 今日请求数和 Magpie 今日未计价数。合成请求均未计价。局部区域按约 647 × 593 逻辑像素校准。匹配只比较像素，无法确认数字正确、索引完成或页面可交互。若首次采样已经匹配，只能知道此时已显示。任一轮缺测则该项中位数留空。

采样定时器间隔 16 毫秒，实际间隔受读回次数和调度影响。每幅整窗或区域图缩至 80 × 60，排除外圈 10%。横向或纵向相邻像素的任一颜色通道差至少 48 即为特征。参考图至少要有 32 对特征，样本中至少 80% 的特征对两端各通道偏差均不超过 20 才算匹配。同一位置连续两次匹配时取首次采样结束时间。尺寸变化或九点检查发现遮挡会导致样本失效，小浮窗仍可能干扰结果。

## 如何读桌面数据

`samples.csv` 按 `app`、`round`、`phase` 记录约每秒一次的读数。`seconds` 在每个阶段重新计时。`tray` 从网关首次返回正确的 PID 和版本开始，`open` 和 `restored` 从窗口能响应消息开始，`hidden` 从关窗返回托盘开始。

- 每次累加 Windows Job 内所有进程的私有工作集和私有提交量，包含 WebView2 和索引进程。两项有重叠。阶段读数取最后五次采样的中位数，再取各轮中位数。Soak 对照第 71–75 秒和最后五次采样。
- 整轮均值按阶段内实际采样间隔做梯形积分，除以总采样时长。阶段间不插值。峰值取每轮采样最大值。先逐轮计算，再取中位数。
- 阶段 CPU 使用率为 Job 累计 CPU 时间增量除以阶段时长及逻辑处理器数。整轮 CPU 秒从进程启动累计到重开末次采样，包含已经退出的子进程。
- 显存按 `GPU Process Memory` 计数器汇总进程和适配器。共享分配可能重复计入，缺测留空。与进程内存分开看。

Quick 隐藏 5 秒时通常仍保留渲染资源。Relayouter 首次隐藏 20 秒后释放 GPU 资源，近期反复切换时最长保留 60 秒。Magpie 轻量模式通常等到连续两次 30 秒检查均处于隐藏状态才释放 WebView2。比较回收后的恢复请用 Standard。

## 请求列表的绘制时间

Quick 和 Standard 单独运行 [Relayouter 离屏测试](../../internal/desktop/bench_ui_test.go)。使用 10 万条模拟请求和已建索引，从概览切至请求列表，翻到第 2 页、跳至第 801 页、筛选失败请求，再逐行滚动 20 次。预热 1 轮，测 10 轮，校验页码、行序和可见记录。

MyGo Tester 在 660 × 600 画布上以软件方式离屏绘制。计时包括输入、读取索引及绘制目标记录，排除桌面合成和显示器刷新。此项仅测 Relayouter，桌面程序继续使用 GPU 渲染。

## 接口回归

- [历史接口测试](history/README.md)使用独立日志，Quick 为 1 万行，Standard 为 10 万行。对齐列表、汇总和模型趋势图，分别记录首次建库、重启和完整查询序列。单独分页的结果保留在接口明细。
- Quick、Standard 和 Soak 在桌面采样后向本机网关发送 JSON 与 SSE 请求，分别使用 1、8、32 并发。每组预热后 Quick 测 32 个请求，其余两种模式测 128 个。模拟服务立即回复。吞吐量取各轮中位数，首字节和完整响应耗时合并各轮后计算分位数。

## 复核与归档

本地输出位于 `dist/benchmark/` 下的独立目录。`results.json` 记录桌面测试。Startup 与 EarlyTray 另写 `startup.md`。其余模式输出 `samples.csv`、双语报告、内存图和 `diagnostics.md`。Quick 与 Standard 还生成 `history.json` 和 `ui.json`。

从 [0.1.0 归档](../../benchmarks/0.1.0/README.md)重生成报告时，将启动样本复制到预览目录。`startup.ps1` 会在输入文件旁写报告。

```powershell
$archive = './benchmarks/0.1.0'
$preview = './dist/benchmark/0.1.0-preview'
./tools/benchmark/report.ps1 -InputFile "$archive/results.json"
foreach ($name in 'startup-10000', 'startup-100000', 'early-tray', 'startup-100000-repeat') {
    [void][IO.Directory]::CreateDirectory("$preview/$name")
    Copy-Item -LiteralPath "$archive/$name/results.json" -Destination "$preview/$name/results.json"
    ./tools/benchmark/startup.ps1 -InputFile "$preview/$name/results.json"
}
```

新版本归档前，确认桌面程序和历史测试从同一干净提交构建。检查 Standard 结果后，`report.ps1 -InputFile <本地结果目录>/results.json -Publish` 会写入该版本的三份 JSON 和接口明细，**同版本已有文件会被替换**。启动测试单独保存。复查冻结的 0.1.0 数据请只用上面的预览命令。

[Windows Benchmark](../../.github/workflows/benchmark.yml) 在主分支匹配指定路径的推送上运行 Quick，也支持手动选择 Standard。Windows x64 结果保留 14 天。
