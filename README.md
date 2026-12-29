# Relayouter

Windows 原生桌面客户端。MyGo 负责窗口与绘制，Magpie 提供网关、供应商和会话能力，Relayouter 维护本地用量索引。

直接启动 `dist\Relayouter.exe` 即可使用内置 Magpie。初次使用可以在「供应商」添加 API 或登录订阅，再到「Agents」接入客户端。已有 Magpie 的用户共用供应商、密钥、路由和账本。若其他进程已提供网关，Relayouter 使用现有服务，端口释放后按本机偏好接管。

「网关」页可更改端口并同步已接入的 Agent。更改前会检查新端口，手动填写地址的客户端需自行更新。启用自动启动时，其他程序占用端口会触发每 15 秒一次的重试，可在网关页取消。设置了 `MAGPIE_ADDR` 时，网关地址以环境变量为准。

「供应商 → 登录订阅」可搜索内置和已启用插件的登录方式。Codex 支持浏览器回调和设备码。回调端口被占用时，可粘贴授权后浏览器的完整回调地址，或改用设备码。「设置 → 通用 → 登录时仅显示链接」适合手动选择浏览器。

点击订阅账号可查看授权状态、调整别名、临时停用、重新登录或查看该账号的额度和请求。账号列表可直接切换和启停。临时停用到期后自动恢复，也可以提前打开开关。

点击供应商开关旁的时钟，或右键上游密钥选择「临时停用」，可暂停 1、4、12 或 24 小时。列表会显示恢复时间，打开开关可提前恢复。暂停首选密钥时，下一把已启用的密钥会成为首选，原密钥恢复后作为备用。只有一把可用密钥时，可用供应商的时钟暂停转发。

「供应商 → 可用 Agent」可为每个客户端指定一把上游密钥或一个订阅账号。选择「跟随路由策略」恢复自动分配。切到「仅限所选」后，网关只让勾选的 Agent 使用该供应商，其他客户端会转到可用的备用模型，没有备用时返回 403。Agent 由网关按客户端标识识别。给外部应用授权可在「网关密钥 → 账号范围」设置账号限制。

「供应商 → 上游密钥 → 余额查询」可测试首选密钥的读数。自定义 API 支持设定 GET 或 POST、余额字段和查询间隔，例如 `$data.balance`、`$data.quota / 500000`。令牌留空保留原值，勾选清除后恢复密钥查询。编辑某一把密钥的「独立余额账号」可为它设置专用访问令牌和 New API 用户 ID。保存并刷新只查询当前供应商。

对没有余额接口的密钥，右键选择「手动余额」可录入美元或人民币金额，设置每日、每周、每月重置，或添加限时赠款。保存时只用本机账本重算，额度页和托盘用 ≈ 标记估算。按模型价格扣除起算后的用量，先抵扣最早到期的赠款。重新校准会更新起算时间，单独修改周期会保留原起算时间。接入余额接口后，已校准的密钥仍可查看或移除原金额。

「供应商 → 上游密钥 → 预算」可同时设置每日、每周、每月的金额和 Token 上限。人民币按保存时的汇率折算，Token 默认统计普通输入、输出和缓存写入，可选择计入缓存读取。右键密钥选择「消费上限」可单独限制每日、每月或累计金额。每月可自定重置日、时间和时区，调整累计金额会保留起算时间。达到上限后，网关会跳过相应的供应商或密钥。到「额度 → 预算与密钥限额」可查看进度、追溯请求或编辑限制。

关窗默认驻留托盘。左键打开快速面板，查看当前模型、今日用量、账号额度和网关状态。点击失败次数或账号可直达相应记录，Ctrl+R 刷新模型、用量与额度。右键可切换模型、进入用量页面、复制地址、启停内置网关或退出。再次启动会唤回窗口。按 Ctrl+Q 完全退出并关闭本进程的网关。

