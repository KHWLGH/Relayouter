[← 开发指南](../../docs/DEVELOPMENT.md) · [English](README.en.md)

# Windows 桌面性能测试

[性能实测](../../docs/PERFORMANCE.md)使用[三轮开发版样本](../../benchmarks/development/2027-01-01/README.md)。复测前用 Quick 检查环境。测直接打开用量页选 Startup，网关就绪立即开窗选 EarlyTray，比较内存与恢复选 Standard。Soak 只观察持续驻留托盘的资源占用。

测试支持 Windows x64 和 ARM64，记录 Relayouter、Magpie 默认模式和轻量模式的内存、CPU、显存及窗口响应时间。请求列表绘制只测 Relayouter。

## 运行

需要 PowerShell 7.4 或更高版本、[项目指定的 Go](../../go.mod)、已登录的 GitHub CLI、WebView2，以及支持 `PROCESS_MEMORY_COUNTERS_EX2` 的 Windows。请在仓库根目录运行。测试期间请勿操作测试窗口。

```powershell
./tools/benchmark/run.ps1
./tools/benchmark/run.ps1 -Mode Startup -ObserveContent
./tools/benchmark/run.ps1 -Mode Startup -Rows 100000 -ObserveContent
./tools/benchmark/run.ps1 -Mode EarlyTray -ObserveContent
./tools/benchmark/run.ps1 -Mode Standard
./tools/benchmark/run.ps1 -Mode Standard -ObserveContent
./tools/benchmark/run.ps1 -Mode Standard -Rows 100000 -Executable ./dist/Relayouter.exe
./tools/benchmark/run.ps1 -Mode Soak -Hours 8
```

| 模式 | 每种配置的轮数 | 只在托盘运行 | 打开主窗口 | 关窗回托盘 | 再次打开 |
| --- | ---: | ---: | ---: | ---: | ---: |
| Quick（默认） | 1 | 10 秒 | 5 秒 | 5 秒 | 5 秒 |
| Standard | 3 | 75 秒 | 10 秒 | 70 秒 | 5 秒 |
| Soak | 1 | 每种配置默认 8 小时 | — | — | — |

- **Quick** 约两分钟，适合验证环境。关窗 5 秒时，两款程序都还保留着渲染资源。
- **Standard** 约 25 分钟。每轮调整启动顺序。Relayouter 初次关窗后保留 GPU 资源 20 秒。若上次隐藏 20 至 60 秒就恢复，下一次快速关窗可延长保留期，最多 60 秒。Magpie 轻量模式在 30 到 60 秒后释放 WebView2。
- **Soak** 对比启动后第 75 秒和长测结束时的托盘内存。`-Hours` 是单个配置的运行时间，默认三组共约 24 小时。长测只采集托盘资源，最后检查网关转发。

脚本默认从源码构建 Relayouter。`-Executable` 只指定桌面程序，Quick 和 Standard 的离屏界面与历史接口测试仍由当前工作区构建，报告会标注来源。比较不同构建时先核对可执行文件摘要和源码版本。脚本按 `go.mod` 锁定的版本下载同架构的 Magpie，核对发行文件的 SHA-256、Go 模块版本、网关进程 ID 和应用版本。

## 从打开到看见内容

这两组独立测试都需要 `-ObserveContent` 和至少一条记录，每种配置运行 3 轮，轮换启动顺序。每轮使用全新的便携目录，操作系统、驱动和文件缓存可能已经预热。请使用简体中文默认布局、解锁的交互桌面，避免遮挡测试窗。结果写入 `startup.md` 和 `results.json`，不用于发布。

- **Startup** 从创建进程前开始，同时观察网关与窗口。Relayouter 直接启动，Magpie 使用 `gui usage`，两边都看用量概览。窗口可见 5 秒后，工具尝试点击「请求」，从发送事件起再采集 2.5 秒。它校验尺寸、窗口层级、控件类型和测试进程树，向窗口投递消息，不移动系统鼠标。校准或数据区域检查失败时跳过点击。
- **EarlyTray** 从托盘启动，网关就绪且托盘宿主可用时立即发送左键事件，观察 5 秒。Gateway、Event 和 LaunchReference 从创建进程前计时，其他列从点击计时。这里保留各自的默认页面，可能看到不同内容。对照 Quick 和 Standard 时要考虑托盘预热和渲染资源回收。

