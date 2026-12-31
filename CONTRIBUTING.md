# 贡献指南

## 反馈问题与申请功能

**安全漏洞请按[安全政策](SECURITY.md)私下报告。** 公开反馈前请检查日志和截图，隐去密钥、令牌、账号、私有地址和对话内容。请勿上传完整配置、数据库或备份。

先查阅[使用手册](docs/README.md)和[已有 Issue](https://github.com/KHWLGH/Relayouter/issues)。遇到相同问题可直接补充信息，新问题请[选择反馈表单](https://github.com/KHWLGH/Relayouter/issues/new/choose)。

- **Bug 反馈**　写明版本、运行环境和复现步骤，说明预期与实际结果。请求失败时可附上状态码和脱敏后的诊断摘要。
- **功能申请**　描述使用场景、当前遇到的困难和希望达到的效果。申请接入新服务时可附上公开的接口文档。

## 本地验证

在 Windows x64 或 ARM64 上使用 PowerShell 7。Go、MyGo 和 Magpie 的版本以 [go.mod](go.mod) 为准，更新工具的依赖见 [tools/update/go.mod](tools/update/go.mod)。

CI 使用 [build.ps1](build.ps1)。在仓库根目录运行 `.\build.ps1 -Task Check`，检查格式和依赖并执行静态分析与测试。涉及网关或客户端启动时，可再运行 `.\build.ps1 -Task Smoke`。更多命令见[开发、测试与发布](docs/DEVELOPMENT.md)。

## 提交 PR

每个 PR 聚焦一个问题，说明改动原因、关联 Issue 和验证结果。修复 Bug 时尽量补上回归测试。涉及界面时请附上脱敏截图，使用方式有变化时请同步更新手册。
