# one2all user-local installer. Run in Windows PowerShell 5.1 or PowerShell 7.
param([Parameter(Mandatory=$true)][ValidateSet('link','join','pair','help')][string]$Action, [string]$Invitation)
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$version = 'v0.8.3'
$base = "https://github.com/xmszm/one2all/releases/download/$version"
$cpu = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
if ($cpu -notin 'AMD64','ARM64') { throw "Unsupported CPU: $cpu" }
$asset = 'one2all-windows-' + $cpu.ToLowerInvariant() + '.exe'
$dir = Join-Path $env:LOCALAPPDATA "Programs\one2all\$version"
$exe = Join-Path $dir 'one2all.exe'
New-Item -ItemType Directory -Force -Path $dir | Out-Null
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$expected = if ($cpu -eq 'AMD64') { '6db1d89c3eb83ef168c93d2939656ddc50b048e1831c0bbfcf34d7859e751c79' } else { '1c28c3eaf338dfb32a3a70a24f27ffd7dd88948813cbbbbdc4c488cf51d3a681' }
if ($expected -notmatch '^[0-9a-f]{64}$') { throw 'Use the installer from GitHub Releases' }
if (-not (Test-Path -LiteralPath $exe)) {
    $tmp = Join-Path $dir ([IO.Path]::GetRandomFileName())
    try {
        Invoke-WebRequest -UseBasicParsing -Uri "$base/$asset" -OutFile $tmp -TimeoutSec 180
        if ((Get-FileHash -LiteralPath $tmp -Algorithm SHA256).Hash -ne $expected) { throw 'Download checksum mismatch' }
        [IO.File]::Move($tmp,$exe)
    } finally { if (Test-Path -LiteralPath $tmp) { Remove-Item -LiteralPath $tmp } }
}
if ((Get-FileHash -LiteralPath $exe -Algorithm SHA256).Hash -ne $expected) { throw "Checksum mismatch. Inspect $exe before reinstalling." }
Write-Host "one2all $version : $exe"
& $exe $Action $Invitation
if ($LASTEXITCODE -ne 0) { throw "one2all exited with code $LASTEXITCODE" }
