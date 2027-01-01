# 2027-01-01 开发版样本 · Development samples

[性能实测](../../../docs/PERFORMANCE.md) · [Benchmarks](../../../docs/PERFORMANCE.en.md) · [桌面测试](../../../tools/benchmark/README.md) · [Desktop tests](../../../tools/benchmark/README.en.md) · [历史接口](../../../tools/benchmark/history/README.md) · [History APIs](../../../tools/benchmark/history/README.en.md)

这组 Windows x64 测试使用基于 `295fab8` 的两个本地开发构建，时间为 2027-01-01 UTC。两者均含未提交的修改，早于后续回归修复。桌面二进制的 SHA-256 见下表。单凭提交号无法还原测试构建。正式 [0.1.0 归档](../../0.1.0/)保留原口径。

These Windows x64 measurements were taken on January 1, 2027 UTC. Both local builds included uncommitted changes on top of `295fab8` and predate the subsequent regression fixes. The commit alone cannot reproduce the measured binaries. The [0.1.0 archive](../../0.1.0/) retains its original methodology.

| 桌面程序 / Desktop build | SHA-256 |
| --- | --- |
| Relayouter 本轮 / Current run | `2607310a87467ee5e873cf2f15350f07b8511a99faa1e04974eec25d72263479` |
| Relayouter 优化前 / Baseline | `a87fbf66e6d1ea09915193969cb63c6e3e27967167b54dbb3f076d636ca9c682` |
| Magpie v0.1.8124 | `9e45d08e586441c534c008567fb17afbb0d5d55c94205d3c96ab127bf0bdfcb0` |

## 原始数据 · Raw data

| 场景 / Scenario | JSON |
| --- | --- |
| 标准周期 / Standard cycle | [桌面 / Desktop](standard/results.json) · [历史 / History](standard/history.json) · [离屏绘制 / Offscreen UI](standard/ui.json) |
| 直接启动用量页 / Launch into Usage | [10,000](startup-10000/results.json) · [100,000](startup-100000/results.json) |
| 网关刚就绪就打开 / Early tray click | [10,000](early-tray/results.json) |
| 优化前 / Baseline | [启动 / Launch](baseline/startup.json) · [隐藏 / Hidden](baseline/hidden.json) · [历史 / History](baseline/history.json) |

桌面测试统一设置了 `ALLUSERSPROFILE` 和 `ProgramData`。1 万条日志时，首次匹配用量数字的三轮中位数从 711.9 ms 降至 577.1 ms。隐藏 70 秒后的私有工作集，优化前仅测一次为 46.0 MiB，本轮三次中位数为 45.3 MiB。这组数据不足以证明隐藏内存改善。启动样本采集时尚无 `TodayRows` 字段，文件名指日志总行数，概览只显示当天记录。

All desktop runs set both profile variables. With 10,000 log entries, the three-round median time to the first count match fell from 711.9 to 577.1 ms. After 70 seconds hidden, the single baseline reading was 46.0 MiB versus a median of 45.3 MiB across three current runs. This is insufficient evidence of a memory improvement. The startup samples predate `TodayRows`. File names give the total log size. Only today's records contribute to the count.

## 10 万条历史接口对照 · History API comparison with 100,000 rows

| Relayouter（ms） | 新库首屏数据 / Fresh list + chart | 重启 / Restart | 预热六步 / Warm P50 | Warm P95 |
| --- | ---: | ---: | ---: | ---: |
| [补测旧版 / Baseline rerun](pages/baseline.json) | 2,276.43 | 86.19 | 1.94 | 2.70 |
| [新版改回 16 KiB / Updated, 16 KiB](pages/16k.json) | 1,904.10 | 83.65 | 1.70 | 2.36 |
| [新版 32 KiB / Updated, 32 KiB](pages/32k.json) | 1,757.99 | 82.80 | 3.71 | 4.35 |

主测试中新库首次取得列表和图表的耗时从 2,307.85 降至 1,768.75 ms，预热后六步从 1.94 增至 3.56 ms。旧版计时期间有一次额外的链接任务。上表为独立补测，排除了该干扰。两组新版仅改变新库的 SQLite 页大小。各文件取 `engines.relayouter.page_and_chart` 下的 `fresh_to_first_page`、`restart_to_first_page` 和 `warm_sequence`。首访、重启各三次，预热后六步合计 30 次。

In the main comparison, the first list and chart took 2,307.85 ms before the changes and 1,768.75 ms afterwards. The warm sequence went from 1.94 to 3.56 ms. A separate link job overlapped the original baseline. The table shows independent reruns without that job. Only the SQLite page size for new databases changed between the two updated builds. Use the three fields listed above for three fresh reads, three restarts and 30 warm sequences.

## 从样本重建报告 · Regenerate reports

在仓库根目录用 Windows 上的 PowerShell 7.4 或更高版本执行。命令只对副本生成标准报告和三份启动报告，最后输出目录路径。复测新构建请按页首的测试说明操作。

Run from the repository root using PowerShell 7.4 or later on Windows. This writes the standard and three startup reports to a fresh copy and prints its path. For new measurements, see the test instructions above.

```powershell
$raw = './benchmarks/development/2027-01-01'
$dest = Join-Path $PWD ("dist/perf-preview-" + [guid]::NewGuid().ToString('N'))
Copy-Item -LiteralPath $raw -Destination $dest -Recurse
./tools/benchmark/report.ps1 -InputFile "$dest/standard/results.json"
foreach ($mode in 'startup-10000','startup-100000','early-tray') {
    ./tools/benchmark/startup.ps1 -InputFile "$dest/$mode/results.json"
}
$dest
```
