[← User guide](README.en.md) · [简体中文](REFERENCE.md)

# Settings and shortcuts

Press `Ctrl+K` and type a setting’s name. You can also search account aliases, routing groups, `providerID/modelID`, and loaded conversation titles. Choose **在会话标题和正文中搜索** to search titles and messages across all readable conversations.

[Shortcuts](#keyboard-shortcuts) · [Tray](#window-and-tray) · [Alerts](#quotas-and-alerts) · [Gateway](#gateway-and-processes) · [Network](#network-activity-and-privacy) · [Redaction](#request-bodies-and-redaction) · [Files](#local-files)

## Keyboard shortcuts

| Where | Keys | Action |
| --- | --- | --- |
| Main window | `Ctrl+K` | Find pages, commands, accounts, models, and conversations |
| Main window | `Ctrl+B` | Switch between side and top navigation |
| Main window | `Ctrl+Q` | Quit and stop the embedded gateway |
| 用量 → 概览 | `F5` | Refresh local usage immediately and query providers for account quotas |
| 用量 → 请求 | `F5` | Refresh local usage records immediately |
| Panels showing a save shortcut | `Ctrl+S` | Save |
| Panel or search field | `Esc` | Go back or clear the filter |
| Tray home | `Ctrl+K` | List all switchable clients and search by name or current model |
| Tray home | `Ctrl+R` | Refresh models, usage, and quotas |
| Model picker | `Ctrl+R` | Detect clients again |
| Model picker | `↑` `↓` / `Enter` | Move / apply |
| Providers, requests, routes, plugins, conversations | `Ctrl+F` | Search the current page |
| Request list, outside text fields | `F` / `Space` | Open filters / toggle the selected request preview |
| Request list | `Ctrl+G` | Jump to a page with filters intact |
| Conversation list | `Ctrl+F3` / `Ctrl+Shift+F3` | Next / previous conversation with a matching message |
| Conversation reader | `Ctrl+Shift+F` | Find messages in this conversation |
| Conversation reader | `F3` / `Shift+F3` | Next / previous match |

## Window and tray

By default, left-clicking the tray icon opens the quick panel. Right-click to copy an address, switch models, start or stop the gateway, or quit. With **关闭窗口后驻留托盘** enabled, closing the window keeps the page, filters, and drafts. Press `Ctrl+Q` or choose **退出 Relayouter** in the tray menu to quit.

| Location | Settings |
| --- | --- |
| 设置 → 通用 → 界面缩放 | Scale from 80% to 150%. The window defaults to 660 × 600 with a 560 × 420 minimum. Narrow windows move navigation to the top. |
| 设置 → 通用 | Light, dark, or system theme, contrast, and fonts. **减少动态效果** pauses the overview’s raindrops. |
| Title bar pin | Keep the window on top. |
| 设置 → 托盘 | Startup and close behavior, left click, costs, and refresh interval. |
| Agents → 排序与显示 | Reorder, hide, or restore clients. Tray home shows up to three switchable clients. |
| 托盘显示 | Pin accounts, change quota windows, or restore hidden providers. The icon can show the first pinned account’s quota percentage when available. |

## Quotas and alerts

**设置 → 用量与通知 → 自动检查本机用量** controls [how often the active window checks local records](ACTIVITY.en.md#when-usage-refreshes). It leaves background quota queries on their own schedule.

Automatic tray refresh reads the local cache. Press `Ctrl+R` on tray home to query providers immediately.

Under **设置 → 用量与通知**, set **额度读取** to **按需读取** (On demand) or **仅手动** (Manual only). Claude can use manual queries independently. For **后台查询间隔** (Background interval), choose Off or 5, 10, 15, 20, or 30 minutes.

The embedded gateway checks enabled usage, balance, and reset alerts every five minutes. Manual mode uses existing readings. Set a usage, balance, reset, or long-reply threshold to zero to disable that alert. Click a notification to open its quota, account, conversation, or redaction record.

Warm-ups send requests to the provider and consume quota. Under **设置 → 模型与路由**, search for **Codex 预热时间** or **Claude 预热时间** and enter one daily time per line. Set separate time zones for warm-ups, quiet hours, and **用量与通知 → 签到时间**. Changing a time preserves its zone. Quiet hours pause only warm-ups triggered by quota resets.

Under **用量 → 额度**, open a local account’s menu. Use **账号预热时间** to set one daily time for a Codex or Claude account, or choose **取消定时** to skip scheduled warm-ups. For providers that support automatic check-in, **供应商签到时间** applies to the provider’s participating accounts. Setting a time leaves automatic check-in off if it was disabled. Choose **跟随全局** to remove an override.

## Gateway and processes

- **Startup.** Toggle **启动时自动运行内置网关** under **设置 → 网络与共享**. If the port is busy, automatic startup retries every 15 seconds. Cancel under **网关状态** or [change the port](GATEWAY.en.md#ports-and-lan-access).
- **Stopping the gateway.** Before stopping, you can see connected clients, active requests, and conversations waiting for tool results. Stopping leaves client settings in place. To disconnect a client, [restore its original settings](USAGE.en.md#restore-a-client).
- **Codex background service.** **设置 → 网络与共享 → 允许内置网关重启 Codex 后台服务** is off by default. You can restart Codex yourself after editing settings. When enabled, the gateway decides when to restart the service. On Windows this can affect other `CODEX_HOME` instances.
- **Update proxy.** The first selection comes from Magpie and subsequent choices are saved separately. **跟随全局设置** uses the shared proxy. Named proxies and groups use IDs.
- **Network proxies.** Save named proxies or group them for failover under **设置 → 网络与共享 → 代理管理**. Select proxies independently for upstream requests, plugin downloads, and remote sync. For a custom address, enter the username and password separately.
- **Allowed addresses.** Under **设置 → 网络与共享 → 来源地址限制**, enable **限制远程来源** and enter IP addresses or CIDR ranges. Review the list after duplicates have been removed. Turning the restriction off and saving clears the list. When `MAGPIE_ALLOW_IPS` is set, the panel shows the environment override as read-only.
- **Request retries.** Under **设置 → 模型与路由 → 请求与重试**, separate HTTP status codes with commas or spaces, or enter a range such as `500-599`. Direct responses take precedence over retries. Review the number of overlapping codes before saving.
- **Scheduled backups.** The built-in gateway runs scheduled backups while active. The schedule and destination appear in [backup settings](MAINTENANCE.en.md#back-up-and-restore).

## Network activity and privacy

Usage records stay local. Model requests go to the provider chosen by routing. Release builds omit product analytics, installation IDs, partner promotions, and the built-in OpenTelemetry exporter. External gateways, plugins, and standalone clients control their own connections.

Configure price, region, and exchange rate checks under **设置 → 隐私与安全**. The table covers common network activity.

| Service | When it connects |
| --- | --- |
| GitHub Releases | Builds with the official feed check after startup by default. Disable checks or set a proxy under **关于与更新**. |
| Accounts and quotas | Sign-in, model queries, and balance or quota refreshes contact the relevant service. See [Quotas and alerts](#quotas-and-alerts). |
| Remote sync | A preview reads data from the remote destination. Sync transfers only the [selected items](MAINTENANCE.en.md#sync-computers). |
| Model prices and region checks | Automatic price updates from models.dev and background Claude region checks are disabled by default. Region restrictions can trigger checks before a request. |
| Exchange rates | Updated on demand. When disabled, the app uses cached or built-in rates. |
| Plugin and resource marketplaces | Opening a marketplace fetches its catalog. Community indexes and descriptions use GitHub first. The resource market may load avatars. |
| Icon proxy | The default uses bundled, embedded, or cached icons. A configured `RELAYOUTER_ICON_PROXY` receives the image URL in `?url=`. |

Under **设置 → 隐私与安全**, disable vendor telemetry for supported clients. The embedded gateway checks for newly discovered clients every minute. See the current state in each client’s advanced settings. **MCP 服务遥测** passes opt-out environment variables to compatible services.

## Request bodies and redaction

| Setting | Effect |
| --- | --- |
| 隐私与安全 → 显示请求正文 | Turning this off hides bodies and clears the embedded gateway’s recent body cache. Existing archives remain. |
| 隐私与安全 → 网关会话记录 | Recording stores conversation bodies locally and may include sensitive information. Set time and storage limits separately under **保留策略**. Exceeding either limit removes older records. Review the resulting limits before lowering them. |
| 隐私与安全 → 请求归档 | Archiving works independently of body display. Review **保存位置** and **容量上限** before enabling it. The archive then stores requests, responses, and HTTP headers that may contain sensitive information. |
| 网关 → 请求脱敏 → 规则与设置 | Choose categories, sensitive terms, exceptions, image detection, and providers allowed to receive original text. |
| 网关 → 请求脱敏 → 本机测试 | **文本规则** runs local text rules only. **完整检测** follows gateway settings and can download models or call plugin rules. |

Enable **本地模型未完成脱敏检查时拦截请求** to block requests that require a local masking check if the model cannot finish it. This option applies only to this computer.

Local agents working in folders listed in **项目脱敏例外** (project masking exceptions) or their subfolders may send keys and personal data without masking. An exception applies only when a local agent sends the request, the gateway can identify its project, and no rule requires masking. Click **显示并编辑** to review the list. Enter one absolute local project path per line. Remove a line and save to revoke that exception.

To test text redaction, add `Project Delta` as a temporary sensitive term in **规则与设置**. Open **本机测试**, enter “Summarize the Project Delta meeting notes,” and click **预览结果** to see the match. Remove the term when finished.

![Local test with text rules selected and a preview button](screenshots/mask-test.png)

## Local files

Press `Ctrl+K` and search for **数据目录与迁移**. Check **当前目录** (Active folder). Separate profiles use these locations.

- Installed copies use `%APPDATA%\Relayouter\profiles\<ID>`. Choosing **直接共用** uses Magpie’s folder.
- Portable copies use `data\profiles\<ID>\data` beside the app. Keep the entire outer `data` folder when moving or backing up the app.

The preferences folder is `%APPDATA%\Relayouter` for installed copies and the outer `data` folder for portable copies. The active folder holds providers, routes, keys, plugins, and usage records.

| Path | Contents |
| --- | --- |
| `storage.json` in the preferences folder | Active folder and pending switch |
| `window.json` in the preferences folder | Window, update, and network preferences |
| `display.json` in the preferences folder | Appearance, fonts, pin, and tray settings |
| `relayouter-update-proxy.dat` in the active folder | Update proxy selection protected by Windows DPAPI. Configure it again on a new computer. |
| `relayouter-autobackup.json` in the active folder | Backup schedule |

Profiles share window preferences. Your [first choice](MIGRATION.en.md#choose-a-data-directory) takes effect immediately. Later switches apply on restart. External clients keep their own configuration files. Changing profiles leaves those files in place.

If window preferences are damaged, Relayouter first saves `window.damaged-*.json` alongside the original, then rebuilds preferences. Gateway autostart, background library sync, and automatic update checks pause. Re-enable them in **网络与共享**, **通用**, and **关于与更新** respectively. If the directory is unreadable or backup fails, window preferences last only for this run.
