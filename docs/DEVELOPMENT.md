[← 使用手册](README.md) · [English](DEVELOPMENT.en.md) · [贡献指南](../CONTRIBUTING.md)

# 开发、测试与发布

[本地开发](#本地开发) · [代码入口](#代码入口) · [桌面和网关测试](#桌面和网关测试) · [专项验证](#专项验证) · [兼容性验证范围](#兼容性验证范围) · [版本历史与手册](#维护版本历史与图文指南) · [签名更新包](#生成签名更新包)

## 本地开发

目前的开发环境是 Windows x64 或 ARM64、PowerShell 7 和 [go.mod](../go.mod) 指定的 Go 版本。在仓库根目录执行以下命令。

```powershell
go version
go list -m github.com/egoist/mygo github.com/yetone/magpie
.\build.ps1 -Task Build
.\dist\Relayouter.exe
```

`build.ps1` 会通过 [internal/enginebuild](../internal/enginebuild/main.go) 为当前 Magpie 版本生成临时 Go overlay，选择需要的辅助命令和本机管理接口，调整程序名、隐私和备份行为。直接运行 `go build` 会跳过这些步骤。首次创建独立目录或[导入已有配置](MIGRATION.md)时，请使用脚本构建的程序。

### 构建与测试命令

| 命令 | 用途 |
| --- | --- |
| `.\build.ps1` | 完整检查、构建双架构安装器和便携 ZIP，运行本机架构的后台验证，生成校验文件 |
| `.\build.ps1 -Task Check` | 检查格式、依赖、静态分析并运行测试 |
| `.\build.ps1 -Task Build` | 直接构建，适合本地迭代 |
| `.\build.ps1 -Task Package` | 构建两个架构的安装器、便携 ZIP 和校验文件 |
| `.\build.ps1 -Task Package -Arch arm64` | 仅构建 ARM64 的两种发行包 |
| `.\build.ps1 -Task Package -Arch amd64 -SkipInstaller` | 仅生成 x64 便携 ZIP 及校验文件 |
| `.\build.ps1 -Task Screenshots` | 用 MyGo 生成首页和手册引用的界面截图 |
| `.\tools\guide.ps1` | 单独导出带本地图片的 Markdown 手册到 `dist/Relayouter-Guide/` |
| `.\tools\benchmark\run.ps1` | 打开和关闭两款客户端的主窗口，测量托盘唤起、内存变化和 Relayouter 请求列表的绘制耗时 |
| `.\build.ps1 -Task Licenses` | 升级依赖或修改许可后，刷新直接运行 Go 和界面测试使用的 [许可快照](../assets/licenses.gz) |
| `.\build.ps1 -Task Background` | 在内存中验证托盘、雨滴和快捷键，再通过 MyGo 自动化插件在隐藏的主窗口和托盘面板中切换模型 |
| `.\build.ps1 -Task Smoke` | 后台验证界面、独立启动、端口恢复与迁移、限流后切换模型、预算拦截、路由与用量记录、索引更新和错误恢复 |
| `.\build.ps1 -Task NativeTray` | 前台专项测试，会显示真实窗口、托盘面板和 Windows 右键菜单 |
| `go run -tags nogui .` | 用未适配的内核调试共用目录。首次创建独立目录和导入副本需用 `build.ps1` |

`Build` 默认构建本机架构。`Build`、`Package`、`Release` 均可用 `-Arch amd64`、`-Arch arm64` 或 `-Arch all`。本机程序在 `dist\Relayouter.exe`，交叉编译的程序在 `dist\windows-<架构>\Relayouter.exe`。交叉构建会验证 PE 架构、产品版本和内核裁剪结果。请在对应架构的 Windows 机器上运行 `.\build.ps1 -Task Smoke` 验证启动、更新和恢复。

安装器优先使用 PATH 中的 `makensis.exe`，否则由 MyGo 复用缓存或下载并校验其锁定的 NSIS 版本。[安装脚本](../tools/windows/installer.nsi) 以当前用户权限运行，默认安装到 `%LOCALAPPDATA%\Programs\Relayouter`。安装和卸载都支持 `/S` 静默模式。便携 ZIP 包含 `portable.txt`，首次启动后会在同级建立 `data`。

`nogui` 关闭的是 Magpie 自带的 GUI。运行 `go test -trimpath -tags nogui ./...` 可以覆盖所有包，单独运行界面集成测试可指定 `./internal/desktop`。构建脚本还为 EXE 嵌入产品版本和图标，使用 MyGo 的生产标志关闭界面检查器和动态库自动下载。分发包内含使用说明、Go 和字体许可，以及按实际构建依赖收集的模块根目录和已引用包目录中的许可与声明。

[窗口适配模块](../internal/mygoview/)通过 MyGo 的内部窗口接口控制首次绘制和隐藏后的资源回收。升级 MyGo 时同步检查主模块、窗口适配模块和 `tools/update` 的版本，运行 `Check` 和 `NativeTray` 验证托盘启动、恢复和退出。

正式构建通过 `packedassets` 和 `grpcnotrace` 精简体积。脚本在临时目录运行当前 Magpie 版本的打包工具，压缩供应商图标及清单、资源库快照、Codex 指令和网关聊天页。原生界面仅从原版网页目录取用图标及清单，插件页面由插件包提供，桥接脚本单独嵌入。临时模块文件和 Go overlay 在构建结束后自动清理。

## 代码入口

| 位置 | 职责 |
| --- | --- |
| [main.go](../main.go) | 根据启动参数进入桌面程序或索引子进程 |
| [internal/datadir](../internal/datadir) | 数据目录选择、本机导入与重启切换 |
| [internal/appupdate](../internal/appupdate)、[tools/update](../tools/update) | 客户端检查、代理、安装与回滚，构建时生成清单及签名归档 |
| [internal/backend](../internal/backend) | Magpie 运行时、内置插件、Agent 辅助命令与网关监听 |
| [internal/desktop](../internal/desktop) | 窗口生命周期、页面组装、导航、快捷键和跨页回归测试 |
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
| [resources](../internal/desktop/resources) | 资源库、资源编辑和作品 |
| [preferences](../internal/desktop/preferences) | 设置、权限、插件和备份 |
| [tray](../internal/desktop/tray) | 托盘中的 Agent、模型与推理强度选择器，复用接入页的模型目录 |

模块路径位于 `github.com/yetone/magpie` 下，以满足 Go 对上游 `internal` 包的导入限制。升级 Magpie 时，用 `TestUsageHandler` 和 `TestSessionDeltaRecovery` 检查管理接口、标签及增量读取，用 `TestSnapshotMatchesMagpie` 对照统计口径。

## 桌面和网关测试

桌面测试用临时用户目录和本机回环地址。测试会设置 `RELAYOUTER_NO_CODEX_RESTART=1`，禁止内置网关自动重启 Codex。日常运行时也可以设置这个变量，它优先于本机偏好。

**后台界面。** `TestBackgroundUI` 临时构建带 `e2e` 标签的客户端，通过 `MYGO_AUTOMATION` 指定的本地套接字给隐藏窗口发送输入。托盘面板挂在隐藏主窗口上，测试期间不会注册系统托盘图标。只有 `e2e` 构建会包含自动化插件。

- 切换内置插件，打开和卸载扩展，创建、删除并恢复技能，逐字节比较恢复后的文件。
- 切换请求正文显示，读取路由详情。通过临时 Codex 配置里的地址发送 Responses 请求，检查子 Agent 选模、供应商限制、备用模型和密钥权限。
- 按 `Ctrl+K` 打开「切换模型」，从托盘切换主模型，调整并重置推理强度。检查两个窗口的可见性、焦点和写回的配置，退出后确认端口已经释放。设置 `RELAYOUTER_PREVIEWS` 可以保留 `background-*.png`。

**打包后的程序。** `TestPackagedDesktop` 默认只启动托盘。本机模拟服务返回 200、400 和 429。测试按路由编号检查请求状态、最终响应、计费密钥和缓存用量，再修改 Token 预算，统计实际到达服务的请求数。Claude Code 的 Haiku 路由使用 Messages 请求测试。

**真实窗口。** 选择 `NativeTray` 会打开前台窗口，检查正常启动、隐藏启动、重复启动唤回，以及左键快捷面板和右键「切换模型」。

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

先完成本机构建。测试会为正式程序准备临时用户目录，首次定时检查约需两分钟。

```powershell
$env:RELAYOUTER_NO_CODEX_RESTART = '1'
$env:RELAYOUTER_CHECK_AUTO_BACKUP = '1'
go test -trimpath -tags 'nogui,smoke' -count=1 -run '^TestPackagedDesktop$' -v ./internal/backend
```

### 对照本机用量历史

这组命令读取本机的真实历史记录，在临时目录建立测试索引。

```powershell
$env:RELAYOUTER_NO_CODEX_RESTART = '1'
$env:RELAYOUTER_CHECK_LOCAL = '1'
$env:RELAYOUTER_CHECK_BREAKDOWNS = '1'
go test -trimpath -tags nogui -timeout 22m -count=1 -run '^TestInstalledLedger$' -v ./internal/stats
```

## 兼容性验证范围

Relayouter 0.1.0 使用 [go.mod](../go.mod) 锁定的 Magpie 运行时。升级依赖时，可以根据下表选择需要重测的功能。

| 入口 | Relayouter 中的操作 | 测试方法和运行条件 |
| --- | --- | --- |
| 用量 | 概览、额度、请求、会话分析、上下文。查看额度历史、按账号或模型查看明细、筛选请求、导出 CSV | 两种导航均覆盖请求列表、详情和返回。账户预热取决于登录和空闲状态 |
| Agents | 切换主模型及子 Agent、调整压缩、查看配置、预览断开恢复、管理关联资源 | 用临时配置验证了模型切换和路由。具体选项由客户端和安装实例提供 |
| 供应商 | 提取或上传图标、探测协议、登录订阅、查看与测试多把密钥、管理模型和路由组 | 使用合成密钥及本机模拟上游验证。登录和余额查询取决于供应商 |
| 会话 | 搜索标题与正文、多选导出、清理、回收站、迁移与跨客户端续聊 | 搜索和迁移使用隔离会话验证。续聊依赖本机客户端和终端 |
| 资源库 | 安装、更新、导出技能，分配给 Agent 或项目，处理同步冲突，恢复已删除资源 | 隐藏窗口验证了技能创建、移除和恢复。另有同名冲突、中断恢复和 Windows 目录联接测试 |
| 作品 | 从模板新建、导入、管理文件夹、版本、分享权限及存储 | 通过本机模拟分享服务验证导入和分享流程 |
| 网关 | 启停、端口、局域网共享、接入示例、网关密钥与分组、请求路由、脱敏记录 | 回环测试覆盖端口切换、授权、限流后切换模型和预算拦截。监听调整由内置网关执行 |
| 插件 | 管理内置功能、安装扩展、浏览市场、打开页面和面板、检查更新 | 用 WebView2 测试两个上游样例。市场使用模拟数据，带运行时钩子的扩展还依赖其宿主 |
| 设置 | 搜索设置、调整外观和窗口、控制请求正文与归档、定时备份和同步预览 | 定时备份使用托盘模式验证，远端同步使用隔离配置和模拟服务验证 |

## 维护上游对比

1. 对照 [go.mod](../go.mod) 和[构建适配](../internal/enginebuild/main.go)，检查网关、客户端配置、数据目录和插件。升级时如果 overlay 里的代码匹配失败，回到上游查看对应实现。
2. 同步更新[功能对照](COMPARISON.md)两种语言的版本号和行为差异。导入选项、默认值或切换时机变化时，同时更新[迁移指南](MIGRATION.md)。
3. 按[测试说明](../tools/benchmark/README.md#复核与归档)生成报告，核对[性能实测](PERFORMANCE.md)中的平台、条件和数值。用 `-Mode Startup -ObserveContent` 检查用量数字，用 `-Mode Standard -ObserveContent` 检查托盘开窗与内存。区分窗口响应、画面匹配、历史接口返回和离屏绘制。[开发样本](../benchmarks/development/2027-01-01/README.md)单独保存，正式版本归档时才用 `-Publish`。升级内核但尚未复测时，保留原测试版本和数据链接。
4. 更新[中文首页](../README.md)和[英文首页](../README.en.md)中的网关版本。

## 维护版本历史与图文指南

在 [CHANGELOG.md](../CHANGELOG.md) 的版本列表顶部增加版本索引，每个版本在 `changelog/<版本号>/` 维护 `zh-CN.md` 和 `en-US.md`。沿用 [0.1.0 中文](../changelog/0.1.0/zh-CN.md) 和 [English](../changelog/0.1.0/en-US.md) 的格式。第一段为版本号和日期，第二段为语言链接，后面用普通段落、二级标题和单行列表项写正文。客户端按语义版本倒序读取，签名更新清单取对应版本的双语正文。运行 `go test ./changelog` 检查索引、日期和双语文件。

用户手册的每个主题都有 `NAME.md` 和 `NAME.en.md` 两个版本。在 [tools/guide.ps1](../tools/guide.ps1) 的 `$chapters` 中登记一次不带语言和扩展名的路径，脚本会同时打包两份文件。两版使用相同的操作示例。英文版保留界面上的中文按钮名，方便读者找到对应位置。

首页图片用 `docs/screenshots/`，手册用 `screenshots/`。脚本识别 Markdown 图片和 HTML 的 `src`、`srcset`。把仅在线可用的徽章、开发说明和源码链接放进 `<!-- github-only -->` 与 `<!-- /github-only -->` 之间。

运行 `.\tools\guide.ps1` 可以单独导出离线手册，只需 PowerShell 7。导出时会去掉在线内容，将自适应图片转为普通 Markdown 图片。检查两种语言的首页、章节链接和图片，尤其是改过标题的段落。安装器、便携 ZIP 和更新包都用这份手册。转到其他文档平台时请保留相对路径。

示例模型集中在 [preview_test.go](../internal/desktop/preview_test.go) 的 `previewProviders`。每组首项用于概览、路由与 Agent 预览。更换示例前查看厂商公布的模型 ID 和上下文窗口，正文中的接入步骤用实际返回的模型列表。运行 `.\build.ps1 -Task Screenshots`，对照正文检查浅色、深色和窄窗口截图。设置 `RELAYOUTER_PREVIEWS` 后运行 `.\build.ps1 -Task Background`，可查看隐藏窗口和 F12 检查器的截图。

构建脚本按发行依赖重新生成许可，压缩后通过 Go overlay 嵌入 EXE。同一批模块声明写入 `Relayouter-Guide/THIRD-PARTY.txt`。

## 生成签名更新包

构建版本默认取自 [CHANGELOG.md](../CHANGELOG.md) 的第一条记录。两个架构均默认使用 `KHWLGH/Relayouter` 和[仓库内的公钥](../tools/update/mygo-update.pub)。`Build` 和普通 `Package` 已能检查更新。

### 通过 GitHub Actions 准备发布

[Windows CI](../.github/workflows/ci.yml) 在推送到 `main`、提交 PR 和手动触发时运行。x64 和 ARM64 分别在原生 Windows 运行器执行完整构建，检查安装、覆盖安装、卸载、用户额外文件保留以及便携目录移动。每个架构的安装器、便携 ZIP 与校验文件在 Actions 中保留 7 天。

确认版本、日期和双语说明后，在 [Windows Release](https://github.com/KHWLGH/Relayouter/actions/workflows/release.yml) 选择 **Run workflow → main**，通过 `mode` 指定操作。三个模式都复用本次运行的双架构 CI 产物。

| `mode` | 操作 |
| --- | --- |
| `verify`（默认） | 签名更新包并验签，逐项比对两个便携包中的内容。跳过签名产物上传和草稿任务，可在同版本草稿仍指向旧提交时测试。 |
| `draft` | 签名验证后，独立任务再次检查两个架构的 SHA-256、签名、程序和手册，创建双语草稿或补传缺失附件。 |
| `local` | 只准备双语草稿、四个下载包和 `SHA256SUMS`，供本机补签。推送与版本一致的 `v*` 标签也走此流程。 |

自动签名仅限从 `main` 手动触发。GitHub 的 `release` 环境只允许 `main` 部署，审核人可选。将 MyGo 私钥文件中的 Base64 文本存为环境机密 `MYGO_UPDATER_PRIVATE_KEY`。Windows `sign` 任务对仓库只读，仅签名步骤读取私钥。只有 `draft` 任务具备仓库内容写权限。

每个架构按语义版本倒序选取最近 3 个已发布的较早版本（含预览版），下载清单和全量归档，用仓库公钥验签后生成差分。首发只生成全量更新。历史归档缺失或验签失败时流程停止。

上传中断时，在原运行选择 **Re-run failed jobs**，复用已验证的产物。仅允许补齐同一提交的草稿。旧提交的同名草稿、已发布版本、说明或附件不匹配都会使发布停止。核对 [Releases](https://github.com/KHWLGH/Relayouter/releases) 中的双语说明、架构、预发布标记和附件（首发签名后共 9 个），由维护者点击 **Publish release**。

### 本机补签 Actions 草稿

对 `local` 或标签运行，记下 **Windows Release** 运行地址末尾的编号。在 Windows 上用 PowerShell 7.4 或更高版本和已登录的 GitHub CLI，检出该次提交，确认工作区干净后运行以下命令。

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

私钥由 MyGo 生成，保存在仓库外，后续版本需要同一把私钥。请另行备份。自动构建也可通过 `MYGO_UPDATER_PRIVATE_KEY` 提供私钥文件内的 Base64 文本。构建脚本在测试前核对公私钥。签名输出目录已经存在时会停止，重做尚未发布的版本前请先把原目录移出 `dist\updates`。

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

将 `<架构>` 分别替换为 `amd64` 和 `arm64`。两个目标均完成后，脚本才将签名归档与清单一起写入版本目录。安装器和 ZIP 内的 `.mygo-files` 只列出 `Relayouter.exe` 和 `Relayouter-Guide`。更新时程序和手册一同替换，便携标记和用户数据独立保存。

首次发布时，确保每份清单都指向同一标签下对应架构的附件。稳定通道读取 GitHub Releases 的 `latest/download/update-windows-<架构>.json`，预览通道通过 GitHub API 选择最高的已发布版本。发布后用同版本客户端点「检查更新」，应显示「当前通道暂无新版本」。

后续版本同时上传生成的 `.delta` 文件。脚本默认从 `dist\updates` 查找同架构最近三个较早版本，包含预览版。可通过 `-UpdateHistory` 指向其他历史目录。每个版本子目录保留原清单和签名归档。仅有裸 `Relayouter.exe` 的历史版本按旧版 x64 读取。体积达到全量包大小的补丁会被丢弃。

### 自定义更新源

- 使用 `-UpdateRepository owner/repo` 指定另一仓库，用 `-UpdatePublicKeyFile` 提供对应公钥。自定义更新源签名时只指定私钥可推导公钥。
- 自建发布源时，用 `-UpdateUrl https://example.org/relayouter/` 替换 `-UpdateRepository`，先上传更新包，再上传清单。自建目录按架构各提供一份清单，稳定通道会忽略预览版清单。本机测试可使用 HTTP 回环地址。
