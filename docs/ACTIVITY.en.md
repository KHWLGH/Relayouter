[← User guide](README.en.md) · [简体中文](ACTIVITY.md)

# Usage, quotas, and conversations

**用量 → 概览** (Usage → Overview) shows token counts, estimated costs, and response times. **请求** (Requests) lists individual calls. **额度** (Quotas) shows remaining quotas and balances by account.

## When usage refreshes

On the Usage page, click the interval at the top of the window (**5 秒** by default) to change it, or open **设置 → 用量与通知 → 自动检查本机用量**. While the window is active, Relayouter checks local records for changes every 5 seconds by default. With **5 秒** or **10 秒** selected, Relayouter batches changes during sustained traffic and refreshes usage about every 30 seconds.

![The 5 秒 control in Usage and its tooltip explaining the 30-second refresh during sustained traffic](screenshots/usage-refresh.png)

Automatic checks pause when the window loses focus and resume when you return. You can still refresh manually with **关闭** (Off) selected. Press `F5` in **用量 → 概览** to refresh usage immediately and query providers for account quotas. To refresh only local usage, click **刷新本机账本** in the title bar.

## Track direct requests

With your permission, Relayouter can read usage data that a client saves in local session files when it connects directly to a provider.

1. Open **会话 → 读取权限** (Conversations → Read permissions) and enable access for the client.
2. In the source menu under **用量 → 概览**, choose **全部来源** (All sources) to include gateway traffic, usage reported by apps, and local sessions.
3. To see direct requests alone, choose **查看直连请求** (View direct requests) from the same menu or set the source to **本机会话** (Local sessions) under **用量 → 请求**.

