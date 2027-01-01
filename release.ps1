#requires -Version 7.0
# 在本机构建、签名并校验 Windows 和 Mac 安装包。加 -Publish 时上传为 GitHub 正式版。
[CmdletBinding()]
param([switch]$Publish)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
[Console]::OutputEncoding = [Text.Encoding]::UTF8
$repo = 'Saksk-IT/Suchuan'

function Invoke-Tool([string]$Tool, [string[]]$Options) {
    & $Tool @Options
    if ($LASTEXITCODE -ne 0) { throw "$Tool 执行失败 ($LASTEXITCODE)" }
}

Push-Location -LiteralPath $PSScriptRoot
try {
    $version = (Get-Content -Raw -LiteralPath 'internal/update/VERSION').Trim()
    $tag = "v$version"
    $notes = "docs/releases/$tag.md"
    if (-not (Get-Command go -ErrorAction Ignore)) { throw '找不到 Go，请先安装 Go 1.27。' }
    if (-not (Test-Path -LiteralPath $notes)) { throw "缺少版本说明 $notes" }
    if (Invoke-Tool git @('status', '--porcelain')) { throw '请先提交改动，安装包要和源码一致。' }
    $commit = Invoke-Tool git @('rev-parse', 'HEAD')
    if ($Publish) {
        # 构建前先检查，免得白等。
        $gh = (Get-Command gh, 'build/gh-tool/bin/gh.exe' -ErrorAction Ignore | Select-Object -First 1)?.Source
        if (-not $gh) { throw '找不到 GitHub CLI，请先安装 gh。' }
        Invoke-Tool $gh @('auth', 'status')
        Invoke-Tool git @('fetch', '--tags', 'origin')
        if ($commit -cne (Invoke-Tool git @('rev-parse', 'origin/main'))) { throw '请先把当前提交推送到 main。' }
        $latest = Invoke-Tool git @('tag', '--list', 'v*') | ForEach-Object { [version]$_.Substring(1) } | Sort-Object -Bottom 1
        if ($latest -and [version]$version -le $latest) { throw "v$latest 已经发布，请先调高 internal/update/VERSION。" }
    }

    $env:CGO_ENABLED = '0'
    $env:GOWORK = 'off'
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    Invoke-Tool go @('vet', './...')
    Invoke-Tool go @('test', '-count=1', '-timeout=180s', './...')
    & ./build.ps1
    & ./build-mac.ps1
    Invoke-Tool go @('run', './cmd/publisher', '-sign')

    # 用应用自己的更新代码走一遍下载、验签和暂存。
    $dir = (Resolve-Path -LiteralPath "dist/$tag").Path
    $env:SUCHUAN_RELEASE_DIR = $dir
    $check = @('test', '-count=1', '-timeout=7m', '-run', '^TestReleaseAssets$', './internal/update')
    Invoke-Tool go $check
    if (-not $Publish) {
        Write-Host "已构建并签名 $tag，尚未上传。文件在 $dir"
        return
    }

    $files = 'Suchuan-Windows-x64.exe', 'Suchuan-Windows-x64.zip', 'Suchuan-macOS-arm64.zip', 'updates.json', 'SHA256SUMS.txt' | ForEach-Object { Join-Path $dir $_ }
    Invoke-Tool $gh (@('release', 'create', $tag, '--repo', $repo, '--target', $commit, '--title', "速传 $tag", '--notes-file', $notes, '--latest') + $files)
    # 从公开地址下载回来再验一次，确认用户能正常更新。
    $env:SUCHUAN_LIVE_UPDATE = '1'
    Invoke-Tool go $check
    Write-Host "已发布 https://github.com/$repo/releases/tag/$tag"
} finally {
    Remove-Item Env:SUCHUAN_RELEASE_DIR, Env:SUCHUAN_LIVE_UPDATE -ErrorAction Ignore
    Pop-Location
}
