<!-- github-only -->
<div align="center">
  <img src="assets/relayouter.png" width="76" alt="Relayouter" />
<!-- /github-only -->

# Relayouter

**Switch AI models from the Windows tray. See what each request used and where the time went.**

<!-- github-only -->
[![Windows CI](https://img.shields.io/github/actions/workflow/status/KHWLGH/Relayouter/ci.yml?branch=main&label=Windows%20CI&style=flat-square)](https://github.com/KHWLGH/Relayouter/actions/workflows/ci.yml)
[![MIT](https://img.shields.io/badge/License-MIT-475569?style=flat-square)](LICENSE)
<!-- /github-only -->

[Quick start](docs/USAGE.en.md) · [Migrate from Magpie](docs/MIGRATION.en.md) · [User guide](docs/README.en.md) · [Changelog](CHANGELOG.md) · [简体中文](README.md)

<!-- github-only -->
</div>
<!-- /github-only -->

Relayouter 0.1.0 includes the [Magpie](https://github.com/yetone/magpie) v0.1.8124 gateway. Claude Code, Codex, OpenCode, Gemini CLI, and other clients can share subscriptions, API keys, and local models. Pick a model per client or use the same routing rules across clients.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/overview-dark.png" />
  <img src="docs/screenshots/overview-light.png" width="100%" alt="Hourly token usage today and yesterday, usage by model, and remaining account quotas" />
</picture>

## Everyday tasks

- **[Switch from the tray](docs/ROUTING.en.md#switch-models-from-the-tray)**. Pick a client, change its model or reasoning effort, and check quotas. Routing groups can fall back to another model when you hit a rate limit.
- **[Find slow requests](docs/ACTIVITY.en.md#find-slow-requests)**. Filter by time to first token or measured output speed. Check which model answered and what happened on each attempt.
- **[Review usage and costs](docs/ACTIVITY.en.md)**. Break down usage by client, model, or provider. With your permission, Relayouter can include direct requests from local sessions.
- **[Continue a conversation](docs/ACTIVITY.en.md#continue-in-another-client)**. Search local messages, export Markdown, or pick up the conversation in another supported client.

## Native windows and local history

[MyGo](https://github.com/egoist/mygo) renders the main window and tray panel on the GPU. Web plugins load WebView2 on demand. Preview usage during large imports, then press `Ctrl+G` in the request list to jump to a page with your filters intact once the local SQLite index is ready.

The build removes upstream product analytics and promotional requests.

[Compare with Magpie](docs/COMPARISON.en.md) · [Benchmarks](docs/PERFORMANCE.en.md) · [Network activity and privacy](docs/REFERENCE.en.md#network-activity-and-privacy)

## Get started

Relayouter supports Windows x64 and ARM64. The interface is in Simplified Chinese. Run `*-setup.exe` to install, or extract `*-portable.zip` and open `Relayouter.exe`.

Add an account or API key in **供应商**, enable a model, and select it as the primary model in **Agents**. Existing Magpie users can [import a copy](docs/MIGRATION.en.md). You can also [connect apps with a custom API URL](docs/GATEWAY.en.md).

<!-- github-only -->
[Releases](https://github.com/KHWLGH/Relayouter/releases) · [Build from source](docs/DEVELOPMENT.en.md) · [Contribute](CONTRIBUTING.en.md) · [Report a security issue](SECURITY.en.md)
<!-- /github-only -->

[MIT license](LICENSE) · [Magpie notice](LICENSE-Magpie) · [MyGo notice](LICENSE-MyGo)
