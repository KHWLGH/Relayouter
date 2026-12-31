$ErrorActionPreference = 'Stop'
$heading = Select-String -LiteralPath "$PSScriptRoot/../../CHANGELOG.md" -Pattern '^## ' | Select-Object -First 1
if ($heading.Line -cnotmatch '^## \[([0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?)\] - \d{4}-\d{2}-\d{2}$') {
    throw 'Expected the latest release at the top of CHANGELOG.md'
}
$Matches[1]
