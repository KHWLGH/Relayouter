# 同版本 Magpie 对照测试

在带 WebView2 的 Windows x64 或 ARM64 桌面运行。需要系统支持 `PROCESS_MEMORY_COUNTERS_EX2`、PowerShell 7.4+、[项目指定的 Go](../../go.mod) 和已登录的 GitHub CLI。在仓库根目录执行。

```powershell
./tools/benchmark/run.ps1
./tools/benchmark/run.ps1 -Mode Standard
./tools/benchmark/run.ps1 -Mode Standard -Rows 100000 -Executable ./dist/Relayouter.exe
./tools/benchmark/run.ps1 -Mode Soak -Hours 8
```

| 档位 | 每组轮次 | 每轮托盘采样 | 每轮每种负载的请求数 |
| --- | ---: | ---: | ---: |
| Quick（默认） | 1 | 10 秒 | 32 |
| Standard | 3 | 75 秒 | 128 |
| Soak | 1 | 由 `-Hours` 指定，默认 8 小时 | 128 |

三组依次运行，Soak 的 8 小时设置合计约 24 小时。长测期间每秒记录托盘资源，结束后运行网关测试。Quick 用于验证环境，Magpie 轻量模式通常需要 30～60 秒才会释放隐藏窗口的 WebView。

## 请求历史

Quick 和 Standard 会在桌面测量前运行[请求历史对照](history/)。程序从当前源码构建，直接调用两套 Go 分页接口，使用独立的合成账本。`-Rows` 控制桌面测试的账本大小。`-Executable` 指定桌面程序。

| 档位 | 历史记录数 | 独立轮数 | 每轮额外预热 | 每轮重复访问 |
| --- | ---: | ---: | ---: | ---: |
| Quick | 10,000 | 1 | 1 | 2 |
| Standard | 100,000 | 3 | 1 | 10 |

单独测试其他规模可运行 `go run ./tools/benchmark/history -rows 500000 -out dist/history.json`。每轮从空缓存开始，依次测量首次导入与首页、翻页、筛选和重复访问。每次返回都校验行序、记录字段、匹配数量和 Token 合计。

## 桌面与网关

1. 脚本使用 `build.ps1 -Task Build` 构建本机架构。传入 `-Executable` 可直接测量已经解压的 Relayouter 发行版。脚本从 Go 模块读取内核版本，从上游同名标签获取对应架构的 Windows 桌面程序，校验 SHA-256、二进制 Go 模块信息、网关版本和 PID。
2. 每轮轮换 Magpie 默认、Magpie 轻量、Relayouter 的顺序。每次都使用独立便携目录和回环端口，生成相同的合成账本。`-Rows` 默认 10,000，支持 0～1,000,000。两端关闭账号发现、自动更新和产品统计，使用临时用户路径和模拟凭据。Magpie 启动会注册 `magpie://`，工具暂存并恢复它写入的关联项。对严格隔离有要求时可在独立 Windows 测试账号下运行。
3. 网关就绪后每秒采集 Windows Job 内进程的内存、进程数、累计 CPU 时间及 I/O 字节数。I/O 计数包括进程的多种读写。常规运行请保持供电、桌面环境和后台负载相近。
4. 每次采样结束后，在回环地址请求 `/v1/chat/completions`。JSON 和 SSE 各测 1、8、32 并发，预热后校验每条回复，记录 HTTP 首字节和完整响应时间。指标包含本机模拟供应商和客户端开销。

## 报告与归档

脚本在 `dist/benchmark/` 下输出独立目录，包含每秒资源数据 `samples.csv`、桌面与网关记录 `results.json`、双语 Markdown 和内存图。Quick 和 Standard 另存 `history.json`，其中包含请求历史的逐次耗时、样本数量和校验摘要。

```powershell
./tools/benchmark/run.ps1 -Mode Standard -Publish
./tools/benchmark/report.ps1 -InputFile ./benchmarks/0.1.0/results.json
```

`-Publish` 校验两项测试的版本、轮次、查询样本和网关负载，将 `results.json` 和 `history.json` 一并归档到 `benchmarks/<版本>/`，更新两份 README 中的实测段落及[中文报告](../../docs/BENCHMARKS.md)、[英文报告](../../docs/BENCHMARKS.en.md)和图表。归档时请使用同一提交的桌面程序与历史测试程序。也可在检查完输出后单独给 `report.ps1` 加 `-Publish`。此开关只写本地文件，同版本复测会替换该版本的归档。

用上面第二条命令从仓库中的 JSON 重绘报告时，预览写入 `dist/benchmark/0.1.0-preview/`。比较不同版本时，请核对机器、架构、账本规模和两端构建信息。旧版本的原始记录可以单独重绘。

[Windows Benchmark](../../.github/workflows/benchmark.yml) 在主分支的 Go 代码、依赖、构建脚本、基准工具或该工作流变化时运行 Quick，也可手动选择 Standard。云端输出保留 14 天，供同一轮内比较。公开数据使用固定设备复测，历史测量随原始 JSON 保存。
