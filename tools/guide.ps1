#requires -Version 7.0
[CmdletBinding()]
param(
    [string]$OutputRoot = "$PSScriptRoot/../dist",
    [ValidatePattern('^[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?\z')]
    [string]$Version,
    [switch]$ListScreenshots
)

$ErrorActionPreference = 'Stop'
$root = [IO.Path]::GetFullPath("$PSScriptRoot/..")
$pages = @{}
foreach ($file in Get-ChildItem -LiteralPath "$root/docs" -File -Filter '*.md') {
    if ($file.Name -in 'DEVELOPMENT.md', 'DEVELOPMENT.en.md') { continue }
    $pages[$file.Name] = [IO.File]::ReadAllText($file.FullName)
}
$chapters = @('README') + ($pages.Keys -replace '(\.en)?\.md$', '')
foreach ($chapter in $chapters | Sort-Object -Unique) {
    if (!$pages["$chapter.md"] -or !$pages["$chapter.en.md"]) {
        throw "Missing Chinese or English guide page: $chapter"
    }
}

# Screenshot generation also covers the project homepages and responsive variants.
if ($ListScreenshots) {
    $sources = @($pages.Values) + [IO.File]::ReadAllText("$root/README.md") + [IO.File]::ReadAllText("$root/README.en.md")
    $images = [regex]::Matches(($sources -join "`n"), '[( "](?:docs/)?screenshots/([a-z0-9-]+\.png)[)"]')
    if (!$images.Count) { throw 'No screenshot references found' }
    $images |
        ForEach-Object { $_.Groups[1].Value } | Sort-Object -Unique
    return
}

if (!$Version) { $Version = & "$PSScriptRoot/windows/version.ps1" }
$repo = "https://github.com/KHWLGH/Relayouter/blob/v$Version"
$files = @{}
foreach ($path in 'CHANGELOG.md', 'LICENSE', 'LICENSE-Magpie', 'LICENSE-MyGo', 'assets/inter-OFL.txt', 'assets/dmmono-OFL.txt') {
    $files[$path] = [IO.Path]::GetFileName($path)
}
$index = [IO.File]::ReadAllText("$root/CHANGELOG.md")
foreach ($link in [regex]::Matches($index, '\((changelog/[0-9][0-9a-zA-Z.-]*/(zh-CN|en-US)\.md)\)')) {
    $path = $link.Groups[1].Value
    $files[$path] = $path
}

# Flatten docs/ and keep only images that the offline Markdown actually uses.
$picture = '(?m)^[ \t]*<picture>\s*(?:<source [^>]+>\s*)+' +
           '<img src="([^"]+)"[^>]* alt="([^"]*)"[^>]*>\s*</picture>'
foreach ($name in @($pages.Keys)) {
    $text = $pages[$name] -replace $picture, '![$2]($1)'
    # Replace only relative link paths, leaving URLs, query strings and anchors intact.
    $pages[$name] = $text -replace '(?<=\]\()([^:#?\s)]+)(?=[#?)])', {
        $path = $_.Value
        if ($path.StartsWith('//')) { return $path }
        $source = [IO.Path]::GetFullPath($path, "$root/docs")
        $relative = [IO.Path]::GetRelativePath($root, $source).Replace('\', '/')
        if ([IO.Path]::IsPathRooted($relative) -or $relative.StartsWith('../') -or ![IO.File]::Exists($source)) {
            throw "Invalid link in $name -> $path"
        }
        if ($relative -match '^docs/(.+)$' -and $pages.ContainsKey($Matches[1])) { return $Matches[1] }
        if ($relative -match '^docs/(screenshots/.+)$') { $files[$relative] = $Matches[1] }
        if ($files.ContainsKey($relative)) { return $files[$relative] }
        return "$repo/$relative"
    }
}

$dir = [IO.Path]::GetFullPath("$OutputRoot/Relayouter-Guide", $PWD.Path)
[void][IO.Directory]::CreateDirectory($dir)
foreach ($name in $pages.Keys) {
    [IO.File]::WriteAllText("$dir/$name", $pages[$name])
}
foreach ($file in $files.Keys) {
    $dest = "$dir/$($files[$file])"
    [void][IO.Directory]::CreateDirectory([IO.Path]::GetDirectoryName($dest))
    Copy-Item -LiteralPath "$root/$file" -Destination $dest
}
