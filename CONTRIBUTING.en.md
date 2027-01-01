[← Relayouter](README.en.md) · [简体中文](CONTRIBUTING.md)

# Contributing

## Report an issue or request a feature

Check the [user guide](docs/README.en.md) and [existing issues](https://github.com/KHWLGH/Relayouter/issues) first. Add details to an existing report or [choose a form](https://github.com/KHWLGH/Relayouter/issues/new/choose) for a new one.

**[Report security vulnerabilities privately](SECURITY.en.md).** Remove keys, tokens, account details, private addresses, and conversations from public logs and screenshots. Keep full configurations, databases, and backups private.

- For bugs, include the version, environment, steps, and expected and actual results. For failed requests, add the status code and a redacted diagnostic summary if available.
- For features, describe your workflow, where you get stuck, and what you’d like to do. For a new service, link to public API documentation if available.

## Run local checks

Use Windows x64 or ARM64, PowerShell 7.4+, and the Go version in [go.mod](go.mod). Run the routine checks from the repository root.

```powershell
.\build.ps1 -Task Check
```

The script checks formatting and dependencies, runs static analysis, and executes tests. For gateway or startup changes, consider `.\build.ps1 -Task Smoke` as well. [Windows CI](.github/workflows/ci.yml) also builds and tests packages on both architectures. See the [development guide](docs/DEVELOPMENT.en.md#build-and-test-commands) for more commands.

## Open a pull request

Focus each PR on one problem. Explain the change, link related issues, and summarize test results. Include regression tests for bug fixes where possible. Add redacted screenshots for UI changes and update both guides when the workflow changes.
