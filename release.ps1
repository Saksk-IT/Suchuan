[CmdletBinding()]
param(
    [string]$Version = '0.1.3',
    [string]$Notes = '支持通用更新包、65,536 项文件清单、富文本和表格。新增聊天及网页粘贴准备、磁盘空间检查和缓存自动回收。',
    [switch]$NoImport
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
function Invoke-ReleaseTool([string]$Tool, [string[]]$Options) {
    & $Tool @Options
    if ($LASTEXITCODE -ne 0) { throw "$Tool failed ($LASTEXITCODE)" }
}
Push-Location -LiteralPath $PSScriptRoot
try {
    if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
        $tools = Join-Path $env:LOCALAPPDATA 'ClipboardSyncTrial\build'
        $env:Path = "$tools\go\bin;$env:Path"
        $env:GOPATH = "$tools\gopath"
        $env:GOCACHE = "$tools\gocache"
    }
    $go = (Get-Command go -CommandType Application).Source
    $env:CGO_ENABLED = '0'
    $env:GOWORK = 'off'
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $pin = (Get-Content -LiteralPath 'release-public.txt' -Raw).Trim()
    Invoke-ReleaseTool $go @('vet','./...')
    Invoke-ReleaseTool $go @('test','-count=1','-timeout','150s','./...')
    & .\build.ps1 -Version $Version -Notes $Notes
    & .\build-mac.ps1 -Version $Version -Notes $Notes
    $publisher = Join-Path $PSScriptRoot 'build\publisher.exe'
    $pkg = "dist\速传-$Version.scup"
    $mac = "build\速传-$Version-macOS-arm64.scup"
    $win = "build\速传-$Version-Windows-x64.scup"
    $common = @('-universal','-public',$pin,'-version',$Version)
    Invoke-ReleaseTool $publisher ($common+@('-win-package',$win,'-mac-package',$mac,'-out',$pkg,'-notes',$Notes))
    Invoke-ReleaseTool $publisher ($common+@('-verify',$pkg))
    $env:SUCHUAN_UNIVERSAL_PACKAGE = (Resolve-Path -LiteralPath $pkg).Path
    $env:SUCHUAN_MAC_PACKAGE = (Resolve-Path -LiteralPath $mac).Path
    $env:SUCHUAN_PUBLIC = $pin
    try {
        Invoke-ReleaseTool $go @('test','-count=1','-timeout','120s','-run','TestSignedMacLANRelease|TestUniversalRelease','./internal/update','-v')
    } finally {
        Remove-Item Env:SUCHUAN_UNIVERSAL_PACKAGE,Env:SUCHUAN_MAC_PACKAGE,Env:SUCHUAN_PUBLIC -ErrorAction SilentlyContinue
    }
    $sum = Get-FileHash -LiteralPath 'dist\速传.exe',$pkg,"dist\速传-$Version-Windows-x64.zip","dist\速传-$Version-macOS-arm64.zip" -Algorithm SHA256
    $sum | ForEach-Object { $_.Hash.ToLowerInvariant()+'  '+[System.IO.Path]::GetFileName($_.Path) } | Set-Content -LiteralPath 'dist\SHA256SUMS.txt' -Encoding utf8
    if (-not $NoImport) {
        Invoke-ReleaseTool $publisher ($common+@('-verify',$pkg,'-publish'))
    }
} finally {
    Pop-Location
}
