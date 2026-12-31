#requires -Version 7.4
# Actions prepares the draft. A maintainer signs the exact same CI payloads locally.
[CmdletBinding()]
param(
    [Parameter(Mandatory, ParameterSetName='Draft')][string]$Artifacts,
    [Parameter(Mandatory, ParameterSetName='Sign')][long]$RunId,
    [Parameter(Mandatory, ParameterSetName='Sign')][string]$UpdateKeyFile
)

$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true
$repo = 'KHWLGH/Relayouter'
$version = & "$PSScriptRoot/version.ps1"
$tag = "v$version"
$sign = $PSCmdlet.ParameterSetName -eq 'Sign'
$architectures = 'amd64', 'arm64'

function Get-Digest($path) {
    (Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash.ToLowerInvariant()
}

function Get-Draft {
    $releases = @(gh api "repos/$repo/releases" --paginate --jq ".[] | select(.tag_name == ""$tag"")" | ConvertFrom-Json)
    if ($releases.Count -eq 0) { return }
    if ($releases.Count -ne 1 -or !$releases[0].draft -or $releases[0].target_commitish -ne $commit) {
        throw "$tag must be a single draft for $commit"
    }
    return $releases[0]
}

function New-Draft($files) {
    $notes = foreach ($language in 'zh-CN','en-US') {
        $content = Get-Content -LiteralPath "changelog/$version/$language.md" -Raw
        $header, $links, $body = $content -split '\r?\n\r?\n', 3
        if (!$header.StartsWith("# $version - ") -or !$body) { throw "Invalid $language notes" }
        $body.Trim()
    }
    $notesPath = "$work/notes.md"
    [IO.File]::WriteAllText($notesPath, ($notes -join "`n`n## English`n`n"))
    $options = @('--draft', '--target', $commit, '--title', "Relayouter $version", '--notes-file', $notesPath)
    if ($version.Contains('-')) { $options += '--prerelease' }
    $paths = @($files.Values)
    gh release create $tag --repo $repo @options @paths | Write-Host
}

function Test-DraftAssets($draft, $files, [switch]$AllowMissing) {
    if (!$draft) { throw "Missing draft for $tag" }
    foreach ($asset in $draft.assets) {
        if (!$files.Contains($asset.name) -or $asset.state -ne 'uploaded' -or
            $asset.digest -cne "sha256:$(Get-Digest $files[$asset.name])") {
            throw "Unexpected or mismatched draft asset $($asset.name)"
        }
    }
    if (!$AllowMissing -and $draft.assets.Count -ne $files.Count) { throw 'Incomplete draft' }
}

# GitHub can briefly return the old release list after a successful write.
# Poll only for visibility. Never retry a write or accept a digest mismatch.
function Confirm-Draft($files) {
    foreach ($delay in 0, 1, 2, 4, 8, 15) {
        if ($delay) { Start-Sleep -Seconds $delay }
        $current = Get-Draft
        if ($current -and $current.assets.Count -ge $files.Count) { break }
    }
    Test-DraftAssets $current $files
}

function Add-VerifiedUpdates {
    $history = [IO.Directory]::CreateDirectory("$root/dist/updates").FullName
    $destination = "$history/$version"
    $new = !(Test-Path -LiteralPath $destination)
    if ($new) { $signed = (New-Item -ItemType Directory -Path "$work/signed").FullName }
    foreach ($arch in $architectures) {
        $zip = $files["Relayouter-$version-windows-$arch-portable.zip"]
        $payload = "$work/$arch"
        [IO.Compression.ZipFile]::ExtractToDirectory($zip, $payload)
        $exe = "$payload/Relayouter.exe"
        if ((Get-Item -LiteralPath $exe).VersionInfo.ProductVersion -cne $version) { throw "Unexpected $arch version" }
        $common = @("-version=$version", "-arch=$arch", "-repository=$repo", "-public-key-file=$root/tools/update/mygo-update.pub")
        $source = $history
        if ($new) {
            $source = "$work/updates-$arch"
            $options = @("-history=$history", "-key-file=$key", "-out=$source", "-exe=$exe", "-guide=$payload/Relayouter-Guide")
            go -C tools/update run -mod=readonly . @common @options
        }
        $verified = go -C tools/update run -mod=readonly . @common "-history=$source" "-verify=$payload"
        if ($verified.Count -lt 2) { throw "Incomplete signed update for $arch" }
        foreach ($name in $verified) {
            if ($new) { Move-Item -LiteralPath "$source/$version/$name" -Destination $signed }
            $files[$name] = "$destination/$name"
        }
    }
    if ($new) { [IO.Directory]::Move($signed, $destination) }
}

$work = $null
if ($sign) { $key = (Get-Item -LiteralPath $UpdateKeyFile).FullName }
else { $Artifacts = (Get-Item -LiteralPath $Artifacts).FullName }
Push-Location -LiteralPath "$PSScriptRoot/../.."
try {
    $root = (Get-Location).Path
    $commit = git rev-parse HEAD
    $work = (New-Item -Path "dist/release-$([guid]::NewGuid())" -ItemType Directory).FullName
    if ($sign) {
        if (!$IsWindows -or (git status --porcelain)) { throw 'Sign from a clean Windows checkout' }
        $run = gh api "repos/$repo/actions/runs/$RunId" | ConvertFrom-Json
        if ($run.path -ne '.github/workflows/release.yml' -or $run.conclusion -ne 'success' -or
            $run.event -notin 'workflow_dispatch','push' -or $run.head_sha -ne $commit -or
            $run.head_repository.full_name -ne $repo -or $run.head_branch -notin 'main',$tag) {
            throw "Expected a successful Windows Release run for $commit"
        }
        $Artifacts = "$work/artifacts"
        gh run download $RunId --repo $repo --pattern 'windows-*' --dir $Artifacts
    } elseif ($env:GITHUB_REPOSITORY -ne $repo -or $env:GITHUB_SHA -ne $commit -or
              $env:GITHUB_REF -cnotin 'refs/heads/main',"refs/tags/$tag") {
        throw "Expected main or $tag at $commit in $repo"
    }

    $files = [ordered]@{}
    $lines = foreach ($arch in $architectures) {
        $folder = "$Artifacts/windows-$arch"
        if (@(Get-ChildItem -LiteralPath $folder -Force).Count -ne 4) { throw "Unexpected files in $folder" }
        foreach ($suffix in 'portable.zip','setup.exe') {
            $name = "Relayouter-$version-windows-$arch-$suffix"
            $path = "$folder/$name"
            $line = "$(Get-Digest $path)  $name"
            if ((Get-Content -LiteralPath "$path.sha256" -Raw).Trim() -cne $line) { throw "Checksum mismatch for $name" }
            $files[$name] = $path
            $line
        }
    }
    $files['SHA256SUMS'] = "$work/SHA256SUMS"
    [IO.File]::WriteAllText($files['SHA256SUMS'], ($lines -join "`n") + "`n")
    $draft = Get-Draft
    if ($sign) {
        $packages = $draft.assets | Where-Object { $files.Contains($_.name) }
        Test-DraftAssets @{assets=@($packages)} $files
        Add-VerifiedUpdates
        $draft = Get-Draft
    }

    if (!$sign -and !$draft) {
        New-Draft $files
    } else {
        Test-DraftAssets $draft $files -AllowMissing
        $missing = @($files.Keys | Where-Object { $_ -cnotin $draft.assets.name } | ForEach-Object { $files[$_] })
        if ($missing.Count) { gh release upload $tag --repo $repo @missing }
    }
    Confirm-Draft $files
    Write-Host "Verified $($files.Count) assets on draft $tag for $commit"
} finally {
    if ($work -and [IO.Path]::GetDirectoryName($work) -eq (Join-Path $root 'dist')) {
        Remove-Item -LiteralPath $work -Recurse -Force
    }
    Pop-Location
}
