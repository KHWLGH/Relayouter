[← Relayouter](README.md) · [English](CONTRIBUTING.en.md)

# 贡献指南

## 反馈问题与建议

先查阅[使用手册](docs/README.md)和[已有 Issue](https://github.com/KHWLGH/Relayouter/issues)。可在原 Issue 中补充信息，或[选择表单](https://github.com/KHWLGH/Relayouter/issues/new/choose)提交新问题。

**安全漏洞请[私下报告](SECURITY.md)。** 公开日志或截图前，请隐去密钥、令牌、账号、私有地址和对话。请勿上传完整配置、数据库或备份。

- 报告 Bug 请写明版本、环境、复现步骤、预期和实际结果。请求失败时可附状态码和脱敏诊断摘要。
- 功能建议请说明使用场景、遇到的困难和期望的操作方式。接入新服务时可附公开接口文档。

## 本地验证

使用 Windows x64 或 ARM64、PowerShell 7.4+ 和 [go.mod](go.mod) 指定的 Go 版本。在仓库根目录运行常规检查。

```powershell
.\build.ps1 -Task Check
```

脚本检查格式和依赖，运行静态分析和测试。改动涉及网关或启动时，可再运行 `.\build.ps1 -Task Smoke`。[Windows CI](.github/workflows/ci.yml) 还会在两种架构上分别构建和验证安装包。更多命令见[开发指南](docs/DEVELOPMENT.md#构建与测试命令)。

## 提交 PR

每个 PR 尽量解决一个问题，写清原因、相关 Issue 和测试结果。修复 Bug 时尽量附上回归测试。界面变化请附脱敏截图，操作方式变化请同步更新中英文手册。
