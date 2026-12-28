# Relayouter 全历史用量实施计划

**决策稿 1.0 · 2026-12-28 · Windows 优先 · MyGo 原生界面 · Magpie 同进程 Fork**

首屏显示最近一次校验通过的全历史总计和趋势，同时标注统计截至时间。新请求、额度、延迟分析和会话榜单独立更新。用户打开页面的动作永远不触发同步全量扫描。

> **最终选择**　保留 Magpie 的原始记录、匹配和计价。Relayouter 独立写一份可删除重建的 SQLite 查询库，只维护请求明细、单维日汇总、发布快照、进度与删除版本。按需接入 AgentsView 的并发合并和 Keeper 的 P95 计算。Coach 的诊断只进详情页。首个试验先测小快照加上游查询，让实测决定何时启用完整查询库。

## 01　“秒开”的验收条件

用户应当可以在进入用量页后立即知道从何时起、共花了多少、用了多少以及数据齐不齐。可以切换范围、筛选模型、打开最近请求。电线杆插图是背景，不能遮挡数值。概览、请求、会话、上下文、供应商沿用同一组选中条件，不裁掉上游能力。

| 场景 | 交付的第一帧或结果 | Windows 发布目标（P95） |
|---|---|---|
| 已建库，应用已运行 | 点击到全历史卡片、真实曲线和截至时间已绘制，筛选可用 | ≤ 100 ms |
| 已建库，完全退出后重启 | 进程启动到可交互的同一首屏，包括必要初始化 | ≤ 1 s，单列系统冷盘和热盘 |
| 最近 7 天、30 天、全部和常用单选 | 总计与曲线一起切换，无旧范围数字冒充新范围 | ≤ 150 ms |
| 模型与供应商组合 | 目标筛选的统计和首 100 条请求 | ≤ 250 ms |
| 全历史列表、深翻页 | 同代首 100 条或下一页完成绘制 | ≤ 150 ms |
| 写入中切回 | 仍可见上一份完整结果，有同步时间 | ≤ 150 ms，另记追平延迟 |
| 正常小增量 | 已落在上游可读账本的变更至新结果可见 | 活跃时目标 ≤ 10 s，单独记录来源等待 |
| 第一次接入，无历史索引 | 有明确进度、来源与可取消操作。完成前不得声称已覆盖全部 | 进度可交互 ≤ 1 s，另报首次可信总计和完整建库时间 |

**边界**　“全部”指所选资料库和已授权来源内，Magpie 在同一时刻、同一统计口径下仍能读取且未被清除的历史。缺文件不能凭空还原，日汇总不能还原逐条记录。实时、上次完整和局部预览是三种不同状态。首次无可信摘要时，无法承诺一秒读完任意规模的原始历史。若要求首次就看到全量，需把建库前移至迁移步骤，并明确告知耗时。

**不要用一个平均值验收。** 记录启动、首条可信数据、首帧、首个可交互帧、同步完成、峰值内存及数据库体积。首屏带总数、趋势与时间戳才算达标。只计 SQL、空白框、仅显示网关小计都不算。

## 02　四个仓库的取舍

本次固定四个 main 快照，通过 GitHub 获取 71 份选定源文件、清单、测试和文档并逐个比对 Git blob。这里只对抽样代码和本次实验负责。实际发版重新在所选 Magpie Stable 的精确 SHA 上核对。

