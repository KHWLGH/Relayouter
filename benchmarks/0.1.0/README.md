# Relayouter 0.1.0 · Windows x64

[性能实测](../../docs/PERFORMANCE.md) · [Benchmarks](../../docs/PERFORMANCE.en.md)

2027-01-01 在同一台电脑上用 `e7e0ad6` 的干净检出构建发布候选。5 组桌面测试共 45 次启动，均校验程序哈希。后续汇总文档和数据的提交不参与计时。只要切换到下方提交，就能取得本轮源码与测试工具。

All 45 launches on January 1, 2027 used the same pair of hash-checked binaries. The desktop, history, and offscreen UI tests came from the same clean candidate checkout. The later documentation and sample commit is separate. Check out the revision below to repeat the tests.

| 构建与环境 / Build and environment | 标识 / Identifier |
| --- | --- |
| Relayouter 0.1.0 · Go 1.27.5 | `e7e0ad6f619d83628578b090d13a3fc0ccb282e2` |
| Relayouter.exe SHA-256 | `89b1961218f5e69115ed7fbab1002556c7c8addc0674d3ed7e42ef3ddcba0851` |
| [Magpie v0.1.8124](https://github.com/yetone/magpie/releases/tag/v0.1.8124) · Go 1.26.12 · SHA-256 | `9e45d08e586441c534c008567fb17afbb0d5d55c94205d3c96ab127bf0bdfcb0` |
| Windows 10.0.26300 x64 · UTC+8 | Intel Core Ultra 9 285H · 16 logical CPUs |
| 显示 / Display | Intel Arc 140T · 32.0.101.9261 · 3200 × 2000 · 165 Hz · 192 DPI |

## 原始样本 · Raw samples

| 组别 / Group | 记录 / Records |
| --- | --- |
| [直接启动 / Usage, 10,000](startup-10000/results.json) | 当天 / Today 10,000 |
| [直接启动 / Usage, 100,000](startup-100000/results.json) | 当天 / Today 57,601 |
| [网关刚就绪 / Early tray click](early-tray/results.json) | 10,000 |
| [标准周期 / Standard cycle](results.json) | 10,000 · [接口与网关明细 / API and gateway results](diagnostics.md) |
| [历史接口 / History APIs](history.json) | 100,000 · [离屏绘制 / Offscreen UI](ui.json) |
| [独立补测 / Usage repeat, 100,000](startup-100000-repeat/results.json) | 当天 / Today 59,237 |

每组中的每种配置各三轮，启动顺序轮换。每次使用全新便携目录和本机模拟供应商，同时隔离 `ProgramData` 与 `ALLUSERSPROFILE`，保留系统和驱动缓存。直接启动时两端打开用量概览。模拟请求全部未计价，分别匹配 Relayouter 的今日请求数和 Magpie 的今日未计价数。每条日志相隔一秒，只有当天记录计入这两个数字。托盘点击统一打开主窗口，各自默认页为用量和 Agents。

Each configuration ran three times per group in rotating order. Fresh portable directories isolated both profile variables. A local mock provider served requests. OS and driver caches remained intact. All synthetic rows were unpriced and one second apart. On direct launches the observer compared today's request count in Relayouter with today's unpriced count in Magpie. Tray clicks opened the main window on each default page, Usage and Agents respectively.

### 缺测与补测 · Missing observation and repeat

首次 10 万条测试中，Relayouter 第二轮切换到「请求」后未取得有效的末帧，故原组不报告该项中位数。用原程序重跑全部三种配置各三轮。下表保留两组，正文只引用原组的首屏。补测时间较晚，当天行数随之增加，不合并计算。

The final reference frame was unavailable after clicking Requests in Relayouter’s second 100,000-row run. The original group has no median for that metric. We repeated the full group for all three configurations. The later run had more rows for today. The summary uses the original startup timings and keeps the repeat separate.

| 毫秒 / ms | Relayouter | Magpie 默认 / Default | Magpie 轻量 / Lightweight |
| --- | ---: | ---: | ---: |
| 原组切页 / Original switch | — | 369.2 | 259.9 |
| 补测切页 / Repeat switch | 33.6 | 272.8 | 271.6 |
| 补测预览 / Repeat first count | 1,129.2 | 1,449.1 | 1,462.1 |
| 补测最终位置 / Repeat final position | 2,361.5 | 1,449.1 | 1,462.1 |

## 复测 · Run the tests

在 Windows x64 仓库根目录使用 PowerShell 7.4 或更高版本，准备好 Go 1.27.5、已登录的 GitHub CLI 和 WebView2。测试窗会置顶，请保持桌面解锁、无遮挡。下列各组共用第一次构建的桌面程序，历史接口和离屏绘制测试由同一份源码单独编译。每项分别轮换三种配置的启动顺序，测三轮，结果写入 `dist/benchmark/`。

Start in the repository root on Windows x64 using PowerShell 7.4 or later with Go 1.27.5, an authenticated GitHub CLI, and WebView2. Keep the desktop unlocked and test windows unobstructed. All groups use one desktop executable. The UI and history tests build separately from the same checkout. Each test rotates three configurations across three rounds and writes to `dist/benchmark/`.

```powershell
git worktree add --detach ../Relayouter-010-test e7e0ad6f619d83628578b090d13a3fc0ccb282e2
Set-Location ../Relayouter-010-test
./build.ps1 -Task Build -Arch amd64
$exe = (Resolve-Path ./dist/Relayouter.exe).Path
./tools/benchmark/run.ps1 -Executable $exe -ObserveContent -Mode Startup -Rows 10000
./tools/benchmark/run.ps1 -Executable $exe -ObserveContent -Mode Startup -Rows 100000
./tools/benchmark/run.ps1 -Executable $exe -ObserveContent -Mode EarlyTray -Rows 10000
./tools/benchmark/run.ps1 -Executable $exe -ObserveContent -Mode Standard -Rows 10000
./tools/benchmark/run.ps1 -Executable $exe -ObserveContent -Mode Startup -Rows 100000
```

[桌面方法](../../tools/benchmark/README.md) · [Desktop methodology](../../tools/benchmark/README.en.md) · [历史接口](../../tools/benchmark/history/README.md) · [History APIs](../../tools/benchmark/history/README.en.md)
