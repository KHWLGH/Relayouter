# Exercise the installer only on a disposable hosted runner.
param([Parameter(Mandatory)][ValidateSet('amd64', 'arm64')][string]$Arch)

$ErrorActionPreference = 'Stop'
if ($env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or !$env:RUNNER_TEMP) {
    throw 'Installer tests require a GitHub-hosted runner'
}
$key = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\io.github.khwlgh.relayouter'
if (Test-Path -LiteralPath $key) { throw 'Expected a fresh user profile' }

function Invoke-Installer($exe, $arguments) {
    $process = Start-Process -FilePath $exe -ArgumentList $arguments -WindowStyle Hidden -Wait -PassThru
    if ($process.ExitCode -ne 0) { throw "$exe exited with $($process.ExitCode)" }
}

$root = Join-Path $env:RUNNER_TEMP "Relayouter 测试 $Arch"
$installed = Join-Path $root 'installed'
$portable = Join-Path $root 'portable'
$setup = Get-Item "dist/Relayouter-*-windows-$Arch-setup.exe"
$zip = Get-Item "dist/Relayouter-*-windows-$Arch-portable.zip"
foreach ($file in $setup, $zip) {
    $hash = (Get-FileHash -LiteralPath $file.FullName).Hash
    if ((Get-Content -Raw "$($file.FullName).sha256").Trim() -ne "$hash  $($file.Name)") {
        throw "Checksum mismatch for $file"
    }
}
Expand-Archive -LiteralPath $zip.FullName -DestinationPath $portable
$version = (Get-Item "$portable/Relayouter.exe").VersionInfo.ProductVersion
if (!$version -or $setup.Name -ne "Relayouter-$version-windows-$Arch-setup.exe") {
    throw 'Package version mismatch'
}

# NSIS expects an unquoted /D at the end, including spaces in the path.
Invoke-Installer $setup.FullName "/S /D=$installed"
if ((Get-ItemProperty -LiteralPath $key).InstallLocation -ne $installed) {
    throw 'Unexpected install location'
}
Set-Content -LiteralPath "$installed/preserve.txt" -Value 'user file'
Invoke-Installer $setup.FullName "/S /D=$installed"
foreach ($file in Get-ChildItem -LiteralPath $portable -Recurse -File -Force) {
    $relative = [IO.Path]::GetRelativePath($portable, $file.FullName)
    if ($relative -eq 'portable.txt') { continue }
    if ((Get-FileHash -LiteralPath $file.FullName).Hash -ne (Get-FileHash -LiteralPath "$installed/$relative").Hash) {
        throw "Installer and portable payload differ at $relative"
    }
}
if ((Test-Path "$installed/portable.txt") -or !(Test-Path "$portable/portable.txt")) {
    throw 'Incorrect portable marker'
}
Invoke-Installer "$installed/Uninstall.exe" '/S'
if ((Test-Path $key) -or (Test-Path "$installed/Relayouter.exe") -or !(Test-Path "$installed/preserve.txt")) {
    throw 'Uninstaller did not preserve the expected files'
}

$env:MAGPIE_NO_KEYCHAIN = '1'
$env:USERPROFILE = $env:APPDATA = $env:LOCALAPPDATA = $root
function Test-Portable($folder) {
    Invoke-Installer "$folder/Relayouter.exe" '--refresh-usage-index'
    $profile = Get-Content "$folder/data/storage.json" -Raw | ConvertFrom-Json
    if ($profile.active -notmatch '^[0-9a-f]{16}$' -or !(Test-Path "$folder/data/profiles/$($profile.active)/data")) {
        throw 'Expected a private portable profile'
    }
    return $profile.active
}
$first = Test-Portable $portable
Rename-Item -LiteralPath $portable -NewName 'moved'
if ((Test-Portable "$root/moved") -ne $first) { throw 'Lost the profile after moving the portable folder' }