点击托盘中的 Agent 行可搜索模型、供应商或路由组，点击右侧强度可单独调整推理级别。Ctrl+K 查找全部可切换的 Agent，方向键选择，Enter 应用，Esc 返回。选择网关模型会通过 Magpie 接入并更新该 Agent 的本机配置，部分客户端需新建会话或重启后生效。可在 Agents 页将常用项移到列表和托盘首位。选择器里的 Ctrl+R 仅重新检测 Agent。

「Agents → 排序与显示」可拖动排序，点击眼睛图标可隐藏或恢复 Agent。托盘首页显示前三个可切换模型的 Agent。隐藏后该项会从托盘移除，仍能在 Agents 列表底部管理。恢复默认顺序会保留隐藏状态。

「Agents → 模型列表」可按客户端选择要列出的网关模型和路由组。拖动行可排序，点右侧箭头可把模型移到首位。搜索名称、ID 或供应商后，「全选」和「全不选」只作用于搜索结果。关闭「自动显示新增的网关模型」可固定当前选择。保存后，托盘主模型选择器和对应客户端的 `/v1/models` 会采用新列表。隐藏模型后，已有会话仍能按模型 ID 请求。相同 Agent 的配置目录与 WSL 实例共用这份列表。

内置网关会读取 Agent 的模型设置。例如，Codex 已接入网关且供应商没有提供 `codex-auto-review` 时，自动审查可以使用当前配置的主模型。Claude Code 按模型系列选择对应的 Haiku、Sonnet 或 Opus 配置。请求直接指定可用的 `供应商ID/模型ID` 时仍可选用该模型。

「Agents → Codex」中的「子 Agent 默认模型」用于主 Agent 没有指定模型的任务。「子 Agent 路由模型」由网关执行，可按请求选择、跟随主模型或指定固定模型。更改路由模型时，Magpie 会清除 Codex 原先的子 Agent 默认模型。恢复「按请求选择」后，新任务使用请求中的模型。托盘选择器中的「…」也可调整这些选项，以及压缩模型、记忆模型和子 Agent 推理强度。Claude Code 可将各系列模型恢复为跟随主模型，推理强度恢复为跟随会话。

主窗口按 Ctrl+K，输入「切换模型」可打开托盘选择器。输入 Agent、供应商、路由组、账号别名、模型名称或 `供应商ID/模型ID` 可直接打开对应项。隐藏账号时，搜索也会隐藏邮箱。快速查找会匹配已加载的会话标题，选择「在会话标题和正文中搜索」可检索完整目录。

「设置 → 托盘」可调整启动驻留、关窗行为、左键操作、费用显示和额度刷新间隔。点击账号旁的图钉固定到托盘，首个账号的额度百分比会显示在托盘图标上。可以单独选择每个供应商的额度时间窗口。定时刷新读取本机额度缓存，Ctrl+R 向供应商发起查询。

「设置 → 用量与通知」控制向供应商查询额度的频率，可选 5、10、15、20、30 分钟或关闭。启用用量、余额或重置提醒后，Magpie 每 5 分钟检查一次，与定时查询共用读数。选择「仅手动」后，自动检查使用已有读数，仍可在额度页主动刷新。Claude 可单独设为仅手动。

用量、余额、重置和长回复提醒可填写阈值，填 0 关闭。点击系统通知可查看相应额度、登录账号、会话或脱敏记录。回复完成和脱敏提醒由本进程的内置网关触发。

在「会话」按 Ctrl+F 搜索标题或正文，Ctrl+F3 与 Ctrl+Shift+F3 可跳到下一个或上一个有正文命中的会话。Ctrl+Shift+F 单独查找当前会话，F3 与 Shift+F3 在消息间移动。长会话跨过已读片段的边界时会继续向后或向前查找。按 Esc 返回目录搜索结果。

按住 Ctrl 点选或 Shift 连选会话，点击列表底部的导出图标，可将所选会话打包成 ZIP。每个会话对应一份 Markdown，默认只保留对话，取消勾选后包含工具调用、结果和思考。

会话菜单、请求详情和上下文窗口里的「缓存诊断」显示整段会话的输入与缓存读写。命中率按供应商已报告的输入 Token 加权。点击「未命中」或「未报告」筛选对应请求，点击峰值或最大降幅前后的时间查看当时的请求。降幅只比较模型、供应商、账号、密钥和来源一致的相邻记录。

