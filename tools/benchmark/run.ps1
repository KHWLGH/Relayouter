#requires -Version 7.4
[CmdletBinding()]
param(
    [ValidateSet('Quick','Standard','Soak','Startup','EarlyTray')][string]$Mode = 'Quick',
    [ValidateRange(0,1000000)][int]$Rows = 10000,
    [ValidateRange(1,168)][int]$Hours = 8,
    [string]$Executable,
    [switch]$ObserveContent,
    [switch]$Publish
)

$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true
if (!$IsWindows) { throw 'Run on Windows with a desktop session' }
$Mode = (Get-Culture).TextInfo.ToTitleCase($Mode.ToLowerInvariant())
if ($Mode -eq 'EarlyTray') { $Mode = 'EarlyTray' }
$startup = $Mode -in 'Startup','EarlyTray'
if ($startup -and (!$ObserveContent -or $Rows -eq 0)) { throw 'Startup and EarlyTray need -ObserveContent and at least one row' }
if ($Publish -and $Mode -ne 'Standard') { throw 'Publish requires Standard mode' }
if ($ObserveContent -and $Mode -eq 'Soak') { throw 'Soak does not open a window' }
$root = (Get-Item -LiteralPath "$PSScriptRoot/../..").FullName
$externalDesktop = [bool]$Executable
if ($Executable) { $Executable = (Get-Item -LiteralPath $Executable).FullName }

Push-Location -LiteralPath $root
try {
    $kernel = go list -mod=readonly -m -f '{{.Version}}' github.com/yetone/magpie
    $arch = go env GOHOSTARCH
    if ($kernel -cnotmatch '^v\d+\.\d+\.\d+$' -or $arch -notin 'amd64','arm64' -or (go env GOARCH) -ne $arch) {
        throw 'Expected a tagged Magpie version and native amd64 or arm64 Go'
    }
    $version = & ./tools/windows/version.ps1
    if (!$Executable) {
        & ./build.ps1 -Task Build -Arch $arch
        $Executable = "$root/dist/Relayouter.exe"
    }

    $asset = "magpie-windows-$arch.exe"
    $release = gh api "repos/yetone/magpie/releases/tags/$kernel" | ConvertFrom-Json
    $binary = @($release.assets | Where-Object name -CEQ $asset)
    if ($release.tag_name -cne $kernel -or $binary.Count -ne 1 -or $binary[0].digest -cnotmatch '^sha256:([a-f0-9]{64})$') {
        throw "Missing exact release or SHA-256 for $asset at $kernel"
    }
    $sha = $Matches[1]
    $cache = "$root/dist/benchmark/cache/$kernel"
    $magpie = "$cache/$asset"
    if (!(Test-Path -LiteralPath $magpie) -or (Get-FileHash -LiteralPath $magpie).Hash -ne $sha) {
        gh release download $kernel --repo yetone/magpie --pattern $asset --dir $cache --clobber
    }

    $options = switch ($Mode) {
        'Quick'    { '-seconds=10', '-rounds=1', '-requests=32' }
        'Standard' { '-seconds=75', '-rounds=3', '-requests=128' }
        'Soak'     { "-seconds=$($Hours * 3600)", '-rounds=1', '-requests=128' }
        'Startup'  { '-seconds=5','-rounds=3' }
        'EarlyTray' { '-seconds=5','-rounds=3' }
    }
    if ($ObserveContent) { $options += '-observe-content' }
    if ($externalDesktop -and !$startup -and $Mode -ne 'Soak') { $options += '-external-desktop' }
    $dir = "$root/dist/benchmark/$version-$arch-$Mode-" + (Get-Date -Format 'yyyyMMdd-HHmmss-fff')
    $output = "$dir/results.json"
    if ($Mode -ne 'Soak' -and !$startup) {
        [void][IO.Directory]::CreateDirectory($dir)
        $previousUI = $env:RELAYOUTER_BENCH_UI
        try {
            $env:RELAYOUTER_BENCH_UI = "$dir/ui.json"
            $uiVersion = "-X github.com/yetone/magpie/relayouter/internal/desktop/preferences.clientVersion=$version"
            go test -mod=readonly -trimpath -tags nogui -ldflags $uiVersion -count=1 -run '^TestRelayouterBenchUI$' ./internal/desktop
            if (!(Test-Path -LiteralPath "$dir/ui.json")) { throw 'Missing request list UI samples' }
        } finally {
            $env:RELAYOUTER_BENCH_UI = $previousUI
        }
        # The API test uses a separate fixed fixture, independent of -Rows.
        # Build once so both workers report the same binary and VCS revision.
        [string[]]$historyOptions = if ($Mode -eq 'Quick') { '-rows=10000', '-rounds=1', '-repeat=2' } else { '-rows=100000' }
        $historyExe = "$dir/history.exe"
        go build -mod=readonly -trimpath -tags nogui -o $historyExe ./tools/benchmark/history
        try {
            & $historyExe @historyOptions -out "$dir/history.json"
        } finally {
            Remove-Item -LiteralPath $historyExe
        }
    }
    go run -mod=readonly ./tools/benchmark @options "-mode=$Mode" "-rows=$Rows" "-version=$version" "-kernel=$kernel" `
        "-magpie=$magpie" "-sha256=$sha" "-relayouter=$Executable" "-out=$output"
    Write-Host "Results: $output"
    if ($startup) {
        & "$PSScriptRoot/startup.ps1" -InputFile $output
    } else {
        & "$PSScriptRoot/report.ps1" -InputFile $output -Publish:$Publish
    }
} finally {
    Pop-Location
}
