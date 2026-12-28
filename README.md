# Relayouter

Windows 原生桌面客户端。MyGo 负责窗口与绘制，Magpie 提供网关、供应商和会话能力，Relayouter 维护本地用量索引。

## 本地开发

在 Windows PowerShell 或 PowerShell 7 中运行。Go 版本要求见 [go.mod](go.mod)，当前在 Windows amd64、Go 1.27.4 下验证。

| 命令 | 用途 |
| --- | --- |
| `.\build.ps1` | 检查通过后构建 `dist\Relayouter.exe` |
| `.\build.ps1 -Task Check` | 检查格式、依赖、静态分析并运行测试 |
| `.\build.ps1 -Task Build` | 直接构建，适合本地迭代 |
| `go run -tags nogui .` | 在控制台启动原生客户端 |

`nogui` 控制 Magpie 的原版 GUI。Relayouter 的 MyGo 窗口由根包启动。

## 代码入口

| 位置 | 职责 |
| --- | --- |
| [main.go](main.go)、[shell.go](shell.go)、[window.go](window.go) | 应用生命周期、导航、快捷键和窗口布局 |
| [workspace.go](workspace.go) | 异步加载、过期请求取消、跨页面失效 |
| [internal/magpieapi](internal/magpieapi) | 进程内管理接口、JSON、增量响应头、归档错误映射 |
| [worker.go](worker.go)、[internal/stats](internal/stats) | 子进程读取账本、发布 SQLite 索引，主进程读取快照和分页结果 |
| [usage_view.go](usage_view.go) | 用量入口。概览见 `overview.go`，额度见 `quota*.go`，会话统计见 `activity_*.go`，上下文见 `context_*.go` |
| [conversations.go](conversations.go) | 会话管理、搜索与阅读，相关实现位于 `session_*.go` |
| [assets](assets)、[design](design) | 嵌入程序的插画与字体、原始设计资料 |

模块路径位于 `github.com/yetone/magpie` 下，以满足 Go 对上游 `internal` 包的导入限制。升级 Magpie 时，先跑 `TestUsageHandler` 检查管理接口，再跑 `TestSnapshotMatchesMagpie` 对照统计口径。部分页面仍直接依赖上游数据类型和业务函数。

## 专项验证

以下命令分别在独立的 PowerShell 会话中运行。界面预览使用合成数据，账本对照读取本机历史，在临时目录建立测试索引。

```powershell
$env:RELAYOUTER_PREVIEWS = 'dist\previews'
go test -trimpath -tags nogui -count=1 -run '^TestPreview$' .
```

```powershell
$env:RELAYOUTER_CHECK_LOCAL = '1'
$env:RELAYOUTER_CHECK_BREAKDOWNS = '1'
go test -trimpath -tags nogui -timeout 22m -count=1 -run '^TestInstalledLedger$' -v ./internal/stats
```
