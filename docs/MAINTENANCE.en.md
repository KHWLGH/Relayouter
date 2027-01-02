[← User guide](README.en.md) · [简体中文](MAINTENANCE.md)

# Backups, sync, and updates

Use a [snapshot](#back-up-and-restore) to restore local settings, an encrypted backup to [move keys to a new computer](#move-to-another-computer), or [remote sync](#sync-computers) to share settings across devices.

<a name="migrate-from-magpie"></a>
<a name="import-from-settings"></a>

Import existing Magpie data [on first launch](MIGRATION.en.md#choose-a-data-directory) or [from Settings](MIGRATION.en.md#import-from-settings).

## Back up and restore

Open **设置 → 备份与恢复** (Backup and restore) and click **立即备份**. Manual and scheduled local snapshots exclude provider and gateway keys. To include transferable sign-ins, enable **备份登录状态** under **备份设置** and keep the snapshot passphrase safe.

A local snapshot restores all the settings it contains. Find it by date in **快照记录** and click **预览与恢复** to see the settings and any plugins to install. When you click **恢复此快照**, Relayouter saves a copy of the current settings first so you can roll back from **快照记录**. It skips sign-ins the current passphrase cannot unlock.

Keep pre-restore copies private. They can contain previous keys encrypted on this device. Rolling back restores the providers and keys changed by that operation. It clears keys for providers that had none and removes providers added by the restore. Expand **查看受影响的供应商和模型 ID** in the preview to check the list. Rollback stops if those providers have changed since the restore. Older copies lack a record of additions and cannot remove them.

Current local snapshots restore saved selections, offline model lists, favorites, and recent models exactly as recorded, including empty lists. Older backups that lack these records leave the local entries intact.

When importing an encrypted backup, select **供应商与路由组** for saved picks and matching rules. Select **偏好设置** to merge offline lists, favorites, and recent models. Recent models from the backup come first in their saved order, followed by local entries missing from the backup. Explicit model visibility choices in the backup take precedence for each client. Unspecified choices keep their local values.

### Move to another computer

1. On the old computer, choose **导出加密备份**. Select **包含供应商、网关等密钥** to include provider and gateway keys. Usage history and transferable sign-ins have separate checkboxes. Set a passphrase and save the file.
2. On the new computer, click **导入加密备份**, enter the passphrase, preview the contents, and restore your selection. Reading or restoring sign-ins requires **发现订阅账号** under **设置 → 隐私与安全**. Make sure external plugin paths, project files, and system credentials work on the new computer.
3. Check the accounts under **供应商**, then [connect your clients](USAGE.en.md#connect-a-client) and [verify a request](USAGE.en.md#verify-a-request).

<a name="missing-requests"></a>

If replies arrive after the restore but no new records appear, [check the gateway connection and usage index](ACTIVITY.en.md#missing-requests).

### Sync computers

Open **设置 → 备份与恢复 → 远端同步**. Before saving a connection, use **临时预览 → 读取预览** for a read-only comparison.

| Service | Connection details |
| --- | --- |
| WebDAV | Directory URL, username, and service password |
| S3-compatible storage | Bucket, access key ID, and secret access key. Enter the endpoint for R2, MinIO, or a similar service. |
| Private GitHub repository | `owner/repo` or `owner/repo/folder` and a token with Contents read and write access for that repository |
| Azure Blob | Paste the complete container SAS URL into **SAS 或账户密钥**, or enter the container URL and account key separately. |

1. Click **配置同步**. Enter the service credentials and a separate sync passphrase. Use the same sync passphrase on every computer connecting to this destination.
2. Choose what to sync, paying particular attention to keys, transferable sign-ins, and redacted conversation titles. Selecting **确认保存在本机** and clicking **仅保存配置** saves the credentials and sync passphrase locally.
3. The default is manual two-way sync. On each computer, click **同步预览** and check each transfer direction before syncing.

**从远端恢复** replaces local settings after saving an encrypted copy. If an undo record exists, you can undo the most recent configuration restore or sync. Undoing a remote restore excludes sign-ins.

## Check for updates

If you want to stop sharing any Artifacts (作品), revoke the links in your current version before upgrading to 0.4.0. This version removes Artifacts, its MCP server, and page sync. Your local files stay in place and published links remain active.

Press `Ctrl+K` and search for **关于与更新**. The current version appears under the app name. Click **检查更新** beside **软件更新**. If this page says a manual update is required, follow the [manual update steps](#update-problems).

![Relayouter 0.4.0 About and updates with automatic checks on and automatic installation off](screenshots/about-release.png)

Installed and portable builds configured with the official feed check GitHub Releases for the matching architecture. The stable channel is the default. Relayouter checks about 10 seconds after launch and, while running, 24 hours after a successful check. Automatic installation is off by default.

1. If an update appears, read **更新日志** and choose **立即更新**. You can also skip a version under **更新选项**. With automatic checks on, **24 小时后提醒** defers the reminder for a day. A manual check still shows skipped versions.
2. The updater waits for usage indexing to finish, takes a snapshot, and keeps the old program. After verifying the package, it replaces `Relayouter.exe` and `Relayouter-Guide`. Portable copies keep `data` and `portable.txt`.
3. Wait until the next launch or choose **立即重启**. Relayouter checks for active requests and tool calls before restarting. Return to this page to see the new version.

### Update problems

- **Manifest unavailable.** Check the network and **更新代理**. Confirm that your channel has a manifest matching your architecture, either `update-windows-amd64.json` or `update-windows-arm64.json`.
- **Permission or filename error.** Use the name `Relayouter.exe` and make sure both its folder and the parent folder are writable.
- **Manual update required.** Take a snapshot and quit with `Ctrl+Q`. Run the new installer for the same architecture. For a portable copy, back up the folder, keep `data` and `portable.txt`, and extract the entire new ZIP into the original directory.
- **Crash on first launch after updating.** If the app wrote its startup marker and exited before desktop initialization finished, the next launch attempts to restore the previous version and skip the faulty one. If recovery fails, follow the prompt to retrieve the program from `.relayouter-previous`. Restore settings from the earlier snapshot if needed.

[GitHub Releases](https://github.com/KHWLGH/Relayouter/releases) lists versions and their files.

### Release history and licenses

Both Chinese interfaces open release notes in Simplified Chinese. Other languages open them in English. Switch between 简体中文 and English at the top of **版本历史** without changing the interface language. The app displays the same [release notes](../CHANGELOG.md) as the repository.

![English release notes for 0.4.0 with a language selector](screenshots/history-en-660.png)

Under **开源许可**, click the component name at the top. Enter `Magpie`, `MyGo`, a font name, or a module path and press `Enter`. Read offline, select text, or use **复制全文** for the complete license and notices.

![Full license with a copy button](screenshots/licenses-660.png)

## Before uninstalling

Before uninstalling, [switch clients back to Magpie](MIGRATION.en.md#switch-back-to-magpie) or restore their previous settings so they no longer send requests to the inactive gateway.

- **From the main window** — In **Agents**, select the client and click **断开接入** (Disconnect). Review and confirm the changes, then quit. This works for both installed and portable copies.
- **During uninstall** — Start the uninstall from **Installed apps** in Windows and choose **打开 Relayouter 检查接入**. For each client, click **预览恢复** (Preview restore) to see the affected files and settings, then click **断开接入**. If a file changed, scan and preview again. Close the window to continue uninstalling.

Restore the original URL, key, and model in each manually configured app. Reopen the clients and check their connections.

![Preview the settings to restore for each connected client](screenshots/uninstall-review.png)

The uninstaller preserves user data and shared folders. Silent uninstall also leaves client settings in place. Portable builds keep settings and usage history in the adjacent `data` folder. Back it up before removing the folder.
