[← User guide](README.en.md) · [简体中文](DEVELOPMENT.md) · [Contributing](../CONTRIBUTING.en.md)

# Build, test, and release

[Local development](#local-development) · [Code map](#code-map) · [Desktop and gateway tests](#desktop-and-gateway-tests) · [Targeted tests](#targeted-tests) · [Compatibility coverage](#compatibility-coverage) · [Release notes and guides](#maintain-release-notes-and-guides) · [Signed updates](#signed-updates)

## Local development

Use Windows x64 or ARM64, PowerShell 7, and the Go version in [go.mod](../go.mod). From the repository root, run the following commands.

```powershell
go version
go list -m github.com/egoist/mygo github.com/yetone/magpie
.\build.ps1 -Task Build
.\dist\Relayouter.exe
```

The build script uses [internal/enginebuild](../internal/enginebuild/main.go) to generate a temporary Go overlay for the pinned Magpie release. It selects helper commands and local management endpoints and adapts naming, privacy, and backups. A plain `go build` skips those steps. Use the script build to create separate profiles or [import existing data](MIGRATION.en.md).

### Build and test commands

| Command | Purpose |
| --- | --- |
| `.\build.ps1` | Run checks, build both installers and portable ZIPs, run host background checks, and write checksums. |
| `.\build.ps1 -Task Check` | Check formatting and dependencies, run static analysis and tests. |
| `.\build.ps1 -Task Build` | Build for local iteration. |
| `.\build.ps1 -Task Package` | Package both architectures and generate checksums. |
| `.\build.ps1 -Task Package -Arch arm64` | Produce both ARM64 packages only. |
| `.\build.ps1 -Task Package -Arch amd64 -SkipInstaller` | Produce the x64 portable ZIP and checksums only. |
| `.\build.ps1 -Task Screenshots` | Render the screenshots referenced by the READMEs and guides with MyGo. |
| `.\tools\guide.ps1` | Export the offline Markdown guides and local images to `dist/Relayouter-Guide/`. |
| `.\tools\benchmark\run.ps1` | Measure tray and window behavior for both apps and rendering in Relayouter. |
| `.\build.ps1 -Task Licenses` | Refresh the [license snapshot](../assets/licenses.gz) used by direct Go runs and UI tests after changes to licenses or dependencies. |
| `.\build.ps1 -Task Background` | Test tray behavior, raindrops, and shortcuts in memory, then automate model switching in hidden MyGo windows. |
| `.\build.ps1 -Task Smoke` | Test desktop startup, port recovery and migration, rate limits, fallbacks, budgets, routes, usage, indexing, and recovery. |
| `.\build.ps1 -Task NativeTray` | Exercise real windows, the tray panel, and native context menus in the foreground. |
| `go run -tags nogui .` | Debug a shared directory with the unmodified gateway. Use the script build for separate profiles and imports. |

`Build` defaults to the host architecture. `Build`, `Package`, and `Release` accept `-Arch amd64`, `-Arch arm64`, or `-Arch all`. Native output goes to `dist\Relayouter.exe`. Cross builds write `dist\windows-<arch>\Relayouter.exe` and validate the PE architecture, product version, and gateway trimming. Run `.\build.ps1 -Task Smoke` on matching Windows hardware to exercise startup, updates, and recovery.

The installer uses `makensis.exe` from PATH if available. Otherwise MyGo reuses or downloads and verifies its pinned NSIS version. The [installer script](../tools/windows/installer.nsi) runs as the current user and defaults to `%LOCALAPPDATA%\Programs\Relayouter`. Both install and uninstall support `/S`. Portable packages include `portable.txt` and create an adjacent `data` folder at first launch.

`nogui` disables Magpie’s original GUI. Run `go test -trimpath -tags nogui ./...` for all packages or target `./internal/desktop` for desktop integration. The build script embeds version and icon resources. MyGo production flags disable the inspector and automatic library downloads. Packages include the manual, Go and font licenses, and notices collected from module roots and imported package directories.

The [window adapter](../internal/mygoview/) uses internal MyGo interfaces for first paint and resource release. Keep MyGo versions aligned across the root module, adapter, and `tools/update`. Run `Check` and `NativeTray` after upgrades.

Production builds use `packedassets` and `grpcnotrace`. The pinned Magpie packer runs in a temporary directory to compress provider icons and manifests, library snapshots, Codex instructions, and gateway chat. The native UI takes icons and manifests from the original web directory. Plugins provide their own pages and the bridge script is embedded separately. Temporary module files and overlays are removed after the build.

## Code map

| Location | Responsibility |
| --- | --- |
| [main.go](../main.go) | Dispatch to the desktop or index worker |
| [internal/datadir](../internal/datadir) | Data directory selection, import, and restart |
| [internal/appupdate](../internal/appupdate), [tools/update](../tools/update) | Update checks, proxies, installation, rollback, manifests, and signing |
| [internal/backend](../internal/backend) | Magpie runtime, built-in plugins, agent helpers, and gateway listener |
| [internal/desktop](../internal/desktop) | Window lifecycle, page assembly, navigation, shortcuts, and integration tests |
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
| [resources](../internal/desktop/resources) | Library, editors, and artifacts |
| [preferences](../internal/desktop/preferences) | Settings, permissions, plugins, and backups |
| [tray](../internal/desktop/tray) | Client, model, and reasoning controls sharing the connections catalog |

The module lives under `github.com/yetone/magpie` to satisfy Go’s rules for importing upstream `internal` packages. When updating Magpie, use `TestUsageHandler` and `TestSessionDeltaRecovery` for management calls, tags, and incremental reads. Compare usage calculations with `TestSnapshotMatchesMagpie`.

## Desktop and gateway tests

Desktop tests use temporary home directories and loopback addresses. They set `RELAYOUTER_NO_CODEX_RESTART=1` to block automatic Codex restarts. This variable also takes precedence over local preferences in normal use.

**Background UI.** `TestBackgroundUI` builds the client with the `e2e` tag. It sends input over the local socket named by `MYGO_AUTOMATION`. The tray panel attaches to the hidden main window, so it needs no system tray icon. Only `e2e` builds include the automation plugin.

- Toggle built-in plugins, open and uninstall extensions, create and delete skills, then restore and compare files byte for byte.
- Toggle request body visibility and inspect routes. Send a Responses request to the address in a temporary Codex configuration and test subagent routing, provider restrictions, fallbacks, and key access.
- Use `Ctrl+K` and **切换模型** to switch models from the tray, adjust and reset reasoning effort, and check focus, visibility, configuration changes, and port release on exit. Set `RELAYOUTER_PREVIEWS` to keep `background-*.png`.

**Packaged desktop.** `TestPackagedDesktop` starts in the tray by default. A local mock returns 200, 400, and 429. The test follows request IDs through in-flight state, final status, billing key, and cache usage, then changes token budgets and counts calls reaching the provider. Messages requests exercise Claude Code’s Haiku routing.

**Visible windows.** `NativeTray` covers normal and hidden startup, activating the existing instance, the left-click panel, and the right-click model switcher.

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

Build locally first. The test runs the packaged app with a temporary user directory. The first scheduled check takes about two minutes.

```powershell
$env:RELAYOUTER_NO_CODEX_RESTART = '1'
$env:RELAYOUTER_CHECK_AUTO_BACKUP = '1'
go test -trimpath -tags 'nogui,smoke' -count=1 -run '^TestPackagedDesktop$' -v ./internal/backend
```

### Compare local usage history

This test reads actual local usage history and builds its test index in a temporary directory.

```powershell
$env:RELAYOUTER_NO_CODEX_RESTART = '1'
$env:RELAYOUTER_CHECK_LOCAL = '1'
$env:RELAYOUTER_CHECK_BREAKDOWNS = '1'
go test -trimpath -tags nogui -timeout 22m -count=1 -run '^TestInstalledLedger$' -v ./internal/stats
```

## Compatibility coverage

Relayouter 0.1.0 uses the Magpie runtime pinned in [go.mod](../go.mod). Use the affected areas below to select tests after an upgrade.

| Page | Features | Coverage and dependencies |
| --- | --- | --- |
| Usage | Overview, quotas, requests, session analytics, context, filters, CSV | Both navigation modes cover the list, details, and return. Account preloading depends on sign-in and idle state. |
| Agents | Main and subagent models, compression, configuration previews, restore, resources | Temporary configurations exercise switching and routing. Options depend on each installation. |
| Providers | Icons, protocol probes, sign-ins, multiple keys, models, and groups | Synthetic keys and a local mock. Live authorization and balance lookups depend on the provider. |
| Conversations | Search, export, cleanup, trash, migration, and continuation in another client | Isolated search and migration tests. Continuation needs a local client and terminal. |
| Library | Install, update, export, assign, sync, and restore skills | Hidden window tests cover creation, removal, and restoration. Additional tests cover conflicts, interruptions, and Windows junctions. |
| Artifacts | Templates, imports, folders, versions, sharing permissions, storage | Local mock sharing service for import and publishing. |
| Gateway | Start, stop, ports, LAN, examples, keys, groups, routing, redaction | Loopback tests cover port changes, access, fallbacks, and budget limits. The embedded gateway manages listening. |
| Plugins | Built-ins, extensions, marketplace, pages, panels, updates | WebView2 exercises two upstream samples. Marketplace tests use mock data. Hooks need the host runtime. |
| Settings | Search, appearance, window settings, bodies, archives, backups, sync preview | Tray-mode scheduled backup tests. Sync tests use isolated settings and a mock service. |

## Maintain the upstream comparison

1. Compare [go.mod](../go.mod) with [build adaptations](../internal/enginebuild/main.go). Check gateway, client configuration, profiles, and plugins. Inspect upstream code if an overlay match fails.
2. Update versions and behavior in both languages of the [comparison](COMPARISON.en.md). Reflect changes to import options, defaults, or timing in the [migration guide](MIGRATION.en.md).
3. [Regenerate the reports](../tools/benchmark/README.en.md#review-and-archive) and check the platform, conditions, and figures against the [benchmarks](PERFORMANCE.en.md). Use `-Mode Startup -ObserveContent` for visible counts and `-Mode Standard -ObserveContent` for tray opens and memory. Distinguish message responses, screen matches, history API calls and offscreen rendering. Keep [development samples](../benchmarks/development/2027-01-01/README.md) separate and reserve `-Publish` for release archives. Retain the measured version and data links until you rerun the tests.
4. Update the gateway version in the [Chinese](../README.md) and [English](../README.en.md) READMEs.

## Maintain release notes and guides

Add the newest version first in [CHANGELOG.md](../CHANGELOG.md). Each `changelog/<version>/` contains `zh-CN.md` and `en-US.md`. Follow the [Chinese](../changelog/0.1.0/zh-CN.md) and [English](../changelog/0.1.0/en-US.md) examples. Put version and date in the first block and language links in the second. Use ordinary paragraphs, level-two headings, and single-line list items for the body. The client sorts versions in descending semantic order. Signed manifests include both languages. Run `go test ./changelog` to check the index, dates, and paired files.

For each manual chapter, create `NAME.md` and `NAME.en.md`. Add its path once, without language or extension, to `$chapters` in [tools/guide.ps1](../tools/guide.ps1). Both editions use the same examples. Keep Chinese UI labels in the English guide so readers can find the controls.

Use `docs/screenshots/` from the root and `screenshots/` from the guide. The script recognizes Markdown images and HTML `src` and `srcset`. Enclose online-only badges, developer notes, and source links in `<!-- github-only -->` and `<!-- /github-only -->`.

Run `.\tools\guide.ps1` in PowerShell 7 to export the offline manual. It removes online-only blocks and converts responsive images to Markdown. Check both home pages, chapter links, and images, especially after renaming headings. Installers, portable ZIPs, and updates all ship the same manual. Preserve relative paths when moving it to another documentation platform.

`previewProviders` in [preview_test.go](../internal/desktop/preview_test.go) defines sample models. The first in each group appears in overview, route, and agent previews. Check model IDs and context limits before changing samples. Use the model list returned by the service for real connections. Run `.\build.ps1 -Task Screenshots` to review light, dark, and narrow layouts. Set `RELAYOUTER_PREVIEWS` and run `.\build.ps1 -Task Background` for hidden windows and the F12 inspector.

The build regenerates dependency notices, compresses them, and embeds them in the executable through a Go overlay. The same notices go to `Relayouter-Guide/THIRD-PARTY.txt`.

## Signed updates

The first entry in [CHANGELOG.md](../CHANGELOG.md) sets the default build version. Both architectures default to `KHWLGH/Relayouter` and the [repository public key](../tools/update/mygo-update.pub). Regular `Build` and `Package` outputs can check for updates.

### Prepare a release with GitHub Actions

[Windows CI](../.github/workflows/ci.yml) runs on pushes to `main`, pull requests, and manual dispatch. Native Windows x64 and ARM64 runners build and test installation, reinstall, uninstall, preservation of user files, and portable folder moves. Actions keeps installers, portable ZIPs, and checksums for seven days.

Check the version, date, and both release notes. In [Windows Release](https://github.com/KHWLGH/Relayouter/actions/workflows/release.yml), select **Run workflow → main**. All three modes use the two architecture builds from this run.

| `mode` | Result |
| --- | --- |
| `verify` (default) | Sign and verify the updates, then compare both portable packages. Skip signed uploads and drafts. Works even if an older draft points to a different commit. |
| `draft` | After signing, a separate job checks both sets of SHA-256 hashes, signatures, programs, and guides. It creates a bilingual draft or fills in missing assets. |
| `local` | Prepare the bilingual draft, four downloads, and `SHA256SUMS` for local signing. A matching `v*` tag also takes this path. |

Automatic signing requires manual dispatch from `main`. Restrict the GitHub `release` environment to `main`, with optional reviewers. Store the MyGo private key file’s Base64 text in the environment secret `MYGO_UPDATER_PRIVATE_KEY`. The Windows `sign` job has read-only repository access. Only the signing step reads the key. Only the `draft` job can write repository contents.

For each architecture the workflow selects the latest three earlier published semantic versions, including prereleases. It downloads manifests and full archives, verifies them with the repository key, and builds deltas. The first release has full updates only. Missing or invalid historical archives stop the workflow.

If an upload stops, select **Re-run failed jobs** in the original run to reuse verified artifacts. Only drafts from the same commit can resume. Existing publications, stale drafts, and mismatched notes or assets stop the release. Review the bilingual notes, architectures, prerelease flag, and assets in [Releases](https://github.com/KHWLGH/Relayouter/releases). The first signed release has nine assets. A maintainer chooses **Publish release**.

### Sign an Actions draft locally

For `local` or tag runs, copy the run number from the Windows Release URL. Use Windows, PowerShell 7.4 or later, and an authenticated GitHub CLI. Check out the matching commit in a clean worktree.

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

Generate the MyGo private key once, store it outside the repository, and back it up separately. Later versions need the same key. Automation can supply its Base64 file contents in `MYGO_UPDATER_PRIVATE_KEY`. The build script checks the key pair before tests and stops if the signing output directory exists. Before rebuilding an unpublished version, move its old directory out of `dist\updates`.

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

Use `amd64` and `arm64` for `<arch>`. The script writes manifests and archives to the version directory once both targets finish. The installer and ZIP list only `Relayouter.exe` and `Relayouter-Guide` in `.mygo-files`. Updates preserve the portable marker and user data.

For the first release, check that each manifest points to the matching tag and architecture. Stable clients use `latest/download/update-windows-<arch>.json` on GitHub Releases. Preview clients choose the highest published version through the GitHub API. After publication, checking from the same version should report **当前通道暂无新版本**.

For later releases, upload the generated `.delta` files too. The script searches `dist\updates` for up to three earlier versions of the same architecture, including prereleases. Use `-UpdateHistory` to change the search root. Keep the original manifest and signed archive in each version directory. A lone historical `Relayouter.exe` counts as legacy x64. Patches as large as the full archive are discarded.

### Custom update sources

- Set `-UpdateRepository owner/repo` and `-UpdatePublicKeyFile` for another repository and key. When signing for a custom source, supplying just the private key allows deriving the public key.
- For self-hosting, replace `-UpdateRepository` with `-UpdateUrl https://example.org/relayouter/`. Upload archives first, then one manifest per architecture. Stable clients ignore prerelease manifests. Local tests may use HTTP loopback addresses.
