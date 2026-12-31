# 0.1.0 - 2026-12-31

**English** | [简体中文](zh-CN.md)

The first release of Relayouter for Windows lets you connect agents to models, monitor usage, and trace requests.

## Models and gateway

- Add an API provider or sign in with a subscription. Choose the main model, subagent models, and reasoning effort for each agent. Switch models from the system tray.
- Limit each gateway key to specific models, upstream accounts, and budgets. Set a fallback order for rate-limited requests.

## Usage and sessions

- A local SQLite index speeds up pagination, filtering, and repeat queries in large request histories.
- Review tokens, costs, and quotas by model, provider, or agent. Open a request to check its status, latency, and actual route.
- Search local sessions by title or message, export selected conversations, or resume a session in another client.

## Resources and privacy

- Assign skills, instructions, and MCP servers from the library. Use Magpie plugin pages and panels, and manage their read permissions, external links, and automatic updates.
- Review the source file before removing a discovered hook or MCP server. Relayouter checks for changes even when the file size and timestamp match, then backs up the original before writing.
- Usage records stay local. This build removes product analytics, promotional requests, and built-in telemetry exporters. Configure request body visibility, archiving, and redaction separately.

## Data and updates

- Choose a Windows x64 or ARM64 installer or portable ZIP. When the installed app first detects Magpie data, import selected items, start fresh, or confirm sharing the directory. Portable copies keep settings and profiles in `data` beside the app.
- Preview and confirm settings restoration for each connected agent before uninstalling. The uninstaller preserves user data and shared directories.
- Create local snapshots and encrypted backups. Sync and restore through WebDAV, S3-compatible storage, private GitHub repositories, or Azure Blob Storage.
- Check GitHub Releases for updates matching the app architecture by default. Choose stable or preview releases. Automatic installation is off by default. The updater takes a snapshot, prefers delta downloads, and verifies signatures.
- Open the project with the Star on GitHub button beside the app name. Read release notes in Chinese or English and search, read, or copy full license texts in the app.
- The offline manual updates with the app. It covers connecting Codex, tracing rate limits and fallbacks, assigning skills, and migrating data.

## Desktop and compatibility

- Relayouter builds the usage index in the background at tray startup and initializes the renderer when the main window first opens. After 20 seconds back in the tray, it releases rendering resources and keeps the current page and filters.
- Relayouter imports existing appearance, tray, gateway startup, update proxy, and scheduled backup preferences on first use, then saves them independently.
- Model selectors and reasoning controls line up in the tray. Settings and quick search show only options that Relayouter supports.
- Fixed detection and restoration of status lines and built-in MCP commands for Codex and Claude Code. Fewer dependencies and compressed assets reduce the Windows package size.
