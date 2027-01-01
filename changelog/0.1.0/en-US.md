# 0.1.0 - 2027-01-01

**English** | [简体中文](zh-CN.md)

Relayouter 0.1.0 is a native desktop app built on the Magpie v0.1.8124 gateway. It manages models, accounts, and usage across multiple clients.

## Desktop and request history

- MyGo renders the main window and tray panel natively on the GPU. After the window has been hidden for a while, Relayouter releases rendering resources but keeps the page, scroll position, and filters.
- A local SQLite index builds in the background. You can preview usage during the initial import, then filter by model, provider, or full session ID and jump to a page with Ctrl+G.
- Find slow requests by time to first token or measured output speed. Check trends and individual routing attempts. CSV exports separate measured speed from the estimated lower bound.

## Models and gateway

- Clients can share subscriptions, API keys, and local models. Switch models, adjust reasoning effort, and check remaining quotas from the system tray.
- Routing groups can select models by request content and switch to a fallback after a rate limit. Set model, account, and budget limits for each gateway key.
- Before stopping the gateway, review active requests, sessions waiting for tool results, and connected clients. Restore individual client settings as needed.

## Conversations, resources, and privacy

- Compare token counts and estimated costs by client, provider, or model. Grant access to local sessions to include direct requests.
- Search conversations by title or message, export multiple sessions as Markdown, or continue in another supported client.
- Assign skills, instructions, and MCP servers to clients or projects. Manage plugin permissions, external links, and automatic updates separately.
- Configure request body visibility, archiving, and redaction separately. The build removes upstream product analytics, promotional requests, and built-in telemetry exporters.

## Migration and maintenance

- Windows x64 and ARM64 are supported. Installed copies can import Magpie data, start fresh, or share the original folder. Portable copies use the data folder beside the app.
- An import during initial setup respects the gateway’s paused state unless a startup preference takes precedence. You can also import session routes and account choices.
- Create local snapshots and encrypted backups. Sync through WebDAV, S3-compatible storage, private GitHub repositories, or Azure Blob.
- Stable and preview updates both verify signatures. Automatic installation is off by default. The installer and portable archive both include the Chinese and English offline guides.
