[CmdletBinding()]
param(
    [ValidateSet('Check', 'Build', 'Background', 'Smoke', 'NativeTray', 'Release')]
    [string]$Task = 'Release'
)

$ErrorActionPreference = 'Stop'

function Invoke-Go {
    Write-Host "go $args"
    & go @args
    if ($LASTEXITCODE -ne 0) {
        throw "go $args failed (exit $LASTEXITCODE)"
    }
}

Push-Location -LiteralPath $PSScriptRoot
try {
    if ($Task -in 'Check', 'Release') {
        # dist may hold generated previews or source snapshots from an
        # earlier build. Check this checkout's sources, including new files.
        $sourcePaths = Get-ChildItem -LiteralPath $PSScriptRoot |
            Where-Object { $_.Name -ne 'dist' -and ($_.PSIsContainer -or $_.Extension -eq '.go') } |
            Select-Object -ExpandProperty FullName
        $unformatted = & gofmt -l $sourcePaths
        if ($LASTEXITCODE -ne 0) {
            throw 'gofmt failed'
        }
        if ($unformatted) {
            throw "Run gofmt -w on $unformatted"
        }
        Invoke-Go mod tidy -diff
        Invoke-Go vet -trimpath -tags nogui ./...
        Invoke-Go test -trimpath -tags nogui -count=1 ./...
    }

    if ($Task -in 'Background', 'Smoke') {
        $backgroundTests = '^Test(BannerMotion|Tray.*|SwitchInTray|RefreshDuringSelection|Command.*|Agent.*|ProviderAgentAccess|ProviderFallback.*|KeyScope.*|KeyAliases)$'
        Invoke-Go test -trimpath -tags nogui -count=1 -run $backgroundTests ./internal/desktop ./internal/desktop/tray ./internal/desktop/connections
    }

    if ($Task -eq 'Background') {
        Invoke-Go test -trimpath -tags 'nogui,smoke' -count=1 -v -run '^TestBackgroundUI$' ./internal/backend
    }

    if ($Task -in 'Build', 'Smoke', 'NativeTray', 'Release') {
        Invoke-Go build -trimpath -tags nogui -ldflags '-s -w -H=windowsgui' -o dist/Relayouter.exe .
    }

    if ($Task -in 'Smoke', 'Release') {
        Invoke-Go test -trimpath -tags 'nogui,smoke' -count=1 ./internal/indexworker ./internal/backend
        Invoke-Go test -trimpath -tags 'nogui,smoke' -count=1 -run '^TestLiveGatewayPort$' ./internal/desktop/connections
    }

    if ($Task -eq 'NativeTray') {
        Invoke-Go test -trimpath -tags 'nogui,smoke' -count=1 -run '^TestPackagedDesktop$' ./internal/backend -args -native-tray
    }
} finally {
    Pop-Location
}
