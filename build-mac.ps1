#requires -Version 7.0
[CmdletBinding()]
param([string]$Version = (Get-Content -Raw -LiteralPath "$PSScriptRoot/internal/update/VERSION").Trim())
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
Push-Location -LiteralPath $PSScriptRoot
try {
    $env:CGO_ENABLED = '0'
    $env:GOWORK = 'off'
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $dir = Join-Path $PSScriptRoot 'build\apple-sign'
    New-Item -ItemType Directory -Force -Path $dir | Out-Null
    $archive = Join-Path $dir 'rcodesign.zip'
    $toolName = 'apple-codesign-0.29.0-x86_64-pc-windows-msvc'
    $digest = '54bb500e2da7a8de02fcae0f331d1cac6e6d7173b4281042ff9c528ba3159aaa'
    if (-not (Test-Path -LiteralPath $archive)) {
        $url = "https://github.com/indygreg/apple-platform-rs/releases/download/apple-codesign/0.29.0/$toolName.zip"
        Invoke-WebRequest -Uri $url -OutFile $archive -TimeoutSec 120
    }
    if ((Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash -ne $digest) {
        throw 'Unexpected apple-codesign archive digest.'
    }
    Expand-Archive -LiteralPath $archive -DestinationPath $dir -Force
    $signer = Join-Path $dir "$toolName\rcodesign.exe"
    $bundleArgs = @('-signer', $signer)
    if ($Version) { $bundleArgs += @('-version', $Version) }
    & go run ./cmd/macbundle @bundleArgs
    if ($LASTEXITCODE -ne 0) { throw 'macOS build failed.' }
} finally {
    Pop-Location
}
