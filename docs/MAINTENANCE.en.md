[← User guide](README.en.md) · [简体中文](MAINTENANCE.md)

# Backups, sync, and updates

Local snapshots restore settings and exclude keys. To transfer your settings and API keys to another computer, export an encrypted backup. Use remote sync to share settings across devices.

<a name="migrate-from-magpie"></a>
<a name="import-from-settings"></a>

Import existing Magpie data [on first launch](MIGRATION.en.md#choose-a-data-directory) or [from Settings](MIGRATION.en.md#import-from-settings).

## Back up and restore

Open **设置 → 备份与恢复** (Backup and restore) and click **立即备份** to create a snapshot. To restore one, select it by date under **快照记录**, click **预览与恢复**, and choose the items to restore.

### Move to another computer

1. On the old computer, click **导出加密备份**. Choose settings, keys, usage history, or sign-ins, set a passphrase, and save the file. To include sign-ins, first enable **发现订阅账号** under **隐私与安全**.
2. On the new computer, click **导入加密备份**, enter the passphrase, preview the contents, and restore your selection. Check external plugin paths, project files, and system credentials on the new machine.
3. Check the accounts under **供应商**, then [connect your clients](USAGE.en.md#connect-a-client) and [verify a request](USAGE.en.md#verify-a-request).

<a name="missing-requests"></a>

If replies arrive after the restore but no new records appear, [check the gateway connection and usage index](ACTIVITY.en.md#missing-requests).

### Sync computers

Under **远端同步 → 配置同步**, choose a service and enter connection details and a sync passphrase. Service credentials and the passphrase stay on this computer.

| Service | Connection details |
| --- | --- |
| WebDAV | Service URL and account |
| S3-compatible storage | Endpoint, including R2 or MinIO |
| Private GitHub repository | Repository and a token with Contents read and write access |
| Azure Blob | Full container SAS URL in **SAS 或账户密钥** |

The default is manual two-way sync. Start on the computer with the most complete setup. Click **临时预览** for a read-only comparison. Save the settings, click **同步预览**, and check the direction of each transfer before syncing. Preview on the other computer as well. Keys, sign-ins, and conversation titles each have their own option.

Use **从远端恢复** to replace local settings. Relayouter keeps an encrypted copy first. You can undo the last configuration restore or sync. Handle sign-ins separately.

## Check for updates

Press `Ctrl+K` and search for **关于与更新**. The current version appears under the app name. Click **检查更新** beside **软件更新**.

![About and updates with automatic checks on and automatic installation off](screenshots/about-release.png)

Both packages check GitHub Releases for updates that match the installed architecture. The stable channel is the default. Relayouter checks about 10 seconds after launch and then every 24 hours after a successful check. A dot on Settings indicates an available update. Automatic installation is disabled by default.

1. Read **更新日志** and choose **立即更新**. If you’re busy, use **更新选项** to defer for 24 hours or skip this version. A manual check shows skipped versions again.
2. The updater takes a snapshot and keeps the old program. It tries a delta first and downloads a full archive if the patch is missing or fails. After verifying the signature, it replaces `Relayouter.exe` and `Relayouter-Guide`. Portable installs keep `data` and `portable.txt`.
3. Wait until the next launch or choose **立即重启**. Relayouter checks for active requests and tool calls before restarting. Return to this page to see the new version.

### Update problems

- **Manifest unavailable.** Manifests appear with the first release. Check [Releases](https://github.com/KHWLGH/Relayouter/releases) for `update-windows-amd64.json` or `update-windows-arm64.json` on your channel. If present, check the network and **更新代理**.
- **Permission or filename error.** Use the name `Relayouter.exe` and make sure both its folder and the parent folder are writable.
- **Manual update required.** Take a snapshot and quit with `Ctrl+Q`. Run the new installer for the same architecture. For a portable copy, back up the folder, keep `data` and `portable.txt`, and extract the entire new ZIP into the original directory.
- **Crash on first launch after updating.** If the app wrote its startup marker and exited before desktop initialization finished, the next launch attempts to restore the previous version and skip the faulty one. If recovery fails, follow the prompt to retrieve the program from `.relayouter-previous`. Restore settings from the earlier snapshot if needed.

### Release history and licenses

Switch between 简体中文 and English at the top of **版本历史**. The app displays the same [release notes](../CHANGELOG.md) as the repository.

![Release history with a language selector](screenshots/history-en-660.png)

Under **开源许可**, click the component name at the top. Enter `Magpie`, `MyGo`, a font name, or a module path and press `Enter`. Read offline, select text, or use **复制全文** for the complete license and notices.

![Full license with a copy button](screenshots/licenses-660.png)

## Before uninstalling

Before uninstalling, [switch clients back to Magpie](MIGRATION.en.md#switch-back-to-magpie) or restore their previous settings so they no longer send requests to the inactive gateway.

- **From the main window** — In **Agents**, select the client and click **断开接入** (Disconnect). Review and confirm the changes, then quit. This works for both installed and portable copies.
- **During uninstall** — Start the uninstall from **Installed apps** in Windows and choose **打开 Relayouter 检查接入**. For each client in the review window, click **预览恢复** (Preview restore), check the files and settings, and confirm **断开接入**. If a file changed, scan and preview again. Close the window to continue uninstalling.

Restore the original URL, key, and model in each manually configured app. Reopen the clients and check their connections.

![Preview the settings to restore for each connected client](screenshots/uninstall-review.png)

The uninstaller preserves user data and shared folders. Silent uninstall also leaves client settings in place. Portable builds keep settings and usage history in the adjacent `data` folder. Back it up before removing the folder.