In the request list, **经网关** includes both gateway traffic and reports from apps. Choose **网关** (Gateway) to [verify a client connection](USAGE.en.md#verify-a-request).

Under **会话 → 读取权限**, **以后发现的 Agent** sets the default for clients discovered later. It leaves all listed clients’ permissions unchanged. Click **保持关闭** (Keep off) to remember your decision for a newly discovered client.

Starting with 0.4.0, Relayouter also reads Claude Code session records that use spaces or tabs between fields. If earlier versions skipped those requests, historical totals may increase when Relayouter rebuilds the index. The original session files stay unchanged.

Moving a session folder does not revoke access. Revoke the grant under **暂未发现** (Currently unavailable) to prevent reads when the folder returns. Click **全部关闭** (Turn all off) and confirm to revoke existing grants and turn off access by default for future clients. Local files and gateway records stay intact.

## Investigate a cost spike

1. In **用量 → 概览**, choose today and a source. Open the arrow beside **Token 趋势** and select **预估费用** (Estimated cost).
2. Click a peak on the curve. Narrow the requests by agent, provider, model, or **筛选 → 网关密钥** (Gateway key).
3. Open an expensive request and look at input and output tokens, cache reads and writes, and the billing model.

![Change the chart metric or click the curve to see requests for that period](screenshots/usage.png)

Estimates use model prices. Choose **筛选 → 用量指标 → 未计价** (Unpriced) to find missing prices. Match the time range, sources, and filters when comparing reports. With **指定时分** enabled, the end minute is excluded.

**导出 CSV** saves all matching requests. For call counts by server and tool, open **筛选 → MCP 工具统计** and click **导出统计 CSV** to export the totals.

## Find slow requests

Under **用量 → 请求**, click **筛选** or press `F` outside a text field.

| Metric | Example | Matching requests |
| --- | --- | --- |
| 首字耗时 (time to first token) | `2000` ms | Waited at least two seconds for the first token |
| 实测输出速度 (measured output speed) | `20` tokens/s | Generated at most 20 tokens per second |

Enter time to first token in whole milliseconds greater than zero. Output speed accepts positive decimal values. When both filters are set, a request must match both. Applying an MCP tool filter clears these two fields.

The speed filter uses measured values only. In the **Token/s** column, `≥` marks an estimated lower bound and `—` means data is missing. In narrow windows, open request details. CSV exports give measured speeds and lower bounds separate columns.

A model search matches both the requested model and the one that answered. You can also search by provider, upstream, agent, reasoning effort, MCP server, or tool. Session IDs must be complete and match the original case.

Click **趋势** for the distribution. To jump to a page, click the record range at the bottom or press `Ctrl+G`, type a page number, and press Enter.

## Account quotas

Search **用量 → 额度** by service, account, or plan. Click **查看请求** to see what consumed the quota. Cards can show used or remaining quota. History curves and reference lines always show what remains.

![Examples of short-term, weekly, and monthly quotas and a cash balance](screenshots/quota.png)

A subscription with five-hour and weekly limits resets each independently. You may have used up the weekly quota even after the shorter window resets. See [GitHub billing](https://docs.github.com/en/copilot/concepts/billing-and-usage/individuals/billing) for personal Copilot reset times.

For accounts billed by usage, the quota page shows a balance. An ≈ marks a [local estimate](PROVIDERS.en.md#balances-and-budgets). You can [set alerts](REFERENCE.en.md#quotas-and-alerts) for resets or low balances.

For local accounts and keys that report quota, open **… → 分流上限** (Usage cap) to set a default percentage. Each window can inherit that setting, have no cap, or use its own percentage. Choose **按量** for a fixed amount when the provider reports both the total and its unit. For example, with an 80% weekly cap, the gateway tries other accounts according to the routing strategy once the latest reading reaches 80% used. Requests may fail if no account is available. Direct requests still consume quota.

Under **分流模型**, enter one model ID per line to apply your caps only to those models. Leave the list empty to apply the caps to all models. Provider quotas, budgets, and limits on Claude extra usage still apply.

When Codex uses a reset card, unused quota in the current window does not carry over. In an eligible account’s menu, open **自动使用重置卡** and confirm each condition separately. **周额度耗尽** applies to exhausted weekly quota, and **重置卡即将过期** applies to expiring cards. Reaching a usage cap or exhausting the five-hour quota alone does not trigger the weekly condition.

## Tokens and caching

The Tokens column includes cache reads and writes. With **不含缓存** (Exclude cache), the overview counts only regular input and output, so its total can be lower. Choose **含缓存** (Include cache), match the time range and source, and click the total for the exact count. This setting leaves estimated costs unchanged.

Compare input size, cache reads and writes, and hit rates across requests in the same conversation under **请求详情 → Token 明细 → 缓存诊断** (Cache diagnostics).

![Cache diagnostics distinguish misses from missing reports and compare the largest drop in hit rate](screenshots/context-cache.png)

**未命中** means zero cache reads. **未报告** means the provider supplied no data for that request. The hit rate excludes those requests and divides cache reads by the sum of regular input, cache reads, and cache writes.

**命中率最大降幅** compares consecutive requests with distinct timestamps. They must have the same requested model, responding model, provider, account, provider key, and source. Both must be local or both remote. A missing reading breaks the comparison. Click either timestamp to open the record.

## From a request to a conversation

Select a request and open **请求详情** (Request details). Available views depend on the request source and your session read permissions.

| View | What it shows |
| --- | --- |
| 本次输入与输出 | Local messages around the request time |
| 请求与响应 | Recent or archived gateway bodies, subject to [privacy settings](REFERENCE.en.md#request-bodies-and-redaction) |
| 阅读会话 | Conversation and tool output from the client’s local files |
| 请求路由 | Requested model, actual model, and [each attempt](ROUTING.en.md#which-model-answered) |

A manually connected app may leave only gateway records. For clients with local files, check **会话 → 读取权限** (Read permissions).

## Browse projects and related conversations

Click **按项目分组** (Group by project) at the bottom of **会话** to browse subfolders and conversations. A chain of folders with no conversations of their own appears as one path. Matching folder names show additional path segments, and WSL projects are grouped by distribution. Gateway-only sessions, drafts, and temporary folders have separate groups.

**折叠所有项目** collapses the tree and keeps the current conversation open on the right. Click **定位当前** to reveal its path again. Choose **按最近活动排列** to return to the list ordered by recent activity.

Expand a conversation to see its branches and subagents. Open **会话关系** (Related conversations) and search the current tree by title, type, or ID. Matching entries retain their ancestors. Select an entry to read its transcript and use the up arrow to return one level. If you follow a link outside the current filter, **返回筛选结果** takes you back to the original conversation.

Codex threads can be separate records. You can switch to an embedded Claude Code subagent within its conversation, but cannot select it separately for bulk deletion or export. Right-click a project to select conversations in that folder or include subprojects too. Both actions include related threads within the current filter. Review the selected records before proceeding.

The initial view loads up to 5,000 recent local sessions and up to 5,000 recent gateway-only sessions. Message searches automatically add older conversations that match. Title, folder, model, and label searches cover loaded records only. To browse earlier projects or find a missing parent, click **加载更早会话** (Load older conversations). The catalog updates its links and keeps your filters.

## Search and export conversations

Under **会话**, press `Ctrl+F` to search titles, folders, models, or labels. Enter at least two characters to search message text as well. Select **仅搜索我输入的正文** to search your own prompts. Use `Ctrl+F3` or `Ctrl+Shift+F3` for the next or previous conversation with a matching message.

![Matching conversations on the left and the selected message on the right](screenshots/session-search.png)

In a long conversation, **仅对话** (Conversation only) keeps each prompt, its images, and the last text reply visible. Click the step count to reveal progress updates, reasoning, and tool messages for that turn. **完整** (Full) expands each turn’s steps by default. Press `Ctrl+Shift+F` and use `F3` or `Shift+F3` to navigate matches. Steps containing the current match expand automatically.

The reader remembers positions and fold choices in memory for the 24 most recent conversations and subagents. When you return, it restores positions within the first batch of messages. Search matches take priority. Token and cost totals at the bottom cover the entire owning conversation. Click **会话请求** for individual calls.

In conversation details, open **会话标签** to edit labels or **导出 Markdown** to choose what to export and where to save it. Exports include only messages by default. Clearing **仅导出对话消息** also includes tool calls, results, reasoning, and context. Review the file for sensitive information before sharing it.

Use `Ctrl` to select individual conversations or `Shift` for a range. The batch label editor shows how many selected conversations already have a label. Click the export icon at the bottom to review filenames page by page. The ZIP contains a Markdown file per conversation.

Under **会话 → 回收站** (Trash), filter by client or press `Ctrl+F` to search by title, project, or session ID. Select one entry and hold `Shift` while clicking another to select a range. Outside the search box, `Ctrl+A` selects all matching entries. Changing the filter clears the selection.

Click **恢复所选** (Restore selected) to return conversations to their original locations. If a file already exists, that conversation stays in Trash and the others continue to restore. **永久删除** (Delete permanently) removes the selected conversations and their files. This cannot be undone. Check the count and titles before confirming.

## Continue in another client

Select a local conversation under **会话** and open the **…** menu at the top right. The menu lists the actions available for that conversation.

- **终端续聊** (Resume in terminal) opens the original client. Use **复制续聊命令** to run the command in an existing terminal.
- **在 … 中继续** (Continue in …) opens the conversation in the selected client. To copy the command, choose a client under **复制其他 Agent 续聊命令**.
- **转换后在 … 中继续** (Convert and continue in …) creates a copy in the target client’s session folder and keeps the original. Click **创建并续聊** (Create and continue) and choose the project folder if prompted.

These actions require a local session file. They are unavailable for gateway records alone.

## Missing requests

For gateway traffic, open **设置 → 运行诊断** (Diagnostics) and check the gateway status and the last time the local usage index synced. For direct requests, check [session read permissions](#track-direct-requests).

![The index is ready, but the gateway is stopped](screenshots/diagnostics.png)

If the gateway is stopped, start it under **网关 → 网关状态**. Open **请求路由 → 实时**, make sure updates are running, press `Esc` to clear filters, and send another message.

- **No new live request.** Look at the path in **Agents → 配置预览**. Check the client instance and look for a direct model marked **直连**. If needed, click **重新应用** and restart the client. For manual setups, check the [Base URL and port](GATEWAY.en.md#app-settings).
- **Live entry but no usage record.** Clear time, agent, and source filters under **用量 → 请求**. If **最近同步** predates the request, click **重新同步**. Select the record in **请求路由** and click **关联请求**.
- **Failed request.** For 403, check [key permissions](GATEWAY.en.md#restrict-access). For 429, see [whether a retry succeeded](ROUTING.en.md#rate-limits).

If you can reproduce the problem, click **复制诊断摘要**. Remove private details and include the steps, time, and status in your [issue](https://github.com/KHWLGH/Relayouter/issues).
