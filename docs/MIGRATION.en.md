[← User guide](README.en.md) · [简体中文](MIGRATION.md)

# Migrate from Magpie

Choose **导入副本** (Import a copy) to keep your original Magpie setup. Relayouter copies the selected data into a new folder. Each app then stores its own providers, routes, and usage history.

**Client settings can still be shared.** If both apps manage the same OpenCode configuration, changing the model affects the next OpenCode launch. Note the client configuration path, current model, and gateway URL. Let active requests finish and quit Magpie from the tray to free the port and stop writes during the copy.

## Choose a data directory

On first launch, the installed app shows the source folder if it detects local Magpie data. Gateway services start after you choose a folder. Select **取消并退出** (Cancel and quit) to decide next time.

![Source directory and three options when Relayouter finds Magpie data](screenshots/first-storage.png)

- **导入副本** (Import a copy) starts with your existing setup. Each app saves subsequent changes separately.
- **独立空白** (Start fresh) uses defaults and an empty usage history. You can explore without copying keys and import later.
- **直接共用** (Share the directory) lets both apps read and write the same providers, keys, and usage records. Back up first because deletions and restores affect both apps.

Portable builds create a separate directory automatically and omit the shared option. Relayouter also creates a directory if it finds no Magpie data. In either case, [import from Settings](#import-from-settings).

## Choose what to import

The preview shows the source path, file counts, and any read errors. The importer skips runtime files, caches, and unknown items. Settings, resources, and plugins can contain credentials and local paths.

By default, Relayouter imports providers, routes, and keys (**供应商、路由和密钥**), settings and profiles (**设置与配置方案**), library items, artifacts, and memory (**资源库、作品与记忆**), and usage and quota history (**用量与额度历史**). Both provider and gateway keys are included. Relayouter manages update preferences separately.

The following options start unchecked. Select them individually as needed.

- **登录与账户状态** copies supported sign-in files. Check whether accounts need authorization again.
- **会话路由与账号亲和性** preserves session routes and account choices when still valid. It includes session and account identifiers. If the source contains `providers.json`, import providers too. Expired bindings and unavailable accounts remain unavailable.
- **会话、请求归档与回收站** includes conversations, request archives, and trash. For usage history alone, the default selection is enough.
- **第三方插件与授权** brings over third-party plugins, permissions, and page order. The plugins and automatic updates start disabled. [Review permissions](WORKSPACE.en.md#review-plugin-permissions) before enabling them individually.
- **备份计划与本机快照** copies the schedule and snapshots stored in the source folder. Automatic backups use a new folder. Check external backup locations separately.

Click **下一步** (Next) and review the source, destination, and selected items. Relayouter creates a new folder under `profiles`. On first launch, choose **导入副本并启动** (Import and start). Refresh the preview if the source changed.

## Import from Settings

1. Open **设置 → 备份与恢复 → 数据目录与迁移** (Settings → Backup and restore → Data directory and migration). Note **当前目录** so you can return to it.
2. Choose **从 Magpie 导入** for a local Magpie installation. For other sources, choose **选择其他目录** and open the folder that directly contains `providers.json`, `settings.json`, or usage records. For a portable Relayouter copy, check **当前目录** in the original app. The usual path is `data\profiles\<ID>\data`.
3. Select the items, click **下一步** to check the destination, then choose **复制到独立目录**. New data still goes to the original directory until you restart.
4. Click **立即重启**. Return here to see the new path under **当前目录**. Before restarting, **取消切换** cancels the switch and keeps the copy.

![Data directory and migration controls under Backup and restore](screenshots/backup-compact.png)

## Verify the connection

1. Check **供应商** for your accounts, enabled models, and group members. If you imported projects, check their paths.
2. Open **网关 → 网关状态**. Importing a copy on first launch preserves Magpie’s paused state unless Relayouter already has a startup preference. Click **启动网关** to start forwarding. If the port is busy, quit the other gateway or [change ports](GATEWAY.en.md#ports-and-lan-access).
3. Check the URL under **Agents → 配置预览**. [Reconnect](USAGE.en.md#connect-a-client) any clients disconnected by a previous pause. If the port changed, also update manually configured apps.
4. Reopen the client and [verify a gateway request](USAGE.en.md#verify-a-request) in a new conversation. If you imported usage history, switch back to **全部来源** (All sources) and choose an earlier date to check those records.

## Switch back to Magpie

1. Let requests finish, then press `Ctrl+Q` to quit Relayouter and release its port. Closing the window usually leaves the app running in the tray.
2. Start Magpie and check that its gateway uses the original port. Select the model for the original client instance and reconnect if needed. Restore the original URL, key, and model in manually configured apps.
3. Reopen the client, send a message, and look for the request in Magpie.

If you imported a copy, usage and other gateway data from the trial stay in it. If you shared a directory, quitting leaves changes to that directory in place.

To switch data folders, select the original folder under **数据目录与迁移**, restart, and check the client’s address. To return to the settings used before connection, [preview and restore the client configuration](USAGE.en.md#restore-a-client) before quitting. The original settings may point to Magpie.
