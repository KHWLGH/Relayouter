<!-- github-only -->
<div align="center">
  <img src="assets/relayouter.png" width="76" alt="Relayouter" />
<!-- /github-only -->

# Relayouter

Native Windows AI gateway built on Magpie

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

[**Install**](docs/USAGE.md#安装与启动) · [Guide](docs/README.md) · [Changelog](CHANGELOG.md) · [简体中文](README.md)

  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/overview-dark.png" />
    <img src="docs/screenshots/overview-light.png" width="100%" alt="Hourly token usage, model shares and remaining account quotas" />
  </picture>
<!-- github-only -->
</div>
<!-- /github-only -->

## How Relayouter differs from Magpie

<!-- benchmark:start -->

**Tray memory and startup.** When started directly in the tray on Windows x64, Relayouter used **27.1 MiB** of private working set and its gateway was ready in **351.5 ms**. Magpie v0.1.8124 used 69.0 MiB and took 378.1 ms in default mode, or 31.1 MiB and 384.4 ms in light mode.

**Request history.** Relayouter took 3.80 s to index 100,000 synthetic requests and return the first page. The median time for the first query for page 801 was **2.35 ms** in Relayouter and **260.38 ms** in Magpie, measured at the pagination API.

<!-- benchmark:end -->

**Product telemetry removed.** Release builds omit analytics reporting, installation IDs, partner requests, and the built-in OpenTelemetry exporter. Usage records stay on the device.

[Design and trade-offs](docs/COMPARISON.en.md) · [Same-version benchmarks](docs/BENCHMARKS.en.md) · [Network activity and privacy](docs/REFERENCE.md#联网与隐私)

## Quick start

The desktop interface and illustrated guides are in Simplified Chinese.

1. Download the [Windows installer or portable ZIP](https://github.com/KHWLGH/Relayouter/releases). Choose `amd64` for Intel or AMD and `arm64` for Windows on ARM. Run the installer or extract the ZIP and open `Relayouter.exe`. [Migrate from Magpie](docs/MAINTENANCE.md#从-magpie-迁移).
2. Under **用量 → 概览**, add a provider (**添加供应商**) or sign in (**登录订阅**). Enable a model under **供应商 → 可用模型**.
3. [Select a gateway model](docs/USAGE.md#接入客户端) under **Agents → 快捷切换**, or [enter the gateway URL and key](docs/GATEWAY.md) in another app. Send a message in a new session and check **用量 → 请求** for the result.

---

Relayouter uses the [Magpie](https://github.com/yetone/magpie) gateway and [MyGo](https://github.com/egoist/mygo) native UI. [MIT License](LICENSE) · [Magpie notice](LICENSE-Magpie) · [MyGo notice](LICENSE-MyGo)
