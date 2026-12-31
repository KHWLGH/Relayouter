<!-- github-only -->
<div align="center">
  <img src="assets/relayouter.png" width="76" alt="Relayouter" />
<!-- /github-only -->

# Relayouter

基于 Magpie 的 Windows 原生 AI 网关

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

## 与 Magpie 的主要差异

<!-- benchmark:start -->

**托盘内存与启动速度**　Windows x64 下直接启动到托盘，Relayouter 的私有工作集为 **27.5 MiB**，网关就绪耗时 **346.9 ms**。同内核 Magpie v0.1.8124 默认模式为 69.3 MiB、378.1 ms，轻量模式为 31.6 MiB、390.6 ms。

**请求历史查询**　以 100,000 条合成记录为例，Relayouter 首次建立索引并返回首页耗时 2.57 秒。随后首次读取第 801 页，分页接口的耗时中位数为 Relayouter **1.66 ms**、Magpie **253.49 ms**。

<!-- benchmark:end -->

**移除产品遥测**　发行版在构建时移除产品统计上报、安装标识、合作推广请求和内置 OpenTelemetry 导出器。用量记录保存在本机。

[设计与取舍](docs/COMPARISON.md) · [同内核性能测试](docs/BENCHMARKS.md) · [联网与隐私](docs/REFERENCE.md#联网与隐私)

## 快速开始

1. 下载 [Windows 安装包或便携版](https://github.com/KHWLGH/Relayouter/releases)。Intel 和 AMD 电脑选 `amd64`，Windows on ARM 选 `arm64`。[安装与启动](docs/USAGE.md#安装与启动) · [迁移 Magpie 配置](docs/MAINTENANCE.md#从-magpie-迁移)
2. 在「用量 → 概览」添加供应商或登录订阅，到「供应商 → 可用模型」勾选模型。
3. 在「Agents」中[给客户端选模型](docs/USAGE.md#接入客户端)，或给其他应用[填写网关地址和密钥](docs/GATEWAY.md)。新开会话发一条消息，在「用量 → 请求」查看结果。

---

Relayouter 基于 [Magpie](https://github.com/yetone/magpie) 网关和 [MyGo](https://github.com/egoist/mygo) 原生界面开发，采用 [MIT 许可](LICENSE)。[Magpie 声明](LICENSE-Magpie) · [MyGo 声明](LICENSE-MyGo)