Startup 的 `-Rows` 是所有日志行数。每条间隔一秒，结束于本次测试开始前一秒。`TodayRows` 记录按本地日期落在今天的条数。当天没有样本或运行期间跨日时请重新测试。早期数据可能缺少这个字段。

Visible 是系统报告窗口可见，Response 是窗口能响应空消息，FirstSample 是首次有效采样。Detail 只要求内部区域连续两帧有足够对比度，可能包含占位内容。Reference 和 Requests 使用下面的整窗匹配规则。首次样本已经匹配时，无法确认画面更早何时出现。

CountRegion 用同样的像素规则分别匹配 Relayouter 今日请求数和 Magpie 今日未计价数，模拟请求均未计价。FirstCount 以该区域为参考，在两款应用中都检查原位置与下移 42 个逻辑像素的位置，取两者较早的时间。每个位置独立要求连续两帧匹配。这样可以计入进度条把内容下推时的预览。RequestRegion 分别取 Relayouter 首行模型及供应商和 Magpie 请求合计，后者的明细行在首屏下方。局部区域按约 647 × 593 逻辑像素的客户区校准。布局变化、加载未完成及数字附近的固定文字可能干扰结果。工具不做文字识别，无法确认读数正确、所有记录加载完成或可以交互。各轮的缺测保留在报告中，任一轮缺测就不报告该项中位数。

## 如何读桌面数据

Quick 和 Standard 将两款程序的托盘左键操作统一设为打开主窗口。Relayouter 默认左键打开快捷面板。这两种模式只向这次启动的进程发送托盘事件和关窗消息。它大约每 2 毫秒检查一次窗口，直到窗口可见、未最小化，并能响应 `WM_NULL`。图表加载和屏幕刷新可能稍晚完成。

可见、响应和画面时间都从同一次托盘事件开始。加上 `-ObserveContent` 可在交互式桌面估计画面显示时间。工具将自己的测试窗置顶，前 2 秒以 16 毫秒为定时器间隔从合成桌面读取客户区，缩为 80 × 60，在内存中比对，不保存图片。运行期间请保持屏幕解锁，避免其他窗口覆盖测试窗。置顶与读取像素会影响桌面合成开销，请只比较相同模式下的结果。

画面比对以该窗口在阶段末的画面为参考，排除外圈 10%，检查横向和纵向相邻像素。任一颜色通道相差至少 48 的像素对算作特征，参考图至少要有 32 对。连续两帧各有至少 80% 的特征匹配时，记录第一帧的采样结束时间。匹配要求两个像素的各通道偏差都不超过 20。工具检查九个位置的遮挡情况，窗口尺寸变化或检测到遮挡的帧不参与匹配。小浮窗仍可能影响结果，实际间隔取决于读回耗时和调度。加载动画、遮挡和驱动差异可能导致缺测。此指标无法判断数据是否加载完毕。未启用、缺测或旧归档没有的项目显示为横线。

`-Rows` 决定桌面程序读到的模拟请求数，默认 10,000 条。每次启动都使用新的便携目录、相同的记录和本机模拟供应商。测试关闭自动更新、账号发现和产品统计，使用临时用户目录和模拟凭据。Magpie 启动时会注册 `magpie://`，工具会保存并在正常清理时恢复原有关联。强行结束测试进程可能中断恢复。

每轮将 `ALLUSERSPROFILE` 和 `ProgramData` 一起指向该轮的隔离目录，不继承宿主用户数据。结果中 `IsolatedAllUsersProfile` 为 true 时使用这一环境。旧版工具缺少 `ALLUSERSPROFILE`，在实测的 Intel 核显上会显著改变首次绘制及关窗后的内存，跨版本对照请用同一版工具复测两端。每次都新建便携目录，系统和驱动缓存不清空。

`samples.csv` 每秒一行。按 `app`、`round` 和 `phase` 选择要查看的采样段。`seconds` 从各阶段的起点算起。

| 阶段 | 起点 |
| --- | --- |
| `tray` | 网关首次返回匹配的进程 ID 和版本 |
| `open` | 第一次从托盘打开窗口，窗口已能响应消息 |
| `hidden` | 发送关闭消息后，窗口已隐藏 |
| `restored` | 再次从托盘打开窗口，窗口已能响应消息 |

