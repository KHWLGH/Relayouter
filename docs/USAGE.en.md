[← User guide](README.en.md) · [简体中文](USAGE.md)

# Quick start

Start with a model and a client. If you already use Magpie, [import a copy of your setup](MIGRATION.en.md) and skip to [connecting your client](#connect-a-client).

## Install and start

Current builds run on Windows x64 (`amd64`) and ARM64 (`arm64`). Check **Settings → System → About → System type** in Windows if you’re unsure which build to use.

<!-- github-only -->
Installers are not yet available. [Build and run Relayouter in PowerShell 7](../README.en.md#get-started) from the repository root. Use `build.ps1` for builds that support separate data directories and imports.
<!-- /github-only -->

- **Installer** — Run `*-setup.exe` and open Relayouter from the Start menu. The app stores settings in your [application data folder](REFERENCE.en.md#local-files).
- **Portable** — Extract `*-portable.zip` to a writable folder and open `Relayouter.exe`. Data lives in the adjacent `data` folder. To move the app, quit first and move the whole directory, including `portable.txt` and `data`.

## Add a model

Choose a connection method under **供应商** (Providers). On first launch, **用量 → 概览** (Usage → Overview) also has shortcuts for adding a provider or signing in.

- **API key** — Click **添加供应商** (Add provider), find the service that issued your key, enter the key, and save.
- **Subscription** — Click **登录订阅** (Sign in), choose your service, and authorize it in your browser.
- **Local model** — Start the Ollama or LM Studio server, then select its preset under **添加供应商 → 本地服务** (Local services).

![Shortcuts for adding a provider, signing in, and restoring a backup](screenshots/first-connection.png)

Select the service in **供应商** and check a model under **可用模型** (Available models). If the list is empty, click **拉取模型** (Fetch models). [More connection options](PROVIDERS.en.md)

## Connect a client

**Agents** lists the clients Relayouter detected, such as Claude Code, OpenCode, Codex, Gemini CLI, and Antigravity CLI. If the gateway is stopped, open **网关 → 网关状态** (Gateway → Status) and click **启动网关**.

### Pick a model in Agents

1. Select a client on the left in **Agents**. For entries with the same name, compare the file paths under **配置预览** (Configuration preview).
2. Under **快捷切换 → 主模型** (Quick switch → Main model), choose an entry with a provider name or **路由组** (Routing group). Entries marked **直连** (Direct) bypass the gateway.
3. Selecting a gateway model connects the client automatically. If **接入网关** (Connect to gateway) still appears at the top right, click it and confirm. Look for **已接入** (Connected) below the client name.
4. Let active tasks finish, then reopen the client to load the new settings.

![Claude Code connected to the gateway, with controls for the main model and reasoning effort](screenshots/agents.png)

### Connect an app or script

For apps with a custom API URL, save the original settings, then enter the [gateway URL, gateway key, and model ID](GATEWAY.en.md). The provider key stays in Relayouter.

## Verify a request

Start a new conversation in the client and send a short message such as “Reply with just OK.” Paid services may charge for this request.

Open **用量 → 请求** (Usage → Requests). In the **全部来源** (All sources) menu at the top, choose **网关** (Gateway). Find the request by time and client, select it, and click **路由** (Route) to see which model answered and how each attempt ended.

![Source filter at the top of the request list and Route button at the bottom](screenshots/requests-peek.png)

The **全部来源** view also includes [direct requests recorded in local sessions](ACTIVITY.en.md#track-direct-requests). If the request is missing under **网关**, see [Missing requests](ACTIVITY.en.md#missing-requests).

You can now [switch models from the tray](ROUTING.en.md#switch-models-from-the-tray). By default, closing the main window leaves the app and gateway running. Press `Ctrl+Q` to quit and stop the embedded gateway.

## Client settings

### Claude Code

Set individual models for Haiku, Sonnet, and Opus in **Agents → Claude Code → 高级设置** (Advanced settings). Choose **跟随主模型** (Follow main model) to use the model selected under **快捷切换**.

### OpenCode

Under **快捷切换**, set **主模型** (Main model) and **轻量模型** (Small model) separately. Reasoning effort options depend on the main model. By default, **高级设置 → 请求协议** (Request protocol) follows the selected model.

### Codex

Check **配置预览** to distinguish Windows and WSL instances by configuration path. The main session and subagents can [use different models](ROUTING.en.md#models-for-different-tasks).

## Restore a client

After you stop the gateway or quit Relayouter, clients still send requests to the configured address.

To go back to the previous settings, select the client in **Agents** and click **断开接入** (Disconnect). Review the changes, confirm, and reopen the client. If the file has changed, click **重新预览** to refresh the preview.

For a manually configured app, restore its original URL, key, and model in the app itself. Then you can disable its key under **网关 → 网关密钥**. To use Magpie again, follow [Switch back to Magpie](MIGRATION.en.md#switch-back-to-magpie).
