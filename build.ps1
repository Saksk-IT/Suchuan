#requires -Version 7.0
[CmdletBinding()]
param([string]$Version = (Get-Content -Raw -LiteralPath "$PSScriptRoot/internal/update/VERSION").Trim())

$ErrorActionPreference = 'Stop'
$previousGoBin = $env:GOBIN
Set-StrictMode -Version Latest
function Invoke-BuildTool([string]$Tool, [string[]]$Options) {
    & $Tool @Options
    if ($LASTEXITCODE -ne 0) { throw "$Tool failed ($LASTEXITCODE)" }
}
Push-Location -LiteralPath $PSScriptRoot
try {
    if ($Version -cne (Get-Content -Raw internal/update/VERSION).Trim() -or $Version -cnotmatch '^\d+\.\d+\.\d+$') {
        throw 'Set internal/update/VERSION before building.'
    }
    $env:CGO_ENABLED = '0'
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $env:GOWORK = 'off'
    $out = "dist/v$Version"
    $stage = "build/windows-$Version"
    New-Item -ItemType Directory -Path $out,$stage -Force | Out-Null
    $env:GOBIN = (Resolve-Path -LiteralPath 'build').Path
    if (-not (Test-Path -LiteralPath "$env:GOBIN/rsrc.exe")) {
        Invoke-BuildTool go @('install','github.com/akavel/rsrc@v0.10.2')
    }
    Invoke-BuildTool go @('run','./cmd/icon')
    Invoke-BuildTool "$env:GOBIN/rsrc.exe" @('-arch','amd64','-manifest','cmd/suchuan/suchuan.manifest','-ico','cmd/suchuan/suchuan.ico','-o','cmd/suchuan/resource_windows_amd64.syso')
    $exe = "$out/Suchuan-Windows-x64.exe"
    Invoke-BuildTool go @('build','-trimpath','-ldflags','-s -w -H=windowsgui','-o',$exe,'./cmd/suchuan')
    Copy-Item -LiteralPath $exe -Destination "$stage/速传.exe" -Force
    Copy-Item -LiteralPath 'internal/ui/ThirdPartyNotices.txt','LICENSE' -Destination $stage -Force
    $helpText = (Get-Content -LiteralPath '快速上手.txt' -Encoding utf8 -Raw) -replace '^速传', "速传 $Version"
    Set-Content -LiteralPath "$stage/快速上手.txt" -Value $helpText -Encoding utf8BOM
    $zip = "$out/Suchuan-Windows-x64.zip"
    Compress-Archive -LiteralPath "$stage/速传.exe","$stage/快速上手.txt","$stage/ThirdPartyNotices.txt","$stage/LICENSE" -DestinationPath $zip -Force
    Get-FileHash -LiteralPath $exe,$zip -Algorithm SHA256
} finally {
    $env:GOBIN = $previousGoBin
    Pop-Location
}
