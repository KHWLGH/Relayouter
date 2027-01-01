[← 使用手册](README.md) · [English](COMPARISON.en.md)

# Relayouter 与 Magpie

Relayouter 0.1.0 内置 [Magpie v0.1.8124](https://github.com/yetone/magpie/releases/tag/v0.1.8124) 的网关，可独立运行。下表对比这两个版本在 Windows 上的功能和默认行为。

## 哪些可以沿用

- **供应商、密钥和路由组**默认一起导入。订阅登录状态需要另选「登录与账户状态」，已有对话的账号和路由绑定需要选「会话路由与账号亲和性」。
- **客户端和脚本**在原端口空闲时可以沿用网关地址。更换端口后，在「Agents」中重新连接客户端，手动接入的应用也需[更新地址](GATEWAY.md#填写应用设置)。
- **用量和额度历史**导入后可以按日期、来源和模型查询。第一次读取旧记录时，Relayouter 会在后台建立索引。
- **技能、MCP 服务和插件**可以随资源一起迁移。检查项目和文件路径是否仍然有效。第三方插件默认停用，[查看权限](WORKSPACE.md#检查插件权限)后可以逐个打开。

## 桌面界面与请求历史

| 项目 | Magpie | Relayouter |
| --- | --- | --- |
| 主窗口和托盘面板 | 使用 WebView2 | 由 [MyGo](https://github.com/egoist/mygo) 直接绘制，网页插件按需加载 WebView2 |
| 请求历史 | 使用分块索引和缓存查询用量记录 | 首次打开时在后台建立本地 SQLite 索引，供翻页和筛选使用 |
| [查找慢请求](ACTIVITY.md#定位慢请求) | 显示首字耗时和输出速度 | 还可以筛选等待时间过长或输出速度过低的请求，查看它们的变化趋势 |
| CSV 导出 | 包含首字耗时和总耗时 | 新增「实测输出速度」和「估算输出速度下限」两列 |

在[开发版实测](PERFORMANCE.md)中，Relayouter 更早显示用量预览，切换请求页、跳页和筛选也更快。托盘、开窗、隐藏和恢复一轮下来，平均私有工作集为 53.1 MiB，Magpie 默认模式为 87.4 MiB。首次导入 10 万条记录时，Magpie 更早返回完整列表和图表。关窗 70 秒后，Magpie 轻量模式占用最低。

## 兼容性差异

| 项目 | Magpie | Relayouter |
| --- | --- | --- |
| [暂停转发](REFERENCE.md#网关与进程) | 暂停时断开已接入的客户端，恢复时重新接入 | 停止网关后，客户端仍指向本机网关。重新启动网关即可继续使用，也可以单独恢复某个客户端的原配置 |
| 按会话查找请求 | 支持会话 ID 片段，忽略大小写 | 需要完整的会话 ID，区分大小写。也可以按正文[搜索本机会话](ACTIVITY.md#搜索和导出会话) |
| [新请求的归档位置](REFERENCE.md#请求正文与脱敏) | 根据同步配置写入本机、S3 或 Azure Blob | 内置网关写入本机目录。S3 和 Azure Blob 可用于[备份同步](MAINTENANCE.md#同步多台电脑) |
| [产品遥测](REFERENCE.md#联网与隐私) | 可在设置中关闭产品统计 | 发行版移除了产品统计上报、安装标识、合作推广请求和内置 OpenTelemetry 导出器 |

## 从 Magpie 迁移

[导入副本](MIGRATION.md)后，两款程序各自保存网关数据。迁移指南也说明了[如何切回 Magpie](MIGRATION.md#切回-magpie)和[恢复客户端原配置](USAGE.md#恢复原配置)。

<!-- github-only -->
开发者可以查看[兼容性测试覆盖了哪些功能](DEVELOPMENT.md#兼容性验证范围)，以及[请求索引](../internal/stats/index.go)、[构建适配](../internal/enginebuild/main.go)和[打包测试](../internal/backend/packaged_test.go)。
<!-- /github-only -->
