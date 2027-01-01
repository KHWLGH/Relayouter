<!-- github-only -->
<div align="center">
  <img src="assets/relayouter.png" width="76" alt="Relayouter" />
<!-- /github-only -->

# Relayouter

基于 [Magpie](https://github.com/yetone/magpie) 的原生桌面客户端，集中管理 AI 模型、账号和用量。

<!-- github-only -->
  <p>
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-475569?style=flat-square&amp;labelColor=1E293B" alt="MIT 许可" /></a>
    <a href="https://github.com/KHWLGH/Relayouter/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/KHWLGH/Relayouter/ci.yml?branch=main&amp;label=CI&amp;style=flat-square&amp;labelColor=1E293B" alt="Windows 双架构构建与测试" /></a>
    <a href="https://github.com/KHWLGH/Relayouter"><img src="https://img.shields.io/github/stars/KHWLGH/Relayouter?label=Stars&amp;color=D97706&amp;logo=github&amp;logoColor=white&amp;style=flat-square&amp;labelColor=1E293B" alt="GitHub Star 数" /></a>
  </p>
<!-- /github-only -->

[快速上手](docs/USAGE.md) · [使用手册](docs/README.md) · [从 Magpie 迁移](docs/MIGRATION.md) · [更新日志](CHANGELOG.md) · [English](README.en.md)
<!-- github-only -->
</div>
<!-- /github-only -->

通过内置的本地网关，Claude Code、OpenCode、Codex、Gemini CLI 和 Antigravity CLI 等客户端可以共用订阅账号、API 密钥和本地模型。在系统托盘就能切换模型、调整推理强度和查看剩余额度。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/overview-dark.png" />
  <img src="docs/screenshots/overview-light.png" width="100%" alt="用量概览，按小时对比今天和昨天的 Token 用量，右侧显示模型占比，下方显示账号剩余额度" />
</picture>

## 主要功能

- [模型与路由](docs/ROUTING.md)　为每个客户端单独选模型，或共用路由组。支持多账号轮询、按请求内容选模型和故障转移。
- [用量统计](docs/ACTIVITY.md)　按客户端、供应商或模型查看 Token 用量和预估费用。授权后也能统计本机会话中的直连请求。
- [请求历史](docs/ACTIVITY.md#定位慢请求)　按首字耗时和输出速度筛选慢请求，查看网关每次转发的去向和结果。
- [会话管理](docs/ACTIVITY.md#搜索和导出会话)　搜索对话正文，导出 Markdown，或在其他支持的客户端中继续会话。
- [资源库](docs/WORKSPACE.md)　按客户端或项目分配技能、指令集和 MCP 服务。

## 与 Magpie 的关系

Relayouter 内置 Magpie v0.1.8124 网关，无需另装 Magpie。已有的配置和用量记录可以[导入为副本](docs/MIGRATION.md)。

主窗口和托盘面板由 [MyGo](https://github.com/egoist/mygo) 原生绘制，网页插件按需加载 WebView2。Relayouter 使用本地 SQLite 索引来搜索、筛选和翻阅请求记录。发行版移除了上游的产品统计上报和推广请求。

我们在同一台 Windows x64 电脑上用 1 万条模拟请求做了三轮测试。直接打开用量页，Relayouter 开发版首次显示用量数字的中位时间约为 **0.58 秒**，Magpie 默认模式约为 1.30 秒。首次导入大量历史记录时，Relayouter 可以在建索引期间先显示预览。

[功能与兼容性对照](docs/COMPARISON.md) · [性能实测](docs/PERFORMANCE.md) · [联网与隐私](docs/REFERENCE.md#联网与隐私)

## 开始使用

目前支持 Windows x64 和 ARM64，界面为简体中文。

<!-- github-only -->
首个版本尚未发布。安装 [go.mod](go.mod) 指定版本的 Go 后，在仓库根目录用 PowerShell 7 构建并启动。

```powershell
.\build.ps1 -Task Build
.\dist\Relayouter.exe
```
<!-- /github-only -->

在「供应商」添加 API 密钥、登录订阅或连接本地服务，勾选模型后到「Agents」为客户端选择主模型。[快速上手](docs/USAGE.md)介绍了接入和验证步骤。

支持自定义 API 地址的应用和脚本也可以[手动连接网关](docs/GATEWAY.md)。

<!-- github-only -->
[参与贡献](CONTRIBUTING.md) · [开发、测试与发布](docs/DEVELOPMENT.md) · [报告安全问题](SECURITY.md)
<!-- /github-only -->

---

[MIT 许可](LICENSE) · [Magpie 声明](LICENSE-Magpie) · [MyGo 声明](LICENSE-MyGo)
