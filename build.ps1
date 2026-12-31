[CmdletBinding()]
param(
    [ValidateSet('Check', 'Build', 'Background', 'Smoke', 'NativeTray', 'Package', 'Release', 'Licenses', 'Screenshots')]
    [string]$Task = 'Release',
    [ValidatePattern('^[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?\z')]
    [string]$Version = '0.1.0',
    [string]$UpdateRepository,
    [string]$UpdateUrl,
    [string]$UpdatePublicKeyFile,
    [string]$UpdateKeyFile,
    [string]$UpdateHistory
)

$ErrorActionPreference = 'Stop'
$buildTags = 'nogui,mygo_noinspector,mygo_nodownload,grpcnotrace,packedassets'
$guides = @(
    'README.md', 'README.en.md', 'docs/README.md', 'docs/USAGE.md',
    'docs/PROVIDERS.md', 'docs/GATEWAY.md', 'docs/ROUTING.md', 'docs/ACTIVITY.md',
    'docs/WORKSPACE.md', 'docs/MAINTENANCE.md', 'docs/REFERENCE.md'
)

function Invoke-Go {
    Write-Host "go $args"
    & go @args
    if ($LASTEXITCODE -ne 0) {
        throw "go $args failed (exit $LASTEXITCODE)"
    }
}

function New-PackedMagpie($work, $source) {
    $module = 'github.com/yetone/magpie'
    $internal = Join-Path $source 'internal'
    # The native desktop reads only the picker and marks from the web UI.
    # Plugin files and pagebridge.js are served separately by Magpie.
    $icons = New-Item -ItemType Directory -Path "$work/icons"
    Copy-Item -LiteralPath "$internal/gui/assets/icons" -Destination $icons.FullName -Recurse
    Copy-Item -LiteralPath "$internal/gui/assets/providericons.js" -Destination $icons.FullName
    Invoke-Go run -mod=readonly "$module/build/assetpack" $icons.FullName "$work/assets.zip"

    $chat = @(Get-ChildItem -LiteralPath "$internal/gateway/chatpage" -Filter 'chat-demo-v*.zip' -File)
    if ($chat.Count -ne 1) { throw 'Expected one Magpie chat release' }
    Invoke-Go run -mod=readonly "$module/build/chatpack" $chat[0].FullName "$work/chat-demo.packed.zip"

    # datapack reads the go:embed directives and writes beside its inputs.
    foreach ($package in 'library', 'codexcat') {
        $data = New-Item -ItemType Directory -Path "$work/data/$package" -Force
        Copy-Item -Path "$internal/$package/*_packed.go","$internal/$package/*.json" -Destination $data.FullName
    }
    Invoke-Go run -mod=readonly "$module/build/datapack" "$work/data"

    # Go forbids overlaying the module cache. Give the locked dependency a
    # virtual directory, backed by its original files plus the packed assets.
    Copy-Item -LiteralPath 'go.mod','go.sum' -Destination $work
    Invoke-Go mod edit "-modfile=$work/go.mod" "-replace=$module=./dist/.magpie/src"
    $virtual = Join-Path $work 'src'
    $files = @{}
    $files["$virtual/go.mod"] = "$source/go.mod"
    foreach ($dir in 'internal', 'plugins', 'site') {
        foreach ($file in [IO.Directory]::EnumerateFiles("$source/$dir", '*', 'AllDirectories')) {
            $relative = [IO.Path]::GetRelativePath($source, $file)
            if ($relative -notmatch '_test\.go$|\\testdata\\|\\gui\\assets\\') {
                $files[(Join-Path $virtual $relative)] = $file
            }
        }
    }
    Invoke-Go run -mod=readonly ./internal/enginebuild $source "$work/engine"
    foreach ($file in Get-ChildItem -LiteralPath "$work/engine" -Recurse -Filter '*.go' -File) {
        $relative = [IO.Path]::GetRelativePath("$work/engine", $file.FullName)
        $key = Join-Path $virtual $relative
        if (-not $files.ContainsKey($key)) { throw "Missing upstream source for $relative" }
        $files[$key] = $file.FullName
    }
    $files["$virtual/internal/gui/assets.zip"] = "$work/assets.zip"
    $files["$virtual/internal/gateway/chatpage/chat-demo.packed.zip"] = "$work/chat-demo.packed.zip"
    foreach ($file in Get-ChildItem -LiteralPath "$work/data" -Recurse -Filter '*.gz' -File) {
        $files["$virtual/internal/$($file.Directory.Name)/$($file.Name)"] = $file.FullName
    }
    # vet starts in each package's directory even when all files are virtual.
    $dirs = $files.Keys | Where-Object { $_.EndsWith('.go') } |
        ForEach-Object { [IO.Path]::GetDirectoryName($_) } | Sort-Object -Unique
    foreach ($dir in $dirs) { [void][IO.Directory]::CreateDirectory($dir) }
    # Resolve the shipping graph before embedding its notices in the same overlay.
    $files[(Join-Path $PSScriptRoot 'assets/licenses.gz')] = "$work/licenses.gz"
    [IO.File]::WriteAllBytes("$work/licenses.gz", [byte[]]@())
    [IO.File]::WriteAllText("$work/overlay.json", (@{Replace = $files} | ConvertTo-Json -Compress))
}

