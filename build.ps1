[CmdletBinding()]
param(
    [ValidateSet('Check', 'Build', 'Background', 'Smoke', 'ScheduledBackup', 'NativeTray', 'Package', 'Release', 'Licenses', 'Screenshots')]
    [string]$Task = 'Release',
    [ValidatePattern('^[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?\z')]
    [string]$Version,
    [ValidateSet('amd64', 'arm64', 'all')]
    [string]$Arch,
    [switch]$SkipInstaller,
    [ValidatePattern('^[0-9a-fA-F]{40}$')]
    [string]$CodeSigningThumbprint,
    [string]$TimestampUrl = 'http://timestamp.digicert.com',
    [string]$UpdateRepository,
    [string]$UpdateUrl,
    [string]$UpdatePublicKeyFile,
    [string]$UpdateKeyFile,
    [string]$UpdateHistory
)

$ErrorActionPreference = 'Stop'
if (!$Version) { $Version = & "$PSScriptRoot/tools/windows/version.ps1" }
if ($CodeSigningThumbprint) {
    $certificate = Get-Item -LiteralPath "Cert:\CurrentUser\My\$CodeSigningThumbprint" -ErrorAction SilentlyContinue
    if (!$certificate.HasPrivateKey) { throw 'Missing code signing certificate with a private key in CurrentUser\My' }
    $signTool = (Get-Command signtool.exe -CommandType Application -ErrorAction Stop | Select-Object -First 1).Source
}
$buildTags = 'nogui,mygo_noinspector,mygo_nodownload,grpcnotrace,packedassets'

function Invoke-Go {
    Write-Host "go $args"
    & go @args
    if ($LASTEXITCODE -ne 0) {
        throw "go $args failed (exit $LASTEXITCODE)"
    }
}

# Asset generators, the resource compiler and the signer run on the host.
function Invoke-TargetGo {
    $previousCGO = $env:CGO_ENABLED
    try {
        $env:GOARCH = $targetArch
        if ($targetArch -ne $hostArch) { $env:CGO_ENABLED = '0' }
        Invoke-Go @args
    } finally {
        $env:GOARCH = $hostArch
        $env:CGO_ENABLED = $previousCGO
    }
}

