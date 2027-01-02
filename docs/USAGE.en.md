[← User guide](README.en.md) · [简体中文](USAGE.md)

# Quick start

You need one available model to connect a client. If your client records usage locally, [grant access to its session files](ACTIVITY.en.md#track-direct-requests) to track direct requests. The client can keep its existing configuration.

## Install and start

Check **Settings → System → About → System type** in Windows. Choose a package labeled `windows-amd64` for x64 or `windows-arm64` for ARM64.

[View GitHub Releases](https://github.com/KHWLGH/Relayouter/releases)

- **Installer** — Run `*-setup.exe` and open Relayouter from the Start menu. The default install folder is `%LOCALAPPDATA%\Programs\Relayouter`. Settings live separately in your [application data folder](REFERENCE.en.md#local-files).
- **Portable** — Extract the entire `*-portable.zip` into its own writable folder. Leave `portable.txt` in place and open `Relayouter.exe`. To move the app, press `Ctrl+Q` to quit and move the entire folder, including `data`.

On first launch, the installed app prompts you to [choose a data directory](MIGRATION.en.md#choose-a-data-directory) if it detects Magpie data. If you import your models, continue to [Connect a client](#connect-a-client).

Open **Settings → General → Language** (设置 → 通用 → 界面语言) to switch immediately to Simplified Chinese, Traditional Chinese, English, Japanese, German, or Korean. **System default** (跟随系统) reads the system language at startup and falls back to English for unsupported languages. Upgrades keep an existing language preference.

## Add a model

Choose a connection method under **供应商** (Providers). On first launch, **用量 → 概览** (Usage → Overview) also has shortcuts for adding a provider or signing in.

- **API key** — Click **添加供应商** (Add provider), find the service that issued your key, enter the key, and save.
- **Subscription** — Click **登录订阅** (Sign in), choose your service, and authorize it in your browser.
- **Local model** — Start the Ollama or LM Studio server, then select its preset under **添加供应商 → 本地服务** (Local services).

![Shortcuts for adding a provider, signing in, and restoring a backup](screenshots/first-connection.png)

Open **可用模型** (Available models) for the service. If the list is empty, click **拉取模型** (Fetch models). A check mark means the model is enabled. Press `Ctrl+F` to search by name or ID. Click a model to enable or disable it. Relayouter saves ordinary selections automatically. If **模型列表变更** (Model list changes) opens, review the affected models and selection rules before saving. [More connection options](PROVIDERS.en.md)

## Connect a client

**Agents** lists the clients Relayouter detected, such as Claude Code, OpenCode, Codex, Gemini CLI, and Antigravity CLI. If the gateway is stopped, open **网关 → 网关状态** (Gateway → Status) and click **启动网关**.

### Pick a model in Agents

1. Select a client on the left in **Agents**. For entries with the same name, compare the file paths under **配置预览** (Configuration preview).
2. Under **快捷切换 → 主模型** (Quick switch → Main model), choose an entry with a provider name or **路由组** (Routing group). Entries marked **直连** (Direct) bypass the gateway.
3. Selecting a gateway model connects the client automatically. If **接入网关** (Connect to gateway) still appears at the top right, click it and confirm. Look for **已接入** (Connected) below the client name.
4. Let active tasks finish, then reopen the client to load the new settings.

<picture>
  <source media="(max-width: 680px)" srcset="screenshots/agents.png" />
  <img src="screenshots/agents-wide.png" alt="Claude Code quick switch with reasoning effort controls and a model list on the right showing direct and gateway connections" />
</picture>

### Connect an app or script

For apps with a custom API URL, save the original settings, then enter the [gateway URL, gateway key, and model ID](GATEWAY.en.md). The provider key stays in Relayouter.

## Verify a request

Start a new conversation in the client and send a short message such as “Reply with just OK.” Paid services may charge for this request.

Open **用量 → 请求** (Usage → Requests). In **全部来源** (All sources), choose **网关** (Gateway). Find the request by time and client. For a local request with a route record, select it and click **路由** (Route) to see which model answered and how each attempt ended.

![Source filter at the top of the request list and Route button at the bottom](screenshots/requests-peek.png)

If the request hasn’t appeared yet, press `F5` in **请求** to refresh immediately. Relayouter [batches automatic refreshes](ACTIVITY.en.md#when-usage-refreshes) during sustained traffic.

The **全部来源** view also includes [direct requests recorded in local sessions](ACTIVITY.en.md#track-direct-requests). If the request is missing under **网关**, see [Missing requests](ACTIVITY.en.md#missing-requests).

You can now [switch models from the tray](ROUTING.en.md#switch-models-from-the-tray). By default, closing the main window leaves the app and gateway running. Press `Ctrl+Q` to quit and stop the embedded gateway.

## Client settings

### Claude Code

Set individual models for Haiku, Sonnet, and Opus in **Agents → Claude Code → 高级设置** (Advanced settings). Choose **跟随主模型** (Follow main model) to use the model selected under **快捷切换**.

### OpenCode

Under **快捷切换**, set **主模型** (Main model) and **轻量模型** (Small model) separately. Reasoning effort options depend on the main model. By default, **高级设置 → 请求协议** (Request protocol) follows the selected model.

### Codex

Check **配置预览** to distinguish Windows and WSL instances by configuration path. The main session and subagents can [use different models](ROUTING.en.md#models-for-different-tasks).

### Automatic client maintenance

If gateway models disappear after a client refreshes its settings, select the connected client in **Agents** and open **高级设置**. These options are off by default. Review the scope before enabling one, especially if other apps share the same configuration or service.

| Client | Option | What it does |
| --- | --- | --- |
| DeepSeek Harness, DSH Desktop, DS Bot | 自动修复模型路由 | One switch covers all three. It restores model routes in connected local profiles and new profiles in the same folder, preserving the default session model. |
| OpenMausBot | 自动同步模型列表 | Quit OpenMausBot before enabling this option. It restores the gateway model list if the client overwrites it and keeps the current model. Bot settings are never migrated automatically on Windows. |
| Claude Science | 自动维护后台服务 | Starts and restarts connected services on the host and in running WSL distributions. It may replace old services or services started by other apps when they become idle. Turning it off leaves running services in place. |

Maintenance runs only while the embedded gateway is serving. The installed app remembers your choice per data directory, even after you disconnect and reconnect a client. In the portable app, enable it again after each restart.

## Restore a client

After you stop the gateway or quit Relayouter, clients still send requests to the configured address.

To go back to the previous settings, select the client in **Agents** and click **断开接入** (Disconnect). Review the changes, confirm, and reopen the client. If the file has changed, click **重新预览** to refresh the preview.

For a manually configured app, restore its original URL, key, and model in the app itself. Then you can disable its key under **网关 → 网关密钥**. To use Magpie again, follow [Switch back to Magpie](MIGRATION.en.md#switch-back-to-magpie).