「请求路由」可按进行中、失败、转交、限流、重试或脱敏筛选。点「… → 模型替换」查看原请求、改用的模型和原因。详情可复制目标模型，也会显示上游报告的回复模型和单独计费的模型。Ctrl+F 搜索模型、供应商、Agent、路由组或原因，输入 `#请求号` 精确定位，Esc 清除筛选。点击「暂停更新」可固定列表查看每次尝试的耗时和结果，网关继续转发。连接中断后自动重连，隐藏或最小化窗口时暂停读取实时路由。

「设置 → 通用」可选择浅色、深色、跟随系统、对比度与字体。开启「减少动态效果」或关闭 Windows 动画后，概览插画的雨滴会静止。标题栏的图钉切换窗口置顶。「设置 → 本机偏好」可调整启动时自动运行网关。Magpie 已暂停网关时，需手动启动。

「设置 → 本机偏好 → 允许内置网关重启 Codex 后台服务」默认关闭，接入、断开或切换账号后，可等当前任务结束再手动重启 Codex 以载入新配置。开启后由内置 Magpie 判断何时重启。Windows 上 Magpie 无法通过进程环境区分不同的 `CODEX_HOME`，重启可能影响其他目录的 Codex 会话。此选项仅控制由 Relayouter 运行的网关。

## 本地开发

在 Windows PowerShell 或 PowerShell 7 中运行。Go 版本要求见 [go.mod](go.mod)，当前在 Windows amd64、Go 1.27.4 下验证。

| 命令 | 用途 |
| --- | --- |
| `.\build.ps1` | 完整检查、构建 `dist\Relayouter.exe`，并在后台验证打包客户端 |
| `.\build.ps1 -Task Check` | 检查格式、依赖、静态分析并运行测试 |
| `.\build.ps1 -Task Build` | 直接构建，适合本地迭代 |
| `.\build.ps1 -Task Background` | 在内存中验证托盘、雨滴和快捷键，再通过 MyGo 自动化插件在隐藏的主窗口和托盘面板中切换模型 |
| `.\build.ps1 -Task Smoke` | 后台验证界面、独立启动、端口恢复与迁移、限流转交、预算拦截、路由与用量记录、索引更新和错误恢复 |
| `.\build.ps1 -Task NativeTray` | 前台专项测试，会显示真实窗口、托盘面板和 Windows 右键菜单 |
| `go run -tags nogui .` | 在控制台启动原生客户端 |

`nogui` 控制 Magpie 的原版 GUI。运行 `go test -trimpath -tags nogui ./...` 可以覆盖所有包，单独运行界面集成测试可指定 `./internal/desktop`。

## 代码入口

| 位置 | 职责 |
| --- | --- |
| [main.go](main.go) | 根据启动参数进入桌面程序或索引子进程 |
| [internal/backend](internal/backend) | Magpie 运行时、内置插件、Agent 辅助命令与网关监听 |
| [internal/desktop](internal/desktop) | 窗口生命周期、页面组装、导航、快捷键和跨页回归测试 |
| [desktop/core](internal/desktop/core) | 同一窗口的共享状态、偏好、异步加载与取消、对话框协议 |
| [desktop/widgets](internal/desktop/widgets) | 主题、控件、选择器、图表与数字格式 |
| [internal/magpieapi](internal/magpieapi) | 进程内管理接口、JSON、增量响应头、归档错误映射 |
| [internal/indexworker](internal/indexworker)、[internal/stats](internal/stats) | 子进程读取账本、发布 SQLite 索引，主进程读取快照和分页结果 |
| [internal/allowance](internal/allowance) | 读取并合并供应商额度、处理超时、计算窗口有效性、共享余额和多池汇总 |
| [internal/sessionstats](internal/sessionstats) | 增量会话列表、区间读取、按项目和时段聚合 |
| [internal/testenv](internal/testenv) | 为写入配置的测试提供隔离目录 |
| [assets](assets) | 嵌入程序的原画、字体、字体许可和主题参数 |

