<!-- github-only -->
<div align="center">
  <img src="assets/relayouter.png" width="76" alt="Relayouter" />
<!-- /github-only -->

# Relayouter

A native desktop app for managing AI models, accounts, and usage, built on [Magpie](https://github.com/yetone/magpie).

<!-- github-only -->
  <p>
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-475569?style=flat-square&amp;labelColor=1E293B" alt="MIT License" /></a>
    <a href="https://github.com/KHWLGH/Relayouter/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/KHWLGH/Relayouter/ci.yml?branch=main&amp;label=CI&amp;style=flat-square&amp;labelColor=1E293B" alt="Windows x64 and ARM64 builds and tests" /></a>
    <a href="https://github.com/KHWLGH/Relayouter"><img src="https://img.shields.io/github/stars/KHWLGH/Relayouter?label=Stars&amp;color=D97706&amp;logo=github&amp;logoColor=white&amp;style=flat-square&amp;labelColor=1E293B" alt="GitHub stars" /></a>
  </p>
<!-- /github-only -->

[Quick start](docs/USAGE.en.md) · [User guide](docs/README.en.md) · [Migrate from Magpie](docs/MIGRATION.en.md) · [Changelog](CHANGELOG.md) · [简体中文](README.md)
<!-- github-only -->
</div>
<!-- /github-only -->

The local gateway lets Claude Code, OpenCode, Codex, Gemini CLI, Antigravity CLI, and other clients share subscriptions, API keys, and local models. Switch models, adjust reasoning effort, and check remaining quotas from the system tray.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/overview-dark.png" />
  <img src="docs/screenshots/overview-light.png" width="100%" alt="Hourly token usage today and yesterday, usage by model, and remaining account quotas" />
</picture>

## Features

- [Models and routing](docs/ROUTING.en.md) — Assign models to individual clients or share a routing group. Rotate accounts, route by request content, and set up fallbacks.
- [Usage](docs/ACTIVITY.en.md) — Compare token counts and estimated costs by client, provider, or model. With permission to read local sessions, Relayouter can also count requests that bypass the gateway.
- [Request history](docs/ACTIVITY.en.md#find-slow-requests) — Filter by time to first token or output speed and inspect each attempt the gateway made.
- [Conversations](docs/ACTIVITY.en.md#search-and-export-conversations) — Search messages, export Markdown, or continue a conversation in another supported client.
- [Library](docs/WORKSPACE.en.md) — Assign skills, instructions, and MCP servers to clients or projects.

## How Relayouter uses Magpie

Relayouter includes the gateway from Magpie v0.1.8124 and runs independently. You can [import a copy](docs/MIGRATION.en.md) of your Magpie settings and usage history.

[MyGo](https://github.com/egoist/mygo) renders the main window and tray panel natively. Web plugins load WebView2 on demand. A local SQLite index powers search, filtering, and pagination in the request history. Release builds omit upstream product analytics and promotional requests.

Across three launches into Usage with 10,000 synthetic requests on one Windows x64 PC, the median time to see the count was **0.58 seconds** in the Relayouter development build and 1.30 seconds in default Magpie. During a large initial import, Relayouter can show a preview while it builds the local index.

[Feature comparison](docs/COMPARISON.en.md) · [Benchmarks](docs/PERFORMANCE.en.md) · [Network activity and privacy](docs/REFERENCE.en.md#network-activity-and-privacy)

## Get started

Current builds run on Windows x64 and ARM64. The interface is in Simplified Chinese.

<!-- github-only -->
Until the first release, build from source. Install the Go version listed in [go.mod](go.mod), then run these commands in PowerShell 7 from the repository root.

```powershell
.\build.ps1 -Task Build
.\dist\Relayouter.exe
```
<!-- /github-only -->

Under **供应商** (Providers), add an API key, sign in to a subscription, or connect a local model server. Enable a model and select it for your client in **Agents**. The [quick start](docs/USAGE.en.md) shows how to connect and verify your first request.

Apps and scripts that accept a custom API URL can also [connect to the gateway manually](docs/GATEWAY.en.md).

<!-- github-only -->
[Contribute](CONTRIBUTING.en.md) · [Build, test, and release](docs/DEVELOPMENT.en.md) · [Report a security issue](SECURITY.en.md)
<!-- /github-only -->

---

[MIT license](LICENSE) · [Magpie notice](LICENSE-Magpie) · [MyGo notice](LICENSE-MyGo)
