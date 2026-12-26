# Exercise the installer against local data, including a failed upgrade.
$ErrorActionPreference = 'Stop'
$dir = Join-Path ([IO.Path]::GetTempPath()) "ci-kit test $([IO.Path]::GetRandomFileName())"
$null = New-Item -ItemType Directory -Path $dir
$installer = Join-Path $PSScriptRoot 'install.ps1'
$payload = Join-Path $dir 'sample.exe'
$installed = Join-Path $dir 'ci-kit.exe'
function Invoke-RestMethod { return @{ tag_name = 'v0.3.0' } }
function Invoke-WebRequest([switch]$UseBasicParsing, $Uri, $OutFile) {
    $prefix = 'https://github.com/liorheber/ci-kit/releases/download/v0.3.0'
    if ($Uri -eq "$prefix/checksums.txt") {
        Set-Content -LiteralPath $OutFile -Value "$digest  $wanted" -Encoding ascii
    } elseif ($Uri -eq "$prefix/$wanted") {
        Copy-Item -LiteralPath $payload -Destination $OutFile
    } else { throw "Unexpected request to $Uri" }
}
try {
    $env:PROCESSOR_ARCHITEW6432 = ''
    foreach ($cpu in 'AMD64', 'ARM64') {
        $env:PROCESSOR_ARCHITECTURE = $cpu
        $wanted = "ci-kit_windows_$($cpu.ToLowerInvariant()).exe"
        Set-Content -LiteralPath $payload -Value $cpu
        $digest = (Get-FileHash -LiteralPath $payload).Hash
        & $installer -Version latest -InstallDir $dir
        if ((Get-FileHash -LiteralPath $installed).Hash -ne $digest) { throw 'Incorrect executable' }
        Set-Content -LiteralPath $payload -Value 'tampered'
        try {
            & $installer -Version v0.3.0 -InstallDir $dir
            throw 'Accepted invalid executable'
        } catch {
            if ($_.Exception.Message -notlike 'Checksum verification failed*') { throw }
        }
        if ((Get-FileHash -LiteralPath $installed).Hash -ne $digest) { throw 'Damaged previous install' }
    }
} finally {
    Remove-Item -LiteralPath $dir -Recurse -Force
}
