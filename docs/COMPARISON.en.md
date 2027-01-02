[← User guide](README.en.md) · [简体中文](COMPARISON.md)

# Relayouter and Magpie

Relayouter 0.4.0 runs independently with the gateway from [Magpie v0.1.8292](https://github.com/yetone/magpie/releases/tag/v0.1.8292). This comparison covers the features and defaults of both apps on Windows.

## Settings and data

- **Interface language** uses the same six languages and system detection rules as Magpie. Relayouter saves your choice locally, so changing it leaves Magpie’s language unchanged.

- **Providers, keys, and routing groups** are selected by default. Select **登录与账户状态** to include subscription sign-ins and **会话路由与账号亲和性** to preserve route and account choices for existing conversations.
- **Clients and scripts** can keep their gateway URL if the original port is free. If you change ports, reconnect clients in **Agents** and [update manually entered URLs](GATEWAY.en.md#app-settings).
- **Usage and quota history** is selected by default. Filter request records by date, source, or model.
- **Skills and MCP servers** can move with your library. Check project and file paths. Import third-party plugins separately with **第三方插件与授权**. They start disabled. [Review permissions](WORKSPACE.en.md#review-plugin-permissions) and enable them individually.

## Desktop UI and request history

| Feature | Magpie | Relayouter |
| --- | --- | --- |
| Window and tray panel | WebView2 | [MyGo](https://github.com/egoist/mygo) draws both. Web plugins load WebView2 on demand. |
| Request history | Block indexes and cached results | Builds or updates a local SQLite index in the background at startup for paging and filtering |
| [Slow requests](ACTIVITY.en.md#find-slow-requests) | Shows time to first token and output speed | Also filters by wait time or measured speed and charts the results |
| CSV export | Time to first token and total time | Adds measured output speed and the estimated lower bound in separate columns |

During the initial import, Relayouter can show today’s request count while it builds the index. It reuses the index after a restart and keeps the trend chart when you change pages with the same filters. The [benchmarks](PERFORMANCE.en.md) cover startup, restoring the window, initial indexing, and subsequent queries.

## Compatibility differences

| Feature | Magpie | Relayouter |
| --- | --- | --- |
| [Pausing forwarding](REFERENCE.en.md#gateway-and-processes) | Disconnects clients on pause and reconnects them on resume | Clients keep the gateway address. Restart the gateway to resume or restore each client independently. |
| Lookup by session ID | Accepts partial IDs, ignoring case | Requires a full, case-sensitive ID. You can also [search local messages](ACTIVITY.en.md#search-and-export-conversations). |
| [New request archives](REFERENCE.en.md#request-bodies-and-redaction) | Local, S3, or Azure Blob according to sync settings | The embedded gateway writes new archives locally. S3 and Azure remain available for [backup sync](MAINTENANCE.en.md#sync-computers). |
| [Artifacts](MIGRATION.en.md#choose-what-to-import) | Manage, share, and sync artifacts | Version 0.4.0 removes Artifacts and its MCP server. Import and sync skip artifact files. |
| [Product telemetry](REFERENCE.en.md#network-activity-and-privacy) | Analytics can be turned off in settings | Release builds omit analytics, installation IDs, partner promotions, and the embedded OpenTelemetry exporter. |

## Migrating from Magpie

After you [import a copy](MIGRATION.en.md), the apps store their gateway data separately. Both can still modify the same client configuration. You can [switch back to Magpie](MIGRATION.en.md#switch-back-to-magpie) or [restore the original client settings](USAGE.en.md#restore-a-client).

For implementation details, see [compatibility coverage](DEVELOPMENT.en.md#compatibility-coverage), the [request index](../internal/stats/index.go), [build adaptations](../internal/enginebuild/main.go), and [packaged tests](../internal/backend/packaged_test.go).
