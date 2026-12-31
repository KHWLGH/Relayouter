[← Relayouter](../README.en.md) · [简体中文](COMPARISON.md) · [Benchmark report](BENCHMARKS.en.md)

# Relayouter and Magpie

Relayouter uses Magpie for its gateway, provider integrations and routing. Both support shared subscriptions, model switching from the tray, failover and usage tracking. The [benchmark report](BENCHMARKS.en.md) identifies the common Magpie version and test machine.

## On Windows

| Task | Relayouter | Magpie |
| --- | --- | --- |
| Open the main window and tray | Native MyGo controls. [Web plugins](WORKSPACE.md#检查插件权限) load WebView2 on demand. | Wails and WebView2. Light mode can release hidden WebView2 windows. |
| Browse request history | A separate process indexes the ledger and permitted local sessions in SQLite. The main window reads one page at a time. | Magpie uses its own ledger index and session request cache. |
| Control background traffic | Release builds omit product analytics, the installation ID and requests for partner listings. | Privacy settings let you disable product analytics. |

In Relayouter, press `Ctrl+K` in the [tray panel](ROUTING.md#从托盘切换模型) to find a client, then use the arrow keys and `Enter` to pick a model. To investigate a [cost spike](ACTIVITY.md#查找费用峰值), select a peak, check cache reads and writes, then follow the [request ID](ROUTING.md#核对实际模型) through each retry.

Model calls, update checks and plugins can still [access the network](REFERENCE.md#联网与隐私).

## Which app fits your setup?

Try Relayouter for native Windows x64 or ARM64 controls in Simplified Chinese, or to try a copy of your existing configuration and keep future changes separate.

If tray memory matters most, check the [light mode results](BENCHMARKS.en.md). Choose Magpie if you run on macOS, Linux or Docker, or rely on the full CLI, the terminal or web interface, or the built-in OpenTelemetry exporter.

[Import a copy](MAINTENANCE.md#从-magpie-迁移) to keep future changes separate. Sharing a directory lets both apps write to the same configuration and ledger. Either way, connecting a client edits that client's local configuration.

<!-- github-only -->
[Dependency versions](../go.mod) · [Release build changes](../internal/enginebuild/main.go) · [Usage index](../internal/stats/index.go)
<!-- /github-only -->
