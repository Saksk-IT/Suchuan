[CmdletBinding()]
param(
    [ValidatePattern('^(0|[1-9][0-9]{0,4})\.(0|[1-9][0-9]{0,4})\.(0|[1-9][0-9]{0,4})$')]
    [string]$Version = '0.1.3',
    [string]$Notes = '支持通用更新包、大目录、富文本和表格粘贴，改进文件准备与缓存清理。',
    [switch]$InitializePublisher
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
function Invoke-BuildTool([string]$Tool, [string[]]$Options) {
    & $Tool @Options
    if ($LASTEXITCODE -ne 0) { throw "$Tool failed ($LASTEXITCODE)" }
}
Push-Location -LiteralPath $PSScriptRoot
try {
    $localTools = Join-Path $env:LOCALAPPDATA 'ClipboardSyncTrial\build'
    if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
        $env:Path = "$localTools\go\bin;$env:Path"
        $env:GOPATH = "$localTools\gopath"
        $env:GOCACHE = "$localTools\gocache"
    }
    $env:CGO_ENABLED = '0'
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $env:GOWORK = 'off'
    $go = (Get-Command go -CommandType Application).Source
    $rsrc = Join-Path (Invoke-BuildTool $go @('env','GOPATH')) 'bin\rsrc.exe'
    if (-not (Test-Path -LiteralPath $rsrc)) {
        $env:GOBIN = Split-Path -Parent $rsrc
        Invoke-BuildTool $go @('install','github.com/akavel/rsrc@v0.10.2')
    }
    foreach ($n in $Version.Split('.')) { if ([int]$n -gt 65535) { throw 'Invalid version component' } }
    New-Item -ItemType Directory -Path 'dist','build' -Force | Out-Null
    $publisher = Join-Path $PSScriptRoot 'build\publisher.exe'
    Invoke-BuildTool $go @('build','-o',$publisher,'./cmd/publisher')
    $pin = 'release-public.txt'
    if (Test-Path -LiteralPath $pin) {
        $publicKey = (Get-Content -LiteralPath $pin -Raw).Trim()
        $actual = Invoke-BuildTool $publisher @('-version',$Version)
        if ($actual -cne $publicKey) {throw 'The publisher key does not match release-public.txt.'}
    } elseif ($InitializePublisher) {
        $publicKey = Invoke-BuildTool $publisher @('-init')
        if ($publicKey -cnotmatch '^[a-f0-9]{64}$') { throw 'Invalid publisher identity.' }
        Set-Content -LiteralPath $pin -Value $publicKey -Encoding ascii
    } else {
        throw 'Missing release-public.txt. Use -InitializePublisher only on the first build.'
    }
    Invoke-BuildTool $go @('run','./cmd/icon')
    Invoke-BuildTool $rsrc @('-arch','amd64','-manifest','cmd/suchuan/suchuan.manifest','-ico','cmd/suchuan/suchuan.ico','-o','cmd/suchuan/resource_windows_amd64.syso')
    $ld = "-s -w -H=windowsgui -X suchuan/internal/update.PublicHex=$publicKey -X suchuan/internal/update.Version=$Version"
    $exe = 'build\速传.exe'
    $pkg = "build\速传-$Version-Windows-x64.scup"
    Invoke-BuildTool $go @('build','-trimpath','-ldflags',$ld,'-o',$exe,'./cmd/suchuan')
    Invoke-BuildTool $publisher @('-exe',$exe,'-out',$pkg,'-version',$Version,'-notes',$Notes) | Out-Null
    Invoke-BuildTool $publisher @('-verify',$pkg,'-exe',$exe,'-version',$Version,'-public',$publicKey)
    Copy-Item -LiteralPath $exe,'internal/ui/ThirdPartyNotices.txt' -Destination 'dist' -Force
    $helpText = (Get-Content -LiteralPath '快速上手.txt' -Encoding utf8 -Raw).Replace('速传 0.1.3',"速传 $Version")
    Set-Content -LiteralPath 'dist\快速上手.txt' -Value $helpText -Encoding utf8BOM
    $zip = "dist\速传-$Version-Windows-x64.zip"
    Compress-Archive -LiteralPath 'dist\速传.exe','dist\快速上手.txt','dist\ThirdPartyNotices.txt' -DestinationPath $zip -Force
    $sum = Get-FileHash -LiteralPath 'dist\速传.exe',$zip -Algorithm SHA256
    $sum | ForEach-Object { $_.Hash.ToLowerInvariant()+'  '+[System.IO.Path]::GetFileName($_.Path) } | Set-Content -LiteralPath 'dist\SHA256SUMS.txt' -Encoding utf8
    Get-ChildItem -LiteralPath 'dist' -File | Select-Object Name,Length
} finally {
    Pop-Location
}

