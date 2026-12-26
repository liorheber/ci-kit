# Install ci-kit for Windows x64 or Arm64 without administrator privileges.
[CmdletBinding()]
param(
    [string] $Version = $env:CI_KIT_VERSION,
    [string] $InstallDir = $env:CI_KIT_INSTALL_DIR
)
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$cpu = $env:PROCESSOR_ARCHITEW6432
if (!$cpu) { $cpu = $env:PROCESSOR_ARCHITECTURE }
switch ($cpu) {
    'AMD64' { $arch = 'amd64' }
    'ARM64' { $arch = 'arm64' }
    default { throw "Unsupported Windows architecture '$cpu'. Use x64 or Arm64." }
}
if (!$InstallDir) { $InstallDir = Join-Path $HOME '.local/bin' }
if (!$Version -or $Version -eq 'latest') {
    $Version = (Invoke-RestMethod 'https://api.github.com/repos/liorheber/ci-kit/releases/latest').tag_name
}
if ($Version -cnotmatch '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$') {
    throw "Expected a release tag such as v0.3.0."
}
$base = "https://github.com/liorheber/ci-kit/releases/download/$Version"
$asset = "ci-kit_windows_$arch.exe"
$temp = Join-Path ([IO.Path]::GetTempPath()) ([IO.Path]::GetRandomFileName())
$null = New-Item -ItemType Directory -Path $temp
try {
    $download = Join-Path $temp $asset
    $checksums = Join-Path $temp 'checksums.txt'
    Invoke-WebRequest -UseBasicParsing -Uri "$base/checksums.txt" -OutFile $checksums
    $pattern = '^([a-fA-F0-9]{64})\s+\*?' + [regex]::Escape($asset) + '$'
    $entries = @(Select-String -LiteralPath $checksums -Pattern $pattern -CaseSensitive)
    if ($entries.Count -ne 1) { throw "Expected exactly one SHA-256 checksum for $asset." }
    $expected = $entries[0].Matches[0].Groups[1].Value
    Invoke-WebRequest -UseBasicParsing -Uri "$base/$asset" -OutFile $download
    if ((Get-FileHash -LiteralPath $download -Algorithm SHA256).Hash -ne $expected) {
        throw "Checksum verification failed for $asset."
    }
    $null = [IO.Directory]::CreateDirectory($InstallDir)
    $target = Join-Path $InstallDir 'ci-kit.exe'
    Move-Item -LiteralPath $download -Destination $target -Force
    Write-Output "Installed $Version at $target. Add $InstallDir to your PATH to use ci-kit from any directory."
} finally {
    Remove-Item -LiteralPath $temp -Recurse -Force
}
