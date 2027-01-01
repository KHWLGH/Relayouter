#requires -Version 7.0
# Compare the imported native strings with the pinned Magpie catalogs.
# Each English key identifies one row even if several controls share a
# Simplified Chinese label. Never evaluate JavaScript from a dependency.
[CmdletBinding()]
param()

$ErrorActionPreference = 'Stop'
$root = [IO.Path]::GetFullPath("$PSScriptRoot/..")
$magpie = go -C $root list -mod=readonly -m -f '{{.Dir}}' github.com/yetone/magpie
if ($LASTEXITCODE -ne 0 -or !$magpie) { throw 'Magpie sources unavailable. Run go mod download first.' }
$assets = Join-Path $magpie 'internal/gui/assets'
$rows = Get-Content -Raw -LiteralPath "$root/internal/i18n/magpie.json" | ConvertFrom-Json -AsHashtable
$source = [hashtable]::new([StringComparer]::Ordinal)
foreach ($entry in $rows.GetEnumerator()) {
    $source[$entry.Value[0]] = @{}
}

$files = @("$assets/i18n.js") + @(Get-ChildItem -Path "$assets/plugins/*/i18n.js" -File | Sort-Object FullName | ForEach-Object FullName)
foreach ($file in $files) {
    $lang = ''
    foreach ($line in [IO.File]::ReadLines($file)) {
        if ($line -cmatch '^  "?(zh|zh-TW|ja|de|ko)"?: \{') {
            $lang = $Matches[1]
        } elseif ($lang -and $line -cmatch '^\s*("(?:[^"\\]|\\.)*"):\s*("(?:[^"\\]|\\.)*")') {
            $en = $Matches[1]
            $value = $Matches[2]
            $key = $en.Substring(1, $en.Length - 2)
            if ($key.Contains('\')) { $key = ConvertFrom-Json -InputObject $en }
            if ($source.ContainsKey($key)) {
                $source[$key][$lang] = ConvertFrom-Json -InputObject $value
            }
        }
    }
}

$differences = foreach ($entry in $rows.GetEnumerator()) {
    $expected = $entry.Value
    $actual = $source[$expected[0]]
    if ($entry.Key -cne ([string]$actual.zh).Trim()) { "$($entry.Key) (zh)" }
    $i = 1
    foreach ($lang in 'zh-TW','ja','de','ko') {
        if ($expected[$i] -cne $actual[$lang]) { "$($entry.Key) ($lang)" }
        $i++
    }
}
if ($differences) { throw "Magpie translations changed. Review the following entries: $($differences -join ', ')" }
"Verified $($rows.Count) entries from the Magpie interface and plugin catalogs."
