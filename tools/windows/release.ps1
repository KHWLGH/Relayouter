#requires -Version 7.4
# Only the Sign stage receives the environment key. Local signing uses a key file.
[CmdletBinding()]
param(
    [Parameter(Mandatory, ParameterSetName='Preflight')]
    [ValidateSet('verify','draft','local')][string]$CheckMode,
    [Parameter(Mandatory, ParameterSetName='Actions')][string]$Artifacts,
    [Parameter(ParameterSetName='Actions')]
    [ValidateSet('Prepare','Sign','Verify','SignedDraft','Draft')][string]$Stage = 'Draft',
    [Parameter(Mandatory, ParameterSetName='Local')][long]$RunId,
    [Parameter(Mandatory, ParameterSetName='Local')][string]$UpdateKeyFile
)

$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true
$repo = 'KHWLGH/Relayouter'
$version = & "$PSScriptRoot/version.ps1"
$tag = "v$version"
$local = $PSCmdlet.ParameterSetName -eq 'Local'
$staged = $Stage -in 'Prepare','Sign','Verify'
$architectures = 'amd64', 'arm64'

if (!$local -and (!$IsWindows -or $env:GITHUB_REPOSITORY -cne $repo -or
    $env:GITHUB_EVENT_NAME -cne 'workflow_dispatch' -or $env:GITHUB_REF -cne 'refs/heads/main')) {
    throw 'Expected a manual Windows release from main'
}

if ($CheckMode) {
    # Verification never writes a release. For drafts, check again with Get-Draft
    # after building because the release could change while CI is running.
    if ($CheckMode -ne 'verify') {
        $published = @(gh api "repos/$repo/releases?per_page=100" --paginate --jq '.[] | select(.draft == false) | .tag_name')
        if ($tag -cin $published) {
            $message = "$tag is already published. Skipped the builds, signing and draft. Use verify to test signing."
            Write-Host "::notice::$message"
            $message >> $env:GITHUB_STEP_SUMMARY
            'build=false' >> $env:GITHUB_OUTPUT
            return
        }
    }
    'build=true' >> $env:GITHUB_OUTPUT
    return
}

