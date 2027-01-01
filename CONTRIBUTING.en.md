[← Relayouter](README.en.md) · [简体中文](CONTRIBUTING.md)

# Contributing

## Report an issue or request a feature

Search the [user guide](docs/README.en.md) and [existing issues](https://github.com/KHWLGH/Relayouter/issues) first. Add details to an existing report or [choose a form](https://github.com/KHWLGH/Relayouter/issues/new/choose) for a new one.

**[Report security vulnerabilities privately](SECURITY.en.md).** Remove keys, tokens, account details, private addresses, and conversations from public logs and screenshots. Please keep full configurations, databases, and backups private.

- For a bug, include the version, environment, steps to reproduce, and expected and actual results. For failed requests, include the status code and a redacted diagnostic summary if available.
- For a feature request, describe your workflow, where you get stuck, and how you’d like it to work. For a new service, link to public API documentation if available.

## Run local checks

Use Windows x64 or ARM64 with PowerShell 7. See [go.mod](go.mod) for Go, MyGo, and Magpie versions and [tools/update/go.mod](tools/update/go.mod) for updater dependencies.

Run the same checks as CI from the repository root.

```powershell
.\build.ps1 -Task Check
```

The script checks formatting and dependencies, runs static analysis, and executes tests. For gateway or startup changes, also consider `.\build.ps1 -Task Smoke`. [More build and test commands](docs/DEVELOPMENT.en.md#build-and-test-commands)

## Open a pull request

Keep each PR focused on one problem. Explain why the change helps, link related issues, and summarize test results. Include a regression test for bug fixes where possible. Add redacted screenshots for UI changes and update both guides when the workflow changes.
