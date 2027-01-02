<div align="center">
  <img src="assets/relayouter.png" width="88" alt="Relayouter" />

# Relayouter

A native desktop app for managing AI models, accounts, and usage, built on [Magpie](https://github.com/yetone/magpie).

  <p>
    <a href="CHANGELOG.md"><img src="https://img.shields.io/badge/Version-0.3.0-2563EB?style=flat-square&amp;labelColor=1E293B" alt="Version 0.3.0" /></a>
    <a href="https://github.com/KHWLGH/Relayouter/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/KHWLGH/Relayouter/ci.yml?style=flat-square&amp;labelColor=1E293B&amp;branch=main&amp;label=CI&amp;logo=githubactions&amp;logoColor=white" alt="x64 and ARM64 builds and tests" /></a>
    <a href="https://github.com/KHWLGH/Relayouter/issues"><img src="https://img.shields.io/github/issues/KHWLGH/Relayouter?style=flat-square&amp;labelColor=1E293B&amp;label=Issues&amp;color=0F766E" alt="Open GitHub issues" /></a>
    <a href="https://github.com/KHWLGH/Relayouter/releases"><img src="https://img.shields.io/github/downloads/KHWLGH/Relayouter/total?style=flat-square&amp;labelColor=1E293B&amp;label=Downloads&amp;color=059669&amp;logo=github&amp;logoColor=white" alt="Total GitHub release asset downloads" /></a>
    <a href="https://github.com/KHWLGH/Relayouter"><img src="https://img.shields.io/github/stars/KHWLGH/Relayouter?style=flat-square&amp;labelColor=1E293B&amp;label=Stars&amp;color=D97706&amp;logo=github&amp;logoColor=white" alt="GitHub stars" /></a>
    <br />
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-475569?style=flat-square&amp;labelColor=1E293B" alt="MIT license" /></a>
    <a href="go.mod"><img src="https://img.shields.io/github/go-mod/go-version/KHWLGH/Relayouter?style=flat-square&amp;labelColor=1E293B&amp;label=Go&amp;color=087EA4&amp;logo=go&amp;logoColor=white" alt="Go version" /></a>
    <a href="https://github.com/egoist/mygo/tree/v0.11.1"><img src="https://img.shields.io/badge/MyGo-v0.11.1-4F46E5?style=flat-square&amp;labelColor=1E293B" alt="MyGo v0.11.1" /></a>
    <a href="https://github.com/yetone/magpie/releases/tag/v0.1.8292"><img src="https://img.shields.io/badge/Magpie-v0.1.8292-0F766E?style=flat-square&amp;labelColor=1E293B" alt="Magpie v0.1.8292" /></a>
    <a href="docs/USAGE.en.md#install-and-start"><img src="https://img.shields.io/badge/Arch-x64%20%7C%20ARM64-475569?style=flat-square&amp;labelColor=1E293B" alt="x64 and ARM64 support" /></a>
    <a href="https://linux.do/"><img src="https://img.shields.io/badge/LINUX%20DO-Community-0F172A?style=flat-square&amp;labelColor=1E293B&amp;logo=linux&amp;logoColor=white" alt="LINUX DO Community" /></a>
  </p>

  <p>
    <strong>English</strong> · <a href="README.md">中文</a> |
    <a href="https://github.com/KHWLGH/Relayouter/releases">Download</a>&nbsp;
    <a href="docs/USAGE.en.md">Quick&nbsp;start</a>
    <br />
    <a href="docs/README.en.md">Guide</a>&nbsp;
    <a href="docs/MIGRATION.en.md">Migration</a>&nbsp;
    <a href="docs/PERFORMANCE.en.md">Benchmarks</a>&nbsp;
    <a href="CHANGELOG.md">Changes</a>
  </p>
</div>

Relayouter’s built-in gateway lets Claude Code, OpenCode, Codex, Gemini CLI, Antigravity CLI, and other clients share subscriptions, API keys, and local models. Switch models, adjust reasoning effort, and check remaining quotas from the system tray.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/overview-dark.png" />
  <img src="docs/screenshots/overview-light.png" width="100%" alt="Hourly token usage today and yesterday, usage by model, and remaining account quotas" />
</picture>

## Features

- [Models and routing](docs/ROUTING.en.md) — Assign models to individual clients or share a routing group. Rotate accounts, route by request content, and set up fallbacks.
- [Usage](docs/ACTIVITY.en.md) — Compare token counts and estimated costs by client, provider, or model. With permission to read local sessions, Relayouter can also count requests that bypass the gateway.
- [Request history](docs/ACTIVITY.en.md#find-slow-requests) — Filter by time to first token or measured output speed and inspect each routing attempt.
- [Conversations](docs/ACTIVITY.en.md#search-and-export-conversations) — Search messages, export Markdown, or continue a conversation in another supported client.
- [Library](docs/WORKSPACE.en.md) — Assign skills, instructions, and MCP servers to clients or projects.

## How Relayouter uses Magpie

The Relayouter development build includes the gateway from Magpie v0.1.8292. It runs without a separate Magpie installation and can [import a copy](docs/MIGRATION.en.md) of your settings and usage history. Release builds omit upstream product analytics and promotional requests.

[MyGo](https://github.com/egoist/mygo) renders the main window and tray panel natively on the GPU. Web plugins load WebView2 on demand. The Usage page can show today’s request count while Relayouter builds a local SQLite index. Once the index is ready, `Ctrl+G` jumps to a page in the request history without clearing your filters.

In a three-run comparison with 10,000 simulated requests on the same PC, the median time from launch to the first visible count was 0.63 seconds in Relayouter 0.1.0 and 1.37 seconds in Magpie’s default mode.

[Feature comparison](docs/COMPARISON.en.md) · [Benchmarks](docs/PERFORMANCE.en.md) · [Network activity and privacy](docs/REFERENCE.en.md#network-activity-and-privacy)

## Get started

Relayouter supports Windows x64 and ARM64. The interface can follow your system language. To choose Simplified Chinese, Traditional Chinese, English, Japanese, German, or Korean, open **Settings → General → Language**.

Run `*-setup.exe` to install the app, or extract `*-portable.zip` and open `Relayouter.exe`.

In **供应商** (Providers), add an API key, sign in to a subscription, or connect a local model server. Enable the models you need under **可用模型** (Available models), then choose a main model for each client in **Agents → 快捷切换** (Quick switch). The [quick start](docs/USAGE.en.md) shows how to connect and verify your first request.

Apps and scripts that accept a custom API URL can also [connect to the gateway manually](docs/GATEWAY.en.md).

[Build from source](docs/DEVELOPMENT.en.md) · [Contribute](CONTRIBUTING.en.md) · [Report a security issue](SECURITY.en.md)

## Community

- Thanks to everyone at [LINUX DO](https://linux.do/).
- Report bugs or request features in [GitHub Issues](https://github.com/KHWLGH/Relayouter/issues).

---

[MIT license](LICENSE) · [Magpie notice](LICENSE-Magpie) · [MyGo notice](LICENSE-MyGo)