function Get-Digest($path) {
    (Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash.ToLowerInvariant()
}

function Get-Notes {
    $sections = foreach ($language in 'zh-CN','en-US') {
        $content = (Get-Content -LiteralPath "changelog/$version/$language.md" -Raw).ReplaceLineEndings("`n")
        $header, $links, $body = $content -split '\r?\n\r?\n', 3
        if (!$header.StartsWith("# $version - ") -or [string]::IsNullOrWhiteSpace($body)) { throw "Invalid $language notes" }
        $body.Trim()
    }
    $sections -join "`n`n## English`n`n"
}

function Get-Draft {
    $releases = @(gh api "repos/$repo/releases" --paginate --jq ".[] | select(.tag_name == ""$tag"")" | ConvertFrom-Json)
    if ($releases.Count -eq 0) { return }
    $draft = $releases[0]
    if ($releases.Count -ne 1 -or !$draft.draft -or $draft.target_commitish -cne $commit) {
        throw "$tag must be a single draft for $commit"
    }
    if ($draft.prerelease -ne $version.Contains('-') -or ([string]$draft.body).ReplaceLineEndings("`n").Trim() -cne $notes) {
        throw "Unexpected prerelease flag or bilingual notes for $tag"
    }
    return $draft
}

function New-Draft($files) {
    $notesPath = "$work/notes.md"
    [IO.File]::WriteAllText($notesPath, $notes)
    $options = @('--draft', '--target', $commit, '--title', "Relayouter $version", '--notes-file', $notesPath)
    if ($version.Contains('-')) { $options += '--prerelease' }
    $paths = @($files.Values)
    gh release create $tag --repo $repo @options @paths | Write-Host
}

function Test-DraftAssets($draft, $files, [switch]$AllowMissing) {
    if (!$draft) { throw "Missing draft for $tag" }
    foreach ($asset in $draft.assets) {
        if ($asset.name -cnotin $files.Keys -or $asset.state -ne 'uploaded' -or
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

function Restore-History($history) {
    [void][IO.Directory]::CreateDirectory($history)
    $published = gh api "repos/$repo/releases?per_page=100" --paginate --jq '.[] | select(.draft == false and .published_at != null)' | ConvertFrom-Json
    $earlier = foreach ($release in $published) {
        if ($release.tag_name -cnotmatch '^v(.+)$') { continue }
        $prior = $Matches[1] -as [semver]
        if ($prior -and "v$prior" -ceq $release.tag_name -and $prior -lt [semver]$version) { $release }
    }
    foreach ($arch in $architectures) {
        $manifest = "update-windows-$arch.json"
        $bases = $earlier | Where-Object { $manifest -cin $_.assets.name } |
            Sort-Object { [semver]$_.tag_name.Substring(1) } -Descending -Top 3
        foreach ($release in $bases) {
            $from = $release.tag_name.Substring(1)
            $dir = [IO.Directory]::CreateDirectory("$history/$from").FullName
            $archive = "Relayouter-$from-windows-$arch.tar.gz"
            # Fetch only this release's asset IDs. The updater verifies each base before making a delta.
            foreach ($name in $manifest, $archive) {
                $asset = @($release.assets | Where-Object { $_.name -ceq $name -and $_.state -eq 'uploaded' })
                if ($asset.Count -ne 1) { throw "Missing or ambiguous $name for v$from" }
                gh api "repos/$repo/releases/assets/$($asset[0].id)" -H 'Accept: application/octet-stream' > "$dir/$name"
            }
            $metadata = Get-Content -Raw -LiteralPath "$dir/$manifest" | ConvertFrom-Json
            if ($metadata.url -cne "https://github.com/$repo/releases/download/v$from/$archive") {
                throw "Unexpected archive URL for v$from ($arch)"
            }
        }
    }
}

function Initialize-Updates {
    go -C tools/update build -mod=readonly -o "$work/update.exe" .
    foreach ($arch in $architectures) {
        $zip = $files["Relayouter-$version-windows-$arch-portable.zip"]
        $payload = "$work/$arch"
        [IO.Compression.ZipFile]::ExtractToDirectory($zip, $payload)
        $exe = "$payload/Relayouter.exe"
        if ((Get-Item -LiteralPath $exe).VersionInfo.ProductVersion -cne $version) { throw "Unexpected $arch version" }
    }
}

function New-Updates($history) {
    $options = @("-history=$history")
    if ($local) { $options += "-key-file=$key" }
    foreach ($arch in $architectures) {
        $payload = "$work/$arch"
        & "$work/update.exe" @common @options "-arch=$arch" "-out=$work/updates-$arch" `
            "-exe=$payload/Relayouter.exe" "-guide=$payload/Relayouter-Guide"
    }
}

function Add-VerifiedUpdates($updates, [switch]$Collect) {
    $destination = "$updates/$version"
    if ($Collect) { $signed = (New-Item -ItemType Directory -Path "$work/signed").FullName }
    foreach ($arch in $architectures) {
        $source = $Collect ? "$work/updates-$arch" : $updates
        $verified = @(& "$work/update.exe" @common "-arch=$arch" "-history=$source" "-verify=$work/$arch")
        if ($verified.Count -lt 2) { throw "Incomplete signed update for $arch" }
        foreach ($name in $verified) {
            if ($Collect) { Move-Item -LiteralPath "$source/$version/$name" -Destination $signed }
            $files[$name] = "$destination/$name"
        }
    }
    if ($Collect) { [IO.Directory]::Move($signed, $destination) }
}

$work = $null
if ($local) { $key = (Get-Item -LiteralPath $UpdateKeyFile).FullName }
else { $Artifacts = (Get-Item -LiteralPath $Artifacts).FullName }
Push-Location -LiteralPath "$PSScriptRoot/../.."
try {
    $root = (Get-Location).Path
    $common = @("-version=$version", "-repository=$repo", "-public-key-file=$root/tools/update/mygo-update.pub")
    $files = [ordered]@{}
    if ($staged) {
        $work = "$Artifacts/signing"
        if ($Stage -eq 'Sign') {
            if (!$env:MYGO_UPDATER_PRIVATE_KEY) { throw 'Missing release signing key' }
            New-Updates "$work/history"
            return
        }
        if ($Stage -eq 'Verify') {
            $updates = (New-Item -ItemType Directory -Path "$Artifacts/signed-updates").FullName
            Add-VerifiedUpdates $updates -Collect
            Copy-Item -LiteralPath "$work/SHA256SUMS" -Destination $updates
            Write-Host "Verified $($files.Count) signed update assets for $tag"
            return
        }
        [void](New-Item -ItemType Directory -Path $work)
    } else {
        $work = (New-Item -Path "dist/release-$([guid]::NewGuid())" -ItemType Directory).FullName
    }
    $commit = git rev-parse HEAD
    if ($local) {
        if (!$IsWindows -or (git status --porcelain)) { throw 'Sign from a clean Windows checkout' }
        $run = gh api "repos/$repo/actions/runs/$RunId" | ConvertFrom-Json
        if ($run.path -ne '.github/workflows/release.yml' -or $run.conclusion -ne 'success' -or
            $run.event -cne 'workflow_dispatch' -or $run.head_sha -cne $commit -or
            $run.head_repository.full_name -cne $repo -or $run.head_branch -cne 'main') {
            throw "Expected a successful manual Windows Release run from main for $commit"
        }
        $Artifacts = "$work/artifacts"
        gh run download $RunId --repo $repo --pattern 'windows-*' --dir $Artifacts
    } elseif ($env:GITHUB_SHA -cne $commit) {
        throw "Expected main at $commit in $repo"
    }

    $notes = Get-Notes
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
    if ($Stage -eq 'Prepare') {
        Initialize-Updates
        Restore-History "$work/history"
        return
    }
    if ($Stage -eq 'SignedDraft') {
        $updates = "$Artifacts/signed-updates"
        if ((Get-Digest "$updates/SHA256SUMS") -cne (Get-Digest $files['SHA256SUMS'])) { throw 'Different CI packages' }
        Initialize-Updates
        Add-VerifiedUpdates $updates
    }
    $draft = Get-Draft
    if ($local) {
        $packages = $draft.assets | Where-Object { $files.Contains($_.name) }
        Test-DraftAssets @{assets=@($packages)} $files
        Initialize-Updates
        $updates = [IO.Directory]::CreateDirectory("$root/dist/updates").FullName
        $new = !(Test-Path -LiteralPath "$updates/$version")
        if ($new) { New-Updates $updates }
        Add-VerifiedUpdates $updates -Collect:$new
        $draft = Get-Draft
    }

    if (!$local -and !$draft) {
        New-Draft $files
    } else {
        Test-DraftAssets $draft $files -AllowMissing
        $missing = @($files.Keys | Where-Object { $_ -cnotin $draft.assets.name } | ForEach-Object { $files[$_] })
        if ($missing.Count) { gh release upload $tag --repo $repo @missing }
    }
    Confirm-Draft $files
    Write-Host "Verified $($files.Count) assets on draft $tag for $commit"
} finally {
    if (!$staged -and $work -and [IO.Path]::GetDirectoryName($work) -eq (Join-Path $root 'dist')) {
        Remove-Item -LiteralPath $work -Recurse -Force
    }
    Pop-Location
}