| 仓库及锁定版本 | 直接使用 | 按需抽取或移植 | 不引入 |
|---|---|---|---|
| [Magpie · 433fbadc](https://github.com/yetone/magpie/tree/433fbadc5ed2cf3f6e62eb00c49e404d09f312df) | 同 Go 模块内调用原账本、来源去重、增量、原计价及诊断查询 | 同包新增一个单行统计函数 | 原版用量页面、浏览器鉴权、第二套日志解析 |
| [AgentsView · bb5875a7](https://github.com/kenn-io/agentsview/tree/bb5875a7a293caa92c61d916a3d489c52ee776c8) | 可原样抽取两个仅依赖 Go 标准库的源文件 | 可重建旁库、按维度失效、带版本的查询合并 | 它的档案库、同步解析、定价引擎、Svelte UI |
| [CPA Usage Keeper · a09ff4bd](https://github.com/Willxup/cpa-usage-keeper/tree/a09ff4bd9c8b73226abcdfb35bd578eee12f0d88) | 可原样抽取两个延迟分布文件 | 单写者、提交后唤醒、分开处理耗时诊断 | CLIProxyAPI 采集器、GORM、完整多任务调度器 |
| [AI Engineering Coach · f8117e9a](https://github.com/microsoft/AI-Engineering-Coach/tree/f8117e9a53ddbcf09b7ddc4fa079d09b310c32ed) | 不接入运行时 | 移植有限时间线、证据分级、边界测试 | VS Code、TypeScript 解析器、另一份价格表 |

四个仓库根目录均有 MIT 文本，见 [M](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/LICENSE)、[A](https://github.com/kenn-io/agentsview/blob/bb5875a7a293caa92c61d916a3d489c52ee776c8/LICENSE)、[K](https://github.com/Willxup/cpa-usage-keeper/blob/a09ff4bd9c8b73226abcdfb35bd578eee12f0d88/LICENSE)、[C](https://github.com/microsoft/AI-Engineering-Coach/blob/f8117e9a53ddbcf09b7ddc4fa079d09b310c32ed/LICENSE)。摘取源码时随附对应的版权和许可文本，保留来源、提交和改动记录。独立依赖及素材另核。跨模块无法直接 import 这些 Go internal 包。工具包内的四个可选文件均与锁定版本逐字节相同，附原许可，尚未运行 Go 联合编译。

### Magpie 决定统计口径

| 入口 | 如何用 | 限制 |
|---|---|---|
| [usage.FeedReadContext](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/feed.go#L54-L90) | 本地授权资料的唯一增量输入，取 Row、ID、Seq、Gone、Next、More | 单进程共享状态，读取会写自己的 feed 日志。不要指向原版活目录 |
| [usageapi.FeedContext](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usageapi/feed.go#L63-L107) | 核对来源和 original_ids 的映射，远程模式才考虑此层 | 额外创建命名器并包装展示对象。不可与原始 feed 两次入库 |
| [gatewayMatches](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/ledger.go#L442-L480) | 让上游先匹配网关与本地会话 | 优先 ID，回退依赖会话、Token、结束时间接近且双向唯一。不同请求可能同一秒同量 |
| [PageAllIn / PageIn](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usageapi/usageapi.go#L107-L125) | 原版概览基准、A 阶段生成兼容摘要 | 全来源与网关口径要区分。限制返回会话数量并不消除统计计算 |
| [LedgerPageContext](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usageapi/usageapi.go#L593-L628) | 请求口径基准、非常用筛选与原版详情回退 | 返回总计、来源、时序等。limit 只限结果条数，避免点击时阻塞 |
| [请求页单行贡献](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/request_cells.go#L190-L266) 与 [Totals.addRow](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/ledger.go#L1040-L1073) | 同包薄封装，重用每行计数、有效费用、用量与计时 | 后者未导出。仅对计入汇总的行调用。不要把不可相加的速率当作普通计数 |
| [internal/sqlitedb](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/sqlitedb/sqlitedb.go#L1-L32) | 复用原版 SQLite 注册及环境处理，配合 database/sql | [Magpie 已带 modernc.org/sqlite](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/go.mod)。单独打开自己的库，不再新增一套驱动 |

**一次接入只有一条写数据路径。** Magpie 内部用量接口是本地受信任代码，不能把带任意路径的通用管理接口开放给前端或插件。MyGo 只获得固定的业务方法和轻量结果。原生查询不需要开启浏览器管理或配置管理 Key。供应商正常授权与用户选择接入的 Agent 权限依然保留。

### AgentsView 帮助压低查询开销

[usage-aggregate-cache.md](https://github.com/kenn-io/agentsview/blob/bb5875a7a293caa92c61d916a3d489c52ee776c8/docs/internal/usage-aggregate-cache.md#L1-L35) 将可重建缓存与档案分开。窄事实中不放会话原文，再按本地时区和日期汇总。[GetDailyUsage](https://github.com/kenn-io/agentsview/blob/bb5875a7a293caa92c61d916a3d489c52ee776c8/internal/db/usage_cache_daily.go#L26-L66) 在大计算之外检查快照与安装状态。[UsageSlot](https://github.com/kenn-io/agentsview/blob/bb5875a7a293caa92c61d916a3d489c52ee776c8/internal/db/usage_slot.go#L5-L26) 排除纯展示参数，[usage_kept](https://github.com/kenn-io/agentsview/blob/bb5875a7a293caa92c61d916a3d489c52ee776c8/internal/db/usage_kept.go#L17-L55) 用版本区分可复用结果。Relayouter 直接继承上游去重，只做一份当前统计时区。无需再维护不同会话归属的第二套匹配例外。

- [flights.go](https://github.com/kenn-io/agentsview/blob/bb5875a7a293caa92c61d916a3d489c52ee776c8/internal/kept/flights.go#L29-L159) 可选原样抽取。多个窗口同时请求相同统计时合并工作，最后一个等待者离开才取消。共享工作从 Background 建立，资料范围、代次和超时必须显式捕获。退出及换资料库时 Stop。第一版只有一个读者可暂不用。
- [memo.go](https://github.com/kenn-io/agentsview/blob/bb5875a7a293caa92c61d916a3d489c52ee776c8/internal/kept/memo.go#L9-L120) 可选原样抽取。按查询槽位和版本读取，按写入先后淘汰。要设置 Size 才有字节预算。返回切片只读，异步写回要检查代次。若磁盘快照已足够，先不加第二级内存缓存。
- [完整页面测试](https://github.com/kenn-io/agentsview/blob/bb5875a7a293caa92c61d916a3d489c52ee776c8/docs/internal/usage-page-after-write-benchmark.md) 中，30,946 个会话加入 24 个变更后，分支全历史访问中位数 6.633 秒，热读 2.680 秒。该特定三轮测试包括额外比较分析，不代表其当前版本通用性能，更不能与本次 SQL 实验直接对标。启示是给每个区块独立的加载时机。

### Keeper 用于性能诊断，Coach 用于解释变化

[Keeper 的写入调度](https://github.com/Willxup/cpa-usage-keeper/blob/a09ff4bd9c8b73226abcdfb35bd578eee12f0d88/internal/poller/usage_aggregation_runner.go#L120-L224) 通过提交后通知和启动追平控制工作量。[游标推进](https://github.com/Willxup/cpa-usage-keeper/blob/a09ff4bd9c8b73226abcdfb35bd578eee12f0d88/internal/repository/usage_aggregation_checkpoint.go#L85) 在事务内检查期望值。Relayouter 主汇总与游标在同一事务即可，只有独立耗时的统计才拆出进度。

- [sketch.go](https://github.com/Willxup/cpa-usage-keeper/blob/a09ff4bd9c8b73226abcdfb35bd578eee12f0d88/internal/latency/sketch.go#L10-L117) 和 [query_sketch.go](https://github.com/Willxup/cpa-usage-keeper/blob/a09ff4bd9c8b73226abcdfb35bd578eee12f0d88/internal/latency/query_sketch.go#L9-L60) 可选抽取。正整数毫秒入对数桶，合并后取近似 P95，使用 1% 相对精度参数并做整数舍入。只暴露 P95，不能直接拿到 P50 或 P90。无样本显示未知。删除、更正后重建受影响的桶，没有逐条减法。不能平均各天 P95。
- [Keeper 的查询](https://github.com/Willxup/cpa-usage-keeper/blob/a09ff4bd9c8b73226abcdfb35bd578eee12f0d88/internal/repository/usage_analysis_latency_rollup.go#L16-L90) 与 [合并器](https://github.com/Willxup/cpa-usage-keeper/blob/a09ff4bd9c8b73226abcdfb35bd578eee12f0d88/internal/repository/latencystore/store.go#L45-L98) 依赖自己的 DTO、实体、GORM，且有特殊时间对齐策略。第一版点进性能页再查有效样本做精确分位，只有超预算才接入上述两个文件。
- [Coach 的时间线](https://github.com/microsoft/AI-Engineering-Coach/blob/f8117e9a53ddbcf09b7ddc4fa079d09b310c32ed/src/core/call-timeline.ts#L104-L156) 超过 120 桶时两两合并，保留序号映射。仅移植显示逻辑，统计仍从明细生成。上游 [调用粒度](https://github.com/microsoft/AI-Engineering-Coach/blob/f8117e9a53ddbcf09b7ddc4fa079d09b310c32ed/src/core/prompt-cache-sessions.ts#L27-L65) 对不同工具有区分，缓存中断归因限于特定 Copilot 来源。不要把该限制机械应用于具有实际逐条网关数据的 Magpie。


## 03　首屏与后台分开运行

原版 [loadUsage](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/gui/assets/plugins/usage/page.js#L193-L257) 默认查询所有来源。已命中相同条件时可以后台刷新，首次或范围改变时要等待摘要。Go 端 [page_cache.go](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usageapi/page_cache.go#L235-L305) 已经合并并发工作、缓存结果，过期后可能重新列文件；[direct.go](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/direct.go#L85-L145) 还要合并本地会话。Relayouter 不应把这整条调用链放进 MyGo 页面首次显示。

### 启动顺序

1. 原生外壳解析资料库 ID、访问范围、清除标记、时区、筛选与格式版本。敏感性相关条件未确认时禁止读旧数据，不通过任何远程接口做启动检测。
2. 在只读连接执行一次有键查询。取上次发布的总数、趋势和截至时间，交给 UI 绘制。后台初始化网关、插件、价格目录、历史解析和网络额度，不等待这些任务返回。若默认 CLI 初始化阻塞，即使 SQL 很快也不合格。检查 [cli/main.go](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/cli/main.go#L427-L471) 与 [gui/backend.go](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/gui/backend.go#L44-L115) 的迁移、预读和自动写入行为。
3. 首次无快照时，单独排队计算同口径概览。若已有迁移预计算的可信结果直接采用。不要同时启动两次全量解析。列出已连接来源、已扫描条数及未读原因，没有可靠分母就不给虚假百分比。
4. 进入应用后按需刷新。后台单消费者把突发变更合并，初始建议活跃时 2–5 秒，有新写入时唤醒，空闲退到 30–60 秒并在无变化时休眠。监测扫描成本，再决定是否调频。额度请求只跟随额度模块，与本地历史完全分离。
5. 选择其他范围时生成递增的 requestID。渲染前同时比对资料、条件、发布代及 requestID。已过期的结果丢弃。若缓存不匹配，保留旧范围标签直到新结果就绪。只读线程与同步线程分开，超时不能让 UI 等写锁。

### 首屏快照契约

每个资料目录、权限范围分库。快照包含 scope、generation、revision、period、from、to、tz、selection、metricVersion、priceRev、visibilityRev、builtAt、sourceCheckedAt、coverage、totals、trend。上限建议 32 KiB、趋势至多 120 个显示桶。无正文、路径、账号邮箱或密钥。应用完全退出仍可读，不把快照等同于重新扫描结果。

| 状态 | 页面显示 |
|---|---|
| 第一次构建 | 已扫描条数与来源状态；可选已完成区间预览，不标“全部已完成” |
| 已发布 | 范围、准确总数、趋势和核对时间；无新增时无需闪烁 |
| 追平中 | 显示上次已校验的整页，注明截至时间；一轮增删完成后一起切换 |
| 输入暂时不可读 | 同一权限仍有效才允许查看旧统计，明确缺失来源和时间。禁止用部分结果替代完整结果 |
| 正在重新计价 | 历史费用标明原价格版本或暂时隐藏；禁止混合新旧价 |
| 用户清除、撤权或更换资料库 | 即刻撤下旧快照、列表和内存查询。注销未结束任务；不能把旧数据当作故障回退 |

**模块与加载方式。** 概览只含全量核心计数和趋势。额度、供应商排行独立加载。请求页用同代明细，详情才按原始 ID 定位。会话、上下文沿用 Magpie 原解析，点开才计算。费用、性能、缓存、活动均继承时间与筛选，不在打开概览时初始化全部标签。资源库、Agents 和 API 管理沿用前案，不要求为用量加速重写它们。

## 04　全历史迁移与数据归属

**关键决定**　Relayouter 使用自己的资料目录。导入原版时，先只读核对来源，再从一致性副本构建。复制范围只包括已获授权的统计资料。不能用正在变化的文件拼一份看似完整的快照，更不能用 Relayouter 直接启动原版目录。源程序仍在写入时，优先选受支持的一致导出或短暂停写后复制，核对清单、大小与内容指纹。没有完整快照就报告尚未完成，不覆盖原件。

| 来源 | 正确处理 | 不应做的事 |
|---|---|---|
| [usage.jsonl 与 usage-archive](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/log_file.go#L65-L83) | 活跃日志、既有普通和 gzip 分片一并核对，使用上游读取器重建 | 只导入活跃文件或用 log-v1.bin 代替原始日志 |
| [kept-calls](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/sessions/kept_calls.go#L25-L48) | 逐月保留的已删会话用量也要纳入迁移清单。源码说明普通备份和同步不带该目录 | 删除会话就把全部已计费用量一并清除；或声称能恢复已删除正文 |
| 本地 Agent 历史 | 经授权后交由上游读 Claude、Codex 等会话和归档；核对开启范围、配置根目录和身份 | 另跑 AgentsView 解析器再相加，或依赖单个历史文件 |
| [usage-others](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/shared.go#L3-L15) | 已下载共享天及本机身份、经转发记录、剔重依据要一起检查。机器身份单独映射，避免克隆 ID 后两端同时同步 | 把共享记录当成新的第五来源再加一份 |
| [CC Switch 已导入的用量](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/ccswitch.go#L25-L67) | 复用 Magpie 的 reported 记录与去重状态。若需要额外导入，由独立副本调用官方导入一次，先比对增量 | 重复读取两套数据库。上游按日汇总补入的历史无法还原原始延迟、调用时间和逐条明细 |
| [清除与别名](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/cleared.go#L15-L42) | 迁移 UsageCleared、重命名映射、计价配置、时区、授权来源等必要语义。需提供商配置时仅在授权资料环境读取，不克隆登录态 | 直接把全部 JSONL 求和，会让用户已清除的历史重现 |
| feed 日志、二进制索引、CSV | 在独立副本用原始账本生成自己的 feed 与查询索引。CSV 用作人工核对 | 迁移旧游标再接新日志、依赖 CSV 做增量 ID、把缓存当作唯一历史 |

**先验收再切换。** 固定同一时间点与时区，保存原版“全部来源”和“仅通过网关”基准。对账全部、按月、按来源与模型，以及首尾时刻、随机日、跨月会话、无价格调用、取消和重试数。对不上时按天二分，抽样比原始 ID；区分来源缺失、统计范围、重定价与重复。旧归档若已缺失只能标记缺口。请求索引可重建，用户希望以后即使 Agent 清理文件也不丢历史时，需另立经用户选择的归档策略；此时归档是需要备份的主数据，不可冒充缓存。

## 05　增量同步的正确实现

用 Magpie 模块内的 `usage.FeedReadContext(ctx, usage.FeedRequest{Cursor: cursor, Limit: 500})`。仅本机完整授权的独立资料使用空过滤和空 Key。受限范围明确传 Key 或使用已进行鉴权的后端服务，另库存储。日期、模型等 UI 过滤不传入主同步。各资料库不得同时切换 Magpie 的进程级全局状态，首版限定单一活动资料和单写者。

1. **建库**　从 `usage.FeedStart` 开始，把所有能读取的存量写入候选库。`FeedNow` 只适合从现在开始，会漏历史。仅保存上游返回的 `Next`，永远不自己拼游标，不把最后一次请求时间当游标。完整读到 `More=false`，再从该位置做一次尾差检查。持续有流量时按完整批次的截止位置发布，不能无限等到完全空闲。
2. **去重**　身份键是资料范围、feed 代次和 `FeedItem.ID`。Seq 是同一代的版本序列。原始 RequestID、ResponseID、Session、NativeSession、Computer 与 route 仅用于关联。上游允许两个相似记录有不同 ID。迟到网关记录可能造成先删本地 ID 再增网关 ID，也可能反过来。不要再用时间和 Token 模糊去重。
3. **同步事务**　先在 SQLite 外拉取并窄化。短事务校验当前 cursor 等于 expected；同 ID 的旧版或等版本跳过。旧行先从原日与所有受影响维度扣除，写新行后再加新贡献。Gone 要删现有事实并记录删除版本，避免旧事件复活。即使本页没有有效行也保存合法 Next。最后一起提交数据、汇总、游标与版本。单消费者即可，不用消息队列。
4. **跨页发布**　普通小批次在一笔事务内更新可见状态。出现 More 时，先写临时 staging，单独保存 stagedCursor，直到一轮完整再一次合并。超过预设内存、事务时长或条数预算时转影子库重建。中间绝不把半次增删的总数和列表拼给用户。初建直接在新库分批提交。只读连接用同一个短事务取快照和首批行。长翻页遇 revision 变化保留锚点并提示更新，不保持长读事务。
5. **错误恢复**　[游标校验](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/feed.go#L306-L347) 的 invalid、expired、reset、filter_changed 先检查资料与权限。确认是同一授权范围才从 start 建新代，绝不把新的 ID 空间追加到旧库。临时 busy 或取消保留原 cursor，退避重试。30 天是[删除标记的保留窗口](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/feed.go#L50-L65)，不是历史时间上限。
6. **完整性保护**　FeedPage 没有 Unread。检查 [LogUnread](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/log_file.go#L215-L232)，初建和异常大幅减少时后台调用 [WholeLog](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/log_whole.go#L131-L147)。这只覆盖网关日志。还要单独检查已授权会话根、归档、共享来源可用性和数目突降。遇不可读或异常消失时隔离该批、暂停发布和游标推进；恢复后重新校验，无法证明无缺口就重建。明确清除或撤权不适用保留旧显示规则。

### 需要提前测的最大风险

[feedRefresh](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/feed.go#L494-L623) 先构造带匹配与价格的账本，再按 ID 输出需要的页。[feedChanged](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/feed_window.go#L214-L265) 无基线、元数据变化、日志从头改写等情况会重走全量。即使 SQLite 已有历史，Magpie 每次重启后的首次核对也可能很贵。当前 [memo 只有两秒](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/feed.go#L150-L164)，从创建算起，命中只给后一页。百万个有效 ID 至少 2,000 页。分页不等于每页只处理 500 行。

**先压测，不提前改 feed。** 记录每次 cold 或 warm 读取的累计物化行数、每页耗时、连续页命中、峰值 RSS、网关响应和 journal 增长。禁止每页与 UI 同步或刻意 sleep。用有界缓冲把转换与落库解耦。若静态数据下重复全账本物化超过两次、内存超标或阻塞网关，才开启专项改造。

**改造边界**　只在同包加受测的批量读取入口，基于一次上游已准备的 ID、Row 和一致游标生成只读批次，释放上游锁后再写 SQLite，结束即丢弃；其后从同一游标补差。不能跨数据库写入持有全局锁。若完整物化本身已超内存，固定快照也无效，回到摘要优先，另做源端分块验证。绝不拼接 LedgerOfAt 全扫与晚一点获取的 now，两者之间会漏变更。首个可发布版本不依赖该改造。

## 06　最小数据库与查询策略

初版每个独立资料库一套本地 SQLite，运行期一个活动代，重建时另开候选库。采用 WAL、单写者、少量只读连接和短事务。每个连接明确设置忙等待和只读策略；不可把临时的 PRAGMA 当作整个连接池的配置。应用崩溃后只信已提交的 revision，断电可回退的缓存不能承诺零丢失，依靠原始来源回放。只对可重建缓存考虑 NORMAL；原档案的持久化策略不改。

| 表 | 主键与必要字段 | 写入规则 |
|---|---|---|
| state | 资料与授权摘要、格式、生成代、revision、cursor、语义和价格版本、同步与核对时间 | 同步事务条件更新；来源时间不是 cursor |
| facts | 上游 ID 主键、seq、UTC 纳秒、local_day、来源、模型/供应商/Agent、账号代号、会话关联、状态、Token 分量、费用与计时贡献 | 封装 Row 后只写白名单。保留原始时间和当前显示维度，避免整份 JSON |
| gone | ID、最后删除 seq | 不让旧页重放复活；仅在无未完成批次且旧游标保证不可重放时回收，或重建换代 |
| daily | 主键 (axis, value, local_day)，物理行数与可加计数 | 全局、模型、供应商、Agent、来源各一组。单次读取只选一个 axis，绝不横向重复求和 |
| publication | 主键 (scope, range, zone, metricVersion)，revision、asOf、覆盖状态、内容摘要 | 快照与事实同一发布边界。初期只保留全部、今日、7日、30日和上次选择 |
| 可选 staging | 同步轮次、ID、seq、动作、临时游标 | 用于跨页合并；初建时直接建候选文件，后续清空过期批次 |

### 先按查询路径建索引

```sql
CREATE INDEX by_time ON facts(ts DESC, cid DESC);
CREATE INDEX by_model ON facts(model, ts DESC, cid DESC);
CREATE INDEX by_provider ON facts(provider, ts DESC, cid DESC);
CREATE INDEX by_pair ON facts(model, provider, ts DESC, cid DESC);
-- 模型和供应商都选中时的下一页。第一页省去元组比较。
SELECT cid, ts, model, provider, status, ttft
FROM facts
WHERE model = ? AND provider = ? AND ts >= ? AND ts < ?
  AND (ts, cid) < (?, ?)
ORDER BY ts DESC, cid DESC LIMIT 100;
```

- **全历史**读取一行快照，重新绘制趋势只扫日表。最近一段与精确时间窗取完整的中间自然日加两端不重叠的明细。若首尾同日则只读一次事实。IANA 时区取本地日界后转 UTC，用半开区间，不写死 86,400 秒。按上游 Period.Since、Until 的实际包含规则做边界测试。
- **常用单选**按 (axis, value, day) 范围读取。**组合筛选**按条件拼白名单化的参数 SQL，不把两个单轴总表相乘。模型、供应商、Agent 多选及别名、路由规范化需按 [Filter.keepsRecord](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/ledger.go#L220-L267) 验证。复杂的上游字段、全文、特殊目的或暂未对齐的筛选走原查询并标明加载，保留功能。首版不要建立所有维度的笛卡尔积。
- **账号及会话**按需求新增 (scope_session, ts, cid) 或 (provider, account, ts, cid)。对全程有热点的模型、极端偏斜和空值单独测 EXPLAIN 与实际访问量。长期慢的组合再加稀疏日桶。全文搜索复用现有会话路径，独立于统计库。
- **避免重复存储**　计费 ID 与显示名分开。会话 ID 及账号只保留本地作用域的稳定化名或必要回查指针。永不存 API Key 明文、OAuth 凭证、完整 Prompt、响应、错误正文、原始请求头。索引和备份放在用户私有目录，敏感详情由原版按需读取。
- **磁盘上限**　预留活动库、候选库、WAL、临时排序和 feed 日志的空间。切换前检查格式、资料 ID 和完整性，事务发布活动指针，Windows 等旧连接退出再回收旧代。空间不足时停止候选，保留安全可信的已发布代，提供回退查询。不能对资料目录做通配删除。

## 07　必须守住的统计口径

| 指标 | Relayouter 规则 | 上游依据 |
|---|---|---|
| 请求数与费用 | 区分列表行和 Calls。探测、本地拒绝不计，HandedOn 不加 Calls 但可能有费用和 Token。取消、失败、重试分列 | [count](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/usage.go#L1061-L1105) · [probe](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/probes.go#L45-L61) |
| Token | Input + Output + CacheRead + CacheWrite。Reasoning 及一小时缓存写入作为分项，不能再加一遍 | [AllTokens](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/ledger.go#L1308) · [Totals](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/usage.go#L626-L680) |
| 缓存命中率 | 总 CacheRead ÷ 总 (Input + CacheRead + CacheWrite − CacheUnknown)。先加分子分母再求比，分母不可用显示“未知” | [HitRate](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/usage.go#L988-L996) |
| 原始账号与模型 | ProviderKeyID、CallerKeyID、实际账号和 SessionAccount 含义不同。Requested、Model、Served 分列。来源没给就留空 | [Record](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/usage.go#L30-L103) · [本地会话](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/ledger.go#L411-L439) |
| TTFT 与速度 | TTFT 仅计有正测量且已回答的样本，注明样本量。速度沿用各有效请求 Decode 速度的中位数，Floor 仅为下界 | [速度](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/usage.go#L743-L776) · [Decode](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/ledger.go#L1140-L1179) |
| 费用 | 直接取 Row.Cost / Priced 和账本贡献。明确区分自报费用、按费率估算、未知价与真实零价。积分独立，订阅等效成本不称为账单 | [上游计价](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/ledger.go#L613-L674) · [模型费用](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/ledger.go#L752-L816) |
| 去重与会话数 | 使用上游去重结果，跨日 distinct 不能累加每日 distinct。首屏若无便宜且可靠的全时段会话计数，延后该卡片 | [Direct](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/direct.go#L85-L116) · [匹配](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/ledger.go#L442-L480) |
| 计数与详情覆盖 | Feed 并不保证包括请求页的所有探测、MCP、搜索等诊断行。费用明细与“全部请求日志”分开，诊断回退 LedgerPageContext，避免拼接重复 | [日志索引](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/log_index.go#L295-L319) · [原版请求页](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/request_query.go#L2343-L2397) |

数值建议用 int64 存计数，保留原始 USD float64 与有效价标记。汇总采用稳定累加与定期分桶重算，金额仅在展示时舍入；禁止每行先舍入成分。发布核对要求所有整数逐项一致，费用差额初始门槛为 max(0.000001 USD, abs(参考值) × 1e−9) 且展示精度一致。按币种分别对账。实验的 cost_i 是合成整数，未证明真实价格精度。

### 价格、身份与缓存状态的变化

[feedVersion](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/feed.go#L211-L236) 含 OwnCost、状态、Token 和部分归属，不含计价目录和所有派生字段，不能靠最大 Seq 保证全部内容最新。[SummaryStateKey](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/summary_cache.go#L122-L169) 同时涉及价格、设置、日期和时区，可作为变化提示；[SourcesStamp](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/page_sources.go#L11-L43) 带进程随机种子，不能当成重启后游标。

| 触发条件 | 处理 |
|---|---|
| 新增、迟到、更正、删除 | 旧贡献扣除，新贡献加入，旧日和新日均更新。无有效新事件不重写整库 |
| 修改费率、服务等级或上游价格变更 | 生成独立价格修订；已有金额与新价不能混算。低频时同源重新读取到候选代，即使 seq 相同也接受。高频后才评估保留能完整重算的字段并用 [NewCoster](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/ledger.go#L1519-L1529) 分块重算，不能用简化 Token 公式 |
| 本地跨日、选区或时区变化 | 跨日只更新相对范围，换时区从 UTC 事实重建日桶，切换前不能套旧日界。不要因每天自然过零触发全量重新计价 |
| 授权、别名、来源、清除、迁移 | 权限缩小时立即撤销旧读，清空受影响快照和派生数据；普通归类变化重算受影响维度，缺少确定证据时重建 |
| 统计版本升级、未进入 feedVersion 的字段变化 | 升级及空闲时分段校验。先核对差异来源，按需对受影响区间重算，不能仅重放同版本事件 |

**两种裁判。** 固定数据副本、时区、时间和清除配置。无筛选概览以 PageAllIn 或 PageIn 为准；过滤后的账本以 LedgerPageContext 的 Totals、各来源、原始样本为准。两套上游值不一致时，记录条件并回退该块。特别是来源、探测和共享数据，不可用 UI 差异修正系数硬凑。测试使用独立进程或等待内存缓存更新，防止旧结果误判。

## 08　付出最小代价的诊断页

**性能**　首版按需读选定时间与维度的有效 ttft、duration，后台计算精确分位与样本数。聚合后要给“无数据”“精确”“估算”不同标记。只有精确查询达不到性能预算才加 Keeper 的可合并 P95 摘要。避免用少量抽样散点计算总体 P95。更正或删除时标记相应桶并重建。首屏不依赖这些结果。

**缓存**　把相邻、同一会话、同一主调用链、可比的调用按时间排列。排除重试副本与未知粒度。遇缺失观测、跨来源身份不明或信号断裂时，终止前序比较。区分模型切换、压缩、工具定义更改、上次缓存过期等独立证据，没有直接日志时只能提示时间相关。

以 Coach 的 [阈值](https://github.com/microsoft/AI-Engineering-Coach/blob/f8117e9a53ddbcf09b7ddc4fa079d09b310c32ed/src/core/constants.ts#L129-L135)、[判定](https://github.com/microsoft/AI-Engineering-Coach/blob/f8117e9a53ddbcf09b7ddc4fa079d09b310c32ed/src/core/prompt-cache-cli.ts#L143-L185) 和 [重建量估计](https://github.com/microsoft/AI-Engineering-Coach/blob/f8117e9a53ddbcf09b7ddc4fa079d09b310c32ed/src/core/prompt-cache-cli.ts#L213-L275) 为候选试验。令 P 为上次完整输入，Q 为本次完整输入，R 为本次缓存读取。Magpie 中已知口径的完整输入用 Input + CacheRead + CacheWrite。P ≥ 20,000 且 P − R ≥ max(10,000, 0.30P) 时标记“疑似下降”。估计重建量 max(0, min(P,Q) − R)。该经验规则不是供应商缓存协议。若本次上下文变短导致估计为零，不能报告损耗。默认只展示已观测的命中变化，阈值通过本地样本校验后再开放。

**例子**　P = 80k，Q = 40k，R = 10k。跌幅判定用 70k，重建估计只为 30k。即使附近正好切换供应商，也只能写“与切换同时发生”，不能断定损失 70k。没有真实的逐调用信息时，只提供会话级统计。用 [上游测试样例](https://github.com/microsoft/AI-Engineering-Coach/blob/f8117e9a53ddbcf09b7ddc4fa079d09b310c32ed/src/core/prompt-cache-cli.test.ts#L170-L211) 检验缺失、压缩、恢复与子 Agent 分离。

**上下文**　维护峰值、回合末占用与所依据的模型上限，区分精确上报和估计。参照 [context-window.ts](https://github.com/microsoft/AI-Engineering-Coach/blob/f8117e9a53ddbcf09b7ddc4fa079d09b310c32ed/src/core/context-window.ts#L17-L93)。短图合并时计数相加、峰值取最大、比率按总量重算；点击区块回到原始时间段。会话全文、工具内容和 Markdown 不在用量首页加载。

## 09　百万行验证与取舍

本次重新编写并实跑 Python 标准库 sqlite3 实验。Linux x86_64，Python 3.12.16，SQLite 3.55.0，WAL + NORMAL，连接页缓存约 32 MiB。合成 1,000,000 行、1,095 个固定长度日、48 个模型、13 家供应商、7 个 Agent、3 种来源，三个请求共享同一时间戳。按 5,000 行入库，生成全局和四个单维日表，共 78,840 条汇总，曲线和卡片 JSON 7,670 字节。生成含插入和基础索引 15.88 秒，汇总 7.18 秒，主库 271.59 MiB，未计原始历史、WAL 峰值及新旧代并存。

| 查询 | 次数 | 中位数 ms | P95 ms |
|---|---:|---:|---:|
| 重新打开连接并解码整份首屏快照 | 100 | 0.242 | 0.537 |
| 已有连接解码快照 | 300 | 0.067 | 0.174 |
| 读取全历史 1,095 行日表 | 100 | 0.902 | 1.364 |
| 换起点查询一年汇总 | 100 | 0.064 | 0.135 |
| 单模型全历史汇总 | 100 | 0.210 | 0.470 |
| 最新 100 行 | 100 | 0.192 | 0.280 |
| 从历史锚点再取 100 行 | 100 | 0.211 | 0.308 |
| 无联合索引的模型及供应商组合 | 40 | 144.661 | 184.900 |
| 全明细扫描汇总八项 | 20 | 213.956 | 251.737 |
| 并发写入时读取快照和前 100 行 | 420 | 0.819 | 2.634 |
| 每次提交后首次观察到新版本的读事务 | 60 | 0.769 | 1.329 |
| 单批 50 个更正和重做首屏快照的写事务 | 60 | 17.363 | 23.678 |

**专项对照**　第二次独立生成相同明细，不建日汇总，固定 40 组模型与供应商条件。SQLite 原计划只用 provider_idx，P95 为 199.084 ms。加入 (model, provider, ts DESC, cid DESC) 后使用 mp，P95 为 5.019 ms。40 组各八个求和项全部相等。建索引 1.31 秒，库从 267.99 增至 302.33 MiB，增加 34.34 MiB。推荐把这个索引列入首批候选，真机评估写放大后保留。不对每种组合照此复制。

**已跑通**　跨日迁移、改模型、旧版重放、删除后旧写入、新版本恢复、过期本地 expected cursor、提交前异常回滚、同时间戳翻页、跨夏令时日界的基本检查。并发写完后对所有五个维度及快照与明细重算校验一致。原始结果和复跑脚本在实施包中。

**没有测到的部分**　上游全扫描与 Feed 锁、归档解压、真实币价、混合来源漏读、Go 的 modernc 驱动、MyGo 绘制、Windows 文件锁和防病毒软件、系统冷盘、真正断电、极端偏斜、多个资料库与全链路延迟均未测。重开连接时操作系统页缓存仍可能命中。组合索引实验按单向顺序执行，未消除所有缓存因素。写后读取测的是读事务时间，不是落盘到用户可见的滞后。该实验验证查询设计，不能拿它承诺 Windows 应用已经秒开。

## 10　执行顺序与停止条件

**只保留一个主方案。** 先把首帧与源计算解耦，在相同 UI 上逐步替换查询实现。A 阶段是判定哪些索引真有必要的对照，B 阶段是全历史高频筛选的默认目标。不会同时长期运行两套计费或两条采集管线。

| 步骤 | 代码及验收产物 | 继续或停止 |
|---|---|---|
| P0.1 建对照 | 固定 Stable 哈希。隔离副本内按全量、30 日、跨日和典型条件保存官方结果。给原版与 MyGo 首帧加相同计时点 | 数据口径不一致先修复，不接受少计换速度 |
| P0.2 做最小可用版本 A | 同进程调用 PageAllIn / PageIn，后台发布最近可信快照，列表走 LedgerPageContext。打通点击总计到原请求 | 先验证真实痛点。若常用范围、组合、写入后和重开均达标，停止在 A，避免额外维护事实库 |
| P0.3 验证 Feed | 测首建、重启、连续翻页、并发新请求、撤权和变价。建立上游去重、错误与清除样本 | 若冷读不可承受，先解决第 05 节问题。A 可继续使用，不以牺牲完整性发布索引 |
| P1.1 实施 B | 独立 SQLite，单写者，事实、删除版本、游标、候选库，增量与回退 | 一次加入一条来源，逐月逐项核对。写入中断和游标更换不丢不重 |
| P1.2 原生用量 | 日表与有界快照、组合索引、按键翻页、卡片筛选、会话关联，非热点仍走上游 | 达到第 01 节门槛后切主读；关闭加速可回原查询，不影响原始日志 |
| P1.3 真实升级演练 | 同一数据副本上同步下一期 Stable，复跑正确性和页面性能；保存冲突文件与修复工时 | 连续两期均通过，再开放默认自动构建 |
| P2 性能与上下文 | 首先精确查询，确实超时再抽取 P95。缓存下降和时间线仅用户进入时计算 | 不让 P2 成为首页发布的前置条件 |

**范围预算。** MyGo 壳和 Magpie 核心已联通的前提下，单人 AI 辅助，P0 建议用 4–7 个有效开发日做去留判断；B 阶段和真实迁移、差异处理、验收另预留 10–20 日；P2 另排期。若尚未联通，窗口生命周期、网关和授权隔离另计。估算仅用于排期，不能视作实测产能。缺少真实 Windows 样本时不承诺发布日期。

### 建议代码边界

| 包或文件 | 唯一职责 |
|---|---|
| internal/usage/relayouter_contribution.go | 可选构建标签单行贡献桥。随包附候选代码与契约测试。避免改动 feed.go、ledger.go |
| internal/relayouter/usage/source | 封装 FeedReadContext、完整性标记、上游基准与显示映射。替换上游只改此处与桥 |
| internal/relayouter/usage/store | SQL schema、单写事务、索引及发布代。高成本重建不在 UI 回调 |
| internal/relayouter/usage/query | 首页数据、日范围、列表锚点、按需上游回退和正确性校验 |
| internal/relayouter/usage/diagnostics | 延迟分布与缓存证据，只读，不写账本 |
| internal/relayouter/ui/usage | 只调 Overview、Series、Requests、Inspect、SyncStatus。复用窗口命令、图表、列表、抽屉、会话跳转 |

## 11　发布前测试与维护

### 必测样本

| 类别 | 条件与通过标准 |
|---|---|
| 来源冲突 | 同一调用先本地后网关，先网关后本地，不同 ID 同时间同量，CC Switch 导入和共享设备。与上游逐期总计一致 |
| 原有历史 | 旧 JSONL、gzip、kept-calls、usage-others、不可读归档、会话恢复、跨账户重命名、已清空范围。缺失必须报告，不得悄悄归零 |
| 计价及状态 | 真实零费用、未知价、变价不变 Seq、上游自报费用、取消、重试、转交、探测、下游失败、缓存未知及一小时写入 |
| 容错 | 页面提交前强杀、提交后未通知、游标过期和更换、磁盘满、WAL 占用、候选库损坏、降级。恢复后旧数据不得复活或重复 |
| 时间与筛选 | 跨午夜、2 月 29 日、23/25 小时日、换时区、同一纳秒多条、跨日更正、筛选快速来回切换。逐条结果与固定参考对齐 |
| Windows 实机 | 真实脱敏副本和 10 万、100 万及倾斜数据。相同机器、数据和电源模式，交替 A/B。每个热点至少 100 次，冷启动单列至少 30 次，记录 P50/P95/最大值、可用样本数及 1% 慢样本 |
| 干扰 | 后台连续导入时切分组筛选并发送本机模拟流式网关请求。记录首次响应 P95、CPU、RSS 和磁盘。相较关闭索引基线网关 P95 回退超过 10% 时降速、限并发或暂停构建 |
| 退出与权限 | 在同步途中退出或撤权，所有读者停止，私有字段不出现在日志、快照、导出或旧窗口；原版数据目录前后摘要一致 |

### 上游升级

每周取一次官方 Stable 作为候选，取得精确提交后再构建，日常只额外看紧急修复。审查 [Feed 原有测试](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/feed_test.go#L103-L265)、[窗口更新对照测试](https://github.com/yetone/magpie/blob/433fbadc5ed2cf3f6e62eb00c49e404d09f312df/internal/usage/feed_window_test.go#L85-L245)、来源清除、计价分支、统计字段与历史格式。无差异也要跑契约，变更未审结保留旧版。上游 Stable 与 MyGo 分开升级，只有二进制和数据格式都验证通过才发布。

实施包提供 sources.json 和 audit.py。它们对比指定本地 checkout 的关键文件与这次固定版本，能发现新增影响的线索，不能代替依赖图、上游新增文件审查和真机测试。AgentsView 与 Keeper 的四个可选文件按版本冻结，无需跟随整个仓库。Coach 移植规则维护本地测试即可。

**交付边界**　这是一份最终架构与实施决策，随附可复跑的数据库实验、静态核对清单和少量候选 Go 代码。它没有创建或发布实际 Relayouter Fork，未访问个人账户或真实日志，没有验证完整 Windows 二进制。本阶段最需要的下一条证据是同一 Windows 历史副本上 A 与 B 的首帧、追平耗时、内存和对账结果。
