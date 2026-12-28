# Relayouter 全原生实施规划

2026-12-28 · Windows 优先 · 既有 Magpie 实例 · MyGo 原生窗口

[Magpie e004e9cb](https://github.com/yetone/magpie/commit/e004e9cb47af3602f4cc5a61962a393b86552b27) · [MyGo a1bda72b](https://github.com/egoist/mygo/commit/a1bda72b36615383d1f85c2240bbe4c856a858e2)

## 01　该重写到哪一层

Relayouter 只维护用户看到的工作台、动作权限、跨页面状态和可重建的本地索引。直接运行用户现有的 Magpie，让它继续管理密钥、代理请求、写入 Agent 配置、执行路由、识别敏感内容和生成账本。MyGo 选择原生窗口内容 ui.View。管理界面不载入 WebView，不注入 CSS，也不把 Magpie 的 internal 包搬进客户端。

### 为什么值得单独做

最能拉开差距的三件事是点开用量立即看到已有数据、从一笔异常消费追到具体会话与路由、在同一位置完成 API 与模型管理。原版把很多复杂操作做在不同页面里，Relayouter 可以复用数据与动作，并保留连续的返回路径。把官方页面重新描边带来的收益远小于这三项。

> **交付定义**　所有管理界面都由 MyGo 绘制。服务商授权页、可执行的 HTML 作品交系统浏览器。任意第三方 HTML 插件面板、宿主独占的浏览器访问开关和 Mac 专有 Skydive 不承诺在本客户端内运行。外部交接有明确标记，不作为页内降级。

### 只保留八个常驻工作入口

|区域|常驻入口|从哪里进深层功能|
|---|---|---|
|工作区|Agents、会话、资源库、作品|在对象详情切模型、读会话、看分配、看版本。资源库内部用类型树，项目仅是作用域。|
|接入|供应商、网关|供应商承载上游账号、Key、价格。网关承载客户端 Key、权限、预算。路由组放在供应商二级入口，Agent 选择器也能打开。|
|观察|用量、请求记录|用量内固定概览、额度、会话、上下文。请求内固定明细、实时路由、脱敏记录，以当前条件继续定位。|
|侧栏底部|插件与设置使用小入口|脱敏策略在设置的隐私分组，网关保留同一入口。常用二级页面可固定。状态点、任务、搜索属于窗口，不再增加门户页。|

### 同一个功能只做一份

|从哪里来|共享实现|返回时保留|
|---|---|---|
|@U01 → @U05 → @U06 → @T02 → @C02|请求列表与请求检查器共享 QueryScope 和选中行。只在具备 route_id 时加载对应路由。|原时间范围、来源、维度、排序、选中项和滚动锚点。|
|@AG03 → @R01 → @R02|Agent、供应商、设置三个入口只打开同一路由组编辑器。路由组默认折叠，已有绑定及会话保持始终可见。|来源页面高亮和原先选择。修改不擅自重连现有会话。|
|@P08 ↔ @U03，@G05 ↔ @U05|额度读数共用 QuotaStore。Key 限额是网关策略，点用量时只传稳定的 callerKey 引用。|预算窗口、被选账户、统计口径。受限 Key 不可借其他入口扩大范围。|
|@S02 → @S03 → @C01，@L12 → @L13|会话、用量和项目共用对象引用。项目作用域资源与全局库使用同一编辑器。|Agent 与原生会话 ID、目录、项目覆盖和显式排除。无确定映射时给搜索候选。|
|@F04 → @F05 → @F02|网关、请求和高级设置共用记录检查器和规则编辑器。原文按需取，只有确认过的记录关联才允许直跳。|只保留不敏感筛选和记录标识，关闭即清空临时原文。|

### 界面规格

左上只放连接状态、实例短名和搜索入口。默认沿用上一版 1440 × 960 的节奏，建议侧栏 188–208 DIP，列表主行 36–40 DIP，右侧详情常用 360–440 DIP。小于约 1080 DIP 时收起右栏进入详情层，按可用宽度和字体再调整。这些是产品起始值。

用接近纸张的 #F8F8F6、墨色 #181819 和 #EBEBE9 分隔面，重要信息保持对比度。只在用量概览铺一次电线杆和电线的静态路径，金额、日期、刻度是独立原生文字。无角色、无角落大字标。失败用图标加文字，颜色只辅助。大数等宽对齐，编辑和危险动作用统一底栏。

相关源码　[index.html#L76](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/assets/index.html#L76) · [apppage.go#L293](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/apppage.go#L293) · [pluginpage.go#L31](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/pluginpage.go#L31) · [skydive.go#L29](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/skydive.go#L29)

## 02　哪些授权支撑哪些动作

先选择目标实例，再确定身份和能力。版本号只帮助选择解码器，不能替代权限校验。各通道独立建立，用户可以只启用自己需要的部分。登录到 Magpie 管理接口后，屏幕仍然全部由 MyGo 绘制。

|代号|授权及适用场景|客户端规则|
|---|---|---|
|G 网关|/v1/magpie 下的用量、额度、账户、路由与接入。依本机、共享、受限 Key 和各路由规则判断。|本机也可能要求 Key。先确认范围，受限身份只展示获准字段。受限 Key 可只看到自己的请求，汇总接口可能返回 403。|
|D 管理|/v1/magpie/admin 下供应商、下游 Key、账户组、路由组等指定管理动作。|本机也要启用的 Admin Key，远端还需允许远端管理并共享。仅原生 HTTP 客户端。无法自行增加 Admin 权限或读取已有密钥明文。|
|B 资源库|/v1/magpie/admin/library 的受限指令、技能接口。|Library 单独授权。Admin 不自动包含它。权限由本机用户在受支持入口明确授予。项目分配、MCP 编辑等按各自动作另判定。|
|C 本机 CLI|已安装的 Magpie 命令，优先 --json。用于实例状态、Agent 接管、会话、资源和逐项设置等。|用固定可执行文件和参数数组。核对目标配置目录与服务，远端不得误写本机。无稳定输出时只展示摘要并回读核验。敏感值不放进命令行历史和日志。|
|M MCP|设置走 /mcp/magpie/settings，会话走 /mcp/magpie/sessions。两个 HTTP 入口都要求本机、非浏览器请求。|例如 set_agent_model 只处理已接入且允许修改的 Agent。设置服务还会拒绝受限身份。仅在工具有明确收益时接入。|
|W 管理会话|Magpie 自己的 /api/*。可选用桌面端开启的本机浏览器访问服务或用户明确配置的 magpie web。|这是私有接口。既有桌面窗口进程内的 /api 并不自动对外开放。默认推荐本机同进程服务。独立进程可能看不到原服务内存里的请求、回复和脱敏映射。|
|I 本机跟踪|如 /v1/magpie/trace，只在符合上游本机访问条件时尝试。|不可用就用已授权的事件和路由详情，显示缺失项。不要把本机跟踪当跨机器通用 API。|
|N 与 X|N 是客户端能力。X 是用户主动触发的外部交接。|不伪造后端完成状态。系统授权、作品运行、宿主专有设置各自标明执行位置。|

### 实例初始化与降级

1. 本机先执行 magpie status --json 识别角色、地址和运行版本。远端只用明确指定的服务。实例配置分开存网关地址、可选管理地址、身份引用、时区与允许的操作范围。绑定本机 CLI 前再次确认二者指向同一实例。

2. 管理服务未开时，请用户从 Magpie 自己的界面启用本机浏览器访问。已有外部服务可单独关联。支持 key 表单的部署使用 POST /_magpie/sign-in，按部署保留前缀和独立 Cookie 容器。仅用用户明确提供的授权。SSO 或仅支持特定登录的环境无法建立会话时保持受限状态。

3. 逐项读取能力。GET /api/state?last=1 可能返回 null，按需再读当前快照。区分未授权、网关模式、功能关闭、服务版本不支持、当前平台受限和暂时不可达。管理 API 可能 503，GET 也可能触发扫描、联网或下载，不做盲目全路径探测。

4. 服务拒绝或授权撤销时停止对应订阅、取消未提交动作、隐藏越权旧数据，保留其他仍有效模块。只有同一已验证范围、明确离线时允许显示标注时间的快照。对敏感实例提供关闭离线缓存选项。

> **降级原则**　按钮看动作能力，列表看读取能力。403 不自动切到更高权限渠道，写入超时先对账。没有 W 时仍能用网关账本和获授权的管理功能。上下文画像、原文、脱敏记录等明确提示缺失条件。

### 第一批要写成测试的操作

|业务动作|首选实现与必要输入|验证与副作用|
|---|---|---|
|切模型 @AG03|已有接管用 M set_agent_model 或本机命令。新接管走 @AG02 的预览和确认。W 的 /api/set 传 agent、field、value。|回读有效模型与推理档。把恢复默认和断开接管做成两个命令。切换失败不清空用户草稿。|
|上游换钥 @P04|D 读 providers 后通过 keys/replace 更新明确的供应商与具体密钥引用。新增、批量导入、替换各自建动作。|核对供应商和目标引用，掩码只用于展示。Admin 不可回显明文。可能计费的测试单独确认。旧值展示为后续可选本机授权能力。|
|给客户端发 Key @G03|D 的 gateway-keys/add-key 返回本次结果，再用 models-key、accounts-key、mcp-key、limit-key 按需设置。|多步变更不具备整体事务。先核实约束或禁用态能否在创建时生效，策略核实前不交付密钥。失败显示已完成步骤，不能自动重发。|
|迁移会话 @S06|先预览来源项目、目标目录、会话数和冲突。按支持的 Agent 选择迁移或只改历史归属。|分开验收文件迁移与用量归属。回读会话及索引，不把本地缓存当作上游历史。|
|项目分配 @L13|先读继承关系。W 的 projects/server 管分配，projects/server-off 管排除。两种操作不互换。|更新后重新读取项目实际状态。受支持的 Agent 和可信目录分开校验。不能把本地取消勾选变成全局删除。|
|规则变更 @F02|单条 POST /api/settings/redact-rule 携带 at、was、rule。整体替换和词表导入走独立流程。|旧规则不匹配要保留草稿。预览走 @F03，只代表已生效规则，不虚构未保存规则的命中结果。|
|路由组编辑 @R02|通过 D 的 routing-groups/update 提交有改动的顶层字段。嵌套数组按完整替换处理。|重读最新对象，遇成员或条件变更先显示冲突。客户端预检无法消除最终并发窗口，提交后再次核对。|
|通用设置 @Z03|优先用本机逐键命令，或用 MCP 可写子集。W 的通用设置要遵守上游 Merge 语义。|不能假定缺失字段全部保留。未知字段丢失风险、敏感条目不可读或入口副作用不明时停写。逐项操作后再读回有效值。|

相关源码　[apppage.go#L24](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/apppage.go#L24) · [settings_mcp.go#L40](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/settings_mcp.go#L40) · [sessions_mcp.go#L32](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/sessions_mcp.go#L32) · [web.go#L338](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/web.go#L338) · [web_ownpage_test.go#L72](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/web_ownpage_test.go#L72) · [admin.go#L16](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/admin.go#L16) · [admin.go#L40](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L40) · [admin.go#L406](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L406) · [admin_library.go#L142](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin_library.go#L142) · [api.go#L4081](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L4081) · [settingsapi.go#L118](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/settingsapi/settingsapi.go#L118) · [settingsmcp.go#L41](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/settingsmcp/settingsmcp.go#L41)

## 03　用量与上下文的首屏

原版已经有分页、汇总和缩小会话返回量的优化。新的收益主要来自将统计读取移到进页之前，以及让用户切换筛选时不必再等一次上游计算。没有你的实际数据库和机器，不能把某一段源码直接认定为唯一瓶颈。

### 用量首页的正确时序

|场景|先显示什么|后台做什么|
|---|---|---|
|已有副本|直接查询本机统计日与小时桶，列表仅取首屏。显示范围、身份与最后更新时间。|每个实例只有一个同步器。页面只订阅结果，筛选不重启同步，离页不重扫历史。|
|首次接入|立即出现标题和筛选。按权限并发读取短周期网关摘要与首批请求，明确标为临时范围。|独立发起 cursor=start 的历史回填。快照和分页结果不直接叠加到正式账本。首次全量需要时间，绝不把未同步显示成零。|
|受限 Key|只显示属于该身份且有权看到的明细、预算和本地汇总。|/usage 返回 403 时不扩大身份，使用 /usage/requests 的可见范围。额度与用量各自判断。|
|离线与失败|同一授权范围可显示已有快照及时间。权限失败、换实例和范围变化先隔离旧数据。|瞬时错误退避，校验新身份后恢复。不能再验证的敏感缓存按用户策略锁定。|

### 本地库仅是可重建的副本

1. 用 GET /v1/magpie/usage/requests?cursor=start&limit=500 读取现有账本，当前默认每页 100 条，上限 500。固定上游筛选，按 has_more 和 next_cursor 前进。100 万行即使满页也要至少 2,000 个数据页，不能放进首屏等待链路。

2. 每个流的键由实例、身份与授权版本、规范化的服务器筛选组成。FeedRow.id 是字符串，seq 是该行版本的 64 位序号。route_id、original_ids、Agent 原生会话编号另列，不以时间或费用猜测身份。

3. 一批 rows 和 deleted 放在同一写事务。旧序号忽略。更正先扣回旧统计桶的贡献，删除保留版本墓碑，更新再写新桶。数据、版本与 next_cursor 同时提交。空批次也可以推进游标。失败整批回滚。

4. 追平后携最后已提交游标订阅同一端点的 stream=1 或 Accept: text/event-stream。裸流默认从现在开始，不能拿它回填历史。rows 继续走同一事务。heartbeat 不记账。重连传最近已提交游标，若使用 Last-Event-ID，避免它覆盖更新的 cursor。

5. cursor_invalid 和 cursor_filter_changed 返回 400，检查编码、筛选和授权。cursor_expired 与 cursor_reset 返回 410，或流中出现 reset。隔离新一代数据库重建，完整校验后切换。过期、来源变化及清除历史时，旧数据不得作为当前事实重新显示。

6. 额外校验同日、近七天、近三十天的来源范围、估算费用、缓存读写和未计价记录。网关汇总与全来源口径不同。直连会话只有在上游已收录并允许访问时可见。既有 Magpie 数据无需手工迁移，未记录、删除或未授权数据无法恢复。

|建议存储|主键与索引|用途|
|---|---|---|
|streams|实例、授权范围、服务端过滤、generation|记录同步状态、覆盖范围、已提交游标和统计口径版本。密钥值不进库。|
|requests|stream + id，另建按 stream + 时间 + id 的索引|按需要增加模型、Agent、供应商和 callerKey 的组合索引。持久化最小字段。按时间和 id 做键集分页。|
|buckets|stream + 口径版本 + 统计日或小时 + 常用维度|加总请求数、分项 Token 和原始费用，未知值单列。命中率从分子分母重算。冷门交叉条件查询明细，不预计算所有组合。|
|context_meta|实例、授权、route_id、日期和可用性|只在用户允许时保留分类统计和摘要。原文、回复、密钥、脱敏映射与管理 Cookie 均不进用量库。|

时间按来源记录保留，另算用户时区与日界线。切时区只重建本地桶。建议 SQLite WAL、单写协程、短读事务与背压队列。大列表使用按页查询和 ui.Table。页内搜索只对明确索引的元数据生效，全文能力单独开关。

### 上下文是一套独立的读取逻辑

@C01 用 /api/context?days=7 读取近期画像。有效范围 1–30 天，超范围回到 7 天。总览最多 80 个会话、每会话至多 160 个点。@C02 单会话按 agent、id 和可选的 RFC3339 时间范围取 /api/context/session，单会话上限 1,000 点。界面标明采样与记录范围。

单条请求先确认 route_id 与日期。用可访问的路由或上下文结构绘制系统、工具、技能、记忆、文件与对话等分类。窗口未知时只展示绝对量，缓存读写不重复计入窗口。四百格按比例分配，余数按最大余数法分摊，空闲空间单列，精确值保留在表中。

@C03 只在用户展开时请求 /api/context/text 的 kind 和 item，回复用 /api/context/reply。近期内存和归档都缺失、正文被关闭及无访问权是三种不同提示。仅有账本 Token 时不伪造提示词结构。关闭即丢弃软缓存。

> **可测的首屏目标**　在记录了硬件与数据库大小的 Windows 参考机上，用 1 万、10 万和 100 万行合成数据分开测冷启动、首次导入、热进入及同步中筛选。建议已打开进程和已建库时，概览首个有效数字 P95 小于 150 ms，常用日期筛选 P95 小于 200 ms，首屏 100 条请求 P95 小于 250 ms。每组至少 50 次并捕获慢查询。这些是验收目标，不是跑分。

相关源码　[usageapi.go#L106](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/usageapi/usageapi.go#L106) · [params.go#L31](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/usageapi/params.go#L31) · [feed.go#L36](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/usageapi/feed.go#L36) · [feed.go#L50](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/usage/feed.go#L50) · [feed.go#L278](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/usage/feed.go#L278) · [usage_api.go#L161](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/usage_api.go#L161) · [usage_stream.go#L14](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/usage_stream.go#L14) · [context.go#L127](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/context.go#L127) · [context.go#L1051](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/context.go#L1051) · [context_archive.go#L204](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/context_archive.go#L204)

## 04　如何把维护量压下来

只跟踪 Relayouter 用到的用户动作和行为。一个动作可以有若干实现，但首版为目标环境只做一条主路径，明确需要时再补第二条。清单列的是可用入口、配套读取和候选实现，不能把所有通道相加当成首版工程量。

### Go 仓库边界

|建议目录|负责|不允许跨越的边界|
|---|---|---|
|cmd/relayouter 与 internal/app|启动窗口、实例生命周期、路由历史、系统托盘与命令注册。|不在菜单回调直接发管理请求。|
|internal/domain|定义 ProviderRef、UpstreamKeyRef、GatewayKeyID、SessionRef、LedgerID、RouteRef、ProjectScope。|掩码、显示名、行号均不能用作写入目标。不同 ID 不可隐式混用。|
|internal/ports 与 internal/capability|按领域定义查询、命令与事件。每个动作声明目标、所需通道、授权、风险、失效范围与验收。|业务层不依赖具体 HTTP 路径。能力状态按实例、身份和版本隔离。|
|internal/magpie/gateway、admin、library、cli、web、mcp|集中 URL、参数、响应结构、错误归一和授权。共享超时与诊断，不共享秘密。|W 的版本适配封装在 web 包。先做真实使用的请求，禁止跨渠道无提示重试写入。|
|internal/store 和 internal/sync|SQLite、游标、日汇总、读缓存、单写队列与数据代际。|不改 Magpie 数据目录，不依赖未公开磁盘格式，不持久化整个上游响应。|
|internal/ui/kit 和 internal/ui/features|少量可组合外壳及各页面状态。只绑定领域模型和动作。|禁用直接调用 HTTP、执行命令及导入上游 internal。新表单先找同类字段组件。|
|testdata 与 contract|脱敏后的最小样本、异常结果、交互快照、上游来源与最新验证记录。|测试只用隔离配置和合成身份。禁止提交真实密钥、会话全文与可还原原值。|

### 先实现六种交互，其他按需组合

|通用样式|典型功能|关键差异|
|---|---|---|
|主从工作区|Agents、会话、供应商、作品、插件|可复用路由、侧栏、列表和检查器。各业务提供列表行、详情内容、权限动作。|
|数据表与筛选|请求、额度、密钥、脱敏、规则、路由历史|对稳定 ID 做选择和焦点保持。固定行高优先。分页和本地聚合独立于虚拟滚动。|
|树与分配矩阵|全局库、项目资源、模型授权、账号组|复用树节点、三态选择与差异预览。允许、排除、继承、未支持分开存。|
|声明式编辑器|模型、网络、额度、调优、插件选项|普通标量字段由 schema 生成。涉及凭据、成员数组、命令执行和跨对象写入仍用专用命令。|
|文本与对比|会话、指令、规则、文件预览、配置变更|原生 markdown.View、editor.View、editor.DiffView。语义冲突检测与掩码处理在渲染前完成。|
|趋势与流程|用量、上下文、实时路由、安装与同步|chart 负责坐标和标记。自绘限于电线杆静态背景、上下文块、路由连线等。状态、文字、弹层和键盘仍用原生控件。|

ui.NewAsync 适合按条件请求。缓存或长期订阅用 ui.NewAsyncSource，在主线程投递结果。ui.RefreshCoalesced 可合并短时间内的重复刷新。切换身份要销毁旧查询树，避免异步组件暂时保留上一身份的值。新版本 MyGo 先只升级组件封装包并完成编译与交互检查。

### 五个必须统一处理的状态转换

|变化|哪些数据失效|保持不变|
|---|---|---|
|上游 Key 替换|对应账号可用模型、测试结果、额度摘要和引用它的 Agent 可用性。|下游 Key、历史费用和其他供应商。|
|下游 Key 被轮换或关闭|撤销旧复制内容、接入预览、关联会话与待处理回包。重新核对授权范围。|若只是用量计数改变，仅刷新预算区，正在编辑的草稿不被整页刷新覆盖。|
|项目资源分配|该项目、受影响 Agent 的有效资源和分配矩阵。|其他项目的排除与用户未保存编辑。|
|日界线与时区变化|对应本地统计桶以及依赖它的趋势。|原始请求行、稳定标识和上游同步游标。|
|收到请求更正或删除|旧、新统计桶，命中的当前查询和受影响行。|无关图表、选中对象及滚动位置。若记录已删，详情显示已移除。|

### 上游更新如何处理

设定一个已验证的 Magpie 稳定版本与一个跟踪 main 的兼容性任务。提交号是审阅锚点，用户安装包的真实能力还要靠运行时确认。固定 MyGo 的 Go 模块版本，单独升级，不让两个上游在同一批次改变。当前锁定的 MyGo go.mod 声明 Go 1.27.3。Magpie 的 Go 1.26.12 只与其自身构建相关。

1. 每次候选更新先在独立检出目录运行 check_update.py，按受影响页面分派评审。它抽取 527 条 GUI 路由模式、130 项通用设置、77 项指定管理动作以及 117 项资源库动态分派。四组有重叠，不是 851 个独立公共 API。另跟踪引用的文件及 MyGo 符号声明。

2. 上游 CLI 对照表中 98 条显式映射，429 条标为 notYet。两者都不能单独证明某一操作是否有替代入口。Settings MCP 只允许其中 26 项写入，6 项隐藏。清单变化先分类为新增可选、读取变更、写入行为或授权变更。

3. 新字段用宽容读取器保留可用信息。缺少必需标识、字段含义变化、未知枚举涉及保存时停止对应写入。可继续支持的旧版本只在适配层分支。新增上游功能先登记并打优先级，不自动出现在菜单里。

4. 对改动的模块在隔离实例跑同一个动作的成功、无权、超时、并发变更和回读。金额、密钥、迁移及覆盖型写入须有人工抽查。只更新经验证的基准与测试样本。旧版本兼容需求按实际用户版本决定。

5. 发生破坏性变化时按动作关闭，保留已验证的读功能。更新失败不自动改动上游安装或清空本地数据。版本说明写具体受影响动作，避免笼统的“版本不兼容”。

> **真实变化样例**　复核期间 Magpie 从 dd97521 更新到 e004e9c，只改了网关前端及回归测试。用户在另一个窗口换钥后，接入页需要失效旧片段。只比较路径会漏掉这类行为。当前基准已纳入相关代码和测试。把“异窗轮换、仅消费增长、读值中刷新、重命名或停用”四条用例放到 @G02 和 @G03。Relayouter 默认重新核验状态，明文仍需显式操作。

### AI 辅助开发的单位

一次让 AI 负责一条可验证的用户路径。给出 pages.json 中的 ID、对应版本源码、已批准的操作范围、已有组件、脱敏样本和验收标准。先要求解释字段与副作用并写失败测试，再实现适配器、页面与回读。禁止顺手升级 MyGo、增设新的 HTTP 客户端、复制其他页面的鉴权或为通过测试而直接刷新基准。

示例任务可用 @G03 的轮换按钮。首先复现确认前取消、提交后连接中断、外部已轮换、重复回包四个状态。其次完成调用和失效逻辑，再接入 @G02 的预览。验收时检查日志无明文、并发请求只采纳当前代际、列表保留焦点。这个任务不包含所有网关设置。

相关源码　[settings_parity_test.go#L25](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/settings_parity_test.go#L25) · [admin.go#L70](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L70) · [library.go#L299](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L299) · [keys.js#L150](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/assets/plugins/gateway/keys.js#L150) · [gateway-connect-moved.test.cjs#L46](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/tests/gateway-connect-moved.test.cjs#L46)

## 05　建议开发顺序与退出条件

批次按首次提供可用功能划分。某一项排在 1A 只表示先打通主路径，不要求同时交付所有备选接口、批量写入和高风险操作。不同批次可以围绕独立适配器并行，先把相同的对象 ID 和权限规则定下来。

|顺序|优先实现|通过条件|
|---|---|---|
|P0 验证|@H01 @H02，@U09 → @U01 → @U05，@U06 → @T02 → @C02。另跑 @P04 与 @G03 的隔离假账户读写，验证 @L01 的授权通道。|现有本机实例和仅网关的远端实例分别运行。测 Cursor、W 登录、路由可用范围、权限差异和 MyGo 大列表。前置验证失败就先修对应适配器。|
|P1A 日常闭环|22 项。用量首屏与请求追踪优先。已有 Agent 切模型、会话查阅、技能列表分配、上游换钥、下游 Key 权限与限额紧随。|日常使用不需打开官方管理页。无 W 时能识别缺项。断网重启不会重复计费、串实例、重放危险写入。|
|P1B 完整日用版|27 项。补全上下文趋势与按需正文、接入模板、供应商测试与 OAuth、订阅额度、项目 MCP、指令、作品、基础隐私和路由组查看。|选中一笔请求可以沿有证据的链路返回会话、模型和供应商。能新建实例并完成一套实际接入。权限不足时不画虚假结果。|
|P2 深度编辑|38 项。资源编辑、迁移外的会话操作、路由组编辑、脱敏规则和记录、插件安装、模型策略与共享。|多处入口只维护一份编辑器。冲突、部分失败、切换实例和超时都可恢复。|
|P3 长尾与高风险|20 项。归档、导入迁移、恢复、清理、敏感原文、第三方插件边界与宿主提示。|逐项通过备份、撤销能力说明、权限隔离和故障恢复测试。宿主独占功能只交付边界说明，不伪装可执行。|

### 先砍重复实现，最后才砍功能

若人手有限，优先延后路由组市场、组生成、插件自定义面板、跨设备恢复、原文找回与年度回顾。留住对已有绑定的正确显示、Agent 与模型选择、上下文、会话、资源分配和两类密钥。高频入口保持稳定，后续只添加原生子页或操作。

### 验证边界

这是一份固定源码快照的功能与工程规划。已核对文件、声明、路由模式和原设计索引，并用合成数据检验增量入库。没有构建完整的 Relayouter 客户端，没有读取个人 Magpie 数据或连接真实账号。实际发行包的协议、部署认证、Windows 字体与性能仍需 P0 验证。

## 06　107 项功能与接口

这 107 项包括页面、页签、弹窗和状态。每条列出本次选定的接口模板和其他可用实现。方法、路径及命令参数仍要在适配器里按目标版本编码，尖括号和花括号是占位符。列表不代表所有通道都已获权，也不要求逐一调用。

20 项未列 W，63 项将 W 与其他方式组合，24 项的上游操作只列 W。这个分类只描述本清单的选型，不能推断每个按钮有等效替代。按“仅管理会话”筛选可以看最依赖私有接口的部分。

G 网关及数据　D 管理授权　B 资源库授权　C 本机命令　M MCP 工具　W 管理会话　I 本机受限　N 本地实现　X 外部交接

### 工作台

#### H01 · P1A · 首次连接与实例切换

左上只放连接点和实例短名。先识别本机进程的角色、版本和地址，再让用户选择已有网关、启用过本机浏览器访问的桌面端或远端实例。

**接口与动作**　无管理会话依赖

- C　`magpie status --json`
- C　`magpie doctor --json`
- N　`本地实例与凭据引用`

**复用组合**

- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- CopyAction　`mygo.Clipboard.WriteText`、`mygo.Clipboard.ReadText`

**边界与失败处理**　网关与管理地址分别保存。远端绝不调用本机 CLI 操作同名数据。未配置时展示引导，绝不静默起第二个 Magpie。

**验收场景**　同一地址换身份后，旧页、缓存、请求回调均不可见。

相关功能　H02

上游依据　[cli/status_cli.go#L12](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/status_cli.go#L12) · [cli/main.go#L198](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/main.go#L198) · [gui/apppage.go#L24](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/apppage.go#L24)

#### H02 · P1A · 授权与能力详情

分开登记网关数据、Admin、Library、管理会话和本机命令。每个受限按钮提供“为什么不可用”和对应设置位置。

**接口与动作**　含管理会话

- W　`POST /_magpie/sign-in`
- W　`GET /api/state?last=1`
- C　`magpie plugin builtin`
- N　`按动作保存可用性与最近验证时间`

**复用组合**

- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- FilterStrip　`ui.TokenField`、`ui.MultiSelect`、`ui.Badge`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　只接用户主动提供的管理地址和授权。表单登录仅适用支持 key 的部署，保留子路径，拒绝跨站重定向。不给自己升权。返回 null 表示无上次快照。

**验收场景**　仅 Admin 不显示资源库写权限。只有 W 失效时用量数据流仍可继续。

相关功能　G09、Z08、J05、H01、H03

上游依据　[gui/web.go#L338](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/web.go#L338) · [gui/web.go#L685](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/web.go#L685) · [gui/api.go#L1872](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L1872) · [gateway/admin.go#L16](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/admin.go#L16) · [cli/plugins_cli.go#L42](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/plugins_cli.go#L42) · [gui/web_ownpage_test.go#L72](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/web_ownpage_test.go#L72)

#### H03 · P1A · 导航、全局搜索与返回

默认上次页面，首次有用量数据时打开概览。快捷键搜索页面、已加载实体及命令，最近项按实例分区。大屏主从栏，窄屏详情入栈。用量无访问权时显示可用的工作区。

**接口与动作**　无管理会话依赖

- N　`RouteRef 与 ActionRegistry`
- N　`已授权元数据索引`

**复用组合**

- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- FindBar　`ui.SearchField`、`ui.Autocomplete`
- MasterDetail　`ui.Split`、`ui.SplitVertical`
- ActionMenu　`ui.MenuButton`、`ui.PopoverMenuButton`、`ui.Shortcut`
- ActionPalette　`command.NewState`、`command.Palette`、`ui.Shortcut`

**边界与失败处理**　只索引标题和非敏感标识。无权限、插件关闭、网关模式是不同状态。折叠侧栏仍保留面包屑和返回。

**验收场景**　从用量跳模型、账户、请求再后退，期间日期、排序、焦点和滚动位置不变。

相关功能　H02、H04

原画板　73

上游依据　[gui/api.go#L1888](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L1888) · [gui/gatewaymode.go#L90](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/gatewaymode.go#L90) · [gui/assets/index.html#L76](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/assets/index.html#L76)

#### H04 · P1B · 任务、通知与诊断抽屉

列出同步、下载、导入、测试任务。点错误回原对象。按需拉取上游提示和本机体检，区分应用任务与网关告警。

**接口与动作**　含管理会话

- C　`magpie doctor --json`
- W　`GET /api/notices`
- W　`GET /api/drift`
- N　`本机任务总线与最近结果`

**复用组合**

- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- ActionMenu　`ui.MenuButton`、`ui.PopoverMenuButton`、`ui.Shortcut`
- DesktopActions　`mygo.NewTray`、`mygo.NotificationsSupported`、`mygo.NewNotification`

**边界与失败处理**　主动诊断才执行 doctor。取消本地等待不代表上游停止。导出诊断剔除口令、请求体、身份和路径。

**验收场景**　断网后删除任务呈“结果待核实”，联网先回读，不重复执行。

相关功能　H03、H05

上游依据　[cli/main.go#L198](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/main.go#L198) · [gui/api.go#L137](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L137) · [gui/api.go#L1936](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L1936)

#### H05 · P2 · 托盘与快捷操作

显示实例状态和今日用量，最近 Agent、模型切换、复制地址均调用主窗口同一动作。

**接口与动作**　无管理会话依赖

- N　`本地快照与动作注册表`
- N　`系统托盘与通知`

**复用组合**

- ActionMenu　`ui.MenuButton`、`ui.PopoverMenuButton`、`ui.Shortcut`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- FilterStrip　`ui.TokenField`、`ui.MultiSelect`、`ui.Badge`
- DesktopActions　`mygo.NewTray`、`mygo.NotificationsSupported`、`mygo.NewNotification`

**边界与失败处理**　默认不开第二个常驻图标。无权限时仅显可读动作，退出 Relayouter 不退出 Magpie。

**验收场景**　从托盘切换模型，主窗口选中项同步，回读失败不显示成功。

相关功能　H04、T04

上游依据　[cli/main.go#L77](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/main.go#L77)

### 用量

#### U01 · P1A · 用量概览

顶部切换今天、近七天、近三十天和自选日期，展示请求、输入输出、缓存与费用，点趋势进入对应日期。先读本地快照，后台校准，避免每次进页都同步。

**接口与动作**　含管理会话

- N　`按统计日与可见范围读本地汇总`
- G　`GET /v1/magpie/usage?period={period}`
- G　`GET /v1/magpie/usage/requests`
- W　`GET /api/usage?period={period}`
- W　`GET /api/usage?via=all`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- MetricsPlot　`chart.Plot`、`chart.NewLinear`、`chart.Rect`、`chart.Point`、`chart.RuleX`、`chart.Select`
- CardGrid　`ui.Column`、`style.Tracks`、`style.RepeatAutoFit`、`style.Fr`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- PeriodPicker　`ui.DateRangeInput`、`ui.RangeCalendar`、`ui.Segmented`
- MetricCanvas　`ui.NewCanvas`、`ui.Image`、`ui.ParseSVG`、`ui.ZStack`

**边界与失败处理**　网关汇总不含本机会话直连。全来源读账本或官方页的 via=all，受限密钥只汇总自己可见的请求。

**验收场景**　同日各有一笔网关和直连请求，切换范围后总数与对应账本一致。读取不全时显示缺失提示。

相关功能　U03

原画板　1, 5, 6

上游依据　[gui/assets/plugins/usage/page.js#L5521](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/assets/plugins/usage/page.js#L5521) · [gui/usage.go#L209](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/usage.go#L209) · [usageapi/usageapi.go#L77](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/usageapi/usageapi.go#L77) · [usageapi/usageapi.go#L454](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/usageapi/usageapi.go#L454) · [usageapi/params.go#L31](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/usageapi/params.go#L31) · [usageapi/usageapi.go#L96](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/usageapi/usageapi.go#L96) · [gateway/usage_api.go#L68](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/usage_api.go#L68) · [usageapi/usageapi.go#L106](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/usageapi/usageapi.go#L106) · [usageapi/usageapi.go#L120](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/usageapi/usageapi.go#L120)

#### U02 · P1B · 分项排行与卡片整理

按 Agent、模型、供应商、账号和网关密钥查看占比、费用与命中率，展开排行并带条件进入请求记录。

**接口与动作**　含管理会话

- G　`GET /v1/magpie/usage`
- G　`GET /v1/magpie/usage/requests`
- W　`POST /api/usage/arrange`
- N　`保存本机卡片顺序与折叠状态`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- MetricsPlot　`chart.Plot`、`chart.NewLinear`、`chart.Rect`、`chart.Point`、`chart.RuleX`、`chart.Select`
- FilterStrip　`ui.TokenField`、`ui.MultiSelect`、`ui.Badge`
- ActionMenu　`ui.MenuButton`、`ui.PopoverMenuButton`、`ui.Shortcut`
- PeriodPicker　`ui.DateRangeInput`、`ui.RangeCalendar`、`ui.Segmented`

**边界与失败处理**　本机排序默认只改自己的界面。选择同步到 Magpie 时才调用整理接口，未知缓存率保留空值。

**验收场景**　隐藏一张卡片并重开，排行与账本总量不变。点同名模型的两个供应商，筛选结果能分开。

上游依据　[usageapi/usageapi.go#L77](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/usageapi/usageapi.go#L77) · [usageapi/usageapi.go#L438](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/usageapi/usageapi.go#L438) · [gui/api.go#L3847](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L3847) · [gui/assets/plugins/usage/page.js#L2704](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/assets/plugins/usage/page.js#L2704)

#### U03 · P1B · 额度与账户周期

按供应商折叠账号卡片，展示剩余额度、限额窗口、重置时间与读取时间，点一张卡查看历次读数。

**接口与动作**　含管理会话

- G　`GET /v1/magpie/quotas`
- G　`GET /v1/magpie/quotas/history`
- C　`magpie quota --json`
- C　`magpie quota history --json`
- C　`magpie quota refresh <provider> <account> --json`
- W　`GET /api/usage/quotas/history/holds`
- W　`GET /api/usage/spendcaps`
- G　`GET /v1/magpie/limit`
- W　`GET /api/usage/quotas/history`

**复用组合**

- CardGrid　`ui.Column`、`style.Tracks`、`style.RepeatAutoFit`、`style.Fr`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- MetricsPlot　`chart.Plot`、`chart.NewLinear`、`chart.Rect`、`chart.Point`、`chart.RuleX`、`chart.Select`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- BudgetField　`ui.DecimalInput`、`ui.NumberInput`、`ui.Meter`

**边界与失败处理**　只刷新选中账号。受限密钥不能看账号时只列自身限额，上游超时保留上次读数及时间。

**验收场景**　同一供应商有两个账号，刷新甲不改变乙的时间。从历史切回当前时不把上期余额当成当前值。

相关功能　U01、U05、P10

原画板　4

上游依据　[gateway/readonly.go#L32](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/readonly.go#L32) · [cli/quota_cli.go#L19](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/quota_cli.go#L19) · [cli/quota_cli.go#L103](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/quota_cli.go#L103) · [gui/usage.go#L479](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/usage.go#L479) · [gui/usage.go#L631](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/usage.go#L631) · [gateway/usage_api.go#L34](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/usage_api.go#L34) · [gui/usage.go#L617](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/usage.go#L617)

#### U04 · P3 · 额度操作与签到

从额度卡片进入操作面板，按账号显示支持的签到、插件动作与可用重置次数，操作结果逐项反馈。

**接口与动作**　仅管理会话

- W　`GET /api/usage/quotas`
- W　`GET /api/usage/checkins/off`
- W　`POST /api/usage/checkin-account`
- W　`POST /api/usage/plugin-action`
- W　`POST /api/usage/codex-reset`
- W　`POST /api/usage/quotas/refresh`

**复用组合**

- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- ActionMenu　`ui.MenuButton`、`ui.PopoverMenuButton`、`ui.Shortcut`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`

**边界与失败处理**　按后端返回的能力开放入口。消耗重置机会前展示账号与次数，超时先重读状态，不自动重复提交。

**验收场景**　有两次可用重置时选定其中一次，取消不发请求。模拟超时后重查次数，避免连续扣减。

上游依据　[gui/usage.go#L423](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/usage.go#L423) · [gui/usage.go#L489](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/usage.go#L489) · [gui/usage.go#L574](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/usage.go#L574) · [gui/usage.go#L590](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/usage.go#L590) · [gui/usage.go#L608](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/usage.go#L608) · [gui/usage.go#L648](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/usage.go#L648)

#### U05 · P1A · 历史请求与搜索

分页查看所有来源的请求，按日期、来源、主机、模型、账号、密钥、失败和重试组合筛选，支持关键词搜索。

**接口与动作**　含管理会话

- N　`SQLite 按时间与 id 进行键集分页`
- G　`GET /v1/magpie/usage/requests?period=today&limit=100`
- W　`GET /api/usage/requests`

**复用组合**

- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- FindBar　`ui.SearchField`、`ui.Autocomplete`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- FilterStrip　`ui.TokenField`、`ui.MultiSelect`、`ui.Badge`
- ActionMenu　`ui.MenuButton`、`ui.PopoverMenuButton`、`ui.Shortcut`
- MasterDetail　`ui.Split`、`ui.SplitVertical`
- PeriodPicker　`ui.DateRangeInput`、`ui.RangeCalendar`、`ui.Segmented`
- CopyAction　`mygo.Clipboard.WriteText`、`mygo.Clipboard.ReadText`

**边界与失败处理**　本地先查。未覆盖区间才用服务端分页，切换条件清空偏移量。明示来源与授权范围。缺正文时仅按已存元数据搜索。

**验收场景**　一笔请求重试后成功，检查重试筛选与费用。翻页后打开再关闭详情，保留原筛选与滚动位置。

相关功能　U03、U06

原画板　7, 12

上游依据　[gateway/usage_api.go#L82](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/usage_api.go#L82) · [usageapi/params.go#L35](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/usageapi/params.go#L35) · [usageapi/usageapi.go#L351](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/usageapi/usageapi.go#L351) · [usage/ledger.go#L133](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/usage/ledger.go#L133) · [gui/usage.go#L292](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/usage.go#L292)

#### U06 · P1A · 单笔请求与批量导出

右侧按次展示计费明细、重试、首字耗时与请求来源，按需加载关联会话片段，可按全部筛选条件导出 CSV。

**接口与动作**　含管理会话

- G　`GET /v1/magpie/usage/requests`
- W　`GET /api/usage/requests/content`
- W　`GET /api/usage/requests.csv`
- C　`magpie usage --csv`

**复用组合**

- MasterDetail　`ui.Split`、`ui.SplitVertical`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- ReadPane　`markdown.View`、`ui.RichText`、`ui.Image`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- FileTransfer　`mygo.Dialog.Open`、`mygo.Dialog.Save`
- CopyAction　`mygo.Clipboard.WriteText`、`mygo.Clipboard.ReadText`

**边界与失败处理**　正文依赖会话读取权限和时间匹配。导出默认不含正文。CLI 不能表达当前过滤条件时禁止静默扩大范围。

**验收场景**　匹配不到原文时仍可查看耗时和账单。筛选跨三页后导出，核对总行数、时间范围与费用。

相关功能　U05、U09

上游依据　[gui/usage.go#L340](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/usage.go#L340) · [gui/usage.go#L360](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/usage.go#L360) · [cli/usage_cli.go#L118](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/usage_cli.go#L118) · [usageapi/usageapi.go#L380](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/usageapi/usageapi.go#L380) · [usageapi/usageapi.go#L429](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/usageapi/usageapi.go#L429)

#### U07 · P2 · 趋势、流量与年度回顾

按模型或供应商拆分趋势，查看首字延迟、生成速度、实时上下行与在途数。展开五十三周热力图和年度回顾。

**接口与动作**　含管理会话

- G　`GET /v1/magpie/usage/requests`
- W　`GET /api/usage/traffic`
- W　`GET /api/usage/heatmap`
- W　`GET /api/usage/recap`
- W　`GET /api/usage/mcp`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- MetricsPlot　`chart.Plot`、`chart.NewLinear`、`chart.Rect`、`chart.Point`、`chart.RuleX`、`chart.Select`
- CardGrid　`ui.Column`、`style.Tracks`、`style.RepeatAutoFit`、`style.Fr`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- PeriodPicker　`ui.DateRangeInput`、`ui.RangeCalendar`、`ui.Segmented`
- MetricCanvas　`ui.NewCanvas`、`ui.Image`、`ui.ParseSVG`、`ui.ZStack`

**边界与失败处理**　实时流量为空时标注不可用。热力图沿用筛选，年度回顾按整年独立计算，工具调用按服务与工具另列。

**验收场景**　点热力图某天后表格只显示当天，趋势保留整段时间。切换年份并断开实时网关，历史图仍可读。

上游依据　[usageapi/usageapi.go#L435](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/usageapi/usageapi.go#L435) · [usageapi/usageapi.go#L474](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/usageapi/usageapi.go#L474) · [gui/usage.go#L308](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/usage.go#L308) · [gui/usage.go#L314](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/usage.go#L314) · [gui/usage.go#L320](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/usage.go#L320) · [gui/usage.go#L329](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/usage.go#L329)

#### U08 · P2 · 会话用量与项目排行

按 Agent、仓库、工作目录、模型与标签计算会话数量、每日用量、典型开销和高消耗会话，点一项展开明细。

**接口与动作**　仅管理会话

- W　`GET /api/sessions/stats`
- W　`GET /api/sessions/overview`
- W　`GET /api/sessions/progress`
- W　`GET /api/sessions`
- W　`GET /api/sessions/one`
- W　`GET /api/sessions/work`
- W　`GET /api/sessions/reads`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- MetricsPlot　`chart.Plot`、`chart.NewLinear`、`chart.Rect`、`chart.Point`、`chart.RuleX`、`chart.Select`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- MasterDetail　`ui.Split`、`ui.SplitVertical`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- PeriodPicker　`ui.DateRangeInput`、`ui.RangeCalendar`、`ui.Segmented`

**边界与失败处理**　统计页用后端会话键取详情，文件读取未授权时保留可见网关统计。索引期间显示进度，迁移删除放在会话管理。

**验收场景**　打开早于最近列表的一条高消耗会话，仍能定位其统计。关闭文件读取后不显示无权限的本机正文。

相关功能　S06、C01

原画板　3

上游依据　[gui/sessions.go#L157](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions.go#L157) · [gui/sessions.go#L208](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions.go#L208) · [gui/sessions.go#L216](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions.go#L216) · [gui/sessions.go#L221](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions.go#L221) · [gui/sessions_manage.go#L168](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions_manage.go#L168) · [gui/sessions_reads.go#L78](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions_reads.go#L78)

#### U09 · P1A · 历史同步与离线缓存

首次从起点分批读取授权范围内的现存历史，在本机建立可检索的请求索引。显示同步进度、最近成功时间与可用日期。

**接口与动作**　无管理会话依赖

- G　`GET /v1/magpie/usage/requests?cursor=start`
- G　`GET /v1/magpie/usage/requests?cursor=<next_cursor>`
- N　`按服务器和权限范围隔离本机索引`
- G　`GET /v1/magpie/usage/requests?cursor=<next_cursor>&stream=1`

**复用组合**

- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　按记录 ID 更新并处理删除，游标与数据同时提交。游标过期时重建临时索引，保留可用旧库直至成功。授权失效或范围变化时旧库立即隐藏。

**验收场景**　导入跨年的历史后中途断线重连，重放同批无重复。收到删除记录后摘要同步更新，切换账号不串库。

相关功能　U06、Z02

上游依据　[gateway/usage_api.go#L161](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/usage_api.go#L161) · [gateway/usage_api.go#L181](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/usage_api.go#L181) · [usageapi/feed.go#L63](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/usageapi/feed.go#L63) · [usage/feed.go#L20](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/usage/feed.go#L20) · [usage/feed.go#L260](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/usage/feed.go#L260) · [gateway/usage_stream.go#L14](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/usage_stream.go#L14) · [gateway/usage_stream.go#L58](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/usage_stream.go#L58) · [usageapi/feed.go#L36](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/usageapi/feed.go#L36)

#### U10 · P3 · 历史归属与清除统计

列出已删除供应商的历史名称，预览改名、合并和解除合并后的统计归属。清除统计单独列出影响范围。

**接口与动作**　仅管理会话

- W　`GET /api/usage/deleted/into`
- W　`POST /api/usage/deleted`
- W　`POST /api/usage/clear`
- W　`GET /api/usage`

**复用组合**

- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- PeriodPicker　`ui.DateRangeInput`、`ui.RangeCalendar`、`ui.Segmented`

**边界与失败处理**　清除会让截止当前的用量不再计入展示，账本和密钥限额仍保留。空目标涉及全部统计，禁止误触或重试。

**验收场景**　合并再解除后原记录可查。清除单个模型只影响所选范围，密钥已用额度不减少。取消时不提交。

上游依据　[gui/usage.go#L220](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/usage.go#L220) · [gui/usage.go#L251](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/usage.go#L251) · [gui/usage.go#L267](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/usage.go#L267) · [gui/assets/plugins/usage/page.js#L4735](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/assets/plugins/usage/page.js#L4735)

### 上下文

#### C01 · P1B · Agent 画像与会话趋势

按近一至三十天显示每个 Agent 的上下文基线、峰值、增长和缓存占比，展开会话趋势，点一轮定位请求。

**接口与动作**　仅管理会话

- W　`GET /api/context?days={days}`
- W　`GET /api/context/session?agent={agent}&id={sessionId}&from={RFC3339}&to={RFC3339}`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- MetricsPlot　`chart.Plot`、`chart.NewLinear`、`chart.Rect`、`chart.Point`、`chart.RuleX`、`chart.Select`
- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- PeriodPicker　`ui.DateRangeInput`、`ui.RangeCalendar`、`ui.Segmented`

**边界与失败处理**　仅统计网关可分析的提示。总览最多八十个会话、每个一百六十点，单会话最多一千点。没有样本时说明原因。

**验收场景**　同名会话按 Agent 和会话键区分。打开较早一轮能定位原请求，失败和标题生成调用不推高主会话曲线。

相关功能　T02、C02、U08、L12

原画板　2

上游依据　[gui/context.go#L124](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/context.go#L124) · [gui/context.go#L578](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/context.go#L578) · [gui/context.go#L622](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/context.go#L622) · [gui/context.go#L664](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/context.go#L664) · [gui/context.go#L985](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/context.go#L985) · [gui/context.go#L1051](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/context.go#L1051) · [gui/context.go#L1062](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/context.go#L1062)

#### C02 · P1A · 单次请求的窗口构成

以四百格或矩形树图呈现系统、工具、技能、记忆、文件、工具结果、对话和上游增量，联动高亮明细。

**接口与动作**　含管理会话

- I　`GET /v1/magpie/trace`
- W　`GET /api/gateway/route?id={routeId}&day={day}`
- W　`GET /api/context/session?agent={agent}&id={sessionId}`
- N　`按各类 token 份额分配网格`

**复用组合**

- CardGrid　`ui.Column`、`style.Tracks`、`style.RepeatAutoFit`、`style.Fr`
- MetricsPlot　`chart.Plot`、`chart.NewLinear`、`chart.Rect`、`chart.Point`、`chart.RuleX`、`chart.Select`
- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- ActionMenu　`ui.MenuButton`、`ui.PopoverMenuButton`、`ui.Shortcut`
- MetricCanvas　`ui.NewCanvas`、`ui.Image`、`ui.ParseSVG`、`ui.ZStack`

**边界与失败处理**　按实际窗口取分母，未知时不显示填充率。标注估算或已校准。缓存按末次计量读取，未知与零分开。

**验收场景**　同一请求在宽窄布局均为四百格。切换实时估算和最终计量后重新分配，缓存量不重复计入窗口。

相关功能　C01、C03

上游依据　[gateway/trace.go#L221](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/trace.go#L221) · [gateway/trace.go#L1256](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/trace.go#L1256) · [gui/trace.go#L611](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/trace.go#L611) · [gui/context.go#L1051](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/context.go#L1051) · [gateway/prompt.go#L55](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/prompt.go#L55) · [gui/assets/context.js#L99](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/assets/context.js#L99) · [gui/assets/context.js#L111](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/assets/context.js#L111) · [gui/assets/context.css#L94](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/assets/context.css#L94)

#### C03 · P1B · 提示片段与回复检查

从分类展开条目名称和大小，选中后按需加载文本，另一侧显示回复、工具调用、截断提示与内容来源。

**接口与动作**　仅管理会话

- W　`GET /api/context/text?id={routeId}&kind={part}&day={day}`
- W　`GET /api/context/text?id={routeId}&kind={part}&item={index}&day={day}`
- W　`GET /api/context/reply?id={routeId}&day={day}`

**复用组合**

- ResourceTree　`ui.OutlineTable`、`ui.NewSet`
- MasterDetail　`ui.Split`、`ui.SplitVertical`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- ReadPane　`markdown.View`、`ui.RichText`、`ui.Image`

**边界与失败处理**　用请求编号和日期定位，先取类别再取条目。关闭正文显示时不尝试其他来源，原文不进入索引或日志。

**验收场景**　分别验证隐藏、未归档、已移除和被截断的请求都有明确提示。单项不可读时仍能查看分类占用。

相关功能　C02

上游依据　[gui/context.go#L1069](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/context.go#L1069) · [gui/context.go#L1109](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/context.go#L1109) · [gui/context_archive.go#L28](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/context_archive.go#L28) · [gui/context_archive.go#L168](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/context_archive.go#L168) · [gui/context_archive.go#L204](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/context_archive.go#L204) · [gateway/request_text.go#L29](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/request_text.go#L29) · [gateway/prompt_text.go#L29](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/prompt_text.go#L29) · [gui/context_archive.go#L45](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/context_archive.go#L45)

#### C04 · P3 · 长会话与缓存优化建议

分别展示模型压缩阈值、缓存时长和当前配置，比较建议与现状。支持选择安装实例、应用单项和撤销。

**接口与动作**　仅管理会话

- W　`GET /api/tune`
- W　`POST /api/tune/apply`
- W　`POST /api/tune/takeover`
- W　`POST /api/tune/undo`

**复用组合**

- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`

**边界与失败处理**　网关模式只说明应在 Agent 所在电脑处理。接管手写配置必须单独确认，样本不足时不声称可以节省费用。

**验收场景**　选择一个安装实例应用建议，读回确认其他实例未变。外部改动或拒绝接管时保留原值并提示冲突。

上游依据　[gui/tune.go#L29](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/tune.go#L29) · [gui/tune.go#L518](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/tune.go#L518) · [gui/tune.go#L541](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/tune.go#L541) · [gui/tune.go#L613](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/tune.go#L613) · [gui/tune.go#L644](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/tune.go#L644) · [gui/tune.go#L666](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/tune.go#L666)

### 诊断

#### T01 · P1B · 实时路由与历史回放

绘制来源、网关、供应商和实际账号之间的连线，随请求状态增量更新。可暂停显示、切日期和查看历史。

**接口与动作**　含管理会话

- I　`GET /v1/magpie/trace`
- G　`GET /v1/magpie/route-events/snapshot`
- G　`GET /v1/magpie/route-events?after=<cursor>`
- W　`GET /api/gateway/trace`
- W　`GET /api/gateway/history`

**复用组合**

- MetricsPlot　`chart.Plot`、`chart.NewLinear`、`chart.Rect`、`chart.Point`、`chart.RuleX`、`chart.Select`
- MasterDetail　`ui.Split`、`ui.SplitVertical`
- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- FilterStrip　`ui.TokenField`、`ui.MultiSelect`、`ui.Badge`
- PeriodPicker　`ui.DateRangeInput`、`ui.RangeCalendar`、`ui.Segmented`
- MetricCanvas　`ui.NewCanvas`、`ui.Image`、`ui.ParseSVG`、`ui.ZStack`

**边界与失败处理**　完整跟踪限本机直连。只有事件权限就显示精简状态。历史按日最多返回近期两千条，遇截断标记主动说明。

**验收场景**　同时发出并完成两笔请求，核对连线未互换。重启网关后重新取快照，过期数据不继续显示为进行中。

相关功能　Z02、T02、R05

原画板　8, 19, 62, 96

上游依据　[gateway/trace.go#L1249](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/trace.go#L1249) · [gateway/trace.go#L1406](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/trace.go#L1406) · [gateway/route_events.go#L34](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/route_events.go#L34) · [gateway/route_events.go#L245](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/route_events.go#L245) · [gateway/route_events.go#L259](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/route_events.go#L259) · [gui/trace.go#L685](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/trace.go#L685) · [gui/trace.go#L745](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/trace.go#L745) · [gateway/history.go#L34](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/history.go#L34)

#### T02 · P1A · 单笔路由解释

按时间交代命中的规则、候选顺序、排除原因、每次尝试和最终响应，串联远程节点、用量与上下文。

**接口与动作**　含管理会话

- G　`GET /v1/magpie/route?id=<route_id>&at=<unix_seconds>`
- C　`magpie route <id> --json`
- W　`GET /api/gateway/route`
- W　`GET /api/gateway/remote-route`
- W　`GET /api/gateway/remote-plan`
- W　`POST /api/gateway/unrest`

**复用组合**

- MasterDetail　`ui.Split`、`ui.SplitVertical`
- ResourceTree　`ui.OutlineTable`、`ui.NewSet`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- MetricCanvas　`ui.NewCanvas`、`ui.Image`、`ui.ParseSVG`、`ui.ZStack`

**边界与失败处理**　受限密钥仅能看自己请求且缺候选明细，跟踪过期时保留已知用量。解除冷却会改变后续路由，需确认。

**验收场景**　模拟网关验证成功后上游返回 429，能定位失败账号。再测首选失败、备用成功，两次尝试均保留。

相关功能　T01、C01、AG03

原画板　7

上游依据　[gateway/session_route.go#L28](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/session_route.go#L28) · [gateway/session_route.go#L205](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/session_route.go#L205) · [cli/route_cli.go#L24](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/route_cli.go#L24) · [gui/trace.go#L611](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/trace.go#L611) · [gui/trace.go#L640](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/trace.go#L640) · [gui/trace.go#L666](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/trace.go#L666) · [gui/trace.go#L775](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/trace.go#L775)

#### T03 · P3 · 请求与响应归档

按单次请求查看最近调用的头部和正文，单独打开对应归档，预览请求、响应、大小及截断状态并另存文件。可设置上游归档、检索文件和导出。

**接口与动作**　仅管理会话

- W　`GET /api/gateway/call`
- W　`GET /api/archive`
- W　`GET /api/archive/file`
- N　`在用户选择的位置保存归档`
- W　`POST /api/archive/export`
- W　`POST /api/settings/archive`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- MasterDetail　`ui.Split`、`ui.SplitVertical`
- ReadPane　`markdown.View`、`ui.RichText`、`ui.Image`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- FindBar　`ui.SearchField`、`ui.Autocomplete`
- PeriodPicker　`ui.DateRangeInput`、`ui.RangeCalendar`、`ui.Segmented`
- FileTransfer　`mygo.Dialog.Open`、`mygo.Dialog.Save`

**边界与失败处理**　最近调用与归档权限分开。正文隐藏时不自动查归档。手动打开前说明可能读取远程存储，超大文件只显示大小。

**验收场景**　测试内存命中、未开启归档、大文件和远端超时。仅明确选择另存后写文件，取消下载不留下残件。

相关功能　Z06

上游依据　[gui/providers.go#L2752](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L2752) · [gui/archive.go#L35](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/archive.go#L35) · [gui/archive.go#L77](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/archive.go#L77) · [gui/archive.go#L151](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/archive.go#L151) · [gui/archive.go#L182](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/archive.go#L182) · [gateway/archive.go#L89](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/archive.go#L89) · [gui/archive.go#L25](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/archive.go#L25) · [gui/archive.go#L133](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/archive.go#L133)

#### T04 · P1B · 本机健康检查

按网关、供应商连通性、账号、模型、Agent、推理和日志分组显示检查结果，提供问题定位与报告预览。

**接口与动作**　无管理会话依赖

- C　`magpie doctor --json`
- N　`复制经过用户复核的诊断摘要`

**复用组合**

- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- ReadPane　`markdown.View`、`ui.RichText`、`ui.Image`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- CopyAction　`mygo.Clipboard.WriteText`、`mygo.Clipboard.ReadText`

**边界与失败处理**　检查会探测地址，默认不展示账号。退出码一表示发现问题，二表示检查未完成。复制前提示复核地址和名称。

**验收场景**　停止网关后仍能解析检查结果。模拟检查命令缺失，界面显示检查不可用。未知项不记作通过。

相关功能　H05、Z01

上游依据　[cli/doctor_cli.go#L29](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/doctor_cli.go#L29) · [cli/doctor_cli.go#L50](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/doctor_cli.go#L50) · [cli/doctor_cli.go#L59](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/doctor_cli.go#L59) · [cli/doctor_cli.go#L144](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/doctor_cli.go#L144)

### Agents

#### AG01 · P1A · 本机与远端客户端

左列按设备和连接状态筛选，右侧展示当前模型、推理档与接管状态，可重新扫描、排序、隐藏和打开客户端。

**接口与动作**　含管理会话

- M　`get_config`
- C　`magpie ls`
- C　`magpie agents`
- W　`GET /api/state`
- W　`POST /api/agents/rescan`
- W　`GET /api/agents/remote`
- W　`POST /api/agents/arrange`
- W　`POST /api/agents/open`
- W　`POST /api/agents/reveal`

**复用组合**

- MasterDetail　`ui.Split`、`ui.SplitVertical`
- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- FindBar　`ui.SearchField`、`ui.Autocomplete`
- FilterStrip　`ui.TokenField`、`ui.MultiSelect`、`ui.Badge`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- ActionMenu　`ui.MenuButton`、`ui.PopoverMenuButton`、`ui.Shortcut`

**边界与失败处理**　本机检测结果和支持清单分开。远端记录只读，未开放私有接口时只列本机，排序保存在本地。

**验收场景**　安装前后重扫能区分已支持和已检测。关闭远端接口不会清空本机列表，筛选切回保留选中项。

相关功能　AG02

原画板　13

上游依据　[settingsmcp/settingsmcp.go#L260](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/settingsmcp/settingsmcp.go#L260) · [gateway/settings_mcp.go#L40](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/settings_mcp.go#L40) · [cli/main.go#L854](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/main.go#L854) · [gui/api.go#L1872](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L1872) · [gui/api.go#L1950](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L1950) · [gui/api.go#L3794](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L3794) · [gui/remote_agents.go#L165](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/remote_agents.go#L165) · [gui/sessions.go#L400](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions.go#L400) · [gui/sessions.go#L447](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions.go#L447)

#### AG02 · P1B · 接管、断开与配置冲突

详情页提供选模型接管与单独接管。断开前展示可取得的文件变化，外部修改后可选保留现状或重新应用。

**接口与动作**　含管理会话

- C　`magpie <agent> model <provider/model>`
- C　`magpie <agent> disconnect`
- W　`GET /api/drift`
- W　`GET /api/agents/preview/{id}`
- W　`POST /api/agents/connect/{id}`
- W　`POST /api/agents/disconnect/{id}`
- W　`POST /api/agents/disconnect-offline/{id}`
- W　`POST /api/agents/keep/{id}`
- W　`POST /api/agents/reapply/{id}`

**复用组合**

- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`

**边界与失败处理**　预览仅对应断开。只支持导入链接的客户端须在目标应用确认。无私有接口时只开放受支持的命令行操作。

**验收场景**　用未连接的 Codex 选择网关模型，重读后显示接管。再断开并确认原配置恢复，配置冲突时不自动覆盖。

相关功能　AG01、AG03

原画板　14

上游依据　[cli/main.go#L976](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/main.go#L976) · [cli/main.go#L1065](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/main.go#L1065) · [cli/main.go#L1154](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/main.go#L1154) · [gui/api.go#L1936](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L1936) · [gui/api.go#L2140](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L2140) · [gui/api.go#L2167](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L2167) · [gui/api.go#L2237](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L2237) · [gui/api.go#L2249](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L2249)

#### AG03 · P1A · 模型、推理档与快速模式

按客户端给出的字段区分主模型和子任务模型。弹层搜索可选模型，显示上下文、视觉能力、推理档与快速模式。

**接口与动作**　含管理会话

- M　`get_config`
- M　`list_models`
- M　`set_agent_model`
- C　`magpie models <agent>`
- C　`magpie <agent> <field> <value>`
- C　`magpie <agent> <field> default`
- C　`magpie <agent> fast <provider/model> <mode>`
- W　`POST /api/set`
- W　`POST /api/agents/stage/{id}`
- C　`magpie <agent> <model>`

**复用组合**

- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- FindBar　`ui.SearchField`、`ui.Autocomplete`
- FilterStrip　`ui.TokenField`、`ui.MultiSelect`、`ui.Badge`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`

**边界与失败处理**　总目录按词搜索，单次最多五百项。仅对已接管且可写字段调用 MCP。字段恢复默认与断开须分开。

**验收场景**　切换推理档后展示实际回读值和重启提示。候选不兼容时保留原值，重置一个字段不会误发断开接管命令。

相关功能　AG02、AG04、T02、P05

原画板　15

上游依据　[settingsmcp/settingsmcp.go#L217](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/settingsmcp/settingsmcp.go#L217) · [settingsmcp/settingsmcp.go#L346](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/settingsmcp/settingsmcp.go#L346) · [settingsmcp/settingsmcp.go#L367](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/settingsmcp/settingsmcp.go#L367) · [settingsmcp/settingsmcp.go#L539](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/settingsmcp/settingsmcp.go#L539) · [cli/main.go#L94](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/main.go#L94) · [cli/main.go#L1006](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/main.go#L1006) · [gui/api.go#L1893](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L1893) · [gui/api.go#L1970](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L1970) · [cli/main.go#L89](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/main.go#L89)

#### AG04 · P2 · 模型可见范围

按供应商、系列和路由组组织模型树，勾选、排序或恢复全部。单列新增模型的显示策略和跟随供应商选择。

**接口与动作**　含管理会话

- C　`magpie visible`
- C　`magpie visible <agent> <names>`
- C　`magpie visible <agent> all`
- C　`magpie visible <agent> --only-picked`
- C　`magpie visible <agent> --show-new`
- C　`magpie visible <agent> --provider-picks`
- C　`magpie visible <agent> --no-provider-picks`
- W　`GET /api/agent-models/{id}`
- W　`POST /api/agent-models/{id}`

**复用组合**

- ResourceTree　`ui.OutlineTable`、`ui.NewSet`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- FindBar　`ui.SearchField`、`ui.Autocomplete`
- FilterStrip　`ui.TokenField`、`ui.MultiSelect`、`ui.Badge`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　隐藏只影响列表，按名称仍可能调用。无私有接口时保留按系列选择及新增策略，禁用逐项排序。

**验收场景**　切到只显示已勾选后新增一个模型，确认它默认隐藏。恢复全部后再读，单独隐藏的模型也应重新出现。

相关功能　AG03、AG05

上游依据　[cli/visible_cli.go#L18](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/visible_cli.go#L18) · [cli/visible_cli.go#L35](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/visible_cli.go#L35) · [gui/agent_models.go#L565](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/agent_models.go#L565) · [gui/agent_models.go#L603](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/agent_models.go#L603)

#### AG05 · P2 · 配置方案 Profiles

左列标出当前方案，右侧展示方案摘要。可保存当前配置、重命名、应用和删除，执行后列出实际改动与异常。

**接口与动作**　含管理会话

- C　`magpie profiles`
- C　`magpie save <name>`
- C　`magpie use <name>`
- C　`magpie rename <old> <new>`
- C　`magpie rm <name>`
- W　`GET /api/state`
- W　`POST /api/profile/save`
- W　`POST /api/profile/use`
- W　`POST /api/profile/rename`
- W　`POST /api/profile/delete`

**复用组合**

- MasterDetail　`ui.Split`、`ui.SplitVertical`
- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　CLI 列表为文本，解析失败展示原摘要。方案可能含资源库配置，覆盖同名或应用前列明影响范围。

**验收场景**　保存方案后改动两个客户端，再应用并核对模型回读。资源库应用出现问题时，仍能查看已生效的改动。

相关功能　AG04、AG06

上游依据　[cli/main.go#L1343](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/main.go#L1343) · [cli/main.go#L1364](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/main.go#L1364) · [cli/main.go#L1380](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/main.go#L1380) · [cli/main.go#L1401](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/main.go#L1401) · [cli/main.go#L1410](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/main.go#L1410) · [gui/api.go#L2279](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L2279) · [gui/api.go#L2314](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L2314)

#### AG06 · P3 · 安装、更新与卸载

版本表显示安装信息、可更新项和进行中的任务。详情提供重启及卸载入口，单独询问是否将会话移入回收站。

**接口与动作**　含管理会话

- W　`GET /api/agents/install`
- W　`GET /api/agents/cli`
- W　`GET /api/agents/cli/running`
- W　`POST /api/agents/cli/{id}`
- W　`POST /api/agents/restart/{id}`
- C　`magpie agents uninstall <agent>`
- C　`magpie agents uninstall <agent> --sessions`
- W　`POST /api/agents/uninstall/{id}`

**复用组合**

- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- ActionMenu　`ui.MenuButton`、`ui.PopoverMenuButton`、`ui.Shortcut`

**边界与失败处理**　Web 端拒绝卸载。仅在本机调用官方卸载命令并处理确认，默认保留会话。缺少更新能力时仅列安装提示。

**验收场景**　模拟更新任务运行中再进入页面，不得重复启动。取消卸载后应用和会话仍在，缺少包管理器时给出原因。

相关功能　AG05、Z07

上游依据　[gui/api.go#L1954](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L1954) · [gui/api.go#L1961](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L1961) · [gui/api.go#L1966](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L1966) · [gui/api.go#L1998](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L1998) · [gui/api.go#L2015](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L2015) · [gui/api.go#L2099](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L2099) · [cli/agent_uninstall_cli.go#L16](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/agent_uninstall_cli.go#L16)

### 会话

#### S01 · P1A · 读取授权与网关记录

首次显示各客户端的读取许可，区分本机历史、后续新增客户端和网关记录。开关旁说明保存范围和清除后果。

**接口与动作**　含管理会话

- C　`magpie sessions read`
- C　`magpie sessions read on <agent>`
- C　`magpie sessions read off <agent>`
- C　`magpie sessions read on all`
- C　`magpie sessions read off all`
- W　`GET /api/sessions/reads`
- W　`POST /api/sessions/reads`
- W　`POST /api/sessions/recording`

**复用组合**

- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- FilterStrip　`ui.TokenField`、`ui.MultiSelect`、`ui.Badge`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　未获同意不读本机会话。网关模式单独处理。停录和删除旧记录分开确认，无私有接口时禁用网关录制编辑。

**验收场景**　仅允许读取 Codex 后不能搜到其他客户端。撤销时清除对应预览和检索缓存，关闭录制不自动删除历史。

相关功能　S02

原画板　23, 83

上游依据　[cli/sessions_cli.go#L43](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/sessions_cli.go#L43) · [cli/sessions_cli.go#L53](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/sessions_cli.go#L53) · [cli/sessions_cli.go#L109](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/sessions_cli.go#L109) · [gui/sessions_reads.go#L78](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions_reads.go#L78) · [gui/sessions_reads.go#L84](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions_reads.go#L84) · [gui/sessions_manage.go#L139](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions_manage.go#L139) · [gui/gatewaymode.go#L117](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/gatewaymode.go#L117)

#### S02 · P1A · 最近会话与项目概览

按最近活动排列会话，支持目录、模型、客户端筛选，展开父子线程。另设按日统计，展示项目、模型和费用。

**接口与动作**　含管理会话

- C　`magpie sessions --limit <n> --json`
- C　`magpie sessions --folder <folder> --model <model> --limit <n> --json`
- C　`magpie sessions --days <n> --json`
- W　`GET /api/sessions`
- W　`GET /api/sessions/overview`
- W　`GET /api/sessions/stats`
- W　`GET /api/sessions/progress`

**复用组合**

- MasterDetail　`ui.Split`、`ui.SplitVertical`
- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- FilterStrip　`ui.TokenField`、`ui.MultiSelect`、`ui.Badge`
- MetricsPlot　`chart.Plot`、`chart.NewLinear`、`chart.Rect`、`chart.Point`、`chart.RuleX`、`chart.Select`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- PeriodPicker　`ui.DateRangeInput`、`ui.RangeCalendar`、`ui.Segmented`

**边界与失败处理**　CLI 的 limit 只截输出，仍会遍历会话。按设备和授权范围复用结果，按日统计与最近列表分开加载。

**验收场景**　同一 Codex 子线程只汇总一次。切换统计再返回保持滚动和选中项，未定价模型保留未知标记。

相关功能　S01、S03

原画板　20

上游依据　[cli/sessions_cli.go#L161](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/sessions_cli.go#L161) · [cli/sessions_cli.go#L224](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/sessions_cli.go#L224) · [cli/sessions_cli.go#L328](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/sessions_cli.go#L328) · [cli/sessions_cli.go#L384](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/sessions_cli.go#L384) · [sessions/sessions.go#L128](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/sessions/sessions.go#L128) · [sessions/sessions.go#L158](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/sessions/sessions.go#L158) · [gui/sessions.go#L82](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions.go#L82) · [gui/sessions.go#L157](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions.go#L157) · [gui/sessions.go#L208](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions.go#L208)

#### S03 · P1A · 全文搜索与对话阅读

左侧展示关键词、命中片段和来源，右侧跳到对应消息，支持按客户端及时间筛选、只搜用户输入和继续加载。

**接口与动作**　含管理会话

- C　`magpie sessions search <words> --agent <agent> --days <n> --limit <n> --json`
- C　`magpie sessions show <agent:id> --find <words> --json`
- C　`magpie sessions show <agent:id> --from <n> --full --json`
- M　`search_sessions`
- M　`read_session`
- W　`GET /api/sessions/search?agent=*&only=typed&q={q}`
- W　`GET /api/sessions/transcript`

**复用组合**

- MasterDetail　`ui.Split`、`ui.SplitVertical`
- FindBar　`ui.SearchField`、`ui.Autocomplete`
- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- FilterStrip　`ui.TokenField`、`ui.MultiSelect`、`ui.Badge`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- PeriodPicker　`ui.DateRangeInput`、`ui.RangeCalendar`、`ui.Segmented`
- CopyAction　`mygo.Clipboard.WriteText`、`mygo.Clipboard.ReadText`

**边界与失败处理**　新查询取消旧请求。按返回的 next 续读，保留截断提示。只搜输入依赖私有接口，缺失时清楚标明搜索范围。

**验收场景**　连续改词只显示最终结果。长消息展开后能继续读取下一页，搜索结果中的同名会话依据客户端和 ID 定位。

相关功能　S02、S04

原画板　20

上游依据　[cli/sessions_search_cli.go#L25](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/sessions_search_cli.go#L25) · [cli/sessions_search_cli.go#L168](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/sessions_search_cli.go#L168) · [cli/sessions_search_cli.go#L231](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/sessions_search_cli.go#L231) · [cli/sessions_search_cli.go#L264](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/sessions_search_cli.go#L264) · [gateway/sessions_mcp.go#L24](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/sessions_mcp.go#L24) · [gui/sessions_manage.go#L413](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions_manage.go#L413) · [gui/sessions.go#L264](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions.go#L264)

#### S04 · P2 · 续接、跨客户端转换与导出

会话右栏列出可用续接命令和目标客户端。可复制命令、预览 Markdown、导出到本机，转换前说明新会话位置。

**接口与动作**　含管理会话

- C　`magpie sessions show <agent:id> --from <n> --full --json`
- N　`复制可用的续接命令`
- N　`按页读取并生成 Markdown 文件`
- W　`GET /api/sessions/one`
- W　`POST /api/sessions/terminal`
- W　`POST /api/sessions/carry`
- W　`GET /api/sessions/markdown`
- W　`POST /api/sessions/export`

**复用组合**

- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- ReadPane　`markdown.View`、`ui.RichText`、`ui.Image`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- FileTransfer　`mygo.Dialog.Open`、`mygo.Dialog.Save`

**边界与失败处理**　网页不能启动宿主终端，禁止直接执行返回的命令文本。远端优先下载，原版导出会写入服务所在电脑。

**验收场景**　没有续接命令时隐藏复制。导出长对话逐页核对首尾，读取不全必须标明。取消转换应保留原会话。

相关功能　S03、S05

上游依据　[sessions/sessions.go#L143](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/sessions/sessions.go#L143) · [sessions/sessions.go#L152](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/sessions/sessions.go#L152) · [cli/sessions_search_cli.go#L269](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/sessions_search_cli.go#L269) · [gui/sessions.go#L221](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions.go#L221) · [gui/sessions.go#L332](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions.go#L332) · [gui/sessions.go#L343](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions.go#L343) · [gui/sessions.go#L360](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions.go#L360) · [gui/sessions.go#L484](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions.go#L484)

#### S05 · P3 · 会话标签与回收站

按客户端切换活动会话和回收站，支持批量加减标签、移入回收站、还原或彻底清除，结果区展示逐项拒绝原因。

**接口与动作**　仅管理会话

- W　`GET /api/sessions/manage`
- W　`POST /api/sessions/labels`
- W　`POST /api/sessions/delete`
- W　`POST /api/sessions/restore`
- W　`POST /api/sessions/purge`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- FilterStrip　`ui.TokenField`、`ui.MultiSelect`、`ui.Badge`
- ActionMenu　`ui.MenuButton`、`ui.PopoverMenuButton`、`ui.Shortcut`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`

**边界与失败处理**　标签带上管理列表返回的关联标识，按能力开放删除。无私有接口时只读浏览，不直接改会话文件。

**验收场景**　批量操作混合可删除和受保护记录，核对成功数与失败项。恢复后原项可见，永久清除须再次确认。

相关功能　S04、S06

原画板　21

上游依据　[gui/sessions_manage.go#L178](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions_manage.go#L178) · [gui/sessions_manage.go#L398](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions_manage.go#L398) · [gui/sessions_manage.go#L449](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions_manage.go#L449) · [gui/sessions_manage.go#L504](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions_manage.go#L504) · [gui/sessions_manage.go#L523](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions_manage.go#L523) · [gui/session_labels.go#L82](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/session_labels.go#L82)

#### S06 · P3 · 项目迁移与历史归属

提供 Claude 项目改路径和 Codex 会话迁移两个标签。先预览来源、目标和受影响会话，再展示成功项和备份位置。

**接口与动作**　含管理会话

- C　`magpie sessions relocate-claude --from <old> --to <new>`
- C　`magpie sessions relocate-claude --from <old> --to <new> --confirm <token>`
- W　`POST /api/sessions/relocate-claude`
- W　`POST /api/sessions/codex-provider`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- PeriodPicker　`ui.DateRangeInput`、`ui.RangeCalendar`、`ui.Segmented`
- FileTransfer　`mygo.Dialog.Open`、`mygo.Dialog.Save`

**边界与失败处理**　Claude 仅接受绝对路径，确认须用预览返回的令牌。Codex 归属修改依赖私有接口，活动会话被拒时保留原归属。

**验收场景**　更换目标路径须重新预览。Codex 批量迁移遇到正在使用的会话时区分已迁移和拒绝项，保留还原信息。

相关功能　S05、U08

原画板　22

上游依据　[cli/sessions_cli.go#L24](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/sessions_cli.go#L24) · [cli/sessions_cli.go#L123](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/sessions_cli.go#L123) · [gui/sessions_manage.go#L123](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions_manage.go#L123) · [gui/sessions_manage.go#L463](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions_manage.go#L463) · [gui/sessions_manage.go#L487](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/sessions_manage.go#L487)

### 资源库

#### L01 · P1A · 资源库总览与同步诊断

按资源类型和 Agent 展示分配矩阵。先读概览，再补齐本机扫描结果。点击异常行定位资源和受影响客户端。

**接口与动作**　含管理会话

- W　`GET /api/library?glance=1`
- W　`GET /api/library`
- W　`POST /api/library/all/sync`
- C　`magpie library check --json`
- C　`magpie library sync`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- MasterDetail　`ui.Split`、`ui.SplitVertical`
- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- FindBar　`ui.SearchField`、`ui.Autocomplete`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　概览缺少的字段标为待查。完整响应含密钥，禁记原文。写入后分别显示变更、备份和失败清单。

**验收场景**　模拟两个 Agent 中一个目录不可写。保留成功项，点失败项重试后重新核对，切页不重复全量扫描。

相关功能　L02、L12、A03

原画板　24, 39

上游依据　[gui/library.go#L299](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L299) · [gui/library.go#L1739](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1739) · [gui/library.go#L1749](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1749) · [gui/admin_library.go#L24](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin_library.go#L24) · [library/sync.go#L20](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/library/sync.go#L20) · [library/sync.go#L1012](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/library/sync.go#L1012) · [cli/library_cli.go#L23](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/library_cli.go#L23)

#### L02 · P1B · 指令集、共享文本与预览

左侧管理指令集、排序组合、启停和分配。中间编辑共享正文及专属补充，右侧按 Agent 预览合成指令。

**接口与动作**　含管理会话

- B　`GET /v1/magpie/admin/library/instructions`
- B　`POST /v1/magpie/admin/library/instructions/save`
- W　`POST /api/library/instr-preview`
- W　`POST /api/library/instructions/save`
- W　`POST /api/library/instructions/import`
- C　`magpie library instructions extra --json`
- C　`magpie library instructions set -`

**复用组合**

- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- MasterDetail　`ui.Split`、`ui.SplitVertical`
- SourceEditor　`editor.NewBuffer`、`editor.View`、`ui.TextAreaBase`
- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- ReadPane　`markdown.View`、`ui.RichText`、`ui.Image`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- FileTransfer　`mygo.Dialog.Open`、`mygo.Dialog.Save`

**边界与失败处理**　管理接口只改库内文本，关联文件和导入走已授权控制台接口。拒绝授权时保留草稿，禁止自动切换身份。

**验收场景**　创建两套指令，给 Codex 追加一段。保存前预览与保存后读回一致。文件关联受限时不改原指令。

相关功能　L01、L03

原画板　34, 35, 36

上游依据　[gui/admin_library.go#L54](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin_library.go#L54) · [gui/admin_library.go#L142](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin_library.go#L142) · [gui/admin_library.go#L151](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin_library.go#L151) · [gui/library.go#L310](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L310) · [gui/library.go#L1377](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1377) · [gui/library.go#L1388](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1388) · [cli/library_cli.go#L27](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/library_cli.go#L27)

#### L03 · P2 · 记忆检索与审核

按项目检索、编辑、置顶和批量归档记忆。审核候选项，按建议合并为全局记忆或转成技能，设置是否向指令加入摘要与缘由。

**接口与动作**　仅管理会话

- W　`GET /api/memory`
- W　`POST /api/memory`
- W　`POST /api/memory/remove`
- W　`POST /api/memory/status`
- W　`POST /api/memory/promote`
- W　`POST /api/memory/skill`
- W　`POST /api/memory/decline`
- W　`POST /api/memory/digest`
- W　`GET /api/memory/semantic`
- W　`POST /api/memory/semantic`
- W　`POST /api/memory/rank`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- MasterDetail　`ui.Split`、`ui.SplitVertical`
- SourceEditor　`editor.NewBuffer`、`editor.View`、`ui.TextAreaBase`
- FilterStrip　`ui.TokenField`、`ui.MultiSelect`、`ui.Badge`
- FindBar　`ui.SearchField`、`ui.Autocomplete`
- ReadPane　`markdown.View`、`ui.RichText`、`ui.Image`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　语义排序未启用或无结果时保留关键词搜索。切换项目即取消旧选择，批量操作前列明范围和数量。

**验收场景**　分别在两个项目建立同名记忆，禁用语义查询仍能按词定位。批量归档、恢复后核对未影响另一项目。

相关功能　L02、L04

原画板　37, 38

上游依据　[gui/memory.go#L98](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/memory.go#L98) · [gui/memory.go#L107](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/memory.go#L107) · [gui/memory.go#L148](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/memory.go#L148) · [gui/memory.go#L169](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/memory.go#L169) · [gui/memory.go#L183](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/memory.go#L183) · [gui/memory.go#L197](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/memory.go#L197) · [gui/memory.go#L211](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/memory.go#L211) · [gui/memory_semantic.go#L19](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/memory_semantic.go#L19) · [gui/memory_semantic.go#L41](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/memory_semantic.go#L41) · [gui/memory.go#L15](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/memory.go#L15)

#### L04 · P3 · 会话提炼、整理与记忆导入

选择模型、回溯天数和提炼策略，查看统计与进度。可停止提炼、运行记忆整理、撤销整理及导入 Claude-Mem。

**接口与动作**　仅管理会话

- W　`GET /api/memory/stats`
- W　`GET /api/memory/distill`
- W　`POST /api/memory/distill`
- W　`POST /api/memory/distill/run`
- W　`POST /api/memory/distill/stop`
- W　`POST /api/memory/dream`
- W　`POST /api/memory/dream/run`
- W　`POST /api/memory/dream/undo`
- W　`GET /api/memory/claudemem`
- W　`POST /api/memory/claudemem`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　运行前说明将发送给模型的会话范围和费用。中止提炼不回滚已写入项，仅在后端允许时提供整理撤销。

**验收场景**　运行中退出再回来可读到真实状态。取消后核对已生成候选，重复导入同一批数据不增加重复项。

相关功能　L03、L05

原画板　38

上游依据　[gui/memory.go#L81](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/memory.go#L81) · [gui/memory_distill.go#L553](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/memory_distill.go#L553) · [gui/memory_distill.go#L620](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/memory_distill.go#L620) · [gui/memory_distill.go#L634](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/memory_distill.go#L634) · [gui/memory_distill.go#L644](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/memory_distill.go#L644) · [gui/memory_distill.go#L677](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/memory_distill.go#L677) · [gui/memory_claudemem.go#L40](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/memory_claudemem.go#L40) · [gui/memory_claudemem.go#L58](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/memory_claudemem.go#L58)

#### L05 · P1A · 已安装技能与分配

按名称、目录、来源和分组筛选。详情显示检查结果、备注和生效端，支持批量分配、重新分组及仅在本机停用。

**接口与动作**　含管理会话

- B　`GET /v1/magpie/admin/library/skills`
- C　`magpie library skill agents <name> <agents>`
- W　`POST /api/library/skills/agents`
- W　`POST /api/library/skills/agents-all`
- W　`POST /api/library/skills/agents-some`
- W　`POST /api/library/skills/here`
- W　`POST /api/library/skills/note`
- W　`POST /api/library/skills/group`
- W　`POST /api/library/skills/ungroup`
- W　`POST /api/library/skills/regroup`
- W　`GET /api/library/check/skills`

**复用组合**

- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- FindBar　`ui.SearchField`、`ui.Autocomplete`
- FilterStrip　`ui.TokenField`、`ui.MultiSelect`、`ui.Badge`
- MasterDetail　`ui.Split`、`ui.SplitVertical`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- ActionMenu　`ui.MenuButton`、`ui.PopoverMenuButton`、`ui.Shortcut`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　管理接口无分配动作。共享目录强制可见的端单独标记，切勿将取消勾选或本机停用显示成全局卸载。

**验收场景**　同一技能供三端使用，仅去掉一端并在本机停用。刷新核对另两端分配未丢，恢复后原分组仍在。

相关功能　L04、L06

原画板　24, 25, 26

上游依据　[gui/admin_library.go#L35](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin_library.go#L35) · [gui/admin_library.go#L177](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin_library.go#L177) · [library/sync.go#L834](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/library/sync.go#L834) · [cli/library_cli.go#L52](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/library_cli.go#L52) · [cli/library_cli.go#L57](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/library_cli.go#L57) · [gui/library.go#L337](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L337) · [gui/library.go#L718](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L718) · [gui/library.go#L1590](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1590) · [gui/library.go#L1595](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1595) · [gui/library.go#L1612](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1612)

#### L06 · P2 · 技能发现、检查与安装

市场搜索、详情翻译、粘贴仓库地址或选择本机目录。探测子路径后选技能、目标端和项目，跟踪下载并允许取消。

**接口与动作**　含管理会话

- W　`GET /api/library/market/skills?q=<q>`
- W　`POST /api/library/market/about`
- W　`POST /api/library/market/translate`
- W　`POST /api/library/check/market`
- W　`POST /api/library/skills/probe`
- W　`GET /api/library/download?job=<job>`
- W　`POST /api/library/download/cancel`
- W　`POST /api/library/market/skill`
- W　`POST /api/library/skills/install`
- W　`POST /api/library/skills/add-calls`
- B　`POST /v1/magpie/admin/library/skills/install`
- N　`同机目录选择器`

**复用组合**

- FindBar　`ui.SearchField`、`ui.Autocomplete`
- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- MasterDetail　`ui.Split`、`ui.SplitVertical`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- FilterStrip　`ui.TokenField`、`ui.MultiSelect`、`ui.Badge`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　管理接口仅支持允许的远程来源，不接受本地、SSH 或项目安装。新增告警先展示内容，禁止自动确认。

**验收场景**　多技能仓库只选两项，取消后核对实际落库项。新增告警时暂停，复核后再提交，失败保留选中路径。

相关功能　L05、L07

原画板　27

上游依据　[gui/library.go#L356](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L356) · [gui/library.go#L471](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L471) · [gui/library.go#L486](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L486) · [gui/library.go#L609](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L609) · [gui/library.go#L626](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L626) · [gui/library.go#L635](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L635) · [gui/library.go#L1560](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1560) · [gui/library.go#L1565](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1565) · [gui/library.go#L1677](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1677) · [gui/admin_library.go#L28](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin_library.go#L28) · [gui/admin_library.go#L201](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin_library.go#L201) · [library/install_check.go#L13](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/library/install_check.go#L13)

#### L07 · P2 · 技能文件、更新与移除

树状浏览技能文件，新建或编辑正文。检查更新并对比本地修改，提供自动更新、单项及批量更新和上游已删除项清理。

**接口与动作**　含管理会话

- W　`GET /api/library/skill?name=<name>&file=<file>`
- W　`POST /api/library/skills/create`
- W　`POST /api/library/skills/save`
- W　`POST /api/library/skills/check`
- W　`POST /api/library/skills/update`
- W　`POST /api/library/skills/update-some`
- W　`POST /api/library/skills/update-all`
- W　`POST /api/library/skills/auto-update`
- W　`POST /api/library/skills/remove`
- W　`POST /api/library/skills/remove-all`
- W　`POST /api/library/skills/remove-gone`
- B　`POST /v1/magpie/admin/library/skills/update`
- B　`POST /v1/magpie/admin/library/skills/update-all`
- B　`POST /v1/magpie/admin/library/skills/auto-update`
- B　`POST /v1/magpie/admin/library/skills/remove`
- N　`对比打开时的原文与当前草稿`

**复用组合**

- ResourceTree　`ui.OutlineTable`、`ui.NewSet`
- MasterDetail　`ui.Split`、`ui.SplitVertical`
- SourceEditor　`editor.NewBuffer`、`editor.View`、`ui.TextAreaBase`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ActionMenu　`ui.MenuButton`、`ui.PopoverMenuButton`、`ui.Shortcut`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- FileTransfer　`mygo.Dialog.Open`、`mygo.Dialog.Save`

**边界与失败处理**　编辑提交原文 was，冲突保留草稿。启用自动更新时检查也可能写入，勿在打开页面时调用。移除默认保留备份。

**验收场景**　外部编辑后再保存必须提示冲突。批量更新要区分本地修改、告警和上游已删除，清理需另行确认。

相关功能　L06、L08

上游依据　[gui/library.go#L327](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L327) · [gui/library.go#L688](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L688) · [gui/library.go#L1571](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1571) · [gui/library.go#L1584](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1584) · [gui/library.go#L1592](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1592) · [gui/library.go#L1604](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1604) · [gui/library.go#L1649](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1649) · [library/skill_file.go#L71](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/library/skill_file.go#L71) · [gui/admin_library.go#L35](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin_library.go#L35) · [cli/library_cli.go#L67](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/library_cli.go#L67) · [cli/library_cli.go#L71](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/library_cli.go#L71)

#### L08 · P2 · 技能路由、接管与同名冲突

设置路由技能名、直连例外、链接或副本与共享目录。对比 Agent 自有技能，逐项导入、接管、忽略或保留。

**接口与动作**　含管理会话

- W　`POST /api/library/skills/router`
- W　`POST /api/library/skills/router-name`
- W　`POST /api/library/skills/router-direct`
- W　`POST /api/library/skills/how`
- W　`POST /api/library/skills/where`
- W　`POST /api/library/skills/diff`
- W　`POST /api/library/skills/take-over`
- W　`POST /api/library/skills/hand-over`
- W　`POST /api/library/skills/use-library`
- W　`POST /api/library/skills/own-way`
- W　`POST /api/library/skills/pick-copy`
- W　`POST /api/library/skills/keep-own`
- W　`POST /api/library/skills/import`
- W　`POST /api/library/skills/import-all`
- W　`POST /api/library/skills/found-skip`
- W　`POST /api/library/skills/ignore-new`
- W　`POST /api/library/skills/add-new`
- W　`POST /api/library/skills/leave-found`
- W　`POST /api/library/skills/remove-found`
- W　`POST /api/library/skills/remove-found-some`
- W　`POST /api/library/skills/use-library-all`
- W　`POST /api/library/skills/keep-own-all`
- W　`GET /api/library/check/found-skills`
- C　`magpie library skill hand-back <name>`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　共享目录可能让未勾选端也读到技能。改名、移动或覆盖前展示涉及路径和所有端，写入失败保留待处理项。

**验收场景**　构造库内与本机同名不同内容，比较后保留本机版本。切换路由后核实直连例外和共享目录提示。

相关功能　L07、L09

原画板　28

上游依据　[gui/library.go#L437](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L437) · [gui/library.go#L596](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L596) · [gui/library.go#L1616](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1616) · [gui/library.go#L1628](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1628) · [gui/library.go#L1639](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1639) · [gui/library.go#L1644](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1644) · [gui/library.go#L1652](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1652) · [gui/library.go#L1660](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1660) · [gui/library.go#L1672](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1672) · [cli/library_cli.go#L53](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/library_cli.go#L53) · [cli/library_cli.go#L62](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/library_cli.go#L62) · [cli/library_cli.go#L74](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/library_cli.go#L74) · [cli/library_cli.go#L79](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/library_cli.go#L79)

#### L09 · P1B · MCP 服务与分配

列表按来源、运行方式和启用状态筛选。详情编辑命令、网址、环境、请求头与超时，支持本机覆盖、批量分配和配置预览。

**接口与动作**　含管理会话

- W　`GET /api/library`
- W　`POST /api/library/servers/save`
- W　`POST /api/library/servers/agents`
- W　`POST /api/library/servers/agents-all`
- W　`POST /api/library/servers/agents-some`
- W　`POST /api/library/servers/on`
- W　`POST /api/library/servers/on-some`
- W　`POST /api/library/servers/remove`
- W　`POST /api/library/servers/remove-all`
- W　`POST /api/library/servers/forget-remote`
- W　`POST /api/library/mcp/config`
- W　`GET /api/library/check/servers`
- C　`magpie library mcp agents <name> <agents>`
- C　`magpie library mcp local <name> on`
- C　`magpie library mcp local <name> off`
- C　`magpie library mcp here <name> <command>`
- C　`magpie library mcp here <name> off`

**复用组合**

- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- MasterDetail　`ui.Split`、`ui.SplitVertical`
- FindBar　`ui.SearchField`、`ui.Autocomplete`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- FilterStrip　`ui.TokenField`、`ui.MultiSelect`、`ui.Badge`
- ReadPane　`markdown.View`、`ui.RichText`、`ui.Image`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　请求头和环境值默认遮蔽。全局停用会影响项目，提交前列明范围。只返回 MCP 数据时局部合并并显示写入问题。

**验收场景**　新建一个命令服务和一个远程服务。仅停用前者再恢复，核对分配未丢、其余资源未清空，日志不含密钥。

相关功能　L08、L10

原画板　31

上游依据　[gui/library.go#L374](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L374) · [gui/library.go#L1284](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1284) · [gui/library.go#L1390](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1390) · [gui/library.go#L1432](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1432) · [gui/library.go#L1444](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1444) · [gui/library.go#L1749](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1749) · [cli/library_cli.go#L36](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/library_cli.go#L36) · [cli/library_cli.go#L43](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/library_cli.go#L43) · [cli/library_cli.go#L47](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/library_cli.go#L47) · [library/sync.go#L493](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/library/sync.go#L493)

#### L10 · P2 · MCP 发现、导入与账号授权

检索市场、检查权限、补齐参数、选端安装。另列 Agent 自带服务供导入，账号面板支持新增授权、切换和退出。

**接口与动作**　仅管理会话

- W　`GET /api/library/market/servers?q=<q>`
- W　`POST /api/library/check/market-server`
- W　`POST /api/library/market/server`
- W　`GET /api/library/native`
- W　`GET /api/library/check/found-servers`
- W　`POST /api/library/servers/import`
- W　`POST /api/library/servers/import-some`
- W　`POST /api/library/servers/remove-found`
- W　`POST /api/library/servers/copy-native`
- W　`POST /api/library/mcp-signin`
- W　`GET /api/library/mcp-signin/{id}`
- W　`POST /api/library/mcp-signin/{id}/cancel`
- W　`POST /api/library/mcp-signin/{id}/callback`
- W　`POST /api/library/mcp-account`
- W　`POST /api/library/mcp-signout`
- X　`系统浏览器完成服务授权`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- FindBar　`ui.SearchField`、`ui.Autocomplete`
- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- MasterDetail　`ui.Split`、`ui.SplitVertical`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- ExternalLink　`mygo.Shell.OpenExternal`

**边界与失败处理**　原生插件独占的服务不可复制。授权通过系统浏览器，回调仅交给对应任务，取消或超时清除临时状态并保留原账号。

**验收场景**　为同一服务新增第二个账号，中途取消不影响第一个。重新授权并切换后读回状态，确认没有记录回调地址。

相关功能　L09、L11

原画板　33

上游依据　[gui/library.go#L439](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L439) · [gui/library.go#L443](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L443) · [gui/library.go#L461](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L461) · [gui/library.go#L743](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L743) · [gui/library.go#L1122](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1122) · [gui/library.go#L1145](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1145) · [gui/library.go#L1153](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1153) · [gui/library.go#L1159](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1159) · [gui/library.go#L1174](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1174) · [gui/library.go#L1210](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1210) · [gui/library.go#L1452](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1452) · [gui/library.go#L1675](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1675) · [cli/library_cli.go#L90](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/library_cli.go#L90)

#### L11 · P2 · MCP 路由、工具与连通性

总开关配合逐服务直连例外，编辑路由说明、工具披露和代码执行选项。按需测试、重连，展开工具与调用统计。

**接口与动作**　含管理会话

- W　`POST /api/library/servers/hub`
- W　`POST /api/library/servers/router`
- W　`POST /api/library/servers/hub-note`
- W　`POST /api/library/servers/hub-tools`
- W　`POST /api/library/servers/hub-code`
- W　`POST /api/library/servers/no-track`
- W　`POST /api/library/servers/tools`
- W　`POST /api/library/servers/tool-default`
- W　`POST /api/library/mcp/check`
- W　`POST /api/library/mcp/reconnect`
- W　`GET /api/usage/mcp?period=<period>`
- W　`GET /api/library/servers/unused`
- C　`magpie library mcp router <name> direct`
- C　`magpie library mcp router <name> shared`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- MasterDetail　`ui.Split`、`ui.SplitVertical`
- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- FilterStrip　`ui.TokenField`、`ui.MultiSelect`、`ui.Badge`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　测试可能启动本地命令，需用户触发。读取系统登录凭据另行确认。测试通过仅表明可初始化和列出工具。

**验收场景**　用正常、需登录、超时三种服务验证分行反馈。重测单行不重跑其余项，路由开关切换后保留直连例外。

相关功能　L10、L12

原画板　32

上游依据　[gui/library.go#L1229](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1229) · [gui/library.go#L1259](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1259) · [gui/library.go#L1394](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1394) · [gui/library.go#L1405](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1405) · [gui/library.go#L1421](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1421) · [library/mcp_check.go#L35](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/library/mcp_check.go#L35) · [gui/usage.go#L308](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/usage.go#L308) · [gui/library_unused.go#L22](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library_unused.go#L22) · [cli/library_cli.go#L49](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/library_cli.go#L49)

#### L12 · P1B · 项目目录、工作树与迁移

项目树展示主目录、关联工作树及缺失路径。新增、移除、限制为主工作树，支持导出项目清单和预览导入目标。

**接口与动作**　含管理会话

- C　`magpie library project --json`
- C　`magpie library project export <dir> <file>`
- C　`magpie library project apply <file> <dir>`
- C　`magpie library project rm <dir> --keep-files`
- W　`POST /api/library/projects/add`
- W　`POST /api/library/projects/remove`
- W　`POST /api/library/projects/main-only`
- N　`同机目录选择器`
- C　`magpie library project add <dir>`

**复用组合**

- ResourceTree　`ui.OutlineTable`、`ui.NewSet`
- MasterDetail　`ui.Split`、`ui.SplitVertical`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　目录归属 Magpie 主机。远端仅填主机路径。导出不含账号及密钥，应用为增量合并，不能当作完整回滚。

**验收场景**　导出后向另一目录应用两次，不产生重复项。显示缺失依赖。移除时选择保留文件并核对原文件仍在。

相关功能　C01、L11、L13、L01、L15

原画板　29

上游依据　[cli/library_project_cli.go#L20](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/library_project_cli.go#L20) · [cli/library_project_cli.go#L32](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/library_project_cli.go#L32) · [cli/library_project_cli.go#L68](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/library_project_cli.go#L68) · [gui/library.go#L1681](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1681) · [gui/library.go#L1729](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1729) · [gui/web.go#L54](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/web.go#L54) · [library/projects.go#L910](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/library/projects.go#L910) · [library/project_export.go#L22](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/library/project_export.go#L22) · [library/project_export.go#L167](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/library/project_export.go#L167)

#### L13 · P1B · 项目 MCP 继承与排除

项目页按 Agent 对比全局继承、项目新增、仅此项目排除与项目自有项。可分配已有服务，保存后定位到变更行。

**接口与动作**　含管理会话

- W　`GET /api/library`
- W　`POST /api/library/projects/server`
- W　`POST /api/library/projects/server-off`
- C　`magpie library project server list <dir> --json`
- C　`magpie library project server agents <dir> <server> <agents>`

**复用组合**

- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- MasterDetail　`ui.Split`、`ui.SplitVertical`
- FilterStrip　`ui.TokenField`、`ui.MultiSelect`、`ui.Badge`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`

**边界与失败处理**　排除仅限 Claude Code 与 Codex，后者需信任项目。勿覆盖项目自有同名配置。服务参数仍在库中编辑。

**验收场景**　两个项目共用同一服务。仅在一个项目排除 Codex，分别验证路由开关两种状态，另一项目和原有配置不变。

相关功能　L12、L14

原画板　29, 30

上游依据　[gui/library.go#L1699](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1699) · [gui/library.go#L1722](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1722) · [cli/library_project_cli.go#L33](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/library_project_cli.go#L33) · [library/project_scope.go#L24](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/library/project_scope.go#L24) · [library/project_scope.go#L44](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/library/project_scope.go#L44) · [library/project_scope.go#L52](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/library/project_scope.go#L52) · [library/project_mcp_test.go#L127](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/library/project_mcp_test.go#L127)

#### L14 · P2 · 项目技能与项目指令

分端增删项目技能，切换副本或链接，区分仅此项目接管和推广到全局。指令编辑区支持多项目共享与解除关联。

**接口与动作**　含管理会话

- W　`POST /api/library/projects/skill`
- W　`POST /api/library/projects/skills`
- W　`POST /api/library/projects/skill-everywhere`
- W　`POST /api/library/projects/skill-adopt`
- W　`POST /api/library/projects/skill-off`
- W　`POST /api/library/projects/copy`
- W　`POST /api/library/projects/instructions`
- C　`magpie library project skills <dir> --json`
- C　`magpie library project instructions <dir> --json`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- SourceEditor　`editor.NewBuffer`、`editor.View`、`ui.TextAreaBase`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　仅 Claude Code 支持项目技能排除。未传目标与空列表含义不同，改共享文本前显示会同步变更的项目。

**验收场景**　两个项目共用指令，解除关联后再修改，另一项目保留原文。仅接管项目技能时全局分配保持不变。

相关功能　L13

上游依据　[gui/library.go#L1685](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1685) · [gui/library.go#L1689](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1689) · [gui/library.go#L1693](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1693) · [gui/library.go#L1725](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1725) · [gui/library.go#L1731](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1731) · [library/project_scope.go#L52](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/library/project_scope.go#L52) · [cli/library_project_cli.go#L23](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/library_project_cli.go#L23) · [cli/library_project_cli.go#L61](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/library_project_cli.go#L61) · [cli/library_project_cli.go#L66](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/library_project_cli.go#L66)

#### L15 · P2 · Hooks 与环境变量

按事件列出钩子，编辑匹配条件、命令和目标端，支持导入本机项及项目分配。变量单独列表，按名称管理与分配。

**接口与动作**　含管理会话

- W　`POST /api/library/hooks/save`
- W　`POST /api/library/hooks/agents`
- W　`POST /api/library/hooks/agents-some`
- W　`POST /api/library/hooks/remove`
- W　`POST /api/library/hooks/remove-all`
- W　`POST /api/library/hooks/import`
- W　`POST /api/library/hooks/import-some`
- W　`POST /api/library/hooks/remove-found`
- W　`POST /api/library/projects/hooks`
- W　`POST /api/library/env/save`
- W　`POST /api/library/env/agents`
- W　`POST /api/library/env/remove`
- C　`magpie library project hook list <dir> --json`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- MasterDetail　`ui.Split`、`ui.SplitVertical`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- SourceEditor　`editor.NewBuffer`、`editor.View`、`ui.TextAreaBase`
- FilterStrip　`ui.TokenField`、`ui.MultiSelect`、`ui.Badge`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　钩子可能执行命令，启用前展示完整命令与影响范围。环境值不进入日志和普通缓存，编辑失败保留原有配置。

**验收场景**　批量导入含冲突的钩子，逐项显示结果。只在指定项目分配，切换变量所属端后检查旧端及日志无泄漏。

相关功能　L12、L16

原画板　40, 41

上游依据　[gui/library.go#L1461](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1461) · [gui/library.go#L1463](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1463) · [gui/library.go#L1469](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1469) · [gui/library.go#L1477](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1477) · [gui/library.go#L1485](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1485) · [gui/library.go#L1703](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1703) · [cli/library_project_cli.go#L43](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/library_project_cli.go#L43)

#### L16 · P2 · 子 Agent 管理

探测来源、批量选择和导入子 Agent。编辑说明、模型及工具设置，支持按端分配、单独下发到项目和批量移除。

**接口与动作**　含管理会话

- W　`POST /api/library/subagents/probe`
- W　`GET /api/library/check/subagents`
- W　`POST /api/library/subagents/import`
- W　`POST /api/library/subagents/save`
- W　`POST /api/library/subagents/agents`
- W　`POST /api/library/subagents/agents-all`
- W　`POST /api/library/subagents/remove`
- W　`POST /api/library/subagents/remove-all`
- W　`POST /api/library/projects/subagents`
- C　`magpie library project subagent list <dir> --json`

**复用组合**

- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- MasterDetail　`ui.Split`、`ui.SplitVertical`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- SourceEditor　`editor.NewBuffer`、`editor.View`、`ui.TextAreaBase`
- ReadPane　`markdown.View`、`ui.RichText`、`ui.Image`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　保留不识别的头部字段，无法解析时允许修正文稿并禁止分配。导入前说明目标端差异和可能的同名覆盖。

**验收场景**　导入两份定义，其中一份头部格式有误。修正后读回保留其他字段，仅选定项目和目标端出现新增配置。

相关功能　L15、L17

原画板　42

上游依据　[gui/library.go#L433](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L433) · [gui/library.go#L661](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L661) · [gui/library.go#L1513](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1513) · [gui/library.go#L1526](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1526) · [gui/library.go#L1558](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1558) · [gui/library.go#L1697](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1697) · [cli/library_project_cli.go#L39](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/library_project_cli.go#L39)

#### L17 · P2 · 斜杠命令与规则

命令和规则各自维护列表、正文与目标端。支持探测命令来源、导入与检查、重命名、修改分配及逐项移除。

**接口与动作**　仅管理会话

- W　`POST /api/library/commands/probe`
- W　`GET /api/library/check/commands`
- W　`POST /api/library/commands/import`
- W　`POST /api/library/commands/save`
- W　`POST /api/library/commands/agents`
- W　`POST /api/library/commands/remove`
- W　`POST /api/library/rules/save`
- W　`POST /api/library/rules/agents`
- W　`POST /api/library/rules/remove`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- MasterDetail　`ui.Split`、`ui.SplitVertical`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- SourceEditor　`editor.NewBuffer`、`editor.View`、`ui.TextAreaBase`
- ReadPane　`markdown.View`、`ui.RichText`、`ui.Image`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　命令检查仅列出规则命中的位置，不执行命令。重命名需携带原名，若冲突保留原项和编辑内容。

**验收场景**　导入命令并只分配给单个 Agent。将已有规则改名再读回，确认未产生重复规则，移除命令不影响规则。

相关功能　L16、L18

原画板　43, 44

上游依据　[gui/library.go#L434](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L434) · [gui/library.go#L676](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L676) · [gui/library.go#L1534](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1534) · [gui/library.go#L1540](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1540) · [gui/library.go#L1549](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1549) · [gui/library.go#L1556](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1556)

#### L18 · P3 · 指令与规则市场

按热门或最新分页浏览、搜索、点赞和导入。发布前显示实际公开内容，个人条目标识已发布、已导入或已撤下。

**接口与动作**　仅管理会话

- W　`GET /api/library/share/state`
- W　`POST /api/library/share/list`
- W　`POST /api/library/share/get`
- W　`POST /api/library/share/like`
- W　`POST /api/library/share/public`
- W　`POST /api/library/share/publish`
- W　`POST /api/library/share/unpublish`
- W　`POST /api/library/instructions/from-market`
- W　`POST /api/library/rules/save`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- FindBar　`ui.SearchField`、`ui.Autocomplete`
- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- MasterDetail　`ui.Split`、`ui.SplitVertical`
- ReadPane　`markdown.View`、`ui.RichText`、`ui.Image`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　仅规则和指令集可发布。公开前要求复核敏感文本，网络失败保留本地原件，回读状态后再决定是否重试。

**验收场景**　发布一份测试规则，在另一个测试库按名称找到并导入。撤下后市场不可见，原库和已导入副本仍保留。

相关功能　L17、L19

上游依据　[gui/library_share.go#L23](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library_share.go#L23) · [gui/library_share.go#L38](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library_share.go#L38) · [gui/library_share.go#L49](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library_share.go#L49) · [gui/library_share.go#L57](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library_share.go#L57) · [gui/library_share.go#L64](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library_share.go#L64) · [gui/library_share.go#L70](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library_share.go#L70) · [gui/library_share.go#L77](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library_share.go#L77) · [gui/library_share.go#L87](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library_share.go#L87) · [gui/library.go#L1384](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1384) · [gui/library.go#L1540](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1540)

#### L19 · P3 · Claude 插件与原生插件

市场检索及来源探测后选择插件安装。详情提供风险检查、版本标签、批量更新、工具开关、分端和项目级启停。

**接口与动作**　含管理会话

- W　`GET /api/library/market/claude?q=<q>`
- W　`POST /api/library/plugins/probe`
- W　`GET /api/library/check/plugins`
- W　`GET /api/library/check/found-plugins`
- W　`GET /api/library/native`
- W　`GET /api/library/plugin-tags?name=<name>`
- W　`POST /api/library/plugins/check`
- W　`POST /api/library/plugins/install`
- W　`POST /api/library/plugins/agents`
- W　`POST /api/library/plugins/on`
- W　`POST /api/library/plugins/update`
- W　`POST /api/library/plugins/update-some`
- W　`POST /api/library/plugins/update-all`
- W　`POST /api/library/plugins/upgrade`
- W　`POST /api/library/plugins/remove`
- W　`POST /api/library/servers/plugin-on`
- W　`POST /api/library/projects/plugin`
- W　`POST /api/library/projects/claude-plugin`
- C　`magpie library project plugin list <dir> --json`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- FindBar　`ui.SearchField`、`ui.Autocomplete`
- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- MasterDetail　`ui.Split`、`ui.SplitVertical`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　原生插件声明只读，项目启停与库内卸载分开。打开详情才查询远程标签，检查出现新告警时暂停升级。

**验收场景**　固定版本后出现新版，仅展示可升级标签。项目中停用原生插件不删除插件，取消升级保留当前版本。

相关功能　L18、L20

原画板　45

上游依据　[gui/library.go#L394](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L394) · [gui/library.go#L482](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L482) · [gui/library.go#L646](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L646) · [gui/library.go#L704](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L704) · [gui/library.go#L743](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L743) · [gui/library.go#L748](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L748) · [gui/library.go#L1428](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1428) · [gui/library.go#L1488](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1488) · [gui/library.go#L1509](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1509) · [gui/library.go#L1701](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1701) · [gui/library.go#L1706](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1706) · [cli/library_project_cli.go#L48](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/library_project_cli.go#L48)

#### L20 · P3 · Pi 扩展与 OMP 插件

按 Pi 实例和 OMP 配置查看扩展与包，支持市场查找、安装、启停和卸载。Pi 另外支持跨实例复制及项目接管。

**接口与动作**　仅管理会话

- W　`GET /api/library/market/pi?q=<q>`
- W　`GET /api/library/pi`
- W　`POST /api/library/pi`
- W　`POST /api/library/pi/copy`
- W　`POST /api/library/pi/install`
- W　`POST /api/library/pi/remove`
- W　`GET /api/library/omp`
- W　`POST /api/library/omp`
- W　`POST /api/library/omp/install`
- W　`POST /api/library/omp/remove`
- W　`POST /api/library/projects/pi`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　安装和移除由主机侧工具执行。缺少工具时展示原因，禁用写入。Pi 项目声明可能要等下次启动才生效。

**验收场景**　选两个 Pi 实例复制扩展，核实仅目标实例新增。停用项目包后保留声明，卸载失败时刷新显示实际状态。

相关功能　L19、L21

原画板　49, 50

上游依据　[gui/library.go#L475](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L475) · [gui/library.go#L737](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L737) · [gui/library.go#L756](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L756) · [gui/library.go#L781](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L781) · [gui/library.go#L796](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L796) · [gui/library.go#L825](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L825) · [gui/library.go#L844](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L844) · [gui/library.go#L1714](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1714) · [cli/library_project_cli.go#L56](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/library_project_cli.go#L56)

#### L21 · P3 · RTK、context-mode 与 billion-context

分别展示工具版本、可用更新和接入端。支持按端启停、安装升级、RTK 路径修复及 billion-context 配置。

**接口与动作**　含管理会话

- W　`GET /api/library/rtk`
- W　`POST /api/library/rtk`
- W　`POST /api/library/rtk/upgrade`
- W　`POST /api/library/rtk/path`
- W　`POST /api/library/rtk/install`
- W　`GET /api/library/ctxmode`
- W　`POST /api/library/ctxmode`
- W　`POST /api/library/ctxmode/update`
- W　`GET /api/library/bili`
- W　`POST /api/library/bili`
- W　`POST /api/library/bili/update`
- W　`GET /api/library/bili/settings`
- W　`POST /api/library/bili/settings`
- W　`POST /api/library/bili/install`
- C　`magpie library rtk install <distro>`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　安装前确认主机或 WSL 发行版及执行范围。版本查询超时仍展示已安装状态，缺少包管理器时停止并给出原因。

**验收场景**　断网打开页面时已有工具仍可查看。指定 WSL 发行版安装 RTK，结果仅归入目标环境，失败可复查。

相关功能　L20

原画板　46, 47, 48

上游依据　[gui/library.go#L872](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L872) · [gui/library.go#L893](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L893) · [gui/library.go#L909](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L909) · [gui/library.go#L918](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L918) · [gui/library.go#L927](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L927) · [gui/library.go#L949](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L949) · [gui/library.go#L963](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L963) · [gui/library.go#L994](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L994) · [gui/library.go#L1036](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1036) · [gui/library.go#L1058](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/library.go#L1058) · [cli/library_cli.go#L92](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/library_cli.go#L92)

### 作品

#### A01 · P1B · 作品目录与版本记录

按文件夹、置顶和归档筛选作品。侧栏展示版本时间、作者、文件数和大小，支持改名、整理、复制最新版及打开指定版本。

**接口与动作**　含管理会话

- C　`magpie artifacts --json`
- C　`magpie artifacts open <id>@<n>`
- W　`GET /api/artifacts`
- W　`POST /api/artifacts/meta`
- W　`POST /api/artifacts/duplicate`
- X　`系统浏览器打开指定版本的作品`

**复用组合**

- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- FindBar　`ui.SearchField`、`ui.Autocomplete`
- MasterDetail　`ui.Split`、`ui.SplitVertical`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- ActionMenu　`ui.MenuButton`、`ui.PopoverMenuButton`、`ui.Shortcut`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- ExternalLink　`mygo.Shell.OpenExternal`

**边界与失败处理**　管理界面原生实现。作品中的网页脚本交系统浏览器运行，不在客户端执行。无法打开时保留所选版本和错误提示。

**验收场景**　为同一作品准备三个版本，打开第一版并核对内容。复制后得到独立的最新版副本，归档原作不会删除历史。

相关功能　A02

原画板　51

上游依据　[cli/artifacts_cli.go#L21](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/artifacts_cli.go#L21) · [cli/artifacts_cli.go#L27](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/artifacts_cli.go#L27) · [cli/artifacts_cli.go#L437](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/artifacts_cli.go#L437) · [gui/artifacts.go#L40](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/artifacts.go#L40) · [gui/artifacts.go#L52](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/artifacts.go#L52) · [gui/artifacts.go#L174](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/artifacts.go#L174) · [gui/artifacts.go#L193](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/artifacts.go#L193) · [gui/artifacts.go#L227](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/artifacts.go#L227)

#### A02 · P2 · 新建、导入与存储清理

从模板新建作品，或用分享地址和可选邀请码导入。分别展示数据库和附件空间，可单独清空或删除整个作品。

**接口与动作**　含管理会话

- C　`magpie artifacts types`
- C　`magpie artifacts new <type> <title>`
- W　`POST /api/artifacts/new`
- W　`POST /api/artifacts/import`
- W　`POST /api/artifacts/clear`
- W　`POST /api/artifacts/delete`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- FileTransfer　`mygo.Dialog.Open`、`mygo.Dialog.Save`

**边界与失败处理**　邀请码不记入日志。清空数据库、移除附件、删除所有版本分别确认，展示对象名称和不可逆范围，超时后先读回。

**验收场景**　导入邀请受限作品，失效邀请码不得生成空作品。清空附件后数据库仍在，整项删除后旧版本也不可用。

相关功能　A01、A03

上游依据　[cli/artifacts_cli.go#L28](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/artifacts_cli.go#L28) · [cli/artifacts_cli.go#L37](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/artifacts_cli.go#L37) · [cli/artifacts_cli.go#L38](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/artifacts_cli.go#L38) · [cli/artifacts_cli.go#L40](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/artifacts_cli.go#L40) · [gui/artifacts.go#L71](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/artifacts.go#L71) · [gui/artifacts.go#L250](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/artifacts.go#L250) · [gui/artifacts.go#L277](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/artifacts.go#L277) · [gui/artifacts.go#L355](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/artifacts.go#L355) · [gui/artifacts.go#L372](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/artifacts.go#L372)

#### A03 · P3 · 作品分享与访问审批

区分局域网和站点分享，展示已分享版本。提供自托管站点设置、所有者入口、访问策略、邀请链接和申请审批。

**接口与动作**　含管理会话

- W　`POST /api/artifacts/share`
- W　`POST /api/artifacts/owner-link`
- W　`POST /api/artifacts/unshare`
- W　`POST /api/artifacts/lan`
- W　`POST /api/artifacts/share-site`
- W　`POST /api/artifacts/share-access`
- C　`magpie artifacts share-access <id>`
- C　`magpie artifacts open-shared <id>`
- X　`系统浏览器打开所有者页面`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- ActionMenu　`ui.MenuButton`、`ui.PopoverMenuButton`、`ui.Shortcut`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`

**边界与失败处理**　访问策略与邀请审批共用接口，按 action 区分。所有者入口单独保护。停止局域网分享不代表撤销站点链接。

**验收场景**　同时开启两种分享，撤销邀请并拒绝一条申请。关闭局域网后检查站点状态，再撤销站点分享并核对版本记录。

相关功能　A02、L01

原画板　52

上游依据　[gui/artifacts.go#L64](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/artifacts.go#L64) · [gui/artifacts.go#L291](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/artifacts.go#L291) · [gui/artifacts.go#L305](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/artifacts.go#L305) · [gui/artifacts.go#L318](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/artifacts.go#L318) · [gui/artifacts.go#L332](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/artifacts.go#L332) · [gui/artifacts.go#L388](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/artifacts.go#L388) · [gui/artifacts.go#L403](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/artifacts.go#L403) · [gui/artifacts.go#L423](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/artifacts.go#L423) · [gui/artifacts.go#L430](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/artifacts.go#L430) · [gui/artifacts.go#L443](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/artifacts.go#L443) · [gui/artifacts.go#L450](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/artifacts.go#L450) · [gui/artifacts.go#L461](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/artifacts.go#L461) · [cli/artifacts_cli.go#L29](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/artifacts_cli.go#L29) · [cli/artifacts_cli.go#L35](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/artifacts_cli.go#L35)

### 供应商

#### P01 · P1A · 供应商总览与分组

按名称或主机搜索，分组折叠展示连接状态、账号数和模型数。行菜单可启用、限时停用、调整顺序或删除。

**接口与动作**　含管理会话

- D　`GET /v1/magpie/admin/providers?last=1`
- D　`GET /v1/magpie/admin/providers`
- D　`POST /v1/magpie/admin/provider/on`
- D　`POST /v1/magpie/admin/provider/off`
- D　`POST /v1/magpie/admin/provider/delete`
- G　`GET /v1/magpie/accounts`
- W　`POST /api/providers/arrange`
- W　`POST /api/providers/groups`
- W　`POST /api/providers/groups/fold`

**复用组合**

- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- FindBar　`ui.SearchField`、`ui.Autocomplete`
- FilterStrip　`ui.TokenField`、`ui.MultiSelect`、`ui.Badge`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- ActionMenu　`ui.MenuButton`、`ui.PopoverMenuButton`、`ui.Shortcut`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　缓存为空继续取最新状态。无管理权只展示获准的账号摘要。展示分组不改路由，停用前提示关联客户端可能换模型。

**验收场景**　首次无缓存仍出列表。停用一个被引用的供应商，回读关联客户端变化。折叠分组后路由选择保持不变。

相关功能　P02

原画板　53

上游依据　[gui/admin.go#L42](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L42) · [gui/admin.go#L80](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L80) · [gui/providers.go#L2720](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L2720) · [gui/providers.go#L4499](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L4499) · [gui/providers.go#L4638](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L4638) · [gui/provgroups.go#L127](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/provgroups.go#L127) · [gui/provgroups.go#L174](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/provgroups.go#L174) · [gateway/accounts_list.go#L65](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/accounts_list.go#L65) · [gui/providers.go#L2790](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L2790)

#### P02 · P1B · 新增预设与自定义地址

先选预设或自定义。按协议填写服务地址、密钥、请求头和可选代理，保存前拉取模型、检测协议并试用选中模型。

**接口与动作**　无管理会话依赖

- C　`magpie presets`
- D　`GET /v1/magpie/admin/providers`
- D　`POST /v1/magpie/admin/provider/list`
- D　`POST /v1/magpie/admin/provider/detect`
- D　`POST /v1/magpie/admin/provider/test`
- D　`POST /v1/magpie/admin/provider/save`
- C　`magpie provider add <preset> -`

**复用组合**

- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- SourceEditor　`editor.NewBuffer`、`editor.View`、`ui.TextAreaBase`
- ReadPane　`markdown.View`、`ui.RichText`、`ui.Image`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　新增使用 new=true，避免引用已存对象。试用会发真实请求，需明确触发。密钥不进命令参数、日志或本地草稿。

**验收场景**　自定义地址未保存时拉取模型和测试，列表不新增。取消后清除密钥，保存后重新读取并选中新建的供应商。

相关功能　P01、P03

原画板　56

上游依据　[gui/admin.go#L404](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L404) · [gui/providers.go#L3081](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L3081) · [gui/providers.go#L3655](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L3655) · [gui/providers.go#L4652](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L4652) · [gui/providers.go#L4747](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L4747) · [gui/providers.go#L4952](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L4952) · [cli/providers_cli.go#L1154](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/providers_cli.go#L1154) · [cli/providers_cli.go#L1191](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/providers_cli.go#L1191)

#### P03 · P1B · 连接编辑与敏感变更

分列常规字段和请求目的地。改名、改协议地址或普通请求头先看前后差异，代理、证书和私密头单独确认。

**接口与动作**　含管理会话

- D　`GET /v1/magpie/admin/providers`
- D　`POST /v1/magpie/admin/provider/save`
- C　`magpie provider set <id> name=<name>`
- C　`magpie provider set <id> url=<url>`
- C　`magpie provider set <id> responses=<url>`
- C　`magpie provider set <id> anthropic=<url>`
- C　`magpie provider set <id> gemini=<url>`
- C　`magpie provider set <id> header.<name>=<value>`
- W　`POST /api/provider/save`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- SourceEditor　`editor.NewBuffer`、`editor.View`、`ui.TextAreaBase`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　已存地址、头、代理或证书变化会被管理接口拒绝。仅用户确认旧密钥去向后用本机 CLI 改普通项，敏感项需私有通道。

**验收场景**　更改带密钥的地址，取消时核对原地址不变。远程返回 403 后保留非敏感草稿，不自动改走高权限通道。

相关功能　P02、P04

原画板　54

上游依据　[gui/admin.go#L404](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L404) · [gui/admin.go#L468](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L468) · [gui/providers.go#L3414](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L3414) · [gui/providers.go#L3745](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L3745) · [gui/providers.go#L4061](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L4061) · [cli/providers_cli.go#L675](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/providers_cli.go#L675) · [cli/providers_cli.go#L1588](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/providers_cli.go#L1588) · [cli/providers_cli.go#L2046](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/providers_cli.go#L2046)

#### P04 · P1A · 上游 API Key 管理

按供应商列出密钥掩码、别名、启用状态、协议和权重。支持新增、批量导入、换钥、切换主用及批量删除。本机管理会话经确认才允许单项查看，默认只展示掩码。

**接口与动作**　含管理会话

- D　`GET /v1/magpie/admin/providers`
- D　`POST /v1/magpie/admin/keys/add`
- D　`POST /v1/magpie/admin/keys/import`
- D　`POST /v1/magpie/admin/keys/replace`
- D　`POST /v1/magpie/admin/keys/rename`
- D　`POST /v1/magpie/admin/keys/use`
- D　`POST /v1/magpie/admin/keys/protocol`
- D　`POST /v1/magpie/admin/keys/plan`
- D　`POST /v1/magpie/admin/keys/weight`
- D　`POST /v1/magpie/admin/keys/on`
- D　`POST /v1/magpie/admin/keys/off`
- D　`POST /v1/magpie/admin/keys/remove`
- D　`POST /v1/magpie/admin/keys/remove-many`
- C　`magpie provider key <id> -`
- W　`POST /api/provider/key`

**复用组合**

- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- FindBar　`ui.SearchField`、`ui.Autocomplete`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- SourceEditor　`editor.NewBuffer`、`editor.View`、`ui.TextAreaBase`
- ActionMenu　`ui.MenuButton`、`ui.PopoverMenuButton`、`ui.Shortcut`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- CopyAction　`mygo.Clipboard.WriteText`、`mygo.Clipboard.ReadText`

**边界与失败处理**　按供应商 ID 和密钥引用定位，禁止用掩码定位。CLI 标准输入仅用于主密钥，不能替代按引用换钥。Admin 不返回旧值，查看原值不属首版必需。

**验收场景**　批量导入含重复项时显示新增和已有数。仅替换第二把密钥，主密钥保持不变，停掉最后一把前提示影响。

相关功能　P03、P05

原画板　54, 57, 58

上游依据　[gui/admin.go#L44](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L44) · [gui/providers.go#L5249](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L5249) · [gui/providers.go#L5288](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L5288) · [gui/providers.go#L5301](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L5301) · [gui/providers.go#L5311](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L5311) · [gui/providers.go#L5322](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L5322) · [gui/providers.go#L5351](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L5351) · [cli/providers_cli.go#L725](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/providers_cli.go#L725) · [gui/providers.go#L4305](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L4305) · [gui/admin.go#L28](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L28)

#### P05 · P1B · 模型目录、发布与测试

模型表区分供应商可用、账号可用和已发布三层。详情可改显示名、推理档、视觉与协议，按账号测试并停止。

**接口与动作**　无管理会话依赖

- G　`GET /v1/magpie/accounts?provider={id}&models=full`
- D　`POST /v1/magpie/admin/provider/models`
- D　`POST /v1/magpie/admin/provider/keylisted`
- D　`POST /v1/magpie/admin/provider/accountmodels`
- D　`POST /v1/magpie/admin/provider/accountadded`
- D　`POST /v1/magpie/admin/provider/name`
- D　`POST /v1/magpie/admin/provider/efforts`
- D　`POST /v1/magpie/admin/provider/images`
- D　`POST /v1/magpie/admin/provider/test`
- D　`POST /v1/magpie/admin/provider/teststop`
- C　`magpie provider models <id> <modelIds...>`
- C　`magpie model api <provider/model> <protocol>`
- C　`magpie provider auto-include <id> <rules...>`

**复用组合**

- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- FindBar　`ui.SearchField`、`ui.Autocomplete`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- FilterStrip　`ui.TokenField`、`ui.MultiSelect`、`ui.Badge`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`

**边界与失败处理**　刷新目录与保存勾选是两个动作。全账号测试可能收费，需二次确认，以同一 run 标识停止并保留已完成结果。

**验收场景**　刷新后已发布范围未被全选。指定第二个账号测试，只出现该账号结果。停止再开始不会取消新批次。

相关功能　R01、P04、P06、AG03

原画板　55

上游依据　[gateway/accounts_list.go#L19](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/accounts_list.go#L19) · [gui/providers.go#L4337](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L4337) · [gui/providers.go#L4369](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L4369) · [gui/providers.go#L4393](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L4393) · [gui/providers.go#L4644](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L4644) · [gui/providers.go#L4670](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L4670) · [gui/providers.go#L5003](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L5003) · [cli/providers_cli.go#L1060](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/providers_cli.go#L1060) · [cli/main.go#L137](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/main.go#L137)

#### P06 · P1B · 订阅账号与自动切换

按供应商显示当前账号、别名和计划。支持切换、置顶、暂停、忘记、刷新登录以及指定客户端专用的账号。

**接口与动作**　无管理会话依赖

- C　`magpie accounts --json`
- C　`magpie accounts refresh --json`
- C　`magpie accounts switch <agent> next`
- C　`magpie accounts switch-only <agent> <mode>`
- C　`magpie accounts auto-switch <agent> <mode>`
- D　`GET /v1/magpie/admin/login/usage?agent={agent}`
- D　`POST /v1/magpie/admin/login/switch`
- D　`POST /v1/magpie/admin/login/on`
- D　`POST /v1/magpie/admin/login/off`
- D　`POST /v1/magpie/admin/login/forget`
- D　`POST /v1/magpie/admin/login/forget-many`
- D　`POST /v1/magpie/admin/provider/accountname`
- D　`POST /v1/magpie/admin/provider/arrange`
- D　`POST /v1/magpie/admin/provider/agentaccount`

**复用组合**

- MasterDetail　`ui.Split`、`ui.SplitVertical`
- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- FilterStrip　`ui.TokenField`、`ui.MultiSelect`、`ui.Badge`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- ActionMenu　`ui.MenuButton`、`ui.PopoverMenuButton`、`ui.Shortcut`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　仅对受支持的客户端显示自动切换。绑定指定账号会限制候选。切换等待客户端退出时显示待生效，勿提前改当前标记。

**验收场景**　切换两个同名账号用稳定标识区分。设置专用账号再解除，核对候选恢复。停用最后一个账号提示模型影响。

相关功能　P05、P07

上游依据　[cli/accounts_cli.go#L136](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/accounts_cli.go#L136) · [cli/accounts_cli.go#L197](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/accounts_cli.go#L197) · [cli/accounts_cli.go#L303](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/accounts_cli.go#L303) · [cli/accounts_cli.go#L1091](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/accounts_cli.go#L1091) · [gui/providers.go#L4353](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L4353) · [gui/providers.go#L4381](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L4381) · [gui/providers.go#L4404](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L4404) · [gui/providers.go#L5101](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L5101) · [gui/providers.go#L5164](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L5164)

#### P07 · P1B · OAuth 登录与重新授权

在原生向导中选择服务和账号，显示设备码与等待状态。调用系统浏览器授权，支持回调地址提交、取消及重新登录。

**接口与动作**　无管理会话依赖

- D　`POST /v1/magpie/admin/signin`
- D　`GET /v1/magpie/admin/signin/{id}`
- D　`POST /v1/magpie/admin/signin/{id}/callback`
- D　`POST /v1/magpie/admin/signin/{id}/cancel`
- X　`用系统浏览器打开服务商授权地址`
- C　`magpie accounts add <agent>`
- D　`GET /v1/magpie/admin/providers?wait=1`

**复用组合**

- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- ExternalLink　`mygo.Shell.OpenExternal`

**边界与失败处理**　密码只在服务商页面输入。回调按任务 ID 匹配，不记录回调内容。任务过期或取消后停止轮询并丢弃旧结果。

**验收场景**　启动授权后切换页面再回来仍跟踪同一任务。取消后旧回调不能改变选中账号，成功后刷新账号和模型列表。

相关功能　P06、P08

上游依据　[gui/admin.go#L47](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L47) · [gui/admin.go#L164](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L164) · [gui/providers.go#L2720](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L2720) · [gui/providers.go#L5386](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L5386) · [gui/providers.go#L5394](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L5394) · [gui/providers.go#L5398](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L5398) · [cli/main.go#L146](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/main.go#L146)

#### P08 · P1B · 额度、余额与预算

按账号展示额度窗口、重置时间、余额和历史曲线。单卡刷新与编辑预算分开，可设供应商预算、账号上限及密钥限额。

**接口与动作**　无管理会话依赖

- G　`GET /v1/magpie/quotas`
- G　`GET /v1/magpie/quotas/history?days={n}&provider={id}&user={user}`
- C　`magpie quota --json`
- C　`magpie quota refresh <provider> <account> --json`
- D　`POST /v1/magpie/admin/provider/balance`
- D　`POST /v1/magpie/admin/provider/accountcap`
- D　`POST /v1/magpie/admin/provider/windowcap`
- D　`POST /v1/magpie/admin/provider/keyspendcap`
- D　`POST /v1/magpie/admin/provider/budget`
- D　`POST /v1/magpie/admin/provider/keyownbalance`
- D　`POST /v1/magpie/admin/provider/keybalancerefill`
- D　`POST /v1/magpie/admin/provider/keyexpiring`

**复用组合**

- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- MetricsPlot　`chart.Plot`、`chart.NewLinear`、`chart.Rect`、`chart.Point`、`chart.RuleX`、`chart.Select`
- FilterStrip　`ui.TokenField`、`ui.MultiSelect`、`ui.Badge`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- BudgetField　`ui.DecimalInput`、`ui.NumberInput`、`ui.Meter`

**边界与失败处理**　区分已用比例和剩余比例，刷新失败保留旧值和时间。撤销预算明确提交空值，禁止把零金额当作撤销。

**验收场景**　模拟一个账号暂时不可读，其他卡片正常。更改日预算后核对周期、币种和数值，跨重置点分段画线。

相关功能　P07、P09

上游依据　[gateway/readonly.go#L32](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/readonly.go#L32) · [cli/quota_cli.go#L28](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/quota_cli.go#L28) · [cli/quota_cli.go#L98](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/quota_cli.go#L98) · [gui/providers.go#L4399](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L4399) · [gui/providers.go#L4409](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L4409) · [gui/providers.go#L4430](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L4430) · [gui/providers.go#L4439](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L4439) · [gui/providers.go#L4454](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L4454) · [gui/providers.go#L4814](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L4814)

#### P09 · P2 · 账号池与请求策略

按账号排列候选池，拖动优先级、调整权重、并发及会话黏性。高级区域设置重试、备用模型和允许使用的客户端。

**接口与动作**　无管理会话依赖

- D　`GET /v1/magpie/admin/providers`
- D　`POST /v1/magpie/admin/provider/arrange`
- D　`POST /v1/magpie/admin/provider/route`
- D　`POST /v1/magpie/admin/provider/affinity`
- D　`POST /v1/magpie/admin/provider/sink`
- D　`POST /v1/magpie/admin/provider/usefirst`
- D　`POST /v1/magpie/admin/provider/accountweight`
- D　`POST /v1/magpie/admin/provider/accountconcurrency`
- C　`magpie provider agents <id> <agents>`
- C　`magpie provider retries <id> count=<n>`
- C　`magpie provider fallback <id> <models...>`
- C　`magpie provider queue <id> <length> <seconds>`
- D　`POST /v1/magpie/admin/provider/onlyagents`

**复用组合**

- MasterDetail　`ui.Split`、`ui.SplitVertical`
- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- BudgetField　`ui.DecimalInput`、`ui.NumberInput`、`ui.Meter`

**边界与失败处理**　各动作独立提交，先显示改动范围。任一步失败停止后续写入，再读取实际配置，保留未应用的输入。

**验收场景**　调整顺序与权重只影响目标供应商。模拟并发字段被拒，重新读取后清楚显示哪些变更已经生效。

相关功能　P08、P10

上游依据　[gui/providers.go#L4353](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L4353) · [gui/providers.go#L4425](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L4425) · [gui/providers.go#L4489](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L4489) · [gui/providers.go#L4494](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L4494) · [gui/providers.go#L4613](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L4613) · [cli/providers_cli.go#L116](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/providers_cli.go#L116) · [cli/providers_cli.go#L191](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/providers_cli.go#L191) · [cli/providers_cli.go#L234](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/providers_cli.go#L234) · [cli/providers_cli.go#L3278](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/providers_cli.go#L3278) · [gui/providers.go#L4387](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/providers.go#L4387)

#### P10 · P2 · 模型计价与参考价格

从模型详情和费用异常项进入，查看当前价格及来源，按模型设置价格、跟随参照模型或清除覆盖。

**接口与动作**　仅管理会话

- W　`GET /api/model-price?model={model}`
- W　`GET /api/model-price/models`
- W　`POST /api/model-price`

**复用组合**

- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- BudgetField　`ui.DecimalInput`、`ui.NumberInput`、`ui.Meter`

**边界与失败处理**　明确区分 price 与 like。清空自定义价格可能一并取消参照。只改上游允许的口径，原始账本费用与本地估算分列。

**验收场景**　保存后重读该模型定价。手工对比历史请求的记账费用，不擅自将历史重估为新价格。

相关功能　P09、U03

上游依据　[gui/modelprice.go#L76](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/modelprice.go#L76) · [gui/modelprice.go#L100](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/modelprice.go#L100)

### 网关

#### G01 · P1B · 运行状态与故障恢复

顶栏显示正在服务的地址、角色、版本和进程。下方展示并发请求，提供暂停、恢复、重启和旧实例接管入口。

**接口与动作**　含管理会话

- C　`magpie status --json`
- C　`magpie status --addr <host:port> --json`
- G　`GET /v1/magpie/concurrency`
- W　`GET /api/settings`
- W　`POST /api/gateway/pause`
- W　`POST /api/gateway/restart`
- W　`POST /api/gateway/take-over`

**复用组合**

- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- ActionMenu　`ui.MenuButton`、`ui.PopoverMenuButton`、`ui.Shortcut`

**边界与失败处理**　暂停会断开已接管客户端，只对支持暂停的桌面宿主开放。不能确认端口归属时只诊断，不自动接管。

**验收场景**　模拟网关未启动、其他程序占用和旧实例占用，分别显示原因。恢复后重新核对原客户端与实际监听地址。

相关功能　G02

原画板　63

上游依据　[cli/status_cli.go#L13](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/status_cli.go#L13) · [cli/status_cli.go#L29](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/status_cli.go#L29) · [gateway/readonly.go#L45](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/readonly.go#L45) · [gui/api.go#L2385](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L2385) · [gui/gatewaypause.go#L20](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/gatewaypause.go#L20) · [gui/gatewaypause.go#L235](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/gatewaypause.go#L235) · [gui/gateway_takeover.go#L24](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/gateway_takeover.go#L24) · [gui/gateway_takeover.go#L54](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/gateway_takeover.go#L54)

#### G02 · P1B · 设备接入与配置生成

可用已有密钥或加入密码连接网关，再生成配置。按当前密钥展示模型和限额，预览目标设备的文件路径与内容。

**接口与动作**　无管理会话依赖

- G　`GET /v1/magpie/join`
- G　`POST /v1/magpie/join`
- G　`GET /v1/magpie/me`
- G　`GET /v1/magpie/limit`
- G　`POST /v1/magpie/agent-config`
- C　`magpie agent config <agent> --gateway <url> --key-env <name> --model <model> --json`
- N　`复制选中的配置片段`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- ReadPane　`markdown.View`、`ui.RichText`、`ui.Image`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- CopyAction　`mygo.Clipboard.WriteText`、`mygo.Clipboard.ReadText`

**边界与失败处理**　加入成功产生独立网关密钥，不含管理权。配置优先引用环境变量，远端生成要求合格密钥，受限时只给接入信息。检测到换钥、重命名、停用或移除时撤销旧预览，拒绝过期回包。

**验收场景**　关闭加入时仍能验证已有密钥。只读密钥不列可用模型。生成 Codex 配置后本机实际配置文件保持原样。仅余额变化不重取密钥，异窗轮换后旧片段不可复制。

相关功能　G01、G03

原画板　63, 68

上游依据　[gateway/join.go#L29](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/join.go#L29) · [gateway/join.go#L140](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/join.go#L140) · [gateway/join.go#L173](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/join.go#L173) · [gateway/key_page.go#L24](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/key_page.go#L24) · [gateway/key_page.go#L61](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/key_page.go#L61) · [gateway/key_page.go#L103](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/key_page.go#L103) · [gateway/readonly.go#L44](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/readonly.go#L44) · [gateway/agent_config.go#L17](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/agent_config.go#L17) · [gateway/agent_config.go#L57](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/agent_config.go#L57) · [cli/agent_config_cli.go#L16](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/agent_config_cli.go#L16) · [gui/assets/plugins/gateway/keys.js#L64](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/assets/plugins/gateway/keys.js#L64) · [gui/assets/plugins/gateway/keys.js#L150](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/assets/plugins/gateway/keys.js#L150) · [gui/tests/gateway-connect-moved.test.cjs#L46](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/tests/gateway-connect-moved.test.cjs#L46)

#### G03 · P1A · 下游 Key 列表与轮换

按名称、状态和分组筛选网关密钥。行菜单可创建、重命名、排序、暂停、轮换或撤销，单独展示新密钥。已有密钥的显式复制仅在获授权的本机管理会话开放，独立于日常管理。

**接口与动作**　含管理会话

- D　`GET /v1/magpie/admin/gateway-keys`
- D　`POST /v1/magpie/admin/gateway-keys/add-key`
- D　`POST /v1/magpie/admin/gateway-keys/rename-key`
- D　`POST /v1/magpie/admin/gateway-keys/move-key`
- D　`POST /v1/magpie/admin/gateway-keys/on-key`
- D　`POST /v1/magpie/admin/gateway-keys/off-key`
- D　`POST /v1/magpie/admin/gateway-keys/rotate-key`
- D　`POST /v1/magpie/admin/gateway-keys/remove-key`
- C　`magpie gateway-key list`
- W　`POST /api/caller-keys/copy-key`

**复用组合**

- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- FindBar　`ui.SearchField`、`ui.Autocomplete`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- FilterStrip　`ui.TokenField`、`ui.MultiSelect`、`ui.Badge`
- ActionMenu　`ui.MenuButton`、`ui.PopoverMenuButton`、`ui.Shortcut`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- CopyAction　`mygo.Clipboard.WriteText`、`mygo.Clipboard.ReadText`

**边界与失败处理**　管理接口不回显旧密钥，创建与轮换结果只展示一次。若响应丢失先重读列表核对，不自动重试写入。

**验收场景**　新建成功后刷新仅见掩码。轮换前提示旧值失效，取消无变化。操作其他受保护密钥时准确显示拒绝原因。

相关功能　G02、G04

原画板　69, 71

上游依据　[gui/admin.go#L50](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L50) · [gui/admin.go#L89](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L89) · [gui/admin.go#L187](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L187) · [gui/caller_keys.go#L103](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/caller_keys.go#L103) · [gui/caller_keys.go#L398](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/caller_keys.go#L398) · [access/access.go#L817](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/access/access.go#L817) · [access/access.go#L1086](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/access/access.go#L1086) · [cli/gateway_keys_cli.go#L171](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/gateway_keys_cli.go#L171) · [gui/assets/plugins/gateway/keys.js#L64](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/assets/plugins/gateway/keys.js#L64) · [gui/assets/plugins/gateway/keys.js#L150](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/assets/plugins/gateway/keys.js#L150) · [gui/tests/gateway-connect-moved.test.cjs#L46](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/tests/gateway-connect-moved.test.cjs#L46) · [access/access.go#L1104](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/access/access.go#L1104) · [gui/caller_keys.go#L405](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/caller_keys.go#L405) · [gui/admin.go#L28](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L28)

#### G04 · P1A · 模型、账号与工具授权

分栏配置模型范围、模型别名、允许或排除的账号和 MCP 工具。高级项调整推理档上下限、请求档位与路由偏好。单独显示该 Key 的脱敏策略。

**接口与动作**　无管理会话依赖

- D　`GET /v1/magpie/admin/gateway-keys/models`
- D　`GET /v1/magpie/admin/gateway-keys/mcp`
- D　`POST /v1/magpie/admin/gateway-keys/models-key`
- D　`POST /v1/magpie/admin/gateway-keys/aliases-key`
- D　`POST /v1/magpie/admin/gateway-keys/accounts-key`
- D　`POST /v1/magpie/admin/gateway-keys/mcp-key`
- D　`POST /v1/magpie/admin/gateway-keys/quotas-key`
- D　`POST /v1/magpie/admin/gateway-keys/kinds-key`
- D　`POST /v1/magpie/admin/gateway-keys/tier-key`
- D　`POST /v1/magpie/admin/gateway-keys/efforts-key`
- D　`POST /v1/magpie/admin/gateway-keys/routing-key`
- D　`POST /v1/magpie/admin/gateway-keys/access-key`
- D　`POST /v1/magpie/admin/gateway-keys/redact-key`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- ResourceTree　`ui.OutlineTable`、`ui.NewSet`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- FindBar　`ui.SearchField`、`ui.Autocomplete`
- FilterStrip　`ui.TokenField`、`ui.MultiSelect`、`ui.Badge`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　明确区分全部、无模型和只读，模型与工具权限独立。组内密钥不能直接转只读，切换前提示会清除的授权。

**验收场景**　创建仅允许指定工具的密钥，确认未授予模型。再限制到一个账号组，重新进入后排除规则和别名应一致。

相关功能　G03、G05

原画板　70

上游依据　[gui/admin.go#L51](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L51) · [gui/admin.go#L91](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L91) · [gui/caller_keys.go#L162](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/caller_keys.go#L162) · [gui/caller_keys.go#L379](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/caller_keys.go#L379) · [access/access.go#L904](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/access/access.go#L904) · [access/access.go#L925](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/access/access.go#L925) · [access/access.go#L965](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/access/access.go#L965) · [access/access.go#L998](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/access/access.go#L998) · [cli/main.go#L204](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/main.go#L204) · [access/access.go#L983](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/access/access.go#L983)

#### G05 · P1A · 密钥预算、并发与会话上限

按周期列出多条金额或 Token 限额，支持按模型计算或跟随账号窗口。另设并发、排队方式、会话数和 Skydive 时长。

**接口与动作**　无管理会话依赖

- D　`GET /v1/magpie/admin/gateway-keys`
- D　`GET /v1/magpie/admin/gateway-keys/account-windows`
- D　`POST /v1/magpie/admin/gateway-keys/limit-key`
- D　`POST /v1/magpie/admin/gateway-keys/reset-limit-key`
- D　`POST /v1/magpie/admin/gateway-keys/concurrency-key`
- D　`POST /v1/magpie/admin/gateway-keys/sessions-key`
- D　`POST /v1/magpie/admin/gateway-keys/skydive-key`
- C　`magpie gateway-key limit <id> list`

**复用组合**

- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- BudgetField　`ui.DecimalInput`、`ui.NumberInput`、`ui.Meter`

**边界与失败处理**　重置计数与删除限制是两种操作。提交前核对目标窗口、时区和缓存读取口径，窗口不可读时保留现有设置。

**验收场景**　同时设置日金额和月 Token 限额，仅重置其中一项，另一项保持不变。重开后核对并发上限及排队选择。

相关功能　G04、G06

原画板　69, 72

上游依据　[gui/admin.go#L52](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L52) · [gui/admin.go#L90](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L90) · [gui/caller_keys.go#L149](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/caller_keys.go#L149) · [access/access.go#L835](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/access/access.go#L835) · [access/access.go#L882](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/access/access.go#L882) · [access/access.go#L947](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/access/access.go#L947) · [cli/gateway_keys_cli.go#L240](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/gateway_keys_cli.go#L240)

#### G06 · P2 · 账号组与密钥组

账号组选取上游账号并保存为可引用的集合。密钥组管理下游成员及共享策略，右栏分列受影响的密钥和独立计数。

**接口与动作**　无管理会话依赖

- D　`GET /v1/magpie/admin/account-groups`
- D　`POST /v1/magpie/admin/account-groups/save`
- D　`POST /v1/magpie/admin/account-groups/remove`
- D　`GET /v1/magpie/admin/gateway-keys`
- D　`POST /v1/magpie/admin/gateway-keys/group-key`
- D　`POST /v1/magpie/admin/gateway-keys/accounts-key`
- G　`GET /v1/magpie/accounts`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- MasterDetail　`ui.Split`、`ui.SplitVertical`
- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　两个组分别维护。改变共享策略前列出所有关联成员，组中含其他受保护密钥时可能整组拒绝，回读后再确认。

**验收场景**　创建账号组并授权两把密钥，再让它们加入同一密钥组。验证共享模型变化一致、已用额度仍各自统计。

相关功能　G05、G07

上游依据　[gui/admin.go#L55](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L55) · [gui/admin.go#L203](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L203) · [gui/caller_keys.go#L463](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/caller_keys.go#L463) · [gui/caller_keys.go#L472](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/caller_keys.go#L472) · [access/access.go#L925](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/access/access.go#L925) · [access/access.go#L1106](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/access/access.go#L1106) · [cli/main.go#L214](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/main.go#L214)

#### G07 · P2 · 管理授权、临时密钥与 OIDC

授权向导分开管理、资源库、记忆和用量权限。展示本机与远程范围，另有临时签发、到期时间和持续集成规则。

**接口与动作**　无管理会话依赖

- C　`magpie gateway-key list`
- C　`magpie gateway-key add <name>`
- C　`magpie gateway-key admin <id> <scope>`
- C　`magpie gateway-key library <id> <scope>`
- C　`magpie gateway-key memory <id> <mode>`
- C　`magpie gateway-key usage <id> <mode>`
- C　`magpie gateway-key issue --ttl <duration> --from <id> --json`
- D　`POST /v1/magpie/admin/gateway-keys/issuer-key`
- C　`magpie gateway-key oidc list`
- C　`magpie gateway-key oidc add --key <id> --repo <owner/name> --ref <ref> --ttl <duration>`
- C　`magpie gateway-key oidc remove <ruleId>`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`

**边界与失败处理**　先由用户确认本机专用密钥 ID，再单独授权。管理接口不能自行提权，临时、默认共享、浏览器及只读密钥不能获管理权。

**验收场景**　普通密钥调用管理接口应被拒绝。授予 local 后仅本机生效，资源库仍需另授权。撤销后立即停止管理写入。

相关功能　G06、G08

上游依据　[gateway/admin.go#L63](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/admin.go#L63) · [gui/admin.go#L87](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L87) · [access/access.go#L1020](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/access/access.go#L1020) · [cli/gateway_keys_cli.go#L162](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/gateway_keys_cli.go#L162) · [cli/gateway_keys_cli.go#L218](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/gateway_keys_cli.go#L218) · [cli/gateway_keys_cli.go#L1453](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/gateway_keys_cli.go#L1453) · [cli/gateway_keys_cli.go#L1494](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/gateway_keys_cli.go#L1494) · [cli/gateway_keys_cli.go#L1536](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/gateway_keys_cli.go#L1536) · [cli/gateway_keys_cli.go#L1575](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/gateway_keys_cli.go#L1575) · [cli/gateway_keys_cli.go#L1646](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/gateway_keys_cli.go#L1646) · [cli/gateway_keys_cli.go#L1754](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/gateway_keys_cli.go#L1754)

#### G08 · P2 · 监听、共享和浏览器访问

监听端口、局域网、本机强制密钥、允许地址、隧道、加入密码和网关模式。设置页共用此编辑器。浏览器访问仅展示原宿主开通指引。

**接口与动作**　含管理会话

- C　`magpie status --json`
- C　`magpie lan`
- C　`magpie lan on`
- C　`magpie lan off`
- C　`magpie lan localkey on`
- C　`magpie lan localkey off`
- C　`magpie lan tunnels on`
- C　`magpie lan tunnels off`
- W　`GET /api/settings`
- W　`POST /api/settings/port`
- W　`POST /api/settings/allowips`
- W　`POST /api/settings/join`
- W　`POST /api/settings/gateway-mode`
- X　`原桌面端启用本机浏览器访问`
- C　`magpie lan <on或off>`
- W　`POST /api/settings/lan`
- W　`POST /api/settings/tunnels`
- W　`POST /api/settings/cors`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- FilterStrip　`ui.TokenField`、`ui.MultiSelect`、`ui.Badge`

**边界与失败处理**　浏览器访问开关仅桌面宿主提供。端口和本机密钥变化会影响已接管客户端，环境变量覆盖时显示实际生效地址。

**验收场景**　拒绝把当前连接排除在允许列表之外。变更端口后重新发现网关，未能同步的客户端单列并提示重新连接。

相关功能　G07、G09

原画板　77

上游依据　[cli/lan_cli.go#L15](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/lan_cli.go#L15) · [cli/lan_cli.go#L80](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/lan_cli.go#L80) · [cli/lan_cli.go#L105](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/lan_cli.go#L105) · [gui/api.go#L2377](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L2377) · [gui/api.go#L4016](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L4016) · [gui/api.go#L4049](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L4049) · [gui/join.go#L17](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/join.go#L17) · [gui/apppage.go#L298](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/apppage.go#L298) · [gui/gatewaymode.go#L91](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/gatewaymode.go#L91) · [gui/api.go#L3927](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L3927) · [cli/main.go#L191](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/main.go#L191)

#### G09 · P3 · HTTPS 与客户端证书

分栏显示服务证书、受信状态与设备列表。支持导入或移除服务证书、导出 CA、开启双向认证及签发或吊销设备证书。

**接口与动作**　含管理会话

- C　`magpie https`
- C　`magpie https on`
- C　`magpie https off`
- C　`magpie https trust`
- C　`magpie https untrust`
- C　`magpie https import <cert.pem> <key.pem>`
- C　`magpie https remove`
- C　`magpie https ca --out <folder>`
- C　`magpie mtls list`
- C　`magpie mtls on`
- C　`magpie mtls off`
- C　`magpie mtls issue <device> --out <folder>`
- C　`magpie mtls revoke <device>`
- W　`GET /api/settings/https`
- W　`POST /api/settings/https`
- W　`POST /api/settings/https/import`
- W　`POST /api/settings/mtls`
- W　`POST /api/settings/mtls/issue`
- W　`POST /api/settings/mtls/revoke`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- FileTransfer　`mygo.Dialog.Open`、`mygo.Dialog.Save`

**边界与失败处理**　仅在目标主机操作。信任根证书、撤销信任和同名重签都须说明影响并单独确认。界面只显示路径与指纹。

**验收场景**　同名设备再次签发前提示旧证书将失效。用户拒绝系统信任操作时保留现状，日志和错误提示均不含私钥。

相关功能　G08、H02

上游依据　[cli/https_cli.go#L15](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/https_cli.go#L15) · [cli/https_cli.go#L23](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/https_cli.go#L23) · [cli/https_cli.go#L31](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/https_cli.go#L31) · [cli/https_cli.go#L95](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/https_cli.go#L95) · [cli/mtls_cli.go#L17](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/mtls_cli.go#L17) · [cli/mtls_cli.go#L25](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/mtls_cli.go#L25) · [cli/mtls_cli.go#L33](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/mtls_cli.go#L33) · [gui/https.go#L71](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/https.go#L71) · [gui/mtls.go#L58](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/mtls.go#L58) · [cli/main.go#L189](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/main.go#L189)

### 路由组

#### R01 · P1B · 路由组与成员切换

按启用与隐藏状态展示路由组和候选模型，提供置顶、排序、切换成员、自动发现和手动恢复显示。

**接口与动作**　含管理会话

- D　`GET /v1/magpie/admin/routing-groups`
- D　`GET /v1/magpie/admin/routing-groups/<id>`
- D　`POST /v1/magpie/admin/routing-groups/switch`
- D　`POST /v1/magpie/admin/routing-groups/pick`
- D　`POST /v1/magpie/admin/routing-groups/arrange`
- D　`POST /v1/magpie/admin/routing-groups/refind`
- D　`POST /v1/magpie/admin/routing-groups/show`
- W　`POST /api/groups/pin`
- W　`POST /api/groups/first`
- W　`POST /api/groups/found`
- W　`POST /api/groups/ofone`
- W　`POST /api/groups/skip`
- W　`GET /api/groups`

**复用组合**

- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- MasterDetail　`ui.Split`、`ui.SplitVertical`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- ActionMenu　`ui.MenuButton`、`ui.PopoverMenuButton`、`ui.Shortcut`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　管理接口在本机也需要管理员密钥。分清列表置顶、组顺序和首选成员，自动发现变更前列出受影响的 Agent。首版以查看和沿用现有组为主，写入按需展开。

**验收场景**　给组置顶后首选模型保持不变，手动策略切换成员后回读确认。管理员权限失效时停止提交并保留筛选。

相关功能　Z07、P05、R02

原画板　16, 59, 93

上游依据　[gui/admin.go#L41](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L41) · [gui/admin.go#L70](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L70) · [gui/admin.go#L154](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L154) · [gateway/admin.go#L63](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/admin.go#L63) · [gui/groups.go#L23](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/groups.go#L23) · [gui/groups.go#L1019](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/groups.go#L1019) · [gui/groups.go#L1037](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/groups.go#L1037) · [gui/groups.go#L907](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/groups.go#L907) · [gui/groups.go#L1022](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/groups.go#L1022) · [gui/groups.go#L1041](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/groups.go#L1041)

#### R02 · P2 · 编辑成员与会话保持

新建、复制、重命名和删除组。用有序列表编辑策略、会话保持、改道和全局默认值，保存前展示受影响的绑定。

**接口与动作**　无管理会话依赖

- D　`GET /v1/magpie/admin/routing-groups/<id>`
- D　`POST /v1/magpie/admin/routing-groups/create`
- D　`POST /v1/magpie/admin/routing-groups/update`
- D　`POST /v1/magpie/admin/routing-groups/copy`
- D　`POST /v1/magpie/admin/routing-groups/delete`
- C　`magpie group set <id> stays=session`
- D　`POST /v1/magpie/admin/routing-groups/defaults`

**复用组合**

- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- BudgetField　`ui.DecimalInput`、`ui.NumberInput`、`ui.Meter`

**边界与失败处理**　更新仅合并顶层字段，成员和规则数组整段替换。提交前重读并比较，出现冲突保留草稿，避免用整组保存强制覆盖。

**验收场景**　两窗口分别调顺序并改策略，后提交者得到冲突提示。另测重名创建、目标已删除、重命名后的 Agent 绑定。

相关功能　R01、R03

原画板　17, 60, 94

上游依据　[gui/admin.go#L302](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L302) · [gui/admin.go#L365](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L365) · [gui/groups.go#L977](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/groups.go#L977) · [gui/groups.go#L998](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/groups.go#L998) · [provider/group.go#L58](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/provider/group.go#L58) · [provider/group.go#L251](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/provider/group.go#L251) · [provider/group.go#L2899](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/provider/group.go#L2899) · [cli/groups_cli.go#L634](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/groups_cli.go#L634) · [gui/groups.go#L1029](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/groups.go#L1029)

#### R03 · P2 · 规则编排与试跑

按优先级编辑匹配条件、目标模型和权重，可新增、移除、移动规则，输入样例试跑并用历史请求回放比较。

**接口与动作**　含管理会话

- D　`POST /v1/magpie/admin/routing-groups/update`
- W　`POST /api/groups/patterns`
- W　`POST /api/groups/plan`
- W　`POST /api/groups/replay`
- C　`magpie group rule add <group> use=<model> tokens=<n>`
- C　`magpie group rule rm <group> <n>`
- C　`magpie group rule mv <group> <n> <to>`

**复用组合**

- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- SourceEditor　`editor.NewBuffer`、`editor.View`、`ui.TextAreaBase`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ReadPane　`markdown.View`、`ui.RichText`、`ui.Image`
- BudgetField　`ui.DecimalInput`、`ui.NumberInput`、`ui.Meter`

**边界与失败处理**　命令行规则编号从一开始，编辑前校验当前顺序。试跑不发模型请求，历史缺少关键词或意图时须标为未知。

**验收场景**　调换两条重叠规则后检查命中项改变，回放显示样本时段和无法判断数。取消草稿后已保存组保持不变。

相关功能　R02、R04

上游依据　[gui/group_draft.go#L143](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/group_draft.go#L143) · [gui/group_draft.go#L172](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/group_draft.go#L172) · [gui/group_draft.go#L226](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/group_draft.go#L226) · [gateway/replay.go#L3](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/replay.go#L3) · [gateway/replay.go#L28](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/replay.go#L28) · [gui/admin.go#L374](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L374) · [cli/groups_rules_cli.go#L161](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/groups_rules_cli.go#L161) · [provider/group.go#L441](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/provider/group.go#L441)

#### R04 · P2 · 组用量、节省与版本恢复

查看组内模型分摊、节省估算及单笔依据。历史页并排显示选中版本与现有配置，确认后恢复并刷新成员。

**接口与动作**　仅管理会话

- W　`GET /api/usage/groups`
- W　`GET /api/groups/savings`
- W　`GET /api/groups/saved`
- W　`GET /api/groups/saved/proof`
- W　`POST /api/groups/history`
- W　`POST /api/groups/restore`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- MetricsPlot　`chart.Plot`、`chart.NewLinear`、`chart.Rect`、`chart.Point`、`chart.RuleX`、`chart.Select`
- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　节省额标出比较基准，缺价格时不当作零成本。版本列表以服务器留存为准，恢复前检查当前组和绑定变化。

**验收场景**　无价格的模型保留调用量。恢复旧版后确认成员顺序与选中记录一致，恢复前的配置仍能从历史找到。

相关功能　R03、R05

上游依据　[gui/group_tokens.go#L564](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/group_tokens.go#L564) · [gui/group_savings.go#L474](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/group_savings.go#L474) · [gui/groups.go#L950](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/groups.go#L950) · [gui/groups.go#L964](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/groups.go#L964) · [gui/groups.go#L1033](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/groups.go#L1033) · [provider/grouphistory.go#L42](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/provider/grouphistory.go#L42)

#### R05 · P3 · 路由组库、生成与分享

浏览模板和社区组，按需求生成草稿，预览本地模型映射后导入。分别提供复制分享文本、公开发布和撤回入口。

**接口与动作**　含管理会话

- D　`POST /v1/magpie/admin/routing-groups/template`
- W　`GET /api/groups/draft`
- W　`POST /api/groups/draft`
- W　`POST /api/groups/community`
- W　`POST /api/groups/preview`
- W　`POST /api/groups/import`
- D　`POST /v1/magpie/admin/routing-groups/share`
- W　`POST /api/groups/publish`
- W　`POST /api/groups/unpublish`
- D　`POST /v1/magpie/admin/routing-groups/import`

**复用组合**

- CardGrid　`ui.Column`、`style.Tracks`、`style.RepeatAutoFit`、`style.Fr`
- FindBar　`ui.SearchField`、`ui.Autocomplete`
- SourceEditor　`editor.NewBuffer`、`editor.View`、`ui.TextAreaBase`
- ReadPane　`markdown.View`、`ui.RichText`、`ui.Image`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`

**边界与失败处理**　生成草稿前说明所用模型与可能费用。导入前展示未匹配项，公开发布另行确认，社区不可达时保留本地草稿。

**验收场景**　导入含未知模型的模板时先核对映射，取消后组列表不变。复制分享文本不访问发布接口，发布后可撤回。

相关功能　R04、T01

原画板　18, 61, 95

上游依据　[gui/group_draft.go#L90](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/group_draft.go#L90) · [gui/group_draft.go#L126](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/group_draft.go#L126) · [gui/groups_share.go#L110](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/groups_share.go#L110) · [gui/groups_share.go#L174](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/groups_share.go#L174) · [gui/groups_share.go#L211](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/groups_share.go#L211) · [gui/groups_share.go#L240](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/groups_share.go#L240) · [gui/admin.go#L70](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/admin.go#L70) · [gui/groups.go#L1014](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/groups.go#L1014)

### 脱敏

#### F01 · P1B · 隐私开关与生效范围

分区展示脱敏总开关、敏感类型、个人信息、图片处理和正文显示，逐项查看各 Agent 与供应商的生效范围。

**接口与动作**　含管理会话

- C　`magpie settings get <key> --json`
- C　`magpie settings set <key> <value>`
- W　`GET /api/settings`
- W　`POST /api/settings/agent-redact`
- W　`POST /api/settings/redact-route`

**复用组合**

- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`

**边界与失败处理**　按键保存配置，禁止用残缺表单覆盖整站设置。放行原文时核对接收供应商，敏感词不经过命令行参数。

**验收场景**　只关闭图片脱敏后其他配置不变。单独改一个 Agent 时其余保持原值，未知供应商不能创建放行规则。

相关功能　F02

原画板　64, 79

上游依据　[cli/settings_cli.go#L16](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/settings_cli.go#L16) · [cli/settings_cli.go#L132](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/settings_cli.go#L132) · [settingsapi/settingsapi.go#L43](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/settingsapi/settingsapi.go#L43) · [settingsapi/settingsapi.go#L118](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/settingsapi/settingsapi.go#L118) · [gui/api.go#L2385](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L2385) · [gui/api.go#L3057](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L3057) · [gui/api.go#L3224](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L3224)

#### F02 · P2 · 自定义规则、词表与例外

用表格维护前缀和正则规则、命中动作、词表和例外。分开提供整套脱敏配置导入、复制和单独词表导出。

**接口与动作**　仅管理会话

- W　`GET /api/settings`
- W　`POST /api/settings/redact-rule`
- W　`POST /api/settings/redact-rules`
- W　`POST /api/settings/redact-actions`
- W　`POST /api/settings/redact-allow`
- W　`POST /api/masking/import`
- W　`POST /api/masking/words/export`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- SourceEditor　`editor.NewBuffer`、`editor.View`、`ui.TextAreaBase`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- FileTransfer　`mygo.Dialog.Open`、`mygo.Dialog.Save`

**边界与失败处理**　单条修改携带位置和旧值。导入会替换全部脱敏配置，提交前重读并比较指纹。导出会在服务端下载目录写入明文。

**验收场景**　测试冲突编辑、无效正则及超限词表，失败后保留草稿。导入预览能看出将被移除的旧值，取消时不写入。

相关功能　F01、F03

原画板　11, 65, 66, 80, 81

上游依据　[gui/api.go#L4062](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L4062) · [gui/api.go#L4081](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L4081) · [gui/api.go#L4106](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L4106) · [gui/api.go#L4123](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L4123) · [gui/api.go#L5534](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L5534) · [redact/rules.go#L17](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/redact/rules.go#L17) · [gui/masking.go#L222](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/masking.go#L222) · [gui/masking.go#L243](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/masking.go#L243) · [masking/set.go#L209](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/masking/set.go#L209) · [gui/api.go#L1281](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L1281)

#### F03 · P2 · 文本试验与识别模型

样本与脱敏结果双栏对照，标示模拟运行和截断。可选识别模型、阈值及支持的计算设备，下载、迁移或移除模型。

**接口与动作**　仅管理会话

- W　`POST /api/masking/preview`
- W　`GET /api/privacy-model`
- W　`POST /api/privacy-model`

**复用组合**

- MasterDetail　`ui.Split`、`ui.SplitVertical`
- SourceEditor　`editor.NewBuffer`、`editor.View`、`ui.TextAreaBase`
- ReadPane　`markdown.View`、`ui.RichText`、`ui.Image`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　预览按已生效配置处理前 64 KiB，可能触发模型下载。样本不写日志或本地历史，移除前列出所波及的全部模型。

**验收场景**　关闭脱敏后试验仍显示模拟标记，超长样本明确标出处理上限。下载中断可重查状态，取消移除不影响原模型。

相关功能　F02、F04

原画板　67, 82

上游依据　[gui/masking.go#L21](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/masking.go#L21) · [gui/masking.go#L291](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/masking.go#L291) · [masking/masking.go#L124](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/masking/masking.go#L124) · [masking/masking.go#L639](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/masking/masking.go#L639) · [gui/privacymodel.go#L70](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/privacymodel.go#L70) · [gui/privacymodel.go#L141](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/privacymodel.go#L141)

#### F04 · P2 · 脱敏记录与筛选

按天数汇总命中情况，按类型、来源和拦截状态筛选历史，支持关键词查找和逐页展开。清空历史放在独立菜单。

**接口与动作**　仅管理会话

- W　`GET /api/masking/summary`
- W　`GET /api/masking/seen`
- W　`GET /api/masking/records`
- W　`GET /api/masking/record`
- W　`POST /api/masking/clear`

**复用组合**

- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- FindBar　`ui.SearchField`、`ui.Autocomplete`
- FilterStrip　`ui.TokenField`、`ui.MultiSelect`、`ui.Badge`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- ActionMenu　`ui.MenuButton`、`ui.PopoverMenuButton`、`ui.Shortcut`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- PeriodPicker　`ui.DateRangeInput`、`ui.RangeCalendar`、`ui.Segmented`

**边界与失败处理**　分页游标保留原始字符串。记录受时间和容量双重限制，空页不等于从未命中。清空针对全部历史，需二次确认。

**验收场景**　翻过多页后无重行或跳行，切换筛选后重置游标。筛选中清空仍明确提示全量范围，取消时保留所有记录。

相关功能　F03、F05

原画板　10, 84

上游依据　[gui/masking.go#L30](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/masking.go#L30) · [gui/masking.go#L187](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/masking.go#L187) · [gui/masking.go#L327](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/masking.go#L327) · [gui/masking.go#L342](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/masking.go#L342) · [gui/masking.go#L389](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/masking.go#L389) · [gui/masking.go#L421](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/masking.go#L421) · [maskrec/maskrec.go#L37](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/maskrec/maskrec.go#L37)

#### F05 · P3 · 单次脱敏与原文核对

从单条记录查看实际发送内容与占位符，用户明确请求后按需揭示可恢复值，核对后可将单个值加入放行名单。

**接口与动作**　仅管理会话

- W　`GET /api/masking/value`
- W　`GET /api/masking/sent`
- W　`POST /api/masking/values`
- W　`POST /api/masking/allow`

**复用组合**

- MasterDetail　`ui.Split`、`ui.SplitVertical`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- ReadPane　`markdown.View`、`ui.RichText`、`ui.Image`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　原值仅在进程仍保有映射时可看。关闭正文显示、映射失效或重启后只显示可用元数据，离页清除已揭示内容。无可靠关联键时不按时间猜测请求。

**验收场景**　重启后旧记录仍能展开，原值不可用时禁止放行。当前记录只揭示选中项，返回列表后原文不残留。

相关功能　F04、F06

原画板　9, 85

上游依据　[gui/masking.go#L58](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/masking.go#L58) · [gui/masking.go#L187](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/masking.go#L187) · [gui/masking.go#L258](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/masking.go#L258) · [gui/masking.go#L431](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/masking.go#L431) · [gui/masking.go#L445](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/masking.go#L445) · [gui/masking.go#L459](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/masking.go#L459) · [maskrec/maskrec.go#L5](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/maskrec/maskrec.go#L5)

#### F06 · P2 · 图片识别与本机 OCR

列出正在使用的读取器、系统能力、本地模型与大小，提供启用、切换、下载、取消和移除。设置中复用同一面板。

**接口与动作**　仅管理会话

- W　`GET /api/image-reader`
- W　`POST /api/image-reader`

**复用组合**

- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　按操作 on、off、pick、download、cancel、remove 区分。模型下载完成与实际读取器生效分开确认，未就绪时明确风险。

**验收场景**　取消下载后状态能恢复。删除本地模型后核对系统回退可用性，禁止默认为已保护。

相关功能　F05、Z11

上游依据　[gui/imagereader.go#L15](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/imagereader.go#L15) · [gui/imagereader.go#L54](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/imagereader.go#L54) · [gui/imagereader.go#L72](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/imagereader.go#L72)

### 插件

#### J01 · P1B · 内置模块与预设

按模块显示开关及影响的菜单和数据源，展开查看配置来源。预览 Essentials 与全开预设会修改的模块。

**接口与动作**　含管理会话

- C　`magpie plugin builtin`
- C　`magpie plugin builtin <on/off> <id>`
- C　`magpie plugin preset <essentials/all>`
- C　`magpie plugin dump --json`
- W　`GET /api/plugins/builtin`
- W　`POST /api/plugins/builtin`

**复用组合**

- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　不能依据 CLI 人类可读文本推断权限。先区分内置关闭、当前模式隐藏与服务不支持，再决定能否启用。

**验收场景**　关闭会话后不会清空历史，原链接显示模块状态，重开刷新。

相关功能　J02

原画板　90

上游依据　[cli/plugins_cli.go#L42](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/plugins_cli.go#L42) · [gui/builtins.go#L157](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/builtins.go#L157)

#### J02 · P2 · 已安装与更新

按来源和版本列出社区插件、自动更新策略、差异和剩余文件。批量操作逐个返回。

**接口与动作**　含管理会话

- C　`magpie plugin list --json`
- C　`magpie plugin on <name>`
- C　`magpie plugin off <name>`
- C　`magpie plugin rm <name>`
- C　`magpie plugin update`
- W　`GET /api/plugins`
- W　`GET /api/plugins/updates`
- W　`GET /api/plugins/changes`
- W　`POST /api/plugins/upgrade`
- W　`POST /api/plugins/autoupdate`
- W　`POST /api/plugins/remove`

**复用组合**

- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　CLI update 是批量更新。单项升级只走支持的动作。更新完成重算受影响的供应商、模型及资源类型。

**验收场景**　只升级一项时不触发全量更新。部分失败单独列出。

相关功能　J01、J03

原画板　91

上游依据　[cli/plugins_cli.go#L30](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/plugins_cli.go#L30) · [gui/plugins.go#L843](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/plugins.go#L843) · [gui/plugins.go#L1139](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/plugins.go#L1139)

#### J03 · P2 · 发现、安装与检查

推荐、搜索、Git 和 npm 来源共用详情页。展示包名、版本、来源、检查警告和安装进度。

**接口与动作**　含管理会话

- W　`GET /api/plugins/market`
- W　`GET /api/plugins/search`
- W　`GET /api/plugins/listings`
- W　`GET /api/plugins/git`
- W　`GET /api/plugins/npm`
- W　`POST /api/plugins/check`
- W　`POST /api/plugins/add`
- W　`GET /api/plugins/progress`
- C　`magpie plugin add <spec>`

**复用组合**

- CardGrid　`ui.Column`、`style.Tracks`、`style.RepeatAutoFit`、`style.Fr`
- FindBar　`ui.SearchField`、`ui.Autocomplete`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`

**边界与失败处理**　需要执行第三方代码时展示风险。保留上游交互，禁止默认跳过告警。无管理授权可走明确选择的本机安装。

**验收场景**　检查触发告警时停在确认，取消后安装列表不变。

相关功能　J02、J04

原画板　92

上游依据　[gui/plugins.go#L989](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/plugins.go#L989) · [gui/plugins.go#L1028](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/plugins.go#L1028) · [gui/plugins.go#L1132](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/plugins.go#L1132) · [cli/plugins_cli.go#L31](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/plugins_cli.go#L31)

#### J04 · P2 · 选项、来源与登录

按插件声明渲染受支持字段，处理镜像、注册表、服务优先级及登录提示。供应商页复用同一登录控制器。

**接口与动作**　含管理会话

- W　`POST /api/plugins/options`
- W　`POST /api/plugins/prefer`
- W　`POST /api/plugins/registry`
- W　`POST /api/plugins/mirror`
- W　`POST /api/plugin-signin`
- W　`POST /api/plugin-signin/prompt`
- C　`magpie plugin login <provider> --no-open`
- C　`magpie plugin logout <provider>`
- X　`授权站点`

**复用组合**

- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- ExternalLink　`mygo.Shell.OpenExternal`

**边界与失败处理**　未知参数保留。浏览器只承接第三方授权，口令不进参数历史。插件没有结构化声明时只显示已支持设置。

**验收场景**　取消登录、重复回调和授权过期均不污染其他账户。

相关功能　J03、J05

原画板　88

上游依据　[gui/plugins.go#L1049](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/plugins.go#L1049) · [gui/plugins.go#L1153](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/plugins.go#L1153) · [gui/plugins.go#L1179](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/plugins.go#L1179) · [cli/plugins_cli.go#L36](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/plugins_cli.go#L36)

#### J05 · P3 · 扩展页与面板目录

显示插件提供的页面、面板、声明和排序。已知插件可单独实现原生适配。

**接口与动作**　仅管理会话

- W　`GET /api/plugin-pages`
- W　`GET /api/plugin-panels`
- W　`POST /api/plugin-pages/arrange`
- W　`POST /api/plugin-pages/fold`
- N　`原生适配清单`

**复用组合**

- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- ActionMenu　`ui.MenuButton`、`ui.PopoverMenuButton`、`ui.Shortcut`

**边界与失败处理**　第三方页面依赖 iframe 与宿主桥。未知页面只显示来源和不支持原因，可显式交给原宿主，不在本进程执行脚本。

**验收场景**　只有 HTML 的插件仍可启停，详情不出现空白视图或伪造操作。

相关功能　J04、H02

上游依据　[gui/pluginpage.go#L31](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/pluginpage.go#L31) · [gui/pluginpage.go#L524](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/pluginpage.go#L524) · [gui/pluginpage.go#L630](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/pluginpage.go#L630)

### 设置

#### Z01 · P1B · 外观、语言与快捷键

浅灰纸面、深色文字、细分割线。字号、数字字形、减弱动画、对比度与快捷键只改本客户端。预览用量电线杆的开关。

**接口与动作**　无管理会话依赖

- N　`本机偏好与快捷键映射`

**复用组合**

- SectionTabs　`ui.Tabs`、`ui.TabPanels`、`ui.Segmented`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- ReadPane　`markdown.View`、`ui.RichText`、`ui.Image`

**边界与失败处理**　保留系统键盘焦点。与 Magpie 窗口、托盘和壁纸独立。仅用量概览放插画，不占数据区。

**验收场景**　切换 125% 和 150% 缩放时标题、数值、表头无截断，主操作键可达。

相关功能　T04、Z15

原画板　74

上游依据　[settingsapi/settingsapi.go#L174](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/settingsapi/settingsapi.go#L174)

#### Z02 · P1A · 数据、同步状态与清理

逐实例列最后提交时间、回填范围、队列、占用、失败原因和重建操作。区分“清除本地副本”和“清理上游记录”。

**接口与动作**　无管理会话依赖

- G　`GET /v1/magpie/usage/requests?cursor=<next_cursor>`
- N　`本地 SQLite 游标、分区及重建作业`

**复用组合**

- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　仅删除本地分区，先暂停写入并撤销旧任务。离线不建空库替代已有历史。换凭证先隔离再校验。

**验收场景**　清理 A 不影响 B，重建中断可恢复，查询和写入能并行。

相关功能　U09、T01

原画板　74

上游依据　[gateway/usage_stream.go#L14](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gateway/usage_stream.go#L14) · [usageapi/feed.go#L38](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/usageapi/feed.go#L38)

#### Z03 · P1B · 通用、统计口径与高级字段

分组编辑 dayStart、timeZone、currency、totalCurrency、inUncached 与统计选项。展示现值、默认值、来源，按已知字段生成表单。

**接口与动作**　含管理会话

- C　`magpie settings list --json`
- C　`magpie settings get <key> --json`
- C　`magpie settings set <key> <value>`
- C　`magpie settings reset <key>`
- M　`list_settings`
- W　`GET /api/settings`
- W　`POST /api/settings`

**复用组合**

- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- FindBar　`ui.SearchField`、`ui.Autocomplete`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- BudgetField　`ui.DecimalInput`、`ui.NumberInput`、`ui.Meter`

**边界与失败处理**　本机优先逐键 CLI。远端通用 POST 先比对完整受管字段，缺字段停写。未知键只读，保留显式 false、0 和空值。

**验收场景**　只改日界线，其他字段不丢。重建受影响聚合，不重复下载请求。

相关功能　Z04

原画板　73, 75

上游依据　[cli/settings_cli.go#L16](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/settings_cli.go#L16) · [settingsapi/settingsapi.go#L118](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/settingsapi/settingsapi.go#L118) · [settingsapi/settingsapi.go#L166](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/settingsapi/settingsapi.go#L166) · [gui/api.go#L2385](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L2385)

#### Z04 · P2 · 额度、预热、签到与提醒

额度刷新间隔、单个账户预热、Claude 与 Codex 时段、签到、额度与余额阈值、通道测试。账户详情深链到同一表单。

**接口与动作**　含管理会话

- W　`POST /api/settings/quota-every`
- W　`POST /api/warm-now`
- W　`POST /api/warm-all`
- W　`POST /api/settings/claude-warm-at`
- W　`POST /api/settings/codex-warm-at`
- W　`POST /api/settings/checkin-account`
- W　`POST /api/settings/checkin-at`
- W　`POST /api/settings/alert-channels`
- W　`POST /api/alert-channels/test`
- C　`magpie settings list --json`

**复用组合**

- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- BudgetField　`ui.DecimalInput`、`ui.NumberInput`、`ui.Meter`

**边界与失败处理**　预热可能实际消耗额度，测试告警会外发，均需单独确认。只显示适用于账户的策略。

**验收场景**　日程保存不会自动执行预热。测试消息明确显示目标。

相关功能　Z03、Z05

原画板　76

上游依据　[gui/api.go#L2497](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L2497) · [gui/api.go#L3348](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L3348) · [gui/api.go#L3614](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L3614) · [gui/api.go#L4230](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L4230)

#### Z05 · P2 · 模型能力、重试与回退

回复模型、视觉、绘图、语音、翻译、分类、搜索与回退。编辑重试次数、响应码及等待策略，逐项恢复。

**接口与动作**　含管理会话

- M　`list_models`
- M　`list_settings`
- M　`set_setting`
- C　`magpie settings get <key> --json`
- C　`magpie settings set <key> <value>`
- W　`POST /api/settings/disabled-models`

**复用组合**

- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- FilterStrip　`ui.TokenField`、`ui.MultiSelect`、`ui.Badge`
- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- BudgetField　`ui.DecimalInput`、`ui.NumberInput`、`ui.Meter`

**边界与失败处理**　先用允许列表约束 MCP 写入。设置引用当前不可见模型时保留原值。禁用列表与默认模型分开保存。

**验收场景**　仅 MCP 授权时拒绝代理、脱敏词和 OTel 修改，未知模型不被重置。

相关功能　Z04、Z06

原画板　78

上游依据　[settingsmcp/settingsmcp.go#L33](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/settingsmcp/settingsmcp.go#L33) · [settingsmcp/settingsmcp.go#L52](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/settingsmcp/settingsmcp.go#L52) · [gui/api.go#L3178](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L3178)

#### Z06 · P2 · 联网搜索、网页读取与识图

搜索来源、API 配置、查询数量、获取正文、额度。OCR 状态只读摘要，跳转脱敏模块的同一模型管理器。

**接口与动作**　仅管理会话

- W　`GET /api/settings`
- W　`POST /api/settings/search-api`
- W　`POST /api/settings/search-keys`
- W　`POST /api/settings/search-count`
- W　`POST /api/settings/search-fetch`
- W　`POST /api/settings/search-quota`
- W　`POST /api/settings/page-reader`
- W　`GET /api/image-reader`

**复用组合**

- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　搜索 Key 仅替换时提交。识图能力模型与图片脱敏 OCR 单列。无密钥读取能力时不要将掩码作为值发回。

**验收场景**　调整搜索条数不会重写存量密钥。

相关功能　Z11、T03、Z05、Z07

上游依据　[gui/api.go#L2516](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L2516) · [gui/api.go#L4423](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L4423) · [gui/imagereader.go#L54](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/imagereader.go#L54)

#### Z07 · P2 · Agent 特例、上下文与调优

按 Agent 呈现上下文窗口、压缩触发比例、后缀与全上下文，Claude 缓存及 Codex 服务档位。单独预览调优、接管与撤销。

**接口与动作**　仅管理会话

- W　`POST /api/settings/agent-compact`
- W　`POST /api/settings/agent-compact-pct`
- W　`POST /api/settings/agent-contexts`
- W　`POST /api/settings/agent-suffix`
- W　`POST /api/settings/full-context`
- W　`GET /api/settings/claude-options/{id}`
- W　`POST /api/settings/claude-cache`
- W　`POST /api/settings/codex-service-tier`
- W　`GET /api/tune`
- W　`POST /api/tune/apply`
- W　`POST /api/tune/undo`

**复用组合**

- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- EntityPicker　`ui.Combobox`、`ui.Select`、`ui.MultiSelect`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- BudgetField　`ui.DecimalInput`、`ui.NumberInput`、`ui.Meter`

**边界与失败处理**　复用 Agent 详情，不维护第二套草稿。显示具体作用范围，客户端不重算上游调优策略。

**验收场景**　一个 Agent 切换继承设置，其他 Agent 覆盖值仍保留。

相关功能　AG06、R01、Z06、Z08

上游依据　[gui/api.go#L2976](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L2976) · [gui/api.go#L3015](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L3015) · [gui/api.go#L3292](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L3292) · [gui/tune.go#L518](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/tune.go#L518) · [gui/tune.go#L644](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/tune.go#L644)

#### Z08 · P2 · 网络、代理与测试

代理配置按网关、插件、更新、同步区分，展示命名代理、测试和引用关系。单独展示模型目录刷新。

**接口与动作**　含管理会话

- W　`GET /api/settings`
- W　`POST /api/proxy/check`
- W　`POST /api/proxies/save`
- W　`POST /api/proxies/delete`
- W　`POST /api/proxies/test`
- C　`magpie sync`
- W　`POST /api/sync`

**复用组合**

- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　禁止将含口令代理放入 CLI 参数和日志。目录刷新会访问上游。模型同步与跨设备同步分开。

**验收场景**　测试失败保留编辑区，原代理仍可用。

相关功能　H02、Z07、Z11

原画板　77

上游依据　[gui/proxies.go#L628](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/proxies.go#L628) · [gui/api.go#L3192](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L3192) · [gui/api.go#L2322](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L2322) · [cli/main.go#L251](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/main.go#L251)

#### Z11 · P2 · 隐私、可观测性与保留

区分请求正文、统计上报、OTel、保留天数与容量。脱敏和会话读取权限显示摘要与原页面链接。

**接口与动作**　含管理会话

- C　`magpie settings list --json`
- C　`magpie settings set <key> <value>`
- W　`GET /api/settings`
- W　`POST /api/settings`
- N　`本地数据最小化策略`

**复用组合**

- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- BudgetField　`ui.DecimalInput`、`ui.NumberInput`、`ui.Meter`

**边界与失败处理**　隐藏敏感值。OTel 带凭据时仅走已确认保留字段语义的受保护通道，未验证时只读。缩短上游保留期需单独说明。

**验收场景**　隐藏正文后，重新打开详情、复制与导出均执行相同限制。

相关功能　F06、Z06、Z08、Z13

原画板　86

上游依据　[settingsmcp/settingsmcp.go#L41](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/settingsmcp/settingsmcp.go#L41) · [settingsapi/settingsapi.go#L166](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/settingsapi/settingsapi.go#L166) · [gui/api.go#L2385](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/api.go#L2385)

#### Z13 · P3 · 跨设备同步

WebDAV、S3、GitHub、Azure 与支持的 Drive 共用向导。预览冲突、同步已预览内容、撤销、自动间隔、仅跟随。

**接口与动作**　含管理会话

- W　`GET /api/davsync`
- W　`POST /api/davsync/preview`
- W　`POST /api/davsync/sync-previewed`
- W　`POST /api/davsync/undo-sync`
- W　`POST /api/davsync/save`
- W　`POST /api/davsync/auto`
- W　`POST /api/davsync/follow-server`
- C　`magpie webdav now`
- C　`magpie s3 now`

**复用组合**

- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`

**边界与失败处理**　上游 save 会立刻同步。明确副作用，确认后才提交。Drive 按构建探测，不代管云端凭证。

**验收场景**　预览过期要求重做，完成后仅重载受影响模块并检查用量游标。

相关功能　Z11、Z14

原画板　87

上游依据　[gui/backup.go#L296](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/backup.go#L296) · [gui/backup.go#L307](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/backup.go#L307) · [gui/backup.go#L337](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/backup.go#L337) · [cli/main.go#L118](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/main.go#L118)

#### Z14 · P3 · 备份、还原与目录

导入前查看包含的对象，分别选密钥、登录、资源和用量。自动备份与数据目录迁移分开向导。

**接口与动作**　含管理会话

- C　`magpie backup --no-keys <file>`
- C　`magpie restore <file>`
- W　`POST /api/backup/look`
- W　`POST /api/backup/export`
- W　`POST /api/backup/import`
- W　`GET /api/autobackup`
- W　`POST /api/autobackup/set`
- W　`POST /api/autobackup/now`
- W　`GET /api/datafolder`
- W　`POST /api/datafolder/move`
- W　`POST /api/datafolder/cancel`

**复用组合**

- FieldForm　`ui.Form`、`ui.Field`、`ui.TextInput`、`ui.Switch`、`ui.Checkbox`
- ChangeReview　`editor.DiffView`、`editor.NewBuffer`、`ui.Split`
- ConfirmWrite　`ui.AlertDialog`、`ui.DialogBase`、`ui.PrimaryButton`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- FileTransfer　`mygo.Dialog.Open`、`mygo.Dialog.Save`

**边界与失败处理**　加密口令交互输入。迁移登录会影响原电脑，默认关闭。仅在目标主机和路径明确时允许移动，暂停同步再重连。

**验收场景**　还原失败保留原本地快照。成功后重新核对实例和历史，不把旧游标套在新库上。

相关功能　Z13、Z15

原画板　87

上游依据　[gui/backup.go#L28](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/backup.go#L28) · [gui/backup.go#L118](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/backup.go#L118) · [gui/backup.go#L193](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/backup.go#L193) · [gui/datafolder.go#L79](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/datafolder.go#L79) · [cli/main.go#L108](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/main.go#L108)

#### Z15 · P1B · 版本、兼容性与更新

分别显示 Relayouter、编译时 MyGo 版本、正在服务的 Magpie 和本机 CLI 版本。列支持范围、更新说明和受影响动作。

**接口与动作**　含管理会话

- C　`magpie status --json`
- C　`magpie version`
- C　`magpie update check`
- W　`GET /api/update`
- W　`GET /api/update/notes`
- W　`POST /api/update/check`
- N　`本地兼容性清单`

**复用组合**

- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- RecordTable　`ui.Table`、`ui.NewScrollState`、`ui.Badge`
- TaskStatus　`ui.ProgressBar`、`ui.Spinner`、`ui.ToastViewport`
- ActionMenu　`ui.MenuButton`、`ui.PopoverMenuButton`、`ui.Shortcut`

**边界与失败处理**　检查更新与安装分开。首版不代装上游。未验证版本保留已确认的读取，禁用有风险的写入并标注原因。

**验收场景**　升级后旧快照可读，授权和能力重新确认，命令版本与服务版本不同会提示。

相关功能　Z01、Z14、Z16

原画板　89

上游依据　[cli/status_cli.go#L12](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/status_cli.go#L12) · [cli/main.go#L260](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/cli/main.go#L260) · [gui/update.go#L1170](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/update.go#L1170)

#### Z16 · P3 · 宿主专属能力与限制

列浏览器管理入口的开通步骤、仅限原桌面端的功能、插件面板和平台差异。定位实际可操作的宿主。

**接口与动作**　无管理会话依赖

- N　`平台、进程角色与能力说明`
- X　`用户主动打开 Magpie 桌面端`

**复用组合**

- Inspector　`ui.Column`、`ui.Breadcrumbs`、`ui.ScrollView`、`ui.Badge`
- EntityList　`ui.List`、`ui.NewSet`、`ui.NewScrollState`

**边界与失败处理**　原窗口专有的 /api/web-page 不能用于从零自启管理端。Skydive 限原 Mac 宿主，Windows 不展示启用开关。

**验收场景**　无管理端授权也能看连接说明，原宿主缺席时没有“已启用”的虚假反馈。

相关功能　Z15

上游依据　[gui/apppage.go#L293](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/apppage.go#L293) · [gui/skydive.go#L29](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/skydive.go#L29) · [gui/web.go#L682](https://github.com/yetone/magpie/blob/e004e9cb47af3602f4cc5a61962a393b86552b27/internal/gui/web.go#L682)

## 07　组件复用与自绘边界

左侧英文名是建议在 Relayouter 内部维护的组合，右侧链接才是 MyGo 实际导出的函数或模块方法。前三组贯穿全部页面。只在分散实现确实出现重复时提取封装，避免为每个原生控件再造一套 API。

### 主窗口与返回栈 · AppShell

按实例和对象 ID 维护返回历史。固定导览顺序，收窄时将右栏变成下一层，绝不按入口复制页面。

- [mygo.NewWindow](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/window.go#L627)
- [ui.View](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/window.go#L32)
- [ui.Sidebar](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/sidebar.go#L143)
- [ui.SidebarItem](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/sidebar.go#L372)
- [ui.NewRouter](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/router.go#L258)
- [ui.Breadcrumbs](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/indicators.go#L50)

### 数据请求与状态 · QueryPane

页面订阅查询，仓库持有数据。更换条件取消旧请求，迟到回包按版本丢弃。增量流归实例所有，离页只解除订阅。

- [ui.NewSignal](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/reactive.go#L114)
- [ui.NewMemo](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/reactive.go#L125)
- [ui.NewAsync](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/async.go#L124)
- [ui.NewAsyncSource](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/async.go#L48)
- [ui.RefreshCoalesced](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/async.go#L325)
- [ui.OnCleanup](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/reactive.go#L228)

### 原生交互与截图 · PageHarness

用假服务和虚构数据驱动，固定字体测试 100%、125%、150% 缩放、暗色、空态和键盘。差异图人工复核后更新基线。

- [ui.NewTester](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/tester.go#L231)
- [golden.Match](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/golden/golden.go#L35)
- [golden.Diff](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/golden/golden.go#L68)

### 虚拟列表 · EntityList

给实体稳定键。行内只读轻量模型。长正文按需展开，保留锚点和选中项。

- [ui.List](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/list.go#L265)
- [ui.NewSet](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/list.go#L43)
- [ui.NewScrollState](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/scrollstate.go#L63)

### 虚拟数据表 · RecordTable

列宽、排序、可见列和选中 ID 由宿主保存。把筛选排序下推到仓库，表格只装载已取回的行。

- [ui.Table](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/table.go#L176)
- [ui.NewScrollState](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/scrollstate.go#L63)
- [ui.Badge](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/sidebar.go#L434)

### 局部导航 · SectionTabs

同一屏幕不同语义区用页签，单选范围用分段选择器。切换时只刷新有变动的区域。

- [ui.Tabs](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/tabs.go#L66)
- [ui.TabPanels](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/tabs.go#L86)
- [ui.Segmented](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/tabs.go#L106)

### 检查器 · Inspector

统一标题、来源、读数时间、错误与恢复操作。内容过长时使用列表。只展示得到的字段。

- [ui.Column](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/engine.go#L2572)
- [ui.Breadcrumbs](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/indicators.go#L50)
- [ui.ScrollView](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/widgets.go#L350)
- [ui.Badge](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/sidebar.go#L434)

### 字段表单 · FieldForm

声明值类型、是否可清空和敏感等级。区分未提交、继承、零、空数组。先展示将改动的字段，再提交。

- [ui.Form](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/form.go#L672)
- [ui.Field](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/form.go#L717)
- [ui.TextInput](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/textinput.go#L123)
- [ui.Switch](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/widgets.go#L178)
- [ui.Checkbox](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/widgets.go#L74)

### 可取消检索 · FindBar

本地命中即时显示，服务端查询防抖并取消旧任务。标注检索范围及截断，不把全文常驻内存。

- [ui.SearchField](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/search.go#L20)
- [ui.Autocomplete](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/search.go#L126)

### 代码和文本 · SourceEditor

短文本用多行输入，JSON、配置与指令使用原生编辑器。语法校验与敏感片段保护自行实现。

- [editor.NewBuffer](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/editor/buffer.go#L183)
- [editor.View](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/editor/mount.go#L28)
- [ui.TextAreaBase](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/bases.go#L269)

### 树形数据 · ResourceTree

树按需加载，限定目录和项目作用域，继承与排除分开。服务只返回扁平记录时由适配器组树。

- [ui.OutlineTable](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/outline.go#L40)
- [ui.NewSet](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/list.go#L43)

### 条件与状态 · FilterStrip

可删除条件绑定稳定 ID。标签按文字和形状区分状态，避免单靠颜色。

- [ui.TokenField](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/search.go#L282)
- [ui.MultiSelect](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/select.go#L175)
- [ui.Badge](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/sidebar.go#L434)

### 差异预览 · ChangeReview

文本差异直接用 DiffView。结构化编辑另算字段级变更，先隐藏密钥再比较。预览不等于上游支持回滚。

- [editor.DiffView](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/editor/diffmount.go#L19)
- [editor.NewBuffer](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/editor/buffer.go#L183)
- [ui.Split](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/split.go#L108)

### 确认与冲突 · ConfirmWrite

普通确认用 AlertDialog，敏感操作显示身份、目标、范围和副作用。遇并发变更保留草稿再比较。

- [ui.AlertDialog](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/overlay.go#L349)
- [ui.DialogBase](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/overlay.go#L223)
- [ui.PrimaryButton](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/widgets.go#L50)

### 长任务 · TaskStatus

区分等待、可取消、已部分完成与结果待核对。未知总量不用假百分比。提示可返回任务详情。

- [ui.ProgressBar](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/widgets.go#L293)
- [ui.Spinner](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/indicators.go#L474)
- [ui.ToastViewport](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/toast.go#L195)

### 操作菜单 · ActionMenu

复用动作的显隐、权限和执行方法，禁用时给出原因。全局命令和托盘不绕过权限检查。

- [ui.MenuButton](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/menu.go#L528)
- [ui.PopoverMenuButton](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/menu.go#L535)
- [ui.Shortcut](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/input.go#L137)

### 安全阅读 · ReadPane

会话和指令用 Markdown，代码和未信任 HTML 仅作文本。默认禁外部资源自动加载，链接交用户确认。

- [markdown.View](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/markdown/view.go#L233)
- [ui.RichText](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/richtext.go#L101)
- [ui.Image](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/image.go#L347)

### 趋势与图形 · MetricsPlot

轴、条、点、框选用现成组件。缺失采样、折线分段、窗口分母、指标格式和图表联动由客户端计算。

- [chart.Plot](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/chart/chart.go#L84)
- [chart.NewLinear](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/chart/scale.go#L41)
- [chart.Rect](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/chart/chart.go#L219)
- [chart.Point](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/chart/chart.go#L248)
- [chart.RuleX](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/chart/chart.go#L259)
- [chart.Select](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/chart/chart.go#L308)

### 主从布局 · MasterDetail

按页面记宽度和焦点，窄屏切路由栈。编辑草稿按实体保存，切换对象需要确认。

- [ui.Split](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/split.go#L108)
- [ui.SplitVertical](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/split.go#L113)

### 实体选择器 · EntityPicker

同一个模型或账户目录按动作筛选，可显示已下线的旧值。选择后只返回稳定标识。

- [ui.Combobox](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/select.go#L255)
- [ui.Select](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/select.go#L49)
- [ui.MultiSelect](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/select.go#L175)

### 卡片布局 · CardGrid

网格轨道与卡片间距统一，宽度不足切单列，大数据先分批。这里的卡片网格不承担上下文四百格绘制。

- [ui.Column](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/engine.go#L2572)
- [style.Tracks](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/style/grid.go#L150)
- [style.RepeatAutoFit](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/style/grid.go#L184)
- [style.Fr](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/style/grid.go#L63)

### 时间选择 · PeriodPicker

处理本地时区、日界线、跨月与自定义区间。用半开区间查询本地明细，显式转换上游协议。

- [ui.DateRangeInput](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/daterange.go#L348)
- [ui.RangeCalendar](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/daterange.go#L104)
- [ui.Segmented](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/tabs.go#L106)

### 限额与精度 · BudgetField

金额以十进制字符串或定标整数传递，额度窗口依服务数据。未知、零、关闭分开显示。

- [ui.DecimalInput](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/number.go#L286)
- [ui.NumberInput](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/number.go#L96)
- [ui.Meter](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/indicators.go#L267)

### 特殊绘制 · MetricCanvas

手绘电线杆静态路径、上下文块和路由连线。背景按尺寸与主题缓存，动态层局部更新。提供可聚焦的表格等价视图。

- [ui.NewCanvas](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/canvas.go#L29)
- [ui.Image](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/image.go#L347)
- [ui.ParseSVG](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/image.go#L143)
- [ui.ZStack](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/engine.go#L2599)

### 命令检索 · ActionPalette

仅注册当前身份可执行命令。搜索结果沿用页面名称，进入同一路由。

- [command.NewState](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/command/command.go#L51)
- [command.Palette](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/command/command.go#L67)
- [ui.Shortcut](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/ui/input.go#L137)

### 托盘和通知 · DesktopActions

Windows 权限和系统设置按实际能力判断。仅展示非敏感摘要，点击回同一实例。

- [mygo.NewTray](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/modules.go#L1110)
- [mygo.NotificationsSupported](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/modules.go#L1577)
- [mygo.NewNotification](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/modules.go#L1629)

### 本机文件交互 · FileTransfer

系统选择器返回本机路径，远端服务需另有上传或下载协议才能使用。敏感导出要再次核对范围。

- [mygo.Dialog.Open](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/dialog.go#L145)
- [mygo.Dialog.Save](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/dialog.go#L221)

### 系统关联应用 · ExternalLink

仅对用户点击且经验证的外部链接使用。登录流程与作品内容不自动持有管理会话。

- [mygo.Shell.OpenExternal](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/modules.go#L38)

### 复制操作 · CopyAction

明文只在明确复制时写入。可选定时清理前先比对是否仍为本次内容，避免覆盖用户后续复制。系统历史可能保留记录。

- [mygo.Clipboard.WriteText](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/modules.go#L381)
- [mygo.Clipboard.ReadText](https://github.com/egoist/mygo/blob/a1bda72b36615383d1f85c2240bbe4c856a858e2/modules.go#L375)

## 08　上版 96 张画板迁移表

沿用 Relayouter-Desktop.pdf 的页码。原设计中 68 张标为嵌入。现在全部映射到原生页面或明确的宿主边界。旧 ID 中的 Web 字样只用于追溯。相同功能从不同地方进入时，传入来源与筛选条件，避免重复实现。

|页码|画板|原类型|现功能|
|---|---|---|---|
|1|用量概览 · 今日|原生|U01|
|2|用量概览 · 上下文分析|嵌入|C01|
|3|用量概览 · 会话分析|原生|U08|
|4|用量概览 · 剩余额度|原生|U03|
|5|用量概览 · 近 7 天|原生|U01|
|6|用量概览 · 近 30 天|原生|U01|
|7|请求记录与限流详情|原生|U05 / T02|
|8|请求记录 · 请求路由|嵌入|T01|
|9|请求记录 · 脱敏请求详情|嵌入|F05|
|10|请求记录 · 脱敏记录|嵌入|F04|
|11|请求记录 · 自定义脱敏规则|嵌入|F02|
|12|筛选请求|原生|U05|
|13|Agents · 当前模型与最近工作|原生|AG01|
|14|Agents · 接入与配置|嵌入|AG02|
|15|切换模型与推理强度|原生|AG03|
|16|Agents · 路由组|嵌入|R01|
|17|Agents · 编辑路由组|嵌入|R02|
|18|Agents · 路由组市场|嵌入|R05|
|19|Agents · 请求路由|嵌入|T01|
|20|会话 · 项目筛选与全文阅读|原生|S02 / S03|
|21|会话 · 管理与迁移|嵌入|S05|
|22|会话 · 迁移 Codex 会话|嵌入|S06|
|23|会话 · 会话读取权限|嵌入|S01|
|24|资源库 · 技能与分配|原生|L01 / L05|
|25|资源库 · 技能与分配|嵌入|L05|
|26|预览分配变更|原生|L05|
|27|资源库 · 发现技能|嵌入|L06|
|28|资源库 · 技能路由|嵌入|L08|
|29|资源库 · 项目 MCP|原生|L12 / L13|
|30|资源库 · 项目内的 MCP 服务|嵌入|L13|
|31|资源库 · MCP 服务|嵌入|L09|
|32|资源库 · MCP 路由|嵌入|L11|
|33|资源库 · 发现 MCP 服务|嵌入|L10|
|34|资源库 · 指令集|原生|L02|
|35|资源库 · 指令与外部文件|嵌入|L02|
|36|预览指令变更|原生|L02|
|37|资源库 · 记忆搜索|原生|L03|
|38|资源库 · 记忆与审阅|嵌入|L03 / L04|
|39|资源库 · 更多资源|嵌入|L01|
|40|资源库 · Hooks|嵌入|L15|
|41|资源库 · 环境变量|嵌入|L15|
|42|资源库 · 子 Agent|嵌入|L16|
|43|资源库 · 斜杠命令|嵌入|L17|
|44|资源库 · 规则|嵌入|L17|
|45|资源库 · Claude 插件|嵌入|L19|
|46|资源库 · RTK|嵌入|L21|
|47|资源库 · billion-context|嵌入|L21|
|48|资源库 · context-mode|嵌入|L21|
|49|资源库 · Pi 扩展包|嵌入|L20|
|50|资源库 · omp 插件|嵌入|L20|
|51|作品 · 最近发布与历史版本|原生|A01|
|52|作品 · 管理与共享|嵌入|A03|
|53|供应商与上游密钥|原生|P01|
|54|供应商 · 编辑供应商|嵌入|P03 / P04|
|55|供应商 · 可用模型与测试|原生|P05|
|56|添加供应商|原生|P02|
|57|添加上游密钥|原生|P04|
|58|替换上游密钥|原生|P04|
|59|供应商 · 路由组|嵌入|R01|
|60|供应商 · 编辑路由组|嵌入|R02|
|61|供应商 · 路由组市场|嵌入|R05|
|62|供应商 · 请求路由|嵌入|T01|
|63|网关 · 连接与凭据|原生|G01 / G02|
|64|网关 · 隐私与安全|嵌入|F01|
|65|网关 · 自定义脱敏规则|嵌入|F02|
|66|网关 · 发现敏感值时|嵌入|F02|
|67|网关 · 脱敏预览|嵌入|F03|
|68|网关 · 接入说明|嵌入|G02|
|69|网关密钥与限额|原生|G03 / G05|
|70|网关 · 网关密钥|嵌入|G04|
|71|新建网关密钥|原生|G03|
|72|调整限额|原生|G05|
|73|高级功能 · 设置与诊断|原生|H03 / Z03|
|74|本机偏好 · 外观与数据|原生|Z01 / Z02|
|75|高级功能 · 通用|嵌入|Z03|
|76|高级功能 · 额度|嵌入|Z04|
|77|高级功能 · 网络与共享|嵌入|G08 / Z08|
|78|高级功能 · 模型|嵌入|Z05|
|79|高级功能 · 隐私与安全|嵌入|F01|
|80|高级功能 · 自定义脱敏规则|嵌入|F02|
|81|高级功能 · 发现敏感值时|嵌入|F02|
|82|高级功能 · 脱敏预览|嵌入|F03|
|83|高级功能 · 会话读取权限|嵌入|S01|
|84|高级功能 · 脱敏记录|嵌入|F04|
|85|高级功能 · 脱敏请求详情|嵌入|F05|
|86|高级功能 · 可观测性|嵌入|Z11|
|87|高级功能 · 同步与备份|嵌入|Z13 / Z14|
|88|高级功能 · 插件设置|嵌入|J04|
|89|高级功能 · 关于|嵌入|Z15|
|90|高级功能 · 内置功能|嵌入|J01|
|91|高级功能 · 已安装插件|嵌入|J02|
|92|高级功能 · 发现插件|嵌入|J03|
|93|高级功能 · 路由组|嵌入|R01|
|94|高级功能 · 编辑路由组|嵌入|R02|
|95|高级功能 · 路由组市场|嵌入|R05|
|96|高级功能 · 实时路由|嵌入|T01|
