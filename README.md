<!-- github-only -->
<div align="center">
  <img src="assets/relayouter.png" width="76" alt="Relayouter" />
<!-- /github-only -->

# Relayouter

Windows 本地 AI 网关，支持托盘切换模型和跨应用用量统计

<!-- github-only -->
  <p>
    <a href="docs/USAGE.md#安装与启动"><img src="https://img.shields.io/badge/Windows-x64%20%7C%20ARM64-2563EB?style=flat-square&amp;labelColor=1E293B" alt="Windows x64 和 ARM64 安装说明" /></a>
    <a href="https://github.com/egoist/mygo"><img src="https://img.shields.io/badge/MyGo-Native-0284C7?style=flat-square&amp;labelColor=1E293B" alt="MyGo 原生界面" /></a>
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-475569?style=flat-square&amp;labelColor=1E293B" alt="MIT 许可" /></a>
    <a href="https://github.com/KHWLGH/Relayouter/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/KHWLGH/Relayouter/ci.yml?branch=main&amp;label=CI&amp;style=flat-square&amp;labelColor=1E293B" alt="Windows 双架构构建与测试" /></a>
    <br />
    <a href="https://github.com/KHWLGH/Relayouter/stargazers"><img src="https://img.shields.io/github/stars/KHWLGH/Relayouter?label=Stars&amp;color=D97706&amp;logo=github&amp;logoColor=white&amp;style=flat-square&amp;labelColor=1E293B" alt="GitHub Star 数" /></a>
    <a href="https://github.com/KHWLGH/Relayouter/releases" title="最近 30 个 GitHub Releases 的附件下载量"><img src="https://flat.badgen.net/github/assets-dl/KHWLGH/Relayouter/total?label=Downloads&amp;labelColor=1E293B&amp;color=059669" alt="最近 30 个 GitHub Releases 的附件下载量" /></a>
    <a href="https://github.com/KHWLGH/Relayouter/issues"><img src="https://img.shields.io/github/issues-raw/KHWLGH/Relayouter?label=Issues&amp;color=C93B2B&amp;style=flat-square&amp;labelColor=1E293B" alt="待处理的 GitHub Issues" /></a>
  </p>
<!-- /github-only -->

[**下载与安装**](docs/USAGE.md#安装与启动) · [使用手册](docs/README.md) · [更新日志](CHANGELOG.md) · [English](README.en.md)

  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/overview-dark.png" />
    <img src="docs/screenshots/overview-light.png" width="100%" alt="用量概览，按小时对比今天和昨天的 Token 用量，右侧显示模型占比，下方显示账号剩余额度" />
  </picture>
<!-- github-only -->
</div>
<!-- /github-only -->

## 为什么选 Relayouter

- **在托盘里换模型。** 从[原生托盘面板](docs/ROUTING.md#从托盘切换模型)为 Claude Code、Codex 分别选模型，还能为支持的客户端调整推理强度。
- **追查费用。** 点选[预估费用峰值](docs/ACTIVITY.md#查找费用峰值)，逐条核对实际模型、缓存读写和[限流后的转交记录](docs/ROUTING.md#核对实际模型)。
- **减少后台联网。** 用量在本机统计，发行版移除了产品统计上报和合作推广请求。[联网与隐私](docs/REFERENCE.md#联网与隐私)

[与 Magpie 对比](docs/COMPARISON.md) · [实测报告](docs/BENCHMARKS.md)

<!-- benchmark:start -->

Windows x64 同内核实测 · Magpie v0.1.8124 · 每组 3 轮，每轮 75 秒

| 桌面版 | 主程序 | 托盘内存（私有工作集） | 平均 CPU | 网关就绪 |
|---|---:|---:|---:|---:|
| Relayouter | 125.4 MiB | 193.9 MiB | 0.046% | 837.6 ms |
| Magpie 默认 | 133.5 MiB | 70.4 MiB | 0.314% | 388.5 ms |
| Magpie 轻量 | 133.5 MiB | 31.3 MiB | 0.316% | 403.8 ms |

<!-- benchmark:end -->

## 快速开始

1. 下载 [Windows 安装包或便携版](https://github.com/KHWLGH/Relayouter/releases)。Intel 和 AMD 电脑选 `amd64`，Windows on ARM 选 `arm64`。[安装与启动](docs/USAGE.md#安装与启动) · [迁移 Magpie 配置](docs/MAINTENANCE.md#从-magpie-迁移)
2. 在「用量 → 概览」添加供应商或登录订阅，到「供应商 → 可用模型」勾选模型。
3. 在「Agents」中[给客户端选模型](docs/USAGE.md#接入客户端)，或给其他应用[填写网关地址和密钥](docs/GATEWAY.md)。新开会话发一条消息，在「用量 → 请求」查看结果。

---

Relayouter 基于 [Magpie](https://github.com/yetone/magpie) 网关和 [MyGo](https://github.com/egoist/mygo) 原生界面开发，采用 [MIT 许可](LICENSE)。[Magpie 声明](LICENSE-Magpie) · [MyGo 声明](LICENSE-MyGo)
