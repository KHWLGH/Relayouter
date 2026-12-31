[← 使用手册](README.md) · [English](COMPARISON.en.md) · [实测报告](BENCHMARKS.md)

# Relayouter 与 Magpie

Relayouter 复用 Magpie 的网关、供应商接入和路由引擎。两者都支持共享订阅、托盘选模、故障转交和用量统计。对应的内核版本和测试机器见[同版本实测](BENCHMARKS.md)。

## Windows 桌面体验

| 使用场景 | Relayouter | Magpie |
| --- | --- | --- |
| 主窗口和托盘 | MyGo 原生绘制，打开[网页插件](WORKSPACE.md#检查插件权限)时按需加载 WebView2 | Wails 和 WebView2。轻量模式可以在窗口隐藏后释放 WebView2 |
| 浏览请求历史 | 子进程为网关账本和已授权的本机会话建立 SQLite 索引，主窗口按页读取 | 使用上游的账本索引和会话请求缓存 |
| 后台联网 | 发行版在构建时移除产品统计上报、安装标识和合作推广请求 | 可在隐私设置中关闭产品统计 |

在 Relayouter 的[托盘面板](ROUTING.md#从托盘切换模型)按 `Ctrl+K` 找到客户端，用方向键和 `Enter` 选模型。要查清一次费用增长，可以点选[费用峰值](ACTIVITY.md#查找费用峰值)，核对单次请求的缓存读写，再按[请求编号](ROUTING.md#核对实际模型)追踪每次转交。

模型调用、更新检查和插件仍可能联网。各项功能的触发条件见[联网与隐私](REFERENCE.md#联网与隐私)。

## 如何选择

如果你在 Windows x64 或 ARM64 上使用简体中文界面，希望用原生控件操作网关，或沿用已有配置、把后续改动分开保存，可以试用 Relayouter。

如果优先考虑托盘常驻内存，先看[轻量模式的实测结果](BENCHMARKS.md)。需要在 macOS、Linux 或 Docker 上运行，或依赖完整命令行、终端界面、网页管理或内置 OpenTelemetry 导出器时，选 Magpie。

[导入副本](MAINTENANCE.md#从-magpie-迁移)后，两边各自保存修改。直接共用目录时，两边读写同一份配置和账本。两种方式下，接入客户端都会修改它在本机的配置。

<!-- github-only -->
[依赖版本](../go.mod) · [发行版调整](../internal/enginebuild/main.go) · [用量索引](../internal/stats/index.go)
<!-- /github-only -->
