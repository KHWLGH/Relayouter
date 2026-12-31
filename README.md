<div align="center">
  <img src="assets/relayouter.png" width="76" alt="Relayouter" />
  <h1>Relayouter</h1>
  <p>Windows 本地 AI 网关，支持托盘切换模型和跨应用用量统计</p>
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
  <p>
    <a href="docs/USAGE.md#安装与启动"><strong>下载与安装</strong></a> ·
    <a href="docs/README.md">使用手册</a> ·
    <a href="CHANGELOG.md">更新日志</a> ·
    <a href="README.en.md">English</a>
  </p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/overview-dark.png" />
    <img src="docs/screenshots/overview-light.png" width="100%" alt="用量概览，按小时对比今天和昨天的 Token 用量，右侧显示模型占比，下方显示账号剩余额度" />
  </picture>
</div>

## 适合哪些场景

- **多个应用共用一套模型。** 订阅、API 密钥或本地服务只需配置一次，Claude Code、Codex、OpenCode 和[其他应用](docs/GATEWAY.md)都能用。
- **按任务选择模型。** [把截图交给能读图的模型](docs/ROUTING.md#按请求内容选择模型)，文字继续用默认模型。遇到限流时，可以[转交给备用模型](docs/ROUTING.md#设置备用模型)。
- **查清费用花在哪里。** 在[用量趋势](docs/ACTIVITY.md#查找费用峰值)上点选峰值，查看那段时间的请求、实际使用的模型和缓存读写。

## 快速开始

1. 下载 [Windows 安装包或便携版](https://github.com/KHWLGH/Relayouter/releases)。Intel 和 AMD 电脑选 `amd64`，Windows on ARM 选 `arm64`。[安装与启动](docs/USAGE.md#安装与启动) · [迁移 Magpie 配置](docs/MAINTENANCE.md#从-magpie-迁移)
2. 在「用量 → 概览」添加供应商或登录订阅，到「供应商 → 可用模型」勾选模型。
3. 在「Agents」中[给客户端选模型](docs/USAGE.md#接入客户端)，或给其他应用[填写网关地址和密钥](docs/GATEWAY.md)。新开会话发一条消息，在「用量 → 请求」查看结果。

---

Relayouter 基于 [Magpie](https://github.com/yetone/magpie) 网关和 [MyGo](https://github.com/egoist/mygo) 原生界面开发，采用 [MIT 许可](LICENSE)。[Magpie 声明](LICENSE-Magpie) · [MyGo 声明](LICENSE-MyGo)
