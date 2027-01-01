[← User guide](README.en.md) · [简体中文](COMPARISON.md)

# Relayouter and Magpie

Relayouter 0.1.0 runs independently with the gateway from [Magpie v0.1.8124](https://github.com/yetone/magpie/releases/tag/v0.1.8124). This comparison covers the features and defaults of those two versions on Windows.

## What carries over

- **Providers, keys, and routing groups** are selected by default. Select **登录与账户状态** to include subscription sign-ins and **会话路由与账号亲和性** to preserve route and account choices for existing conversations.
- **Clients and scripts** can keep their gateway URL if the original port is free. If you change ports, reconnect clients in **Agents** and [update manually entered URLs](GATEWAY.en.md#app-settings).
- **Usage and quota history** remains searchable by date, source, and model. Relayouter builds an index in the background the first time it reads the imported records.
- **Skills, MCP servers, and plugins** can move with your resources. Check local project and file paths. Imported third-party plugins start disabled. [Review permissions](WORKSPACE.en.md#review-plugin-permissions) and enable them individually.

## Desktop UI and request history

| Feature | Magpie | Relayouter |
| --- | --- | --- |
| Window and tray panel | WebView2 | [MyGo](https://github.com/egoist/mygo) draws both. Web plugins load WebView2 on demand. |
| Request history | Block indexes and cached results | A local SQLite index for paging and filtering |
| [Slow requests](ACTIVITY.en.md#find-slow-requests) | Shows time to first token and output speed | Also filters by wait time or measured speed and charts the results |
| CSV export | Time to first token and total time | Adds measured output speed and the estimated lower bound in separate columns |

In the [development benchmarks](PERFORMANCE.en.md), Relayouter showed the usage preview sooner and was quicker to switch to Requests, jump between pages and apply filters. Across the tray, open, hide and reopen cycle, private working set averaged 53.1 MiB for Relayouter and 87.4 MiB for default Magpie. Magpie returned the first complete list and chart sooner on a fresh import of 100,000 records. Magpie lightweight used the least memory 70 seconds after closing the window.

## Compatibility differences

| Feature | Magpie | Relayouter |
| --- | --- | --- |
| [Pausing forwarding](REFERENCE.en.md#gateway-and-processes) | Disconnects clients on pause and reconnects them on resume | Clients keep the gateway address. Restart the gateway to resume or restore each client independently. |
| Lookup by session ID | Accepts partial IDs, ignoring case | Requires a full, case-sensitive ID. You can also [search local messages](ACTIVITY.en.md#search-and-export-conversations). |
| [New request archives](REFERENCE.en.md#request-bodies-and-redaction) | Local, S3, or Azure Blob according to sync settings | The embedded gateway writes new archives locally. S3 and Azure remain available for [backup sync](MAINTENANCE.en.md#sync-computers). |
| [Product telemetry](REFERENCE.en.md#network-activity-and-privacy) | Analytics can be turned off in settings | Release builds omit analytics, installation IDs, partner promotions, and the embedded OpenTelemetry exporter. |

## Migrating from Magpie

After you [import a copy](MIGRATION.en.md), the apps store their gateway data separately. You can [switch back to Magpie](MIGRATION.en.md#switch-back-to-magpie) or [restore the original client settings](USAGE.en.md#restore-a-client).

<!-- github-only -->
For implementation details, see [compatibility coverage](DEVELOPMENT.en.md#compatibility-coverage), the [request index](../internal/stats/index.go), [build adaptations](../internal/enginebuild/main.go), and [packaged tests](../internal/backend/packaged_test.go).
<!-- /github-only -->
