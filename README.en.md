<div align="center">
  <img src="assets/relayouter.png" width="76" alt="Relayouter" />
  <h1>Relayouter</h1>
  <p>Local AI gateway for Windows with tray controls and usage tracking</p>
  <!-- github-only -->
  <p>
    <a href="docs/USAGE.md#安装与启动"><img src="https://img.shields.io/badge/Windows-x64%20%7C%20ARM64-2563EB?style=flat-square&amp;labelColor=1E293B" alt="Windows x64 and ARM64 installation" /></a>
    <a href="https://github.com/egoist/mygo"><img src="https://img.shields.io/badge/MyGo-Native-0284C7?style=flat-square&amp;labelColor=1E293B" alt="MyGo native UI" /></a>
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-475569?style=flat-square&amp;labelColor=1E293B" alt="MIT License" /></a>
    <a href="https://github.com/KHWLGH/Relayouter/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/KHWLGH/Relayouter/ci.yml?branch=main&amp;label=CI&amp;style=flat-square&amp;labelColor=1E293B" alt="Windows x64 and ARM64 builds and tests" /></a>
    <br />
    <a href="https://github.com/KHWLGH/Relayouter/stargazers"><img src="https://img.shields.io/github/stars/KHWLGH/Relayouter?label=Stars&amp;color=D97706&amp;logo=github&amp;logoColor=white&amp;style=flat-square&amp;labelColor=1E293B" alt="GitHub stars" /></a>
    <a href="https://github.com/KHWLGH/Relayouter/releases" title="Asset downloads across the last 30 GitHub releases"><img src="https://flat.badgen.net/github/assets-dl/KHWLGH/Relayouter/total?label=Downloads&amp;labelColor=1E293B&amp;color=059669" alt="Asset downloads across the last 30 GitHub releases" /></a>
    <a href="https://github.com/KHWLGH/Relayouter/issues"><img src="https://img.shields.io/github/issues-raw/KHWLGH/Relayouter?label=Issues&amp;color=C93B2B&amp;style=flat-square&amp;labelColor=1E293B" alt="Open GitHub issues" /></a>
  </p>
  <!-- /github-only -->
  <p>
    <a href="docs/USAGE.md#安装与启动"><strong>Install</strong></a> ·
    <a href="docs/README.md">Guide</a> ·
    <a href="CHANGELOG.md">Changelog</a> ·
    <a href="README.md">简体中文</a>
  </p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/overview-dark.png" />
    <img src="docs/screenshots/overview-light.png" width="100%" alt="Hourly token usage, model shares and remaining account quotas" />
  </picture>
</div>

## When to use Relayouter

- **Share models across apps.** Set up a subscription, API key or local service once for Claude Code, Codex, OpenCode and [other apps and scripts](docs/GATEWAY.md).
- **Route requests by task.** [Send images to a vision model](docs/ROUTING.md#按请求内容选择模型) or [try a backup](docs/ROUTING.md#设置备用模型) when the primary model hits a rate limit.
- **Trace a spike in spending.** Select a peak on the [cost chart](docs/ACTIVITY.md#查找费用峰值) to see the requests, models and cache activity behind it.

## Quick start

The desktop interface and illustrated guides are in Simplified Chinese.

1. Download the [Windows installer or portable ZIP](https://github.com/KHWLGH/Relayouter/releases). Choose `amd64` for Intel or AMD and `arm64` for Windows on ARM. Run the installer or extract the ZIP and open `Relayouter.exe`. [Migrate from Magpie](docs/MAINTENANCE.md#从-magpie-迁移).
2. Under **用量 → 概览**, add a provider (**添加供应商**) or sign in (**登录订阅**). Enable a model under **供应商 → 可用模型**.
3. [Select a gateway model](docs/USAGE.md#接入客户端) under **Agents → 快捷切换**, or [enter the gateway URL and key](docs/GATEWAY.md) in another app. Send a message in a new session and check **用量 → 请求** for the result.

---

Relayouter uses the [Magpie](https://github.com/yetone/magpie) gateway and [MyGo](https://github.com/egoist/mygo) native UI. [MIT License](LICENSE) · [Magpie notice](LICENSE-Magpie) · [MyGo notice](LICENSE-MyGo)
