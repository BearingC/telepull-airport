param(
    [ValidateSet('x86_64', 'arm64', 'x86', 'arm', 'all')]
    [string]$Arch = 'all',
    [string]$Version = '3.1.0',
    [string]$Build = '0006',
    [string]$TdlCacheDir = '',
    [string]$MihomoCacheDir = ''
)
$ErrorActionPreference = 'Stop'
$scriptArgs = @(
    (Join-Path $PSScriptRoot 'build_spk.py'),
    '--arch', $Arch,
    '--version', $Version,
    '--build', $Build
)
if ($TdlCacheDir) {
    $scriptArgs += @('--tdl-cache-dir', $TdlCacheDir)
}
if ($MihomoCacheDir) {
    $scriptArgs += @('--mihomo-cache-dir', $MihomoCacheDir)
}
$python = if (Get-Command python -ErrorAction SilentlyContinue) { 'python' } else { 'py' }
& $python @scriptArgs
exit $LASTEXITCODE
