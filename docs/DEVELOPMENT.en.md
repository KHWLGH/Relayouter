[← User guide](README.en.md) · [简体中文](DEVELOPMENT.md) · [Contributing](../CONTRIBUTING.en.md)

# Build, test, and release

[Local development](#local-development) · [Code map](#code-map) · [Desktop and gateway tests](#desktop-and-gateway-tests) · [Targeted tests](#targeted-tests) · [Compatibility coverage](#compatibility-coverage) · [Release notes and guides](#maintain-release-notes-and-guides) · [Signed updates](#signed-updates)

## Local development

Use Windows x64 or ARM64, PowerShell 7.4+, and the Go version in [go.mod](../go.mod). Run all commands from the repository root.

```powershell
go version
go list -m github.com/egoist/mygo github.com/yetone/magpie
.\build.ps1 -Task Build
.\dist\Relayouter.exe
```

The [build script](../build.ps1) uses [enginebuild](../internal/enginebuild/main.go) to generate a temporary Go overlay for the pinned Magpie release. It selects helper commands and local management endpoints and adapts naming, privacy, and backups. The overlay also preserves unknown fields from [imported configurations](MIGRATION.en.md) when Magpie writes `providers.json` and `settings.json`. The desktop entry point requires the gateway prepared by the script. Plain `go build .` and `go run .` cannot build the desktop app. You can still run `go test` on individual packages that do not depend on the overlay.

The gateway is pinned to Magpie `v0.1.8292`. The build excludes the Artifacts runtime and page sync code. [Build adaptations](../internal/enginebuild/trim.go) remove the routes, background tasks, MCP server, and built-in plugin entry. Run `.\build.ps1 -Task Check` to test old sync settings, data directories, and gateway routes. Run `.\build.ps1 -Task Smoke` to verify the executable.

### Build and test commands

| Command | Purpose |
| --- | --- |
| `.\build.ps1 -Task Build` | Build the desktop app for the host architecture. |
| `.\build.ps1 -Task Check` | Verify the offline guide export, check Go formatting and dependencies, and run static analysis and tests for the main module, window adapter, and update tool. |
| `.\build.ps1 -Task Background` | Exercise the UI, tray, and shortcuts in memory and in hidden windows. |
| `.\build.ps1 -Task Smoke` | Build for the host and check startup, migration, ports, gateway, indexing, and updates. |
| `.\build.ps1 -Task ScheduledBackup` | Build for the host and verify scheduled snapshots in a temporary profile. |
| `.\build.ps1 -Task NativeTray` | Exercise real windows, the tray panel, and native context menus in the foreground. |
| `.\build.ps1 -Task Package` | Build installers, portable ZIPs, and checksums for both architectures. |
| `.\build.ps1 -Task Release` | Default task. Run Check, package the app, and run background checks for the host architecture. |
| `.\build.ps1 -Task Licenses` | Refresh the [license snapshot](../assets/licenses.gz) used by package tests and UI previews after dependency or license changes. |
| `.\build.ps1 -Task Screenshots` | Render screenshots for the home pages and guides. |
| `.\tools\guide.ps1` | Export the bilingual Markdown manual with local images. |
| `.\tools\benchmark\run.ps1` | Run the [Quick desktop and API benchmarks](../tools/benchmark/README.en.md). This opens the main windows. |

`Build`, `Package`, and `Release` accept `-Arch amd64`, `-Arch arm64`, or `-Arch all`. For example, `.\build.ps1 -Task Package -Arch amd64 -SkipInstaller` produces just the x64 portable ZIP and checksums. Native output goes to `dist\Relayouter.exe`. Cross builds write `dist\windows-<arch>\Relayouter.exe` and check the PE architecture, version, and gateway trimming. Exercise startup, recovery, and installation on matching Windows hardware.

The [installer](../tools/windows/installer.nsi) uses `makensis.exe` from PATH if available. Otherwise MyGo obtains and verifies its pinned NSIS version. The default installation is per user at `%LOCALAPPDATA%\Programs\Relayouter`. Both install and uninstall support `/S`. The `portable.txt` marker in portable ZIPs directs the app to store data in the adjacent `data` folder.

`nogui` disables Magpie’s original GUI. Release builds keep the native MyGo UI, disable the inspector and automatic library downloads, and use `packedassets` and `grpcnotrace` to reduce size. The script stages temporary module files, packed assets, and license notices under `dist/.magpie` and cleans up afterwards. Run build tasks one at a time in a given worktree.

## Code map

| Location | Responsibility |
| --- | --- |
| [main.go](../main.go) | Dispatch to the desktop or index worker |
| [internal/datadir](../internal/datadir) | Data directory selection, import, and restart |
| [internal/appupdate](../internal/appupdate), [tools/update](../tools/update) | Update checks, proxies, installation, rollback, manifests, and signing |
| [internal/backend](../internal/backend) | Magpie runtime, built-in plugins, agent helpers, and gateway listener |
| [internal/desktop](../internal/desktop) | Window lifecycle, page assembly, navigation, shortcuts, and integration tests |
| [internal/mygoview](../internal/mygoview) | Defer drawing on tray startup, prepare GPU devices, and release graphics and text caches after a long hide |
| [desktop/core](../internal/desktop/core) | Shared window state, preferences, async loading, cancellation, and dialogs |
| [desktop/widgets](../internal/desktop/widgets) | Themes, controls, selectors, charts, and number formatting |
| [internal/magpieapi](../internal/magpieapi) | Native management, in-process endpoints, plugin permissions, incremental headers, and archive error mapping |
| [internal/indexworker](../internal/indexworker), [internal/stats](../internal/stats) | Worker builds a SQLite index from the ledger. The main process reads snapshots and pages. |
| [internal/allowance](../internal/allowance) | Quota merging, timeouts, valid windows, shared balances, and pooled summaries |
| [internal/sessionstats](../internal/sessionstats) | Conversation lists, incremental reads, ranges, and time aggregates |
| [internal/testenv](../internal/testenv) | Isolated directories for tests that write settings |
| [assets](../assets) | Artwork, fonts, license snapshots, and themes |

### Pages and dependencies

Each page’s `state.go` defines its controller and `Host` interface. [Window assembly](../internal/desktop/state.go) binds controllers to a shared `core.Runtime`. Pages own filtering, selection, and loading. Cross-page actions use `Host`. For example, the conversation page calls `Host.OpenSessionContext` and the inspector reads conversation data through `sessionstats`.

| Page package | Features |
| --- | --- |
| [ledger](../internal/desktop/ledger) | Overview, requests, trends, rankings, filters, and export |
| [quota](../internal/desktop/quota) | Quota cards, tables, historical trends, budgets, account actions, and refresh queues |
| [history](../internal/desktop/history) | Conversation statistics, search, reading, tags, migration, and trash |
| [inspector](../internal/desktop/inspector) | Context, optimization advice, routes, and redaction records |
| [connections](../internal/desktop/connections) | Clients, providers, credentials, models, groups, and gateway |
| [resources](../internal/desktop/resources) | Library, editors, and project transfers |
| [preferences](../internal/desktop/preferences) | Settings, permissions, plugins, and backups |
| [tray](../internal/desktop/tray) | Client, model, and reasoning controls sharing the connections catalog |

The [window adapter](../internal/mygoview/go.mod) and [update tool](../tools/update/go.mod) have separate Go modules. When updating MyGo, check its version across all three modules, then run `Check` and `NativeTray`.

The main module lives under `github.com/yetone/magpie` to satisfy Go’s rules for importing upstream `internal` packages. When updating Magpie, use `TestUsageHandler` and `TestSessionDeltaRecovery` for management calls, tags, and incremental reads. Compare usage calculations with `TestSnapshotMatchesMagpie`.

### Interface translations

Each entry in the [interface catalogs](../internal/i18n/) uses the Simplified Chinese text as its key. The five translations are English, Traditional Chinese, Japanese, German, and Korean, in that order. Relayouter uses Magpie’s `uilang.Pick` for system language detection and `settings.Langs` for the supported languages. After a dependency update, run `./tools/check-i18n.ps1` to compare `magpie.json` with the upstream interface and plugin catalogs. Keep desktop-specific wording in a separate catalog and define each key only once.

Use `i18n.T` for interface text and `i18n.F` to translate a complete sentence before inserting numbers and names. Display user content with `widgets.RawLabel` and `widgets.RawTip`. Keep action IDs and stored values stable. Run `go test ./internal/i18n` to check entries, format arguments, and concurrent language changes. Run `go test -tags nogui -run 'Language|Locale|Localized' ./internal/desktop/...` to check switching, search, actions, and narrow layouts.

## Desktop and gateway tests

Desktop tests use temporary home directories and loopback services. Setting `RELAYOUTER_NO_CODEX_RESTART=1` prevents the gateway from restarting Codex and takes precedence over local preferences.

- [TestBackgroundUI](../internal/backend/automation_test.go) builds the client with the `e2e` tag and sends input to a hidden window over the `MYGO_AUTOMATION` local socket. It covers plugin and library restoration, request privacy, model switching, subagent routing, and the tray panel. Set `RELAYOUTER_PREVIEWS` to keep screenshots.
- [TestPackagedDesktop](../internal/backend/packaged_test.go) starts in the tray by default. A local mock returns 200, 400, and 429. The test checks requests, routes, retries, keys, caching, and budget enforcement. `NativeTray` also checks visible startup, reactivation, and tray interactions.
- For a quick package check, run `go test -trimpath -tags nogui ./internal/desktop`. The root `./...` pattern skips nested modules. Run `go -C internal/mygoview test ./...` to check the adapter separately.

## Targeted tests

Run each block in a fresh PowerShell window from the repository root to keep environment settings separate.

### Render previews

Synthetic data, with images saved to `dist\previews`.

```powershell
$env:RELAYOUTER_NO_CODEX_RESTART = '1'
$env:RELAYOUTER_PREVIEWS = Join-Path $PWD 'dist\previews'
go test -trimpath -tags nogui -count=1 -run '^TestPreview$' ./internal/desktop
```

### Exercise web plugins

The hidden WebView2 test copies sample plugins from the pinned Magpie module and instruments the copies. It checks repeated writes, saving on close, reopening, provider switches, and clearing data.

```powershell
$env:RELAYOUTER_NO_CODEX_RESTART = '1'
$env:RELAYOUTER_PLUGIN_WEBVIEW_TEST = '1'
$magpieDir = go list -m -f '{{.Dir}}' github.com/yetone/magpie
$env:RELAYOUTER_MAGPIE_TESTDATA = Join-Path $magpieDir 'internal\gui\testdata'
go test -trimpath -tags nogui -count=1 -run '^TestPluginWebView$' -v ./internal/desktop/preferences
```

### Check scheduled backups

This task builds the app for the host, starts the background gateway in a temporary profile, and checks the snapshot trigger, count, and size. The first scheduled check takes about two minutes. The test and app share the release build's dependency overlay, which recognizes both `relayouter-` and `magpie-` filenames. Running the Go test without that overlay misses `relayouter-` snapshots.

```powershell
$env:RELAYOUTER_NO_CODEX_RESTART = '1'
.\build.ps1 -Task ScheduledBackup
```

### Compare local usage history

**This test reads real local usage records and updates the price cache.** It builds the index in a temporary directory. For synthetic data, use the [history benchmark](../tools/benchmark/history/README.en.md).

```powershell
$env:RELAYOUTER_NO_CODEX_RESTART = '1'
$env:RELAYOUTER_CHECK_LOCAL = '1'
$env:RELAYOUTER_CHECK_BREAKDOWNS = '1'
go test -trimpath -tags nogui -timeout 22m -count=1 -run '^TestInstalledLedger$' -v ./internal/stats
```

## Compatibility coverage

Select regression tests based on what changed during an upgrade. Live sign-ins, provider balances, resuming a conversation in a terminal, and third-party extensions need their respective environments.

| Area | What to check |
| --- | --- |
| Usage, quotas, and requests | Switch navigation modes and check totals, details, model charts, filters, pagination, and export. |
| Agents, providers, and gateway | Use temporary settings and mock services to check main and subagent models, routing, key permissions, ports, rate limits, and budgets. |
| Conversations and library | Test search, migration, trash, name conflicts, interrupted operations, and Windows junctions in isolated directories. |
| Plugins and settings | Check sync with local mocks, exercise plugin pages in hidden WebView2, and test scheduled backups as needed. |

## Maintain the upstream comparison

1. Check [go.mod](../go.mod) and the [build adaptations](../internal/enginebuild/main.go). Inspect upstream code and call paths if an overlay match fails.
2. Update versions and behavior in both languages of the [comparison](COMPARISON.en.md), [migration guide](MIGRATION.en.md), and home pages.
3. Follow the [benchmark instructions](../tools/benchmark/README.en.md#review-and-archive) to check the [results](PERFORMANCE.en.md) against the [0.1.0 archive](../benchmarks/0.1.0/README.md). Distinguish message responses, screen matches, offscreen rendering, and API calls. Limit conclusions to builds that were tested.

## Maintain release notes and guides

The [documentation guidelines](../AGENTS.md) (in Chinese) cover the scope and review process for both editions of the README, user guide, and benchmarks.

The first level-two heading in [CHANGELOG.md](../CHANGELOG.md) sets the default version. Maintain `zh-CN.md` and `en-US.md` in each `changelog/<version>/` folder. Follow the [Chinese](../changelog/0.1.0/zh-CN.md) and [English](../changelog/0.1.0/en-US.md) examples for the dated heading, language links, and body. The client and update manifests use both languages. Run `go test ./changelog` to check the index and files.

The offline guide starts at [docs/README.md](README.md) or [docs/README.en.md](README.en.md). The project homepages stay in the repository. Add `NAME.md` and `NAME.en.md` directly under `docs/` and link them from both guide indexes. Keep Chinese UI labels in the English edition. The [export script](../tools/guide.ps1) picks up all Markdown pairs at this level except the development guide.

Use ordinary Markdown links and refer to screenshots as `screenshots/agents.png`. The export keeps chapters, screenshots, and release notes local. Links to source files, the development guide, and other repository files point to the matching GitHub tag. Existing web URLs stay intact.

Run `.\tools\guide.ps1` and check navigation and images in `dist/Relayouter-Guide/README.md` and `README.en.md`. The version defaults to the latest changelog entry. Override it with `-Version`. Use `-ListScreenshots` to list all images used by the homepages and guide. See [previewProviders](../internal/desktop/preview_test.go) for sample models.

Each build exports the guide once. Installers, portable ZIPs, and updates include the same guide, the Go license, and the `THIRD-PARTY.txt` file for their architecture.

## Signed updates

Both architectures default to `KHWLGH/Relayouter` and the [repository public key](../tools/update/mygo-update.pub). Regular `Build` and `Package` outputs can check for updates.

### Prepare a release with GitHub Actions

[Windows CI](../.github/workflows/ci.yml) runs on pushes to `main`, pull requests, and manual dispatch. Native Windows x64 and ARM64 runners build and test installation, reinstall, uninstall, preservation of user files, and portable folder moves. Actions keeps installers, portable ZIPs, and checksums for seven days.

Check the version, date, and both release notes. In [Windows Release](https://github.com/KHWLGH/Relayouter/actions/workflows/release.yml), select **Run workflow → main**. Choose `draft` to build both architectures, sign the updates, and prepare a release draft in one run. The release workflow only runs when started manually from `main`.

| `mode` | Result |
| --- | --- |
| `verify` (default) | Sign and verify the updates, then compare both portable packages. Skip signed uploads and drafts. Works even if an older draft points to a different commit. |
| `draft` | After signing, a separate job checks both sets of SHA-256 hashes, signatures, programs, and guides. It creates a bilingual draft or fills in missing assets. |
| `local` | Prepare the bilingual draft, four downloads, and `SHA256SUMS`. Follow the steps below to sign locally. |

All three modes use the two architecture builds from the same run. Before building, `draft` and `local` check whether the version in the changelog has already been published, including as a prerelease. If so, the workflow skips the builds, signing, and draft creation and explains why in the run summary. You can still use `verify` to test signing.

Automatic signing requires manual dispatch from `main`. Restrict the GitHub `release` environment to `main`, with optional reviewers. Store the MyGo private key file’s Base64 text in the environment secret `MYGO_UPDATER_PRIVATE_KEY`. The Windows `sign` job has read-only repository access. Only the signing step reads the key. Only the `draft` job can write repository contents.

For each architecture the workflow selects up to three earlier published versions with a matching manifest, including prereleases, in descending semantic version order. It downloads manifests and full archives, verifies them with the repository key, and builds deltas. The first release has full updates only. Missing or invalid historical archives stop the workflow.

If an upload stops, select **Re-run failed jobs** in the original run to reuse verified artifacts. Only drafts from the same commit can resume. The script stops before writing if the version was published during the build or the draft's commit, notes, or assets differ from this build.

A maintainer reviews the bilingual notes, architectures, prerelease flag, and assets in [Releases](https://github.com/KHWLGH/Relayouter/releases), then selects **Publish release**. The first signed release has nine assets. GitHub creates the version tag at the draft's target commit, so there is no need to push it beforehand. Creating or pushing a tag no longer starts the release workflow.

### Sign an Actions draft locally

Once `local` creates the draft, copy the run ID at the end of the Windows Release URL. Use Windows, PowerShell 7.4 or later, and an authenticated GitHub CLI. Check out the matching commit in a clean worktree.

```powershell
$runId = Read-Host 'Windows Release run ID'
.\tools\windows\release.ps1 -RunId $runId -UpdateKeyFile "$env:APPDATA\Relayouter\update-keys\mygo-update.key"
```

The [local signing script](../tools/windows/release.ps1) checks the workflow, commit, draft, and download hashes. It builds updates for both architectures using the CI ZIPs and local `dist\updates` history. It verifies signatures and compares extracted files before upload. Repeat the command to reuse signed files and resume an interrupted upload.

### Build the entire release locally

Use a single dual-architecture build. Update signatures cover full and delta archives. The installer and portable ZIP have separate SHA-256 checksums.

```powershell
.\build.ps1 -Task Release -Version 0.1.0 -UpdateKeyFile "$env:APPDATA\Relayouter\update-keys\mygo-update.key"
```

Generate the MyGo private key once, store it outside the repository, and back it up separately. Later versions need the same key. Automation can supply its Base64 file contents in `MYGO_UPDATER_PRIVATE_KEY`. The build script checks the key pair and stops if the signing output directory exists. Before rebuilding an unpublished version, move its old directory out of `dist\updates`.

For Windows Authenticode, put the Windows SDK’s `signtool.exe` on PATH. Pass `-CodeSigningThumbprint` for a code-signing certificate with its private key in the current user’s personal store. Use `-TimestampUrl` for an RFC 3161 service. The script signs the app before creating and signing the installer and checks signatures and timestamps under the default Windows policy. Upload the entire set from this build so all packages contain the same executable.

### Release assets

These examples use `0.1.0`. Actions drafts use the same names.

| File | Contents |
| --- | --- |
| `dist\Relayouter-0.1.0-windows-<arch>-setup.exe` | Per-user installer |
| `dist\Relayouter-0.1.0-windows-<arch>-portable.zip` | Portable app |
| `dist\SHA256SUMS` | Checksums for both types of download |
| `dist\updates\0.1.0\Relayouter-0.1.0-windows-<arch>.tar.gz` | Signed full update with app and manual |
| `dist\updates\0.1.0\update-windows-<arch>.json` | Version, bilingual notes, URL, and signature |

Use `amd64` and `arm64` for `<arch>`. The script writes manifests and archives to the version directory once all selected targets finish. The installer and ZIP list only `Relayouter.exe` and `Relayouter-Guide` in `.mygo-files`. Updates preserve the portable marker and user data.

For the first release, check that each manifest points to the matching tag and architecture. Stable clients use `latest/download/update-windows-<arch>.json` on GitHub Releases. Preview clients choose the highest published version through the GitHub API. After publication, checking from the same version should report **当前通道暂无新版本**.

For later releases, upload the generated `.delta` files too. The script searches `dist\updates` for up to three earlier versions of the same architecture, including prereleases. Use `-UpdateHistory` to change the search root. Keep the original manifest and signed archive in each version directory. Patches as large as the full archive are discarded.

### Custom update sources

- Set `-UpdateRepository owner/repo` and `-UpdatePublicKeyFile` for another repository and key. When signing for a custom source, supplying just the private key allows deriving the public key.
- For self-hosting, replace `-UpdateRepository` with `-UpdateUrl https://example.org/relayouter/`. Upload archives first, then one manifest per architecture. Stable clients ignore prerelease manifests. Local tests may use HTTP loopback addresses.