### 页面与依赖方向

每个页面包通过自己的 `state.go` 定义控制器和所需的 `Host` 接口。[窗口组装入口](internal/desktop/state.go) 为同一窗口的控制器绑定共享的 `core.Runtime`。页面的筛选、选择和加载状态由该页面持有，跨页操作交给 `Host`。例如会话页调用 `Host.OpenSessionContext`，上下文检查器通过 `sessionstats` 读取会话数据。

| 页面包 | 功能范围 |
| --- | --- |
| [ledger](internal/desktop/ledger) | 概览、请求、趋势、排行、过滤和导出 |
| [quota](internal/desktop/quota) | 额度卡片、表格、周期趋势、预算、账号操作和刷新队列 |
| [history](internal/desktop/history) | 会话统计、搜索、阅读、标签、迁移和回收站 |
| [inspector](internal/desktop/inspector) | 上下文、调优建议、路由追踪和脱敏记录 |
| [connections](internal/desktop/connections) | Agent 接入、供应商、凭据、模型、路由组和网关 |
| [resources](internal/desktop/resources) | 资源库、资源编辑和作品 |
| [preferences](internal/desktop/preferences) | 设置、权限、插件和备份 |
| [tray](internal/desktop/tray) | 托盘中的 Agent、模型与推理强度选择器，复用接入页的模型目录 |

模块路径位于 `github.com/yetone/magpie` 下，以满足 Go 对上游 `internal` 包的导入限制。升级 Magpie 时，用 `TestUsageHandler` 和 `TestSessionDeltaRecovery` 检查管理接口、标签及增量读取，用 `TestSnapshotMatchesMagpie` 对照统计口径。

桌面测试使用临时用户目录和本机回环地址，并设置 `RELAYOUTER_NO_CODEX_RESTART=1`，强制关闭内置网关对 Codex 桌面应用的自动重启。日常运行时也可设置此变量，优先级高于本机偏好。

`TestBackgroundUI` 临时构建带 `e2e` 标签的客户端，通过 `MYGO_AUTOMATION` 指定的本地套接字向隐藏窗口发送输入。测试把托盘面板挂在隐藏主窗口上，免去注册系统托盘图标。在供应商页选择 Codex 后，测试切换子 Agent 模型并检查实时路由，核对模型列表、供应商使用范围和密钥分配，再用 Ctrl+K 打开「切换模型」，从托盘面板切换主模型、调整和重置推理强度。测试检查两个窗口的可见性与焦点、回读临时配置，并在退出后检查端口释放。设置 `RELAYOUTER_PREVIEWS` 可保存 `background-*.png` 界面截图。正式程序只使用 `nogui` 标签，自动化插件仅随 `e2e` 编译。

打包测试 `TestPackagedDesktop` 默认从仅托盘状态启动正式程序。本机模拟上游返回 200、400 和 429，测试按路由编号核对进行中的请求、最终响应、计费密钥和缓存用量，并检查更改 Token 预算后实际到达上游的请求数。后台界面测试用临时 Codex 配置中的地址发起 Responses 请求，打包测试用 Messages 请求核对 Claude Code 的 Haiku 路由。显式选择 `NativeTray` 时，会另行验证正常窗口、隐藏启动、重复启动唤回、左键快速面板和右键「切换模型」。

## 专项验证

以下命令分别在独立的 PowerShell 会话中运行。界面预览使用合成数据，账本对照读取本机历史，在临时目录建立测试索引。

```powershell
$env:RELAYOUTER_PREVIEWS = Join-Path $PWD 'dist\previews'
go test -trimpath -tags nogui -count=1 -run '^TestPreview$' ./internal/desktop
```

```powershell
$env:RELAYOUTER_CHECK_LOCAL = '1'
$env:RELAYOUTER_CHECK_BREAKDOWNS = '1'
go test -trimpath -tags nogui -timeout 22m -count=1 -run '^TestInstalledLedger$' -v ./internal/stats
```