function Write-Licenses {
    $format = '{{if and .Module (not .Module.Main)}}{{.Module.Path}}|{{.Module.Version}}|{{.Module.Dir}}|{{.Dir}}{{end}}'
    $virtual = Join-Path $work 'src'
    $packages = Invoke-Go list @packedArgs -tags $buildTags -deps -f $format . |
        Where-Object { $_ } | ForEach-Object { $_.Replace($virtual, $magpieDir) }
    $modules = $packages | Group-Object { $_.Split('|')[0] } | Sort-Object Name
    if (!$modules) { throw 'Missing dependency inventory' }
    $notices = [Text.StringBuilder]::new()
    foreach ($module in $modules) {
        $name, $revision, $dir, $unused = $module.Group[0].Split('|')
        [void]$notices.AppendLine("==== $name $revision ====")
        $dirs = @($dir) + @($module.Group | ForEach-Object { $_.Split('|')[3] })
        $files = Get-ChildItem -LiteralPath ($dirs | Sort-Object -Unique) -File | Where-Object {
            $_.Name -match '^(LICENSE|LICENCE|NOTICE|COPYRIGHT|COPYING|THIRD[-_ ]PARTY[-_ ](NOTICES?|LICENSES?))([-.].*)?$' -and $_.Extension -ne '.go'
        }
        if ($name -eq 'github.com/yetone/magpie') {
            $files = @($files) + (Get-Item -LiteralPath "$dir/internal/artifact/libs/THIRD_PARTY_LICENSES.txt")
        }
        # go-localereader declares MIT and credits its author in the README.
        # Append the standard grant without Relayouter's copyright line.
        if (!$files -and $name -eq 'github.com/mattn/go-localereader') {
            $readme = [IO.File]::ReadAllText("$dir/README.md")
            if ($readme -notmatch '(?ms)^## License\s+MIT\s+## Author\s+(.+)$') {
                throw "Check the license declaration for $name"
            }
            $author = $Matches[1].Trim()
            $mit = [IO.File]::ReadAllText("$PSScriptRoot/LICENSE") -split '\r?\n\r?\n', 3
            [void]$notices.AppendLine("MIT License").AppendLine($author).AppendLine().AppendLine($mit[2])
            continue
        }
        if (!$files) { throw "No license file found for $name" }
        $parts = foreach ($file in ($files | Sort-Object FullName -Unique)) {
            $file.FullName.Substring($dir.Length + 1).Replace('\', '/')
            [IO.File]::ReadAllText($file.FullName)
        }
        $notice = $parts -join [Environment]::NewLine
        [void]$notices.AppendLine($notice)
        # Some upstream LICENSE files contain only the short Apache notice.
        if ($notice.Contains('apache.org/licenses/LICENSE-2.0') -and !$notice.Contains('END OF TERMS AND CONDITIONS')) {
            [void]$notices.AppendLine().AppendLine([IO.File]::ReadAllText("$PSScriptRoot/assets/Apache-2.0.txt"))
        }
    }
    [IO.File]::WriteAllText("$work/THIRD-PARTY.txt", $notices.ToString())
    $texts = [ordered]@{
        'Relayouter (MIT)' = "$PSScriptRoot/LICENSE"
        'Magpie (MIT)' = "$PSScriptRoot/LICENSE-Magpie"
        'MyGo (MIT)' = "$PSScriptRoot/LICENSE-MyGo"
        'Inter (OFL-1.1)' = "$PSScriptRoot/assets/inter-OFL.txt"
        'DM Mono (OFL-1.1)' = "$PSScriptRoot/assets/dmmono-OFL.txt"
        'Go (BSD-3-Clause)' = "$goRoot/LICENSE"
    }
    $stream = [IO.File]::Create("$work/licenses.gz")
    try {
        $gzip = [IO.Compression.GZipStream]::new($stream, [IO.Compression.CompressionMode]::Compress)
        $writer = [IO.StreamWriter]::new($gzip)
        try {
            foreach ($name in $texts.Keys) {
                $writer.WriteLine("==== $name ====")
                $writer.WriteLine([IO.File]::ReadAllText($texts[$name]))
            }
            $writer.Write($notices.ToString())
        } finally { $writer.Dispose() }
    } finally { $stream.Dispose() }
}

function Get-GuideScreenshots {
    # Markdown images and the GitHub light/dark picture sources use the same fixtures.
    $images = foreach ($path in $guides) {
        $guide = [IO.File]::ReadAllText("$PSScriptRoot/$path")
        foreach ($link in [regex]::Matches($guide, '[( "](?:docs/)?screenshots/([a-z0-9-]+\.png)[)"]')) {
            $link.Groups[1].Value
        }
    }
    if (!$images) { throw 'No screenshots referenced in the guides' }
    $images | Sort-Object -Unique
}

function Write-GuideScreenshots {
    # Stage only isolated MyGo fixtures. Live window captures may show local paths.
    $previous = $env:RELAYOUTER_PREVIEWS
    try {
        $env:RELAYOUTER_PREVIEWS = "$work/previews"
        $tests = '^(TestPreview|TestAboutDocuments|TestSettingsUpdates|TestBackupCompactRows|TestPluginLayout)$'
        Invoke-Go test @packedArgs -trimpath -tags $buildTags -count=1 -run $tests ./internal/desktop ./internal/desktop/preferences
        $frames = foreach ($name in Get-GuideScreenshots) {
            Get-Item -LiteralPath "$work/previews/$name"
        }
        [void][IO.Directory]::CreateDirectory("$PSScriptRoot/docs/screenshots")
        foreach ($frame in $frames) {
            Copy-Item -LiteralPath $frame.FullName -Destination "$PSScriptRoot/docs/screenshots" -Force
        }
    } finally { $env:RELAYOUTER_PREVIEWS = $previous }
}

function Write-ReleasePackage {
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $exe = Join-Path $PSScriptRoot 'dist/Relayouter.exe'
    $info = (Get-Item -LiteralPath $exe).VersionInfo
    if ($info.ProductName -ne 'Relayouter' -or $info.ProductVersion -ne $Version) {
        throw 'Unexpected executable metadata'
    }
    $arch = Invoke-Go env GOARCH

    # Only explicitly named inputs may enter a release, even in a reused dist.
    $zip = Join-Path $PSScriptRoot "dist/Relayouter-$Version-windows-$arch.zip"
    $temp = "$zip.$PID.tmp"
    $archive = [IO.Compression.ZipFile]::Open($temp, 'Create')
    try {
        try {
            [void][IO.Compression.ZipFileExtensions]::CreateEntryFromFile($archive, $exe, 'Relayouter.exe')
            foreach ($file in 'LICENSE', 'LICENSE-Magpie', 'LICENSE-MyGo', 'assets/inter-OFL.txt', 'assets/dmmono-OFL.txt', 'CHANGELOG.md', 'assets/relayouter.png') {
                $source = Join-Path $PSScriptRoot $file
                $entry = if ($file.EndsWith('-OFL.txt')) { [IO.Path]::GetFileName($file) } else { $file }
                [void][IO.Compression.ZipFileExtensions]::CreateEntryFromFile($archive, $source, $entry)
            }
            foreach ($path in $guides) {
                $text = [IO.File]::ReadAllText("$PSScriptRoot/$path")
                # Keep remote badge images and source tree links out of the offline copy.
                $text = $text -replace '(?s)<!-- github-only -->.*?<!-- /github-only -->', ''
                $writer = [IO.StreamWriter]::new($archive.CreateEntry($path).Open())
                try { $writer.Write($text) } finally { $writer.Dispose() }
            }
            $index = [IO.File]::ReadAllText("$PSScriptRoot/CHANGELOG.md")
            foreach ($link in [regex]::Matches($index, '\((changelog/[0-9][0-9a-zA-Z.-]*/(zh-CN|en-US)\.md)\)')) {
                $entry = $link.Groups[1].Value
                [void][IO.Compression.ZipFileExtensions]::CreateEntryFromFile($archive, "$PSScriptRoot/$entry", $entry)
            }
            foreach ($name in Get-GuideScreenshots) {
                $entry = "docs/screenshots/$name"
                [void][IO.Compression.ZipFileExtensions]::CreateEntryFromFile($archive, "$PSScriptRoot/$entry", $entry)
            }
            [void][IO.Compression.ZipFileExtensions]::CreateEntryFromFile($archive, (Join-Path $goRoot 'LICENSE'), 'LICENSE-Go')
            [void][IO.Compression.ZipFileExtensions]::CreateEntryFromFile($archive, "$work/THIRD-PARTY.txt", 'THIRD-PARTY.txt')
        } finally {
            $archive.Dispose()
        }
        $hash = (Get-FileHash -LiteralPath $temp -Algorithm SHA256).Hash.ToLowerInvariant()
        Move-Item -LiteralPath $temp -Destination $zip -Force
        [IO.File]::WriteAllText("$zip.sha256", "$hash  $([IO.Path]::GetFileName($zip))" + [Environment]::NewLine)
        Write-Host "Packaged $zip ($hash)"
    } finally {
        if (Test-Path -LiteralPath $temp) { Remove-Item -LiteralPath $temp }
    }
}

# Resolve caller-relative paths before changing directories. The signing key
# itself stays in its file or MYGO_UPDATER_PRIVATE_KEY, outside the command line.
$updateArgs = @()
$official = 'KHWLGH/Relayouter'
$package = $Task -in 'Package', 'Release'
$sign = $package -and ($UpdateKeyFile -or $env:MYGO_UPDATER_PRIVATE_KEY)
if ($Task -in 'Build', 'Smoke', 'NativeTray', 'Package', 'Release') {
    $os, $arch = Invoke-Go env GOOS GOARCH
    if ("$os-$arch" -eq 'windows-amd64') {
        if (!$UpdateRepository -and !$UpdateUrl) { $UpdateRepository = $official }
        if ($UpdateRepository -eq $official -and !$UpdatePublicKeyFile) {
            $UpdatePublicKeyFile = "$PSScriptRoot/tools/update/mygo-update.pub"
        }
    } elseif ($UpdateRepository -or $UpdateUrl -or $UpdatePublicKeyFile -or $UpdateKeyFile -or $UpdateHistory) {
        throw 'Signed updates target windows-amd64'
    }
}
if ($UpdateRepository -or $UpdateUrl) {
    $updateArgs = @("-version=$Version", "-repository=$UpdateRepository", "-url=$UpdateUrl")
    if ($UpdatePublicKeyFile) { $updateArgs += "-public-key-file=$((Get-Item -LiteralPath $UpdatePublicKeyFile).FullName)" }
    if ($UpdateKeyFile) { $updateArgs += "-key-file=$((Get-Item -LiteralPath $UpdateKeyFile).FullName)" }
    if ($sign) {
        if ($UpdateHistory) { $updateArgs += "-history=$((Get-Item -LiteralPath $UpdateHistory).FullName)" }
        elseif (Test-Path -LiteralPath "$PSScriptRoot/dist/updates" -PathType Container) { $updateArgs += "-history=$PSScriptRoot/dist/updates" }
        $updateArgs += "-out=$PSScriptRoot/dist/updates"
    }
}

$stage = $null
$updateFlags = ''
Push-Location -LiteralPath $PSScriptRoot
try {
    if ($updateArgs.Count) {
        $updateFlags = Invoke-Go -C tools/update run -mod=readonly . @updateArgs -ldflags
    }

    $magpieDir = Invoke-Go list -mod=readonly -tags nogui -f '{{.Module.Dir}}' github.com/yetone/magpie/internal/gui
    # Keep the relative replacement path in Go build metadata reproducible.
    $stage = New-Item -ItemType Directory -Path 'dist/.magpie'
    $work = $stage.FullName
    New-PackedMagpie $work $magpieDir
    $packedArgs = @('-mod=readonly', "-modfile=$work/go.mod", "-overlay=$work/overlay.json")
    $goRoot = Invoke-Go env GOROOT
    Write-Licenses
    if ($Task -eq 'Licenses') {
        Copy-Item -LiteralPath "$work/licenses.gz" -Destination 'assets/licenses.gz' -Force
    }
    if ($Task -eq 'Screenshots') {
        Write-GuideScreenshots
    }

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
        Invoke-Go vet @packedArgs -trimpath -tags $buildTags ./...
        Invoke-Go test @packedArgs -trimpath -tags $buildTags -count=1 ./...
        Invoke-Go -C tools/update mod tidy -diff
        Invoke-Go -C tools/update vet -mod=readonly ./...
        Invoke-Go -C tools/update test -mod=readonly -count=1 ./...
    }

    if ($Task -in 'Background', 'Smoke') {
        $backgroundTests = '^Test(BannerMotion|Tray.*|SwitchInTray|RefreshDuringSelection|Command.*|Agent.*|ProviderAgentAccess|ProviderFallback.*|KeyScope.*|KeyAliases)$'
        Invoke-Go test @packedArgs -trimpath -tags $buildTags -count=1 -run $backgroundTests ./internal/desktop ./internal/desktop/tray ./internal/desktop/connections
    }

    if ($Task -eq 'Background') {
        Invoke-Go test @packedArgs -trimpath -tags "$buildTags,smoke" -count=1 -v -run '^TestBackgroundUI$' ./internal/backend
    }

    if ($Task -in 'Build', 'Smoke', 'NativeTray', 'Package', 'Release') {
        $resource = Join-Path $PSScriptRoot 'relayouter_windows.syso'
        Invoke-Go run ./internal/winres $Version $resource
        try {
            $flags = "-s -w -H=windowsgui -X github.com/egoist/mygo.production=1 -X github.com/yetone/magpie/relayouter/internal/desktop/preferences.clientVersion=$Version"
            $flags += " -X github.com/yetone/magpie/internal/gateway.RelayouterVersion=$Version"
            if ($updateFlags) { $flags += " $updateFlags" }
            Invoke-Go build @packedArgs -trimpath -tags $buildTags -ldflags $flags -o "$work/Relayouter.exe" .
            Invoke-Go run -mod=readonly ./internal/enginebuild check "$work/Relayouter.exe"
            Move-Item -LiteralPath "$work/Relayouter.exe" -Destination 'dist/Relayouter.exe' -Force
        } finally {
            Remove-Item -LiteralPath $resource
        }
    }

    if ($Task -in 'Smoke', 'Release') {
        Invoke-Go test @packedArgs -trimpath -tags "$buildTags,smoke" -ldflags "-X github.com/egoist/mygo.production=1 $updateFlags" -count=1 -run '^TestPackaged(Metadata|Feed)$' ./internal/appupdate -args "-release-version=$Version"
        $packedTests = '^Test(Engine.*|Plugin.*|ProviderIconCatalog|ProviderPresetPicker|ResourceMarketOffline|AgentBundleOfficialMarket)$'
        Invoke-Go test @packedArgs -trimpath -tags $buildTags -count=1 -run $packedTests ./internal/backend ./internal/magpieapi ./internal/desktop ./internal/desktop/connections ./internal/desktop/preferences ./internal/desktop/resources
        Invoke-Go test @packedArgs -trimpath -tags "$buildTags,smoke" -count=1 ./internal/indexworker ./internal/backend
        Invoke-Go test @packedArgs -trimpath -tags "$buildTags,smoke" -count=1 -run '^TestLiveGatewayPort$' ./internal/desktop/connections
    }

    if ($package) {
        Write-ReleasePackage
        if ($sign -and $updateFlags) {
            Invoke-Go -C tools/update run -mod=readonly . @updateArgs "-exe=$PSScriptRoot/dist/Relayouter.exe"
        }
    }

    if ($Task -eq 'NativeTray') {
        Invoke-Go test @packedArgs -trimpath -tags "$buildTags,smoke" -count=1 -run '^TestPackagedDesktop$' ./internal/backend -args -native-tray
    }
} finally {
    Pop-Location
    if ($stage -and $stage.FullName -eq (Join-Path $PSScriptRoot 'dist/.magpie')) {
        Remove-Item -LiteralPath $stage.FullName -Recurse -Force
    }
}
