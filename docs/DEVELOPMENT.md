[← 使用手册](README.md) · [English](DEVELOPMENT.en.md) · [贡献指南](../CONTRIBUTING.md)

# 开发、测试与发布

[本地开发](#本地开发) · [代码入口](#代码入口) · [测试](#桌面和网关测试) · [专项验证](#专项验证) · [兼容性](#兼容性验证范围) · [手册](#维护版本历史与图文指南) · [发布](#生成签名更新包)

## 本地开发

使用 Windows x64 或 ARM64、PowerShell 7.4+ 和 [go.mod](../go.mod) 指定的 Go 版本。下面的命令都从仓库根目录运行。

```powershell
go version
go list -m github.com/egoist/mygo github.com/yetone/magpie
.\build.ps1 -Task Build
.\dist\Relayouter.exe
```

[构建脚本](../build.ps1)通过 [enginebuild](../internal/enginebuild/main.go) 为锁定的 Magpie 生成临时 Go overlay，选择辅助命令和本机管理接口，适配程序名称、隐私与备份行为。脚本还会在 Magpie 写入 `providers.json` 和 `settings.json` 前保留[导入配置](MIGRATION.md)中的未知字段。桌面程序依赖脚本生成的精简网关，直接运行 `go build .` 或 `go run .` 无法生成桌面程序。可用 `go test` 单独测试不依赖构建适配的包。

网关基线固定为 Magpie `v0.1.8292`。构建脚本排除作品运行时和页面同步代码，[精简规则](../internal/enginebuild/trim.go)移除网关路由、后台任务、MCP 服务和内置插件入口。请用 `.\build.ps1 -Task Check` 验证旧同步设置、数据目录和网关接口，用 `.\build.ps1 -Task Smoke` 检查成品。

### 构建与测试命令

| 命令 | 用途 |
| --- | --- |
| `.\build.ps1 -Task Build` | 构建本机架构的桌面程序 |
| `.\build.ps1 -Task Check` | 验证离线手册导出，检查 Go 格式和模块依赖，为主模块、窗口适配和更新工具运行静态分析与测试 |
| `.\build.ps1 -Task Background` | 在内存和隐藏窗口中验证界面、托盘和快捷键 |
| `.\build.ps1 -Task Smoke` | 构建本机程序，验证启动、迁移、端口、网关、索引和更新 |
| `.\build.ps1 -Task ScheduledBackup` | 构建本机程序，在临时用户目录中验证定时快照 |
| `.\build.ps1 -Task NativeTray` | 前台测试真实窗口、托盘面板和 Windows 右键菜单 |
| `.\build.ps1 -Task Package` | 生成双架构安装器、便携 ZIP 和校验文件 |
| `.\build.ps1 -Task Release` | 默认任务，包含 Check、打包和本机架构的后台验证 |
| `.\build.ps1 -Task Licenses` | 依赖或许可变化时更新独立包测试和界面预览使用的[许可快照](../assets/licenses.gz) |
| `.\build.ps1 -Task Screenshots` | 生成首页和手册引用的截图 |
| `.\tools\guide.ps1` | 单独导出带本地图片的双语 Markdown 手册 |
| `.\tools\benchmark\run.ps1` | 运行 [Quick 桌面与接口测试](../tools/benchmark/README.md)，会打开主窗口 |

`Build`、`Package` 和 `Release` 支持 `-Arch amd64`、`-Arch arm64` 和 `-Arch all`。例如 `.\build.ps1 -Task Package -Arch amd64 -SkipInstaller` 只生成 x64 便携包及校验文件。本机 EXE 位于 `dist\Relayouter.exe`，交叉编译的 EXE 位于 `dist\windows-<架构>\Relayouter.exe`。交叉构建检查 PE 架构、版本与内核裁剪结果。启动、恢复和安装流程需在对应架构的 Windows 上验证。

[安装器](../tools/windows/installer.nsi)优先使用 PATH 中的 `makensis.exe`，否则由 MyGo 获取并校验锁定的 NSIS。默认按当前用户安装到 `%LOCALAPPDATA%\Programs\Relayouter`，安装和卸载均支持 `/S`。便携 ZIP 内的 `portable.txt` 让程序在同级 `data` 中保存数据。

`nogui` 关闭 Magpie 自带的 GUI。发行构建保留 MyGo 原生窗口，关闭检查器和动态库自动下载，使用 `packedassets`、`grpcnotrace` 精简资源。脚本在 `dist/.magpie` 中准备临时模块、打包资源和许可，结束后清理。同一工作区请依次执行构建任务。

## 代码入口

| 位置 | 职责 |
| --- | --- |
| [main.go](../main.go) | 根据启动参数进入桌面程序或索引子进程 |
| [internal/datadir](../internal/datadir) | 数据目录选择、本机导入与重启切换 |
| [internal/appupdate](../internal/appupdate)、[tools/update](../tools/update) | 客户端检查、代理、安装与回滚，构建时生成清单及签名归档 |
| [internal/backend](../internal/backend) | Magpie 运行时、内置插件、Agent 辅助命令与网关监听 |
| [internal/desktop](../internal/desktop) | 窗口生命周期、页面组装、导航、快捷键和跨页回归测试 |
| [internal/mygoview](../internal/mygoview) | 延后托盘启动时的绘制，准备 GPU 设备，长期隐藏后释放渲染和文字缓存 |
| [desktop/core](../internal/desktop/core) | 同一窗口的共享状态、偏好、异步加载与取消、对话框协议 |
| [desktop/widgets](../internal/desktop/widgets) | 主题、控件、选择器、图表与数字格式 |
| [internal/magpieapi](../internal/magpieapi) | 原生管理操作、进程内接口、插件页面权限、增量响应头和归档错误映射 |
| [internal/indexworker](../internal/indexworker)、[internal/stats](../internal/stats) | 子进程读取账本、发布 SQLite 索引，主进程读取快照和分页结果 |
| [internal/allowance](../internal/allowance) | 读取并合并供应商额度、处理超时、计算窗口有效性、共享余额和多池汇总 |
| [internal/sessionstats](../internal/sessionstats) | 增量会话列表、区间读取、按项目和时段聚合 |
| [internal/testenv](../internal/testenv) | 为写入配置的测试提供隔离目录 |
| [assets](../assets) | 嵌入程序的原画、字体、字体许可和主题参数 |

### 页面与依赖方向

每个页面包通过自己的 `state.go` 定义控制器和所需的 `Host` 接口。[窗口组装入口](../internal/desktop/state.go) 为同一窗口的控制器绑定共享的 `core.Runtime`。页面的筛选、选择和加载状态由该页面持有，跨页操作交给 `Host`。例如会话页调用 `Host.OpenSessionContext`，上下文检查器通过 `sessionstats` 读取会话数据。

| 页面包 | 功能范围 |
| --- | --- |
| [ledger](../internal/desktop/ledger) | 概览、请求、趋势、排行、过滤和导出 |
| [quota](../internal/desktop/quota) | 额度卡片、表格、周期趋势、预算、账号操作和刷新队列 |
| [history](../internal/desktop/history) | 会话统计、搜索、阅读、标签、迁移和回收站 |
| [inspector](../internal/desktop/inspector) | 上下文、调优建议、路由追踪和脱敏记录 |
| [connections](../internal/desktop/connections) | Agent 接入、供应商、凭据、模型、路由组和网关 |
| [resources](../internal/desktop/resources) | 资源库、资源编辑和项目配置迁移 |
| [preferences](../internal/desktop/preferences) | 设置、权限、插件和备份 |
| [tray](../internal/desktop/tray) | 托盘中的 Agent、模型与推理强度选择器，复用接入页的模型目录 |

[窗口适配](../internal/mygoview/go.mod)和[更新工具](../tools/update/go.mod)各自使用独立 Go 模块。升级 MyGo 时同步核对这两个模块与主模块的依赖，运行 `Check` 和 `NativeTray`。

主模块路径位于 `github.com/yetone/magpie` 下，以满足 Go 对上游 `internal` 包的导入限制。升级 Magpie 时，用 `TestUsageHandler` 和 `TestSessionDeltaRecovery` 检查管理接口、标签及增量读取，用 `TestSnapshotMatchesMagpie` 对照统计口径。

### 界面翻译

[界面词库](../internal/i18n/)使用简体中文原文作为键，每行依次填写英语、繁体中文、日语、德语和韩语。Magpie 的系统语言识别和语言列表分别来自 `uilang.Pick` 和 `settings.Langs`。升级依赖后，运行 `./tools/check-i18n.ps1`，核对 `magpie.json` 与上游主界面和插件词库是否一致。桌面端需要缩短或调整含义的译文保存在其他词库，同一原文只保留一份。

界面控件使用 `i18n.T` 翻译文案。带参数的提示使用 `i18n.F` 翻译完整句子后填入数值和名称。用 `widgets.RawLabel` 和 `widgets.RawTip` 原样显示用户内容，保持操作标识和保存值不变。运行 `go test ./internal/i18n` 检查词条、格式参数和并发切换，再用 `go test -tags nogui -run 'Language|Locale|Localized' ./internal/desktop/...` 检查切换、搜索、操作和窄窗排版。

## 桌面和网关测试

使用临时用户目录和回环服务。设置 `RELAYOUTER_NO_CODEX_RESTART=1` 可禁止内置网关自动重启 Codex，此变量优先于本机偏好。

- [TestBackgroundUI](../internal/backend/automation_test.go) 构建带 `e2e` 标签的客户端，通过 `MYGO_AUTOMATION` 本地套接字向隐藏窗口发送输入。覆盖插件与资源恢复、请求隐私、模型切换、子 Agent 路由和托盘面板。设置 `RELAYOUTER_PREVIEWS` 可保留截图。
- [TestPackagedDesktop](../internal/backend/packaged_test.go) 默认从托盘启动。模拟服务返回 200、400 和 429，测试核对实际请求、路由、重试、密钥、缓存和预算拦截。`NativeTray` 还会显示真实窗口，验证启动、唤回和托盘交互。
- 快速检查单个包可运行 `go test -trimpath -tags nogui ./internal/desktop`。根目录的 `./...` 不会进入嵌套模块。单独验证窗口适配用 `go -C internal/mygoview test ./...`。

## 专项验证

以下示例都从仓库根目录执行。每组命令各用一个新的 PowerShell 窗口，避免沿用上一组的环境变量。

### 生成界面预览

使用示例数据，截图保存在 `dist\previews`。

```powershell
$env:RELAYOUTER_NO_CODEX_RESTART = '1'
$env:RELAYOUTER_PREVIEWS = Join-Path $PWD 'dist\previews'
go test -trimpath -tags nogui -count=1 -run '^TestPreview$' ./internal/desktop
```

### 测试网页插件

隐藏 WebView2 测试从项目当前依赖的 Magpie 模块复制原版样例。测试在副本中加入自动操作和观察脚本，检查连续写入、关窗保存、重开、跨供应商切换与清空。

```powershell
$env:RELAYOUTER_NO_CODEX_RESTART = '1'
$env:RELAYOUTER_PLUGIN_WEBVIEW_TEST = '1'
$magpieDir = go list -m -f '{{.Dir}}' github.com/yetone/magpie
$env:RELAYOUTER_MAGPIE_TESTDATA = Join-Path $magpieDir 'internal\gui\testdata'
go test -trimpath -tags nogui -count=1 -run '^TestPluginWebView$' -v ./internal/desktop/preferences
```

### 测试定时备份

此任务会构建本机程序，在临时用户目录中启动后台网关，并检查定时快照的生成原因、数量和大小。首次定时检查约需两分钟。测试进程和程序共用正式构建的依赖覆盖文件，能识别 `relayouter-` 和 `magpie-` 两种快照前缀。直接运行未加载覆盖文件的 Go 测试会漏掉 `relayouter-` 快照。

```powershell
$env:RELAYOUTER_NO_CODEX_RESTART = '1'
.\build.ps1 -Task ScheduledBackup
```

### 对照本机用量历史

**此项会读取真实的本机用量记录并更新价格缓存。** 测试索引位于临时目录。只需合成数据时，请用[历史接口测试](../tools/benchmark/history/README.md)。

```powershell
$env:RELAYOUTER_NO_CODEX_RESTART = '1'
$env:RELAYOUTER_CHECK_LOCAL = '1'
$env:RELAYOUTER_CHECK_BREAKDOWNS = '1'
go test -trimpath -tags nogui -timeout 22m -count=1 -run '^TestInstalledLedger$' -v ./internal/stats
```

## 兼容性验证范围

升级依赖时，按改动范围选择回归测试。真实账号登录、供应商余额、终端续聊和第三方扩展仍需在相应环境中验证。

| 范围 | 检查重点 |
| --- | --- |
| 用量、额度和请求 | 切换导航，核对总量、明细、模型图表、筛选、翻页和导出 |
| Agent、供应商和网关 | 使用临时配置及模拟服务验证主模型、子 Agent、路由、密钥权限、端口、限流和预算 |
| 会话和资源库 | 在隔离目录测试搜索、迁移、回收站、同名冲突、中断恢复及 Windows 目录联接 |
| 插件和设置 | 用本机模拟服务检查同步，用隐藏 WebView2 检查插件页，按需验证定时备份 |

## 维护上游对比

1. 核对 [go.mod](../go.mod) 与[构建适配](../internal/enginebuild/main.go)。若 overlay 匹配失败，检查上游实现和实际调用路径。
2. 同步更新双语[功能对照](COMPARISON.md)、[迁移指南](MIGRATION.md)及首页中的版本和操作说明。
3. 按[基准说明](../tools/benchmark/README.md#复核与归档)核对[性能实测](PERFORMANCE.md)与 [0.1.0 归档](../benchmarks/0.1.0/README.md)。区分消息响应、屏幕匹配、离屏绘制与接口耗时。未复测的版本不沿用其他构建的结论。

## 维护版本历史与图文指南

[文档规范](../AGENTS.md)说明了中英文首页、手册和性能页各自的内容范围与检查方法。

[CHANGELOG.md](../CHANGELOG.md) 首条二级标题决定默认版本。每个版本维护 `changelog/<版本号>/zh-CN.md` 和 `en-US.md`，沿用 [0.1.0 中文](../changelog/0.1.0/zh-CN.md)和[英文](../changelog/0.1.0/en-US.md)的标题日期、语言链接、正文顺序。客户端和更新清单共用双语说明。运行 `go test ./changelog` 检查索引和文件。

项目首页单独维护。离线手册的入口是 [docs/README.md](README.md) 和 [docs/README.en.md](README.en.md)。新增章节时，在 `docs/` 下创建 `NAME.md` 和 `NAME.en.md`，并在两版目录中添加链接。英文版保留中文按钮名。[导出脚本](../tools/guide.ps1)自动收集这一层的双语 Markdown 文件，开发指南除外。

手册正文使用普通 Markdown 链接，截图路径写成 `screenshots/agents.png`。导出时，章节、截图和更新日志保留为本地文件，源码、开发指南等仓库链接指向对应的 GitHub 版本标签。已有网址保持不变。

运行 `.\tools\guide.ps1` 后，从 `dist/Relayouter-Guide/README.md` 或 `README.en.md` 检查导航和图片。默认版本取自更新日志，`-Version` 可以指定其他版本。`-ListScreenshots` 会列出项目首页和手册引用的全部截图，示例模型见 [previewProviders](../internal/desktop/preview_test.go)。

一次构建只导出一份手册，安装器、便携 ZIP 和更新包都使用这份内容，并附带 Go 许可和对应架构的 `THIRD-PARTY.txt`。

## 生成签名更新包

两个架构均默认使用 `KHWLGH/Relayouter` 和[仓库内的公钥](../tools/update/mygo-update.pub)。`Build` 和普通 `Package` 已能检查更新。

### 通过 GitHub Actions 准备发布

[Windows CI](../.github/workflows/ci.yml) 在推送到 `main`、提交 PR 和手动触发时运行。x64 和 ARM64 分别在原生 Windows 运行器执行完整构建，检查安装、覆盖安装、卸载、用户额外文件保留以及便携目录移动。每个架构的安装器、便携 ZIP 与校验文件在 Actions 中保留 7 天。

确认版本、日期和双语说明后，在 [Windows Release](https://github.com/KHWLGH/Relayouter/actions/workflows/release.yml) 选择 **Run workflow → main**。准备正式发布时，选择 `draft` 即可完成双架构构建、签名和草稿制作。发布工作流仅支持从 `main` 手动启动。

| `mode` | 操作 |
| --- | --- |
| `verify`（默认） | 签名更新包并验签，逐项比对两个便携包中的内容。跳过签名产物上传和草稿任务，可在同版本草稿仍指向旧提交时测试。 |
| `draft` | 签名验证后，独立任务再次检查两个架构的 SHA-256、签名、程序和手册，创建双语草稿或补传缺失附件。 |
| `local` | 准备双语草稿、四个下载包和 `SHA256SUMS`，随后按下节步骤在本机签名。 |

三个模式都使用本次运行的双架构 CI 产物。启动 `draft` 或 `local` 时，工作流会先检查更新日志中的版本是否已发布。已发布的版本（包括预发布版）会跳过构建、签名和草稿任务，原因见运行摘要。需要复测签名时仍可选择 `verify`。

自动签名仅限从 `main` 手动触发。请将 GitHub 的 `release` 环境限制为 `main` 部署，按需设置审核人。将 MyGo 私钥文件中的 Base64 文本存为环境机密 `MYGO_UPDATER_PRIVATE_KEY`。Windows `sign` 任务对仓库只读，仅签名步骤读取私钥。只有 `draft` 任务具备仓库内容写权限。

每个架构按语义版本倒序选取最多 3 个带对应清单的较早已发布版本（含预览版），下载清单和全量归档，用仓库公钥验签后生成差分。首发只生成全量更新。历史归档缺失或验签失败时流程停止。

上传中断时，在原运行选择 **Re-run failed jobs**，复用已验证的产物。仅允许补齐同一提交的草稿。若版本在构建期间已发布，或草稿的提交、说明或附件与本次构建不符，脚本会停止写入。

维护者在 [Releases](https://github.com/KHWLGH/Relayouter/releases) 核对双语说明、架构、预发布标记和附件（首发签名后共 9 个），再点击 **Publish release**。GitHub 会为草稿指定的提交创建版本标签，无需提前推送。创建或推送标签都不会再次启动发布工作流。

### 本机补签 Actions 草稿

`local` 模式生成草稿后，记下 **Windows Release** 运行地址末尾的编号。在 Windows 上用 PowerShell 7.4 或更高版本和已登录的 GitHub CLI，检出该次提交，确认工作区干净后运行以下命令。

```powershell
$runId = Read-Host 'Windows Release 运行编号'
.\tools\windows\release.ps1 -RunId $runId -UpdateKeyFile "$env:APPDATA\Relayouter\update-keys\mygo-update.key"
```

[本地签名脚本](../tools/windows/release.ps1) 核对工作流、提交、草稿和下载摘要，用 CI 便携 ZIP 和本机 `dist\updates` 历史生成两组更新。上传前以公钥验签，解包并逐文件比对。中断后用同一命令复用已签文件并补传缺失附件。

### 完全在本机构建

手动制作整套发行文件时，使用一次双架构构建。更新签名覆盖全量归档和差分包，安装器和便携 ZIP 另附 SHA-256 校验文件。

```powershell
.\build.ps1 -Task Release -Version 0.1.0 -UpdateKeyFile "$env:APPDATA\Relayouter\update-keys\mygo-update.key"
```

私钥由 MyGo 生成，保存在仓库外，后续版本需要同一把私钥。请另行备份。自动构建也可通过 `MYGO_UPDATER_PRIVATE_KEY` 提供私钥文件内的 Base64 文本。构建时核对公私钥。签名输出目录已经存在时会停止，重做尚未发布的版本前请先把原目录移出 `dist\updates`。

如需 Windows Authenticode 签名，将 Windows SDK 的 `signtool.exe` 所在目录加入 PATH，并用 `-CodeSigningThumbprint` 指定当前用户个人证书库中带私钥的代码签名证书指纹。可用 `-TimestampUrl` 指定 RFC 3161 时间戳服务。脚本先签主程序，再生成并签安装器，按 Windows 默认验证策略检查签名和时间戳。上传这一批本机构建的全部文件，确保安装版、便携版及更新归档内的程序一致。

### 发布附件

下表以本机构建的 `0.1.0` 为例。Actions 草稿使用相同的文件名。

| 文件 | 用途 |
| --- | --- |
| `dist\Relayouter-0.1.0-windows-<架构>-setup.exe` | 当前用户安装器 |
| `dist\Relayouter-0.1.0-windows-<架构>-portable.zip` | 便携版 |
| `dist\SHA256SUMS` | 本次打包的安装器及便携 ZIP 校验值 |
| `dist\updates\0.1.0\Relayouter-0.1.0-windows-<架构>.tar.gz` | 程序和手册的签名全量更新 |
| `dist\updates\0.1.0\update-windows-<架构>.json` | 版本号、双语说明、下载地址和签名 |

将 `<架构>` 分别替换为 `amd64` 和 `arm64`。所有指定架构均完成后，脚本将签名归档与清单一起写入版本目录。安装器和 ZIP 内的 `.mygo-files` 只列出 `Relayouter.exe` 和 `Relayouter-Guide`。更新时程序和手册一同替换，便携标记和用户数据独立保存。

首次发布时，确保每份清单都指向同一标签下对应架构的附件。稳定通道读取 GitHub Releases 的 `latest/download/update-windows-<架构>.json`，预览通道通过 GitHub API 选择最高的已发布版本。发布后用同版本客户端点「检查更新」，应显示「当前通道暂无新版本」。

后续版本同时上传生成的 `.delta` 文件。脚本默认从 `dist\updates` 查找同架构最近三个较早版本，包含预览版。可通过 `-UpdateHistory` 指向其他历史目录。每个版本子目录保留原清单和签名归档。体积达到全量包大小的补丁会被丢弃。

### 自定义更新源

- 使用 `-UpdateRepository owner/repo` 指定另一仓库，用 `-UpdatePublicKeyFile` 提供对应公钥。自定义更新源签名时只指定私钥可推导公钥。
- 自建发布源时，用 `-UpdateUrl https://example.org/relayouter/` 替换 `-UpdateRepository`，先上传更新包，再上传清单。自建目录按架构各提供一份清单，稳定通道会忽略预览版清单。本机测试可使用 HTTP 回环地址。
