[← Relayouter](README.md) · [English](CONTRIBUTING.en.md)

# 贡献指南

## 反馈问题与建议

提交前请先查阅[使用手册](docs/README.md)和[已有 Issue](https://github.com/KHWLGH/Relayouter/issues)。同一问题可以直接在原 Issue 中补充信息。新问题请[选择反馈表单](https://github.com/KHWLGH/Relayouter/issues/new/choose)。

**涉及安全漏洞时，请[私下报告](SECURITY.md)。** 公开提交日志或截图前，先隐去密钥、令牌、账号、私有地址和对话内容。请勿上传完整配置、数据库或备份。

- 报告 Bug 请写明版本、运行环境、复现步骤、预期行为和实际结果。请求失败时可以附上状态码和脱敏后的诊断摘要。
- 功能建议请说明使用场景、遇到的困难和期望的操作方式。申请接入新服务时，可附上公开的接口文档。

## 本地验证

目前使用 Windows x64 或 ARM64 和 PowerShell 7。Go、MyGo 和 Magpie 的版本见 [go.mod](go.mod)，更新工具的依赖见 [tools/update/go.mod](tools/update/go.mod)。

在仓库根目录运行和 CI 相同的检查。

```powershell
.\build.ps1 -Task Check
```

脚本会检查格式和依赖，执行静态分析和测试。改动涉及网关或客户端启动时，可以再运行 `.\build.ps1 -Task Smoke`。[更多构建和测试命令](docs/DEVELOPMENT.md#构建与测试命令)

## 提交 PR

每个 PR 尽量解决一个问题，写清改动原因、关联的 Issue 和测试结果。修复 Bug 时尽量附上回归测试。界面变化请附脱敏截图，使用方式有变化时同步更新中英文手册。
