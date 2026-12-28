[CmdletBinding()]
param(
    [ValidateSet('Check', 'Build', 'Release')]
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
    if ($Task -ne 'Build') {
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
} finally {
    Pop-Location
}