- 分别累计 Windows Job 所有进程的私有工作集和私有提交量，包含 WebView2 和索引进程。两项有重叠，不能相加。各阶段取最后 5 次读数的中位数，再取各轮的中位数。
- 整轮平均内存按实际采样间隔在各阶段内做梯形积分，再除以这些阶段的总采样时长。阶段间不插值。峰值取整轮每秒样本的最大值。整轮 CPU 秒取最后一个样本的 Job 累计时间，包括启动和已退出的进程。上述指标均先逐轮计算，再取中位数。
- CPU 用整个阶段的进程树累计 CPU 时间增量除以经过的时间和逻辑处理器数，包括后台建索引的开销。
- 显存来自 Windows 的 `GPU Process Memory` 计数器，按进程和显卡汇总。多进程共享的资源可能重复计入。缺少读数时 CSV 留空，报告用横线标明。显存和私有工作集分别统计。

## 请求列表的绘制时间

Quick 和 Standard 都会单独运行 [Relayouter 界面测试](../../internal/desktop/bench_ui_test.go)。它用 10 万条模拟请求建好索引，打开用量概览，切到请求列表，翻到第 2 页，跳至第 801 页，再筛选失败请求并连续向下滚动 20 行。预热 1 轮后测 10 轮，逐次检查页码、行序和可见记录。

MyGo 在 660 × 600 的画布上用软件绘制。计时覆盖点击或滚动事件到目标记录绘制完成的过程，翻页和筛选包含读取 SQLite 索引的时间。测试使用自己的消息通道，Windows 桌面合成和显示器刷新在计时范围之外。单独复测可运行以下命令。

```powershell
$previousUI = $env:RELAYOUTER_BENCH_UI
try {
    $env:RELAYOUTER_BENCH_UI = Join-Path $PWD 'dist/benchmark/ui-only/ui.json'
    go test -trimpath -tags nogui -count=1 -run '^TestRelayouterBenchUI$' ./internal/desktop
} finally {
    $env:RELAYOUTER_BENCH_UI = $previousUI
}
```

## 接口回归

- [历史接口测试](history/README.md)分两套独立测量。主报告要求同页列表和按模型趋势图都可用，检查行序和每个时间桶、每个模型的请求数与 Token，分别记录首次建库、复用原目录重启、六步首访和预热后重复。Magpie 还准备排行。原分页接口数据保留在明细里。Quick 使用 1 万条记录，Standard 使用 10 万条。两套都不含 UI 绘制。
- 每次桌面采样结束后，脚本向本机网关发送 JSON 和 SSE 请求。每种响应分别测 1、8、32 并发。预热后，Quick 每组发送 32 个请求，其余模式发送 128 个。模拟供应商立即回复。工具检查每条回复，记录首字节时间、完整响应时间和吞吐量。

## 复核与归档

`dist/benchmark/` 下每次运行都有独立目录。中英文桌面报告使用同一张 `benchmark-memory.png`。开发者可以查看 `diagnostics.md` 里的接口结果，或检查原始文件。

| 文件 | 内容 |
| --- | --- |
| `results.json` | 两款程序的版本和当前模式的逐轮原始记录 |
| `startup.md` | Startup 或 EarlyTray 的窗口、内容和分阶段耗时 |
| `samples.csv` | 按时间排列的桌面资源读数 |
| `ui.json` | Relayouter 的界面操作和滚动样本 |
| `history.json` | 两个分页接口的查询样本和校验结果 |

开发构建的原始记录与版本归档分开保存。[开发样本说明](../../benchmarks/development/2027-01-01/README.md)给出了从 JSON 生成报告的命令。

归档前，确保 Relayouter 和分页测试程序来自同一提交，构建时工作区没有未提交的修改。检查 Standard 结果后，用 `report.ps1 -InputFile <结果目录>/results.json -Publish` 归档数据，也可以在启动测试时直接加 `-Publish`。

```powershell
./tools/benchmark/run.ps1 -Mode Standard -Publish
./tools/benchmark/report.ps1 -InputFile ./benchmarks/0.1.0/results.json
```

第一条命令把三份 JSON 和接口明细写入 `benchmarks/<版本>/`，双语报告和图表保存在本次运行的输出目录。同一版本再次归档会替换上次数据。第二条命令从归档重新生成报告，输出到 `dist/benchmark/0.1.0-preview/`。

[Windows Benchmark](../../.github/workflows/benchmark.yml) 在主分支的 Go 代码、依赖或测试工具变化时运行 Quick，也可手动选择 Standard。云端结果保留 14 天，适合同一次运行内的对照。
