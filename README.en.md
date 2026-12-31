<!-- github-only -->
<div align="center">
  <img src="assets/relayouter.png" width="76" alt="Relayouter" />
<!-- /github-only -->

# Relayouter

Local AI gateway for Windows with tray controls and usage tracking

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

## Why Relayouter

- **Switch models from the tray.** Pick separate models for Claude Code and Codex in the [native tray panel](docs/ROUTING.md#从托盘切换模型). Adjust reasoning effort where supported.
- **Trace a cost spike.** Select a peak on the [estimated cost chart](docs/ACTIVITY.md#查找费用峰值) to inspect each request's actual model, cache reads and writes, and [failover history](docs/ROUTING.md#核对实际模型).
- **Reduce background traffic.** Relayouter tracks usage locally. Release builds omit product analytics and requests for partner listings. [Network activity and privacy](docs/REFERENCE.md#联网与隐私)

[Compare with Magpie](docs/COMPARISON.en.md) · [Benchmark report](docs/BENCHMARKS.en.md)

<!-- benchmark:start -->

Windows x64 · Magpie v0.1.8124 · 3 rounds of 75 seconds per configuration

| Desktop | EXE | Tray memory (private WS) | Mean CPU | Gateway ready |
|---|---:|---:|---:|---:|
| Relayouter | 125.4 MiB | 193.9 MiB | 0.046% | 837.6 ms |
| Magpie (default) | 133.5 MiB | 70.4 MiB | 0.314% | 388.5 ms |
| Magpie (light) | 133.5 MiB | 31.3 MiB | 0.316% | 403.8 ms |

<!-- benchmark:end -->

## Quick start

The desktop interface and illustrated guides are in Simplified Chinese.

1. Download the [Windows installer or portable ZIP](https://github.com/KHWLGH/Relayouter/releases). Choose `amd64` for Intel or AMD and `arm64` for Windows on ARM. Run the installer or extract the ZIP and open `Relayouter.exe`. [Migrate from Magpie](docs/MAINTENANCE.md#从-magpie-迁移).
2. Under **用量 → 概览**, add a provider (**添加供应商**) or sign in (**登录订阅**). Enable a model under **供应商 → 可用模型**.
3. [Select a gateway model](docs/USAGE.md#接入客户端) under **Agents → 快捷切换**, or [enter the gateway URL and key](docs/GATEWAY.md) in another app. Send a message in a new session and check **用量 → 请求** for the result.

---

Relayouter uses the [Magpie](https://github.com/yetone/magpie) gateway and [MyGo](https://github.com/egoist/mygo) native UI. [MIT License](LICENSE) · [Magpie notice](LICENSE-Magpie) · [MyGo notice](LICENSE-MyGo)
