# 0.1.0 - 2026-12-31

**English** | [简体中文](zh-CN.md)

The first release of Relayouter includes the Magpie gateway and uses MyGo to render the main window and tray panel.

## Models and gateway

- Share subscriptions, API keys, and local models across clients. Switch models and adjust reasoning effort from the tray.
- Routing groups can select models by request content and switch to a fallback after a rate limit. Each gateway key can have its own models, accounts, and budget.
- Before stopping the gateway, review active requests, sessions waiting for tool results, and connected clients. Preview and restore settings for each client.

## Usage and conversations

- View token counts and estimated costs by client, provider, or model. Grant access to local sessions to include direct requests.
- Search the local SQLite request index by requested model, responding model, reasoning effort, or full session ID. Press Ctrl+G to jump to a page.
- Filter slow requests by time to first token or measured output speed, chart the results, or export CSV. Route details show the status and duration of each attempt.
- Search local conversations by title or message, export multiple sessions as Markdown, or continue in another supported client.

## Resources and privacy

- Assign skills, instructions, and MCP servers to clients and projects. Relayouter checks and backs up the source file before removing a locally discovered hook or MCP server.
- Plugins retain their page order from Magpie. Manage read access, external links, and automatic updates for each plugin.
- Configure request body visibility, archiving, and redaction separately. Release builds omit product analytics, promotional requests, and built-in telemetry exporters.

## Data and updates

- Windows x64 and ARM64 builds come in installed and portable editions. Installed copies can import Magpie data, start fresh, or share the original folder. Portable copies use the data folder beside the app.
- The first import preserves the gateway’s paused state. You can also keep existing session routes and account choices.
- Create local snapshots and encrypted backups. Sync through WebDAV, S3-compatible storage, private GitHub repositories, or Azure Blob.
- Choose stable or preview updates. The updater creates a snapshot, prefers delta downloads, verifies signatures, and updates the bilingual offline guide. Automatic installation is disabled by default.
- Restore client settings individually before uninstalling. The uninstaller keeps user data and shared folders.

## Desktop and compatibility

- Relayouter builds the usage index in the background on tray startup. The renderer initializes when the main window first opens. After 20 seconds minimized or in the tray, Relayouter releases rendering resources and keeps the current page and filters.
- Appearance, tray, gateway startup, update proxy, and backup preferences carry over initially. Relayouter saves subsequent changes separately.
- Fixed detection and restoration of status lines and built-in MCP commands for Codex and Claude Code.
