[CmdletBinding()]
param(
    [ValidateSet('Check', 'Build', 'Smoke', 'Release')]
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
        $unformatted = & gofmt -l .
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

    if ($Task -ne 'Check') {
        Invoke-Go build -trimpath -tags nogui -ldflags '-s -w -H=windowsgui' -o dist/Relayouter.exe .
    }

    if ($Task -in 'Smoke', 'Release') {
        Invoke-Go test -trimpath -tags 'nogui,smoke' -count=1 ./internal/indexworker ./internal/backend
        Invoke-Go test -trimpath -tags 'nogui,smoke' -count=1 -run '^TestLiveGatewayPort$' ./internal/desktop/connections
    }
} finally {
    Pop-Location
}
