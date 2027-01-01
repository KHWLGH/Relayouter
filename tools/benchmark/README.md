[← 开发指南](../../docs/DEVELOPMENT.md) · [English](README.en.md)

# Windows 桌面性能测试

[性能实测](../../docs/PERFORMANCE.md)列出了最近一次归档的结果。复测时先用 Quick 检查环境，再用 Standard 比较三种配置。Soak 用于长时间观察托盘内存占用。

测试支持 Windows x64 和 ARM64，记录 Relayouter、Magpie 默认模式和轻量模式的内存、CPU、显存及窗口响应时间。请求列表绘制只测 Relayouter。

## 运行

需要 PowerShell 7.4 或更高版本、[项目指定的 Go](../../go.mod)、已登录的 GitHub CLI、WebView2，以及支持 `PROCESS_MEMORY_COUNTERS_EX2` 的 Windows。请在仓库根目录运行。测试期间请勿操作测试窗口。

```powershell
./tools/benchmark/run.ps1
./tools/benchmark/run.ps1 -Mode Standard
./tools/benchmark/run.ps1 -Mode Standard -Rows 100000 -Executable ./dist/Relayouter.exe
./tools/benchmark/run.ps1 -Mode Soak -Hours 8
```

| 模式 | 每种配置的轮数 | 只在托盘运行 | 打开主窗口 | 关窗回托盘 | 再次打开 |
| --- | ---: | ---: | ---: | ---: | ---: |
| Quick（默认） | 1 | 10 秒 | 5 秒 | 5 秒 | 5 秒 |
| Standard | 3 | 75 秒 | 10 秒 | 70 秒 | 5 秒 |
| Soak | 1 | 每种配置默认 8 小时 | — | — | — |

- **Quick** 约两分钟，适合验证环境。关窗 5 秒时，两款程序都还保留着渲染资源。
- **Standard** 约 25 分钟。每轮调整启动顺序。Relayouter 在关窗 20 秒后释放渲染资源，Magpie 轻量模式在 30 到 60 秒后释放 WebView2。
- **Soak** 对比启动后第 75 秒和长测结束时的托盘内存。`-Hours` 是单个配置的运行时间，默认三组共约 24 小时。长测只采集托盘资源，最后检查网关转发。

脚本默认从源码构建 Relayouter。用 `-Executable` 可以指定已有的桌面程序。脚本按 `go.mod` 锁定的版本下载同架构的 Magpie，核对发行文件的 SHA-256、Go 模块版本、网关进程 ID 和应用版本。

## 如何读桌面数据

测试将两款程序的托盘左键操作统一设为打开主窗口。Relayouter 默认左键打开快捷面板。工具只向这次启动的进程发送托盘事件和关窗消息。它大约每 2 毫秒检查一次窗口，直到窗口可见、未最小化，并能响应 `WM_NULL`。图表加载和屏幕刷新可能稍晚完成。

`-Rows` 决定桌面程序读到的模拟请求数，默认 10,000 条。每次启动都使用新的便携目录、相同的记录和本机模拟供应商。测试关闭自动更新、账号发现和产品统计，使用临时用户目录和模拟凭据。Magpie 启动时会注册 `magpie://`，工具会保存并恢复原有关联。

`samples.csv` 每秒一行。按 `app`、`round` 和 `phase` 选择要查看的采样段。`seconds` 从各阶段的起点算起。

| 阶段 | 起点 |
| --- | --- |
| `tray` | 网关首次返回匹配的进程 ID 和版本 |
| `open` | 第一次从托盘打开窗口，窗口已能响应消息 |
| `hidden` | 发送关闭消息后，窗口已隐藏 |
| `restored` | 再次从托盘打开窗口，窗口已能响应消息 |

- 内存使用 Windows Job 中所有进程的私有工作集之和，包含 WebView2 和索引进程。先取各阶段最后 5 次读数的中位数，再取各轮的中位数。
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

- [分页接口测试](history/README.md)直接调用两款程序的 Go 接口。Quick 使用 1 万条记录，Standard 使用 10 万条。首次加载包括打开数据库和建立索引的时间。Magpie 的接口还会准备图表数据和排行。
- 每次桌面采样结束后，脚本向本机网关发送 JSON 和 SSE 请求。每种响应分别测 1、8、32 并发。预热后，Quick 每组发送 32 个请求，其余模式发送 128 个。模拟供应商立即回复。工具检查每条回复，记录首字节时间、完整响应时间和吞吐量。

## 复核与归档

`dist/benchmark/` 下每次运行都有独立目录。中英文桌面报告使用同一张 `benchmark-memory.png`。开发者可以查看 `diagnostics.md` 里的接口结果，或检查原始文件。

| 文件 | 内容 |
| --- | --- |
| `results.json` | 两款程序的版本、各阶段采样、窗口响应时间和网关测试 |
| `samples.csv` | 按时间排列的桌面资源读数 |
| `ui.json` | Relayouter 的界面操作和滚动样本 |
| `history.json` | 两个分页接口的查询样本和校验结果 |

归档前，确保 Relayouter 和分页测试程序来自同一提交，构建时工作区没有未提交的修改。检查 Standard 结果后，用 `report.ps1 -InputFile <结果目录>/results.json -Publish` 归档数据，也可以在启动测试时直接加 `-Publish`。

```powershell
./tools/benchmark/run.ps1 -Mode Standard -Publish
./tools/benchmark/report.ps1 -InputFile ./benchmarks/0.1.0/results.json
```

第一条命令把三份 JSON 和接口明细写入 `benchmarks/<版本>/`，双语报告和图表保存在本次运行的输出目录。同一版本再次归档会替换上次数据。第二条命令从归档重新生成报告，输出到 `dist/benchmark/0.1.0-preview/`。

[Windows Benchmark](../../.github/workflows/benchmark.yml) 在主分支的 Go 代码、依赖或测试工具变化时运行 Quick，也可手动选择 Standard。云端结果保留 14 天，适合同一次运行内的对照。
