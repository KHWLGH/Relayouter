[← Relayouter](../README.md) · [更新日志](../CHANGELOG.md) · [反馈问题](https://github.com/KHWLGH/Relayouter/issues)

# 使用手册

从[快速上手](USAGE.md)开始，让常用客户端发出第一条请求。已经在用 Magpie，可以先[导入配置副本](MAINTENANCE.md#从-magpie-迁移)。

[与 Magpie 对比](COMPARISON.md) · [实测报告](BENCHMARKS.md)

## 连接模型

- [供应商和账号](PROVIDERS.md)　登录订阅、添加 API 密钥、连接本地模型，或填写自定义接口。
- [接入本机 Agent](USAGE.md#接入客户端)　为检测到的客户端选模型，核对写入的配置，或恢复原连接。
- [手动接入应用](GATEWAY.md)　给应用或脚本填写 Base URL、网关密钥和模型 ID，验证 OpenAI、Anthropic、Gemini 或 Ollama 接口。

## 日常使用

- [模型与路由](ROUTING.md)　从托盘换模型，按请求内容选择模型，追查限流后由谁接手。
- [用量、额度与会话](ACTIVITY.md)　从费用峰值找到请求，核对缓存命中率，搜索或导出原对话。
- [资源库、作品与插件](WORKSPACE.md)　为项目分配技能和 MCP 服务，分享作品，管理插件权限。

## 设置与维护

- [备份、迁移与更新](MAINTENANCE.md)　换电脑、同步多台设备、检查更新，或从快照恢复。
- [配置参考](REFERENCE.md)　查询快捷键、托盘提醒、联网行为、请求脱敏和数据路径。

## 常见问题

[找不到刚才的请求](MAINTENANCE.md#找不到请求) · [新增的模型没出现](PROVIDERS.md#找不到新模型) · [应用拿不到模型列表](GATEWAY.md#检查接入) · [实际模型与选择不同](ROUTING.md#核对实际模型) · [遇到限流](ROUTING.md#处理限流) · [总量对不上](ACTIVITY.md#核对-token-和缓存)

---

安装版和便携版均附带离线手册，入口在程序旁的 `Relayouter-Guide/README.md`。截图由 MyGo 使用示例数据渲染，地址、模型和额度以你的界面为准。

<!-- github-only -->
[开发、测试与发布](DEVELOPMENT.md) · [维护截图和更新日志](DEVELOPMENT.md#维护版本历史与图文指南)
<!-- /github-only -->
