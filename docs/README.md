[← Relayouter](../README.md) · [English](README.en.md) · [更新日志](../CHANGELOG.md)

# 使用手册

第一次使用 Relayouter 0.1.0？从[安装与启动](USAGE.md#安装与启动)开始。已有 Magpie 配置时，先[选择数据目录](MIGRATION.md#选择数据目录)。

[接入客户端](USAGE.md#接入客户端) · [统计直连用量](ACTIVITY.md#统计直连用量) · [在其他客户端继续会话](ACTIVITY.md#在其他客户端继续会话)

## 接入与路由

- [供应商和账号](PROVIDERS.md)　订阅登录、API 密钥、本地模型、余额和预算
- [手动接入应用](GATEWAY.md)　网关密钥、各协议的 API 地址、模型 ID 和局域网访问
- [模型与路由](ROUTING.md)　托盘切换、多账号分配、备用模型和条件路由

## 用量、会话与资源

- [用量、额度与会话](ACTIVITY.md)　费用明细、慢请求、缓存命中率、会话搜索和导出
- [资源库、作品与插件](WORKSPACE.md)　技能和 MCP 服务的项目分配、作品分享和插件权限

## 设置与维护

- [设置与快捷键](REFERENCE.md)　窗口、托盘、通知、联网行为和本机文件
- [从 Magpie 迁移](MIGRATION.md)　导入副本、共用目录和切回 Magpie
- [备份、同步与更新](MAINTENANCE.md)　换电脑、多设备同步、更新和卸载

## 故障排查

- [添加了模型，客户端里找不到](PROVIDERS.md#找不到新模型)
- [应用连接失败，或返回 401、403、404](GATEWAY.md#测试实际请求)
- [收到了回复，却没有用量记录](ACTIVITY.md#找不到请求)
- [回复的模型和我选的不一样](ROUTING.md#核对实际模型)，或[请求遇到 429](ROUTING.md#处理限流)
- [概览和请求明细的 Token 数对不上](ACTIVITY.md#核对-token-和缓存)

还有问题可以[提交反馈](https://github.com/KHWLGH/Relayouter/issues)。请先隐去截图或日志中的密钥、账号和对话内容。

## 进一步了解

[与 Magpie 的区别](COMPARISON.md) · [性能测试](PERFORMANCE.md) · [恢复客户端原配置](USAGE.md#恢复原配置) · [切回 Magpie](MIGRATION.md#切回-magpie)

<!-- github-only -->
[开发与发布](DEVELOPMENT.md) · [参与贡献](../CONTRIBUTING.md)
<!-- /github-only -->

安装版和便携版的离线手册目录位于程序旁的 `Relayouter-Guide/docs/README.md`。截图使用示例数据。
