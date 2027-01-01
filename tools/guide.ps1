#requires -Version 7.0
[CmdletBinding()]
param(
    [string]$OutputRoot = "$PSScriptRoot/../dist",
    [switch]$ListScreenshots
)

$ErrorActionPreference = 'Stop'
$root = [IO.Path]::GetFullPath("$PSScriptRoot/..")
$chapters = @(
    'README', 'docs/README', 'docs/USAGE', 'docs/PROVIDERS', 'docs/GATEWAY',
    'docs/ROUTING', 'docs/ACTIVITY', 'docs/WORKSPACE', 'docs/MAINTENANCE',
    'docs/REFERENCE', 'docs/COMPARISON', 'docs/PERFORMANCE', 'docs/MIGRATION'
)
$guides = foreach ($chapter in $chapters) {
    "$chapter.md"
    "$chapter.en.md"
}

$images = foreach ($path in $guides) {
    $text = [IO.File]::ReadAllText("$root/$path")
    foreach ($link in [regex]::Matches($text, '[( "](?:docs/)?screenshots/([a-z0-9-]+\.png)[)"]')) {
        $link.Groups[1].Value
    }
}
if (!$images) { throw 'No screenshots referenced in the guides' }
$screenshots = $images | Sort-Object -Unique
if ($ListScreenshots) { return $screenshots }

$dir = [IO.Path]::GetFullPath("$OutputRoot/Relayouter-Guide", $PWD.Path)
[void][IO.Directory]::CreateDirectory($dir)
foreach ($file in 'LICENSE', 'LICENSE-Magpie', 'LICENSE-MyGo', 'assets/inter-OFL.txt', 'assets/dmmono-OFL.txt', 'CHANGELOG.md') {
    Copy-Item -LiteralPath "$root/$file" -Destination $dir
}
$files = @('assets/relayouter.png')
$files += @($screenshots | ForEach-Object { "docs/screenshots/$_" })
$index = [IO.File]::ReadAllText("$root/CHANGELOG.md")
foreach ($link in [regex]::Matches($index, '\((changelog/[0-9][0-9a-zA-Z.-]*/(zh-CN|en-US)\.md)\)')) {
    $files += $link.Groups[1].Value
}
foreach ($file in $files) {
    [void][IO.Directory]::CreateDirectory([IO.Path]::GetDirectoryName("$dir/$file"))
    Copy-Item -LiteralPath "$root/$file" -Destination "$dir/$file"
}

# Use the fallback screenshot in readers that ignore HTML.
$picture = '(?m)^[ \t]*<picture>\s*(?:<source [^>]+>\s*)+' +
           '<img src="([^"]+)"[^>]* alt="([^"]*)"[^>]*>\s*</picture>'
foreach ($file in $guides) {
    $text = [IO.File]::ReadAllText("$root/$file")
    $text = $text -replace '(?s)<!-- github-only -->.*?<!-- /github-only -->', ''
    $text = $text -replace $picture, '![$2]($1)'
    $text = $text.Trim() -replace '(\r?\n){3,}', "$([Environment]::NewLine)$([Environment]::NewLine)"
    [IO.File]::WriteAllText("$dir/$file", $text + [Environment]::NewLine)
}

# A local export can reuse a guide directory from a previous build.
foreach ($file in 'BENCHMARKS.md', 'BENCHMARKS.en.md', 'benchmark-memory.png') {
    [IO.File]::Delete("$dir/docs/$file")
}
