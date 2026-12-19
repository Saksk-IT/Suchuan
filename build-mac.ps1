[CmdletBinding()]
param(
    [string]$Version = '0.1.3',
    [string]$Notes = '支持通用更新包、大目录、富文本和表格粘贴，改进文件准备与缓存清理。'
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
Push-Location -LiteralPath $PSScriptRoot
try {
    $localTools = Join-Path $env:LOCALAPPDATA 'ClipboardSyncTrial\build'
    if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
        $env:Path = "$localTools\go\bin;$env:Path"
        $env:GOPATH = "$localTools\gopath"
        $env:GOCACHE = "$localTools\gocache"
    }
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
    $zip = "dist\速传-$Version-macOS-arm64.zip"
    $package = "build\速传-$Version-macOS-arm64.scup"
    $publicKey = (Get-Content -LiteralPath 'release-public.txt' -Raw).Trim()
    $publisher = Join-Path $PSScriptRoot 'build\publisher.exe'
    & go build -o $publisher ./cmd/publisher
    if ($LASTEXITCODE -ne 0) { throw 'Publisher build failed.' }
    $actual = & $publisher -version $Version
    if ($LASTEXITCODE -ne 0 -or $actual -cne $publicKey) { throw 'Release key does not match.' }
    & $publisher -mac $zip -out $package -version $Version -notes $Notes | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'Mac package signing failed.' }
    & $publisher -verify $package -mac $zip -version $Version -public $publicKey
    if ($LASTEXITCODE -ne 0) { throw 'Mac package verification failed.' }
} finally {
    Pop-Location
}
