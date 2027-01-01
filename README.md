<!-- github-only -->
<div align="center">
  <img src="assets/relayouter.png" width="76" alt="Relayouter" />
<!-- /github-only -->

# Relayouter

**在 Windows 托盘切换 AI 模型，在一个窗口查清每次请求的用量和耗时。**

<!-- github-only -->
[![Windows CI](https://img.shields.io/github/actions/workflow/status/KHWLGH/Relayouter/ci.yml?branch=main&label=Windows%20CI&style=flat-square)](https://github.com/KHWLGH/Relayouter/actions/workflows/ci.yml)
[![MIT](https://img.shields.io/badge/License-MIT-475569?style=flat-square)](LICENSE)
<!-- /github-only -->

[快速上手](docs/USAGE.md) · [从 Magpie 迁移](docs/MIGRATION.md) · [使用手册](docs/README.md) · [更新日志](CHANGELOG.md) · [English](README.en.md)

<!-- github-only -->
</div>
<!-- /github-only -->

Relayouter 0.1.0 内置 [Magpie](https://github.com/yetone/magpie) v0.1.8124 网关。Claude Code、Codex、OpenCode、Gemini CLI 等客户端可以共用订阅账号、API 密钥和本地模型。你可以为每个客户端单独选模型，也可以让它们共用一套路由规则。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/overview-dark.png" />
  <img src="docs/screenshots/overview-light.png" width="100%" alt="用量概览，按小时对比今天和昨天的 Token 用量，右侧显示模型占比，下方显示账号剩余额度" />
</picture>

## 原生窗口与本地索引

[MyGo](https://github.com/egoist/mygo) 使用 GPU 绘制主窗口和托盘面板，网页插件按需加载 WebView2。导入历史时可以先看用量预览。SQLite 索引建好后，按 `Ctrl+G` 可在请求列表中带着筛选条件跳页。

我们在同一台 Windows x64 电脑上用 1 万条模拟请求做了三轮测试。与 Magpie v0.1.8124 默认模式相比，Relayouter 0.1.0 发布候选版显示用量预览的中位耗时缩短约 **54%**，整轮平均私有工作集减少约 **42%**。

| 测量项目 | Relayouter | Magpie 默认 |
| --- | ---: | ---: |
| 启动到用量数字首次匹配 | **0.63 秒** | 1.37 秒 |
| 点击「请求」到首屏匹配 | **33 毫秒** | 228 毫秒 |
| 托盘、开窗、隐藏和恢复的平均私有工作集 | **51.9 MiB** | 88.9 MiB |

工具比对屏幕像素，预览出现时索引可能仍在构建。[查看首次建库、轻量模式与完整测试方法](docs/PERFORMANCE.md)

## 日常使用

- **[从托盘换模型](docs/ROUTING.md#从托盘切换模型)**　选中客户端即可调整主模型和推理强度，查看剩余额度。路由组可在限流时切换到备用模型。
- **[查清哪一步慢](docs/ACTIVITY.md#定位慢请求)**　按首字耗时或实测输出速度筛选请求，核对实际回复的模型和每次转发结果。
- **[核对用量与费用](docs/ACTIVITY.md)**　按客户端、模型或供应商查看明细。授权后还可统计本机会话中绕过网关的请求。
- **[跨客户端继续会话](docs/ACTIVITY.md#在其他客户端继续会话)**　搜索本地对话，导出 Markdown，或在另一个支持的客户端中继续。
- **[管理本地资源](docs/WORKSPACE.md)**　按项目或客户端分配技能、指令集和 MCP 服务。

Relayouter 构建时移除了上游产品统计上报和推广请求。[与 Magpie 的区别](docs/COMPARISON.md) · [联网与隐私](docs/REFERENCE.md#联网与隐私)

## 开始使用

支持 Windows x64 和 ARM64，界面为简体中文。安装版运行 `*-setup.exe`，便携版解压 `*-portable.zip` 后打开 `Relayouter.exe`。

在「供应商」添加账号或密钥并勾选模型，然后在「Agents」中为客户端选择主模型。已有 Magpie 配置时，可以先[导入副本](docs/MIGRATION.md)。支持自定义 API 地址的应用也可[手动接入](docs/GATEWAY.md)。

<!-- github-only -->
[版本与安装包](https://github.com/KHWLGH/Relayouter/releases) · [从源码构建](docs/DEVELOPMENT.md) · [参与贡献](CONTRIBUTING.md) · [报告安全问题](SECURITY.md)
<!-- /github-only -->

[MIT 许可](LICENSE) · [Magpie 声明](LICENSE-Magpie) · [MyGo 声明](LICENSE-MyGo)
