<div align="center">
  <img src="assets/relayouter.png" width="88" alt="Relayouter" />

# Relayouter

基于 [Magpie](https://github.com/yetone/magpie) 的原生桌面客户端，集中管理 AI 模型、账号和用量。

  <p>
    <a href="CHANGELOG.md"><img src="https://img.shields.io/badge/Version-0.4.0-2563EB?style=flat-square&amp;labelColor=1E293B" alt="版本 0.4.0" /></a>
    <a href="https://github.com/KHWLGH/Relayouter/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/KHWLGH/Relayouter/ci.yml?style=flat-square&amp;labelColor=1E293B&amp;branch=main&amp;label=CI&amp;logo=githubactions&amp;logoColor=white" alt="双架构构建与测试" /></a>
    <a href="https://github.com/KHWLGH/Relayouter/issues"><img src="https://img.shields.io/github/issues/KHWLGH/Relayouter?style=flat-square&amp;labelColor=1E293B&amp;label=Issues&amp;color=0F766E" alt="待处理的 GitHub 议题" /></a>
    <a href="https://github.com/KHWLGH/Relayouter/releases"><img src="https://img.shields.io/github/downloads/KHWLGH/Relayouter/total?style=flat-square&amp;labelColor=1E293B&amp;label=Downloads&amp;color=059669&amp;logo=github&amp;logoColor=white" alt="GitHub 发布附件累计下载量" /></a>
    <a href="https://github.com/KHWLGH/Relayouter"><img src="https://img.shields.io/github/stars/KHWLGH/Relayouter?style=flat-square&amp;labelColor=1E293B&amp;label=Stars&amp;color=D97706&amp;logo=github&amp;logoColor=white" alt="GitHub Star 数" /></a>
    <br />
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-475569?style=flat-square&amp;labelColor=1E293B" alt="MIT 许可" /></a>
    <a href="go.mod"><img src="https://img.shields.io/github/go-mod/go-version/KHWLGH/Relayouter?style=flat-square&amp;labelColor=1E293B&amp;label=Go&amp;color=087EA4&amp;logo=go&amp;logoColor=white" alt="Go 版本" /></a>
    <a href="https://github.com/egoist/mygo/tree/v0.11.1"><img src="https://img.shields.io/badge/MyGo-v0.11.1-4F46E5?style=flat-square&amp;labelColor=1E293B" alt="MyGo v0.11.1" /></a>
    <a href="https://github.com/yetone/magpie/releases/tag/v0.1.8292"><img src="https://img.shields.io/badge/Magpie-v0.1.8292-0F766E?style=flat-square&amp;labelColor=1E293B" alt="Magpie v0.1.8292" /></a>
    <a href="docs/USAGE.md#安装与启动"><img src="https://img.shields.io/badge/Arch-x64%20%7C%20ARM64-475569?style=flat-square&amp;labelColor=1E293B" alt="支持 x64 和 ARM64" /></a>
    <a href="https://linux.do/"><img src="https://img.shields.io/badge/LINUX%20DO-%E7%90%86%E6%83%B3%E5%9E%8B%E7%A4%BE%E5%8C%BA-0F172A?style=flat-square&amp;labelColor=1E293B&amp;logo=linux&amp;logoColor=white" alt="LINUX DO 社区" /></a>
  </p>

  <p>
    <strong>简体中文</strong> · <a href="README.en.md">English</a> |
    <a href="https://github.com/KHWLGH/Relayouter/releases">下载安装</a>&nbsp;
    <a href="docs/USAGE.md">快速上手</a>
    <br />
    <a href="docs/README.md">使用手册</a>&nbsp;
    <a href="docs/MIGRATION.md">迁移指南</a>&nbsp;
    <a href="docs/PERFORMANCE.md">性能实测</a>&nbsp;
    <a href="CHANGELOG.md">更新日志</a>
  </p>
</div>

通过内置的本地网关，Claude Code、OpenCode、Codex、Gemini CLI 和 Antigravity CLI 等客户端可以共用订阅账号、API 密钥和本地模型。在系统托盘就能切换模型、调整推理强度和查看剩余额度。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/overview-dark.png" />
  <img src="docs/screenshots/overview-light.png" width="100%" alt="用量概览，按小时对比今天和昨天的 Token 用量，右侧显示模型占比，下方显示账号剩余额度" />
</picture>

## 主要功能

- [模型与路由](docs/ROUTING.md)　为每个客户端单独选模型，或共用路由组。支持多账号轮询、按请求内容选模型和故障转移。
- [用量统计](docs/ACTIVITY.md)　按客户端、供应商或模型查看 Token 用量和预估费用。授权后也能统计本机会话中的直连请求。
- [请求历史](docs/ACTIVITY.md#定位慢请求)　按首字耗时和实测输出速度筛选慢请求，查看网关每次转发的去向和结果。
- [会话管理](docs/ACTIVITY.md#搜索和导出会话)　搜索对话正文，导出 Markdown，或在其他支持的客户端中继续会话。
- [资源库](docs/WORKSPACE.md)　按客户端或项目分配技能、指令集和 MCP 服务。

## 与 Magpie 的关系

Relayouter 0.4.0 内置 Magpie v0.1.8292 网关，无需另装 Magpie。已有的配置和用量记录可以[导入为副本](docs/MIGRATION.md)。发行版移除了上游的产品统计上报和推广请求。

Relayouter 通过 [MyGo](https://github.com/egoist/mygo) 在 GPU 上原生绘制主窗口和托盘面板，网页插件按需加载 WebView2。导入历史记录时，用量页可以先显示当天的请求数。本地 SQLite 索引建好后，在请求列表中按 `Ctrl+G` 跳页会保留当前筛选条件。

在同一台电脑上用 1 万条模拟请求测试了三轮。从启动到用量页首次显示当天的请求数，Relayouter 0.1.0 的中位耗时为 0.63 秒，Magpie 默认模式为 1.37 秒。

[功能与兼容性对照](docs/COMPARISON.md) · [性能实测](docs/PERFORMANCE.md) · [联网与隐私](docs/REFERENCE.md#联网与隐私)

## 开始使用

目前支持 Windows x64 和 ARM64。界面可跟随系统，也可在「设置 → 通用 → 界面语言」中选择简体中文、繁体中文、英语、日语、德语或韩语。

安装版运行 `*-setup.exe`，便携版解压 `*-portable.zip` 后打开 `Relayouter.exe`。

在「供应商」添加 API 密钥、登录订阅或连接本地服务。在「可用模型」中启用需要的模型，再到「Agents → 快捷切换」为客户端选择主模型。[快速上手](docs/USAGE.md)介绍了接入和验证步骤。

支持自定义 API 地址的应用和脚本也可以[手动连接网关](docs/GATEWAY.md)。

[从源码构建](docs/DEVELOPMENT.md) · [参与贡献](CONTRIBUTING.md) · [报告安全问题](SECURITY.md)

## 社区交流

- 感谢 [LINUX DO](https://linux.do/) 社区的佬友们。
- 遇到问题或有功能建议，可以在 [GitHub Issues](https://github.com/KHWLGH/Relayouter/issues) 提交反馈。

---

[MIT 许可](LICENSE) · [Magpie 声明](LICENSE-Magpie) · [MyGo 声明](LICENSE-MyGo)