function New-PackedMagpie($work, $source) {
    $module = 'github.com/yetone/magpie'
    $engineVersion = Invoke-Go list -mod=readonly -m -f '{{.Version}}' $module
    if ($engineVersion -cne 'v0.1.8292') { throw "Review engine adaptations before changing the pinned Magpie version ($engineVersion)" }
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
    # The pinned gateway is assembled from source. Do not link the page
    # runtime, bundled JS libraries, desktop helpers or page sync engine.
    $excluded = '^internal\\((?:artifact|otlp)\\|(?:gateway|gui|cli|library)\\artifacts?(?:_.*)?\.go$|gui\\readme_mermaid\.go$|davsync\\pages\.go$)|^plugins\\otel\\'
    $files["$virtual/go.mod"] = "$source/go.mod"
    foreach ($dir in 'internal', 'plugins', 'site') {
        foreach ($file in [IO.Directory]::EnumerateFiles("$source/$dir", '*', 'AllDirectories')) {
            $relative = [IO.Path]::GetRelativePath($source, $file)
            if ($relative -notmatch $excluded -and $relative -notmatch '_test\.go$|\\testdata\\|\\gui\\assets\\') {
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
    $files["$virtual/internal/configjson/preserve.go"] = Join-Path $PSScriptRoot 'internal/configjson/preserve.go'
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
    $format = '{{if and .Module (not .Module.Main)}}{{.Module.Path}}|{{.Module.Version}}{{with .Module.Replace}}{{if .Version}} => {{.Path}} {{.Version}}{{end}}{{end}}|{{.Module.Dir}}|{{.Dir}}{{end}}'
    $virtual = Join-Path $work 'src'
    # This package is part of Relayouter. Only its import path is virtual.
    $localConfig = Join-Path $virtual 'internal/configjson'
    $packages = Invoke-TargetGo list @packedArgs -tags $buildTags -deps -f $format . |
        Where-Object { $_ -and !$_.EndsWith("|$localConfig") } | ForEach-Object { $_.Replace($virtual, $magpieDir) }
    foreach ($blocked in 'internal/artifact', 'internal/otlp', 'plugins/otel') {
        $path = Join-Path $magpieDir $blocked
        if ($packages.Where({ $_.EndsWith("|$path") }, 'First').Count) {
            throw "Unexpected Magpie dependency in the desktop build: $blocked"
        }
    }
    $modules = $packages | Group-Object { $_.Split('|')[0] } | Sort-Object Name
    if (!$modules) { throw 'Missing dependency inventory' }
    $notices = [Text.StringBuilder]::new()
    foreach ($module in $modules) {
        $name, $revision, $dir, $unused = $module.Group[0].Split('|')
        # The local window adapter is part of Relayouter and covered by its MIT notice.
        if ($dir -eq (Join-Path $PSScriptRoot 'internal/mygoview')) { continue }
        [void]$notices.AppendLine("==== $name $revision ====")
        $dirs = @($dir) + @($module.Group | ForEach-Object { $_.Split('|')[3] })
        $files = Get-ChildItem -LiteralPath ($dirs | Sort-Object -Unique) -File | Where-Object {
            $_.Name -match '^(LICENSE|LICENCE|NOTICE|COPYRIGHT|COPYING|THIRD[-_ ]PARTY[-_ ](NOTICES?|LICENSES?))([-.].*)?$' -and $_.Extension -ne '.go'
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

function Write-GuideScreenshots {
    # Stage only isolated MyGo fixtures. Live window captures may show local paths.
    $previous = $env:RELAYOUTER_PREVIEWS
    try {
        $env:RELAYOUTER_PREVIEWS = "$work/previews"
        $tests = '^(TestPreview|TestUsageRefreshHint|TestModelVisibilityPages|TestModelSwitchWorkspace|TestAboutDocuments|TestSettingsUpdates|TestBackupCompactRows|TestPluginLayout)$'
        Invoke-Go test @packedArgs -trimpath -tags $buildTags -count=1 -run $tests ./internal/desktop ./internal/desktop/preferences
        $frames = foreach ($name in & "$PSScriptRoot/tools/guide.ps1" -ListScreenshots) {
            Get-Item -LiteralPath "$work/previews/$name"
        }
        [void][IO.Directory]::CreateDirectory("$PSScriptRoot/docs/screenshots")
        foreach ($frame in $frames) {
            Copy-Item -LiteralPath $frame.FullName -Destination "$PSScriptRoot/docs/screenshots" -Force
        }
    } finally { $env:RELAYOUTER_PREVIEWS = $previous }
}

function Set-WindowsSignature($path) {
    if (!$CodeSigningThumbprint) { return }
    & $signTool sign /sha1 $CodeSigningThumbprint /fd SHA256 /tr $TimestampUrl /td SHA256 $path
    if ($LASTEXITCODE -ne 0) { throw "Code signing failed for $path" }
    & $signTool verify /pa /tw $path
    if ($LASTEXITCODE -ne 0) { throw "Invalid Windows signature on $path" }
}

function Write-ReleasePackage($payload) {
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $base = "$release/Relayouter-$Version-windows-$targetArch"
    $guide = "$payload/Relayouter-Guide"
    Copy-Item -LiteralPath "$work/Relayouter-Guide" -Destination $guide -Recurse
    Copy-Item -LiteralPath "$work/THIRD-PARTY.txt" -Destination $guide
    [IO.File]::WriteAllText("$payload/.mygo-files", "Relayouter-Guide`nRelayouter.exe`n")

    if (!$SkipInstaller) {
        $numericVersion = ($Version -split '-', 2)[0] + '.0'
        & $compiler /V2 /INPUTCHARSET UTF8 "/DVERSION=$Version" "/DNUMERIC_VERSION=$numericVersion" "/DARCH=$targetArch" `
            "/DPAYLOAD=$payload" "/DOUTPUT=$base-setup.exe" "$PSScriptRoot/tools/windows/installer.nsi"
        if ($LASTEXITCODE -ne 0 -or !(Test-Path -LiteralPath "$base-setup.exe")) {
            throw "NSIS failed for windows-$targetArch"
        }
        Set-WindowsSignature "$base-setup.exe"
    }
    [IO.File]::WriteAllText("$payload/portable.txt", "Relayouter stores this copy's profiles and preferences in data/.`n")
    [IO.Compression.ZipFile]::CreateFromDirectory($payload, "$base-portable.zip")
    if ($sign) {
        Invoke-Go -C tools/update run -mod=readonly . @updateArgs "-exe=$payload/Relayouter.exe" "-guide=$guide"
        Get-ChildItem -LiteralPath "$updateStage/$Version" -File | Move-Item -Destination $signed
    }
}

function Publish-Release {
    $checksums = foreach ($file in Get-ChildItem -LiteralPath $release -File | Sort-Object Name) {
        $hash = (Get-FileHash -LiteralPath $file.FullName -Algorithm SHA256).Hash.ToLowerInvariant()
        $line = "$hash  $($file.Name)"
        [IO.File]::WriteAllText("$($file.FullName).sha256", $line + [Environment]::NewLine)
        $line
    }
    [IO.File]::WriteAllLines("$release/SHA256SUMS", [string[]]$checksums)
    # All requested architectures have succeeded. Publish the manifest set
    # as a single directory and never merge it with an older signed release.
    foreach ($file in Get-ChildItem -LiteralPath $release -File) {
        Move-Item -LiteralPath $file.FullName -Destination "$PSScriptRoot/dist/$($file.Name)" -Force
    }
    if ($sign) {
        [void][IO.Directory]::CreateDirectory("$PSScriptRoot/dist/updates")
        [IO.Directory]::Move($signed, $signedDest)
    }
    $checksums | Write-Host
}

function Build-Executable($payload) {
    $resource = Join-Path $PSScriptRoot 'relayouter_windows.syso'
    $exe = Join-Path $payload 'Relayouter.exe'
    Invoke-Go run ./internal/winres $Version $resource $targetArch
    try {
        $flags = "-s -w -H=windowsgui -X github.com/egoist/mygo.production=1 -X github.com/yetone/magpie/relayouter/internal/desktop/preferences.clientVersion=$Version"
        $flags += " $updateFlags"
        Invoke-TargetGo build @packedArgs -trimpath -tags $buildTags -ldflags $flags -o $exe .
    } finally {
        Remove-Item -LiteralPath $resource
    }
    Invoke-Go run -mod=readonly ./internal/enginebuild check $exe $targetArch
    Set-WindowsSignature $exe
    $info = (Get-Item -LiteralPath $exe).VersionInfo
    if ($info.ProductName -ne 'Relayouter' -or $info.ProductVersion -ne $Version) {
        throw 'Unexpected executable metadata'
    }

    # The native smoke tests and existing local launchers use dist/Relayouter.exe.
    $dir = "$PSScriptRoot/dist"
    if ($targetArch -ne $hostArch) {
        $dir += "/windows-$targetArch"
        [void][IO.Directory]::CreateDirectory($dir)
    }
    Copy-Item -LiteralPath $exe -Destination "$dir/Relayouter.exe" -Force
}

function Test-Packaged {
    Invoke-Go test @packedArgs -trimpath -tags "$buildTags,smoke" -ldflags "-X github.com/egoist/mygo.production=1 $updateFlags" -count=1 -run '^TestPackaged(Metadata|Feed)$' ./internal/appupdate -args "-release-version=$Version"
    $packedTests = '^Test(Engine.*|Plugin.*|ProviderIconCatalog|ProviderPresetPicker|ResourceMarketOffline|AgentBundleOfficialMarket)$'
    Invoke-Go test @packedArgs -trimpath -tags $buildTags -count=1 -run $packedTests ./internal/backend ./internal/magpieapi ./internal/desktop ./internal/desktop/connections ./internal/desktop/preferences ./internal/desktop/resources
    Invoke-Go test @packedArgs -trimpath -tags "$buildTags,smoke" -count=1 ./internal/indexworker ./internal/backend
    Invoke-Go test @packedArgs -trimpath -tags "$buildTags,smoke" -count=1 -run '^TestLiveGatewayPort$' ./internal/desktop/connections
}

# Resolve caller-relative paths before changing directories.
$package = $Task -in 'Package', 'Release'
$compile = $package -or $Task -in 'Build', 'Smoke', 'ScheduledBackup', 'NativeTray'
$sign = $package -and ($UpdateKeyFile -or $env:MYGO_UPDATER_PRIVATE_KEY)
$hostOS, $hostArch = Invoke-Go env GOHOSTOS GOHOSTARCH
if ($hostOS -ne 'windows' -or $hostArch -notin 'amd64', 'arm64') {
    throw 'Run build.ps1 on Windows x64 or ARM64'
}
if (!$Arch) { $Arch = if ($package) { 'all' } else { $hostArch } }
$Arch = $Arch.ToLowerInvariant()
if (!$package -and $Task -ne 'Build' -and $Arch -ne $hostArch) {
    throw "$Task requires the host architecture ($hostArch)"
}
$targets = if ($Arch -eq 'all') { 'amd64', 'arm64' } else { $Arch }

$commonUpdateArgs = @()
if ($compile) {
    $official = 'KHWLGH/Relayouter'
    if (!$UpdateRepository -and !$UpdateUrl) { $UpdateRepository = $official }
    if ($UpdateRepository -eq $official -and !$UpdatePublicKeyFile) {
        $UpdatePublicKeyFile = "$PSScriptRoot/tools/update/mygo-update.pub"
    }
    $commonUpdateArgs = @("-version=$Version", "-repository=$UpdateRepository", "-url=$UpdateUrl")
    if ($UpdatePublicKeyFile) { $commonUpdateArgs += "-public-key-file=$((Get-Item -LiteralPath $UpdatePublicKeyFile).FullName)" }
    if ($UpdateKeyFile) { $commonUpdateArgs += "-key-file=$((Get-Item -LiteralPath $UpdateKeyFile).FullName)" }
    if ($sign) {
        $signedDest = "$PSScriptRoot/dist/updates/$Version"
        if (Test-Path -LiteralPath $signedDest) { throw "Signed release already exists: $signedDest" }
        if ($UpdateHistory) { $commonUpdateArgs += "-history=$((Get-Item -LiteralPath $UpdateHistory).FullName)" }
        elseif (Test-Path -LiteralPath "$PSScriptRoot/dist/updates" -PathType Container) { $commonUpdateArgs += "-history=$PSScriptRoot/dist/updates" }
    }
}

$stage = $null
$previousOS, $previousArch = $env:GOOS, $env:GOARCH
Push-Location -LiteralPath $PSScriptRoot
try {
    $env:GOOS, $env:GOARCH = $hostOS, $hostArch
    $targetArch = $hostArch
    $magpieDir = Invoke-Go list -mod=readonly -tags nogui -f '{{.Module.Dir}}' github.com/yetone/magpie/internal/gui
    # Keep the relative replacement path in Go build metadata reproducible.
    $stage = New-Item -ItemType Directory -Path 'dist/.magpie'
    $work = $stage.FullName
    New-PackedMagpie $work $magpieDir
    $packedArgs = @('-mod=readonly', "-modfile=$work/go.mod", "-overlay=$work/overlay.json")
    $goRoot = Invoke-Go env GOROOT
    if ($package -or $Task -eq 'Check') {
        & "$PSScriptRoot/tools/guide.ps1" -OutputRoot $work -Version $Version
    }
    if ($package) {
        Copy-Item -LiteralPath "$goRoot/LICENSE" -Destination "$work/Relayouter-Guide/LICENSE-Go"
        $release = (New-Item -ItemType Directory -Path "$work/release").FullName
        if ($sign) { $signed = (New-Item -ItemType Directory -Path "$work/signed").FullName }
        if (!$SkipInstaller) {
            $compiler = (Get-Command makensis.exe -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1).Source
            if (!$compiler) { $compiler = Invoke-Go -C tools/update run -mod=readonly ./cmd/nsis }
        }
    }

    if ($Task -ne 'Package' -and $Task -ne 'Build') { Write-Licenses }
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
        # ./... stops at the nested module that connects to MyGo's surface.
        $packages = @('./...', 'github.com/egoist/mygo/relayouter-view')
        Invoke-Go vet @packedArgs -trimpath -tags $buildTags @packages
        Invoke-Go test @packedArgs -trimpath -tags $buildTags -count=1 @packages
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

    if ($compile) {
        foreach ($targetArch in $targets) {
            $payload = (New-Item -ItemType Directory -Path "$work/windows-$targetArch").FullName
            $updateArgs = $commonUpdateArgs + @("-arch=$targetArch")
            if ($sign) {
                $updateStage = "$work/updates-$targetArch"
                $updateArgs += "-out=$updateStage"
            }
            $updateFlags = Invoke-Go -C tools/update run -mod=readonly . @updateArgs -ldflags
            Write-Licenses
            Build-Executable $payload
            if ($targetArch -eq $hostArch -and $Task -in 'Smoke', 'Release') {
                Test-Packaged
            }
            if ($package) { Write-ReleasePackage $payload }
        }
    }
    if ($package) { Publish-Release }

    if ($Task -eq 'ScheduledBackup') {
        # The reader in the test process must recognize the same snapshot
        # prefixes as the packaged desktop it launches.
        $previousCheck = $env:RELAYOUTER_CHECK_AUTO_BACKUP
        try {
            $env:RELAYOUTER_CHECK_AUTO_BACKUP = '1'
            Invoke-Go test @packedArgs -trimpath -tags "$buildTags,smoke" -count=1 -timeout 6m -run '^TestPackagedDesktop$' -v ./internal/backend
        } finally {
            $env:RELAYOUTER_CHECK_AUTO_BACKUP = $previousCheck
        }
    }
    if ($Task -eq 'NativeTray') {
        Invoke-Go test @packedArgs -trimpath -tags "$buildTags,smoke" -count=1 -run '^TestPackagedDesktop$' ./internal/backend -args -native-tray
    }
} finally {
    Pop-Location
    $env:GOOS, $env:GOARCH = $previousOS, $previousArch
    if ($stage -and $stage.FullName -eq (Join-Path $PSScriptRoot 'dist/.magpie')) {
        Remove-Item -LiteralPath $stage.FullName -Recurse -Force
    }
}
