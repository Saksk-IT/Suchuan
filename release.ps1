#requires -Version 7.0
[CmdletBinding()]
param(
    [string]$Version = (Get-Content -LiteralPath "$PSScriptRoot/internal/update/VERSION" -Raw).Trim(),
    [switch]$Publish
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
$repo = 'Saksk-IT/Suchuan'

function Invoke-ReleaseTool([string]$Tool, [string[]]$Options) {
    & $Tool @Options
    if ($LASTEXITCODE -ne 0) { throw "$Tool failed ($LASTEXITCODE)" }
}

function Assert-ReleaseTarget([string]$Commit) {
    $changes = Invoke-ReleaseTool git @('status','--porcelain')
    $branch = Invoke-ReleaseTool git @('branch','--show-current')
    $remote = Invoke-ReleaseTool gh @('api',"repos/$repo/commits/main",'--jq','.sha')
    $head = Invoke-ReleaseTool git @('rev-parse','HEAD')
    if ($changes -or $branch -cne 'main' -or $remote -cne $Commit -or $head -cne $Commit) {
        throw 'Publish from a clean main at the exact GitHub commit.'
    }
    $releases = Invoke-ReleaseTool gh @('api',"repos/$repo/releases?per_page=100",'--jq','.[].tag_name')
    foreach ($existing in $releases) {
        if ($existing -cmatch '^v(\d+\.\d+\.\d+)$' -and [version]$Matches[1] -ge [version]$Version) {
            throw "Release $existing already exists or is newer."
        }
    }
    $tags = Invoke-ReleaseTool gh @('api',"repos/$repo/git/matching-refs/tags/v$Version",'--jq','.[].ref')
    if ($tags -ccontains "refs/tags/v$Version") { throw "Tag v$Version already exists." }
    $ci = Invoke-ReleaseTool gh @('api',"repos/$repo/actions/workflows/ci.yml/runs?branch=main&event=push&head_sha=$Commit&per_page=1",'--jq','.workflow_runs[0].conclusion')
    if ($ci -ne 'success') { throw "Check CI for $Commit before publishing." }
}

Push-Location -LiteralPath $PSScriptRoot
try {
    if ($Version -cne (Get-Content -Raw internal/update/VERSION).Trim() -or $Version -cnotmatch '^(0|[1-9]\d{0,4})\.(0|[1-9]\d{0,4})\.(0|[1-9]\d{0,4})$') {
        throw 'Check internal/update/VERSION and the requested version.'
    }
    foreach ($part in $Version.Split('.')) {
        if ([int]$part -gt 65535) { throw 'Version numbers must not exceed 65535.' }
    }
    $tag = "v$Version"
    $notesFile = "docs/releases/$tag.md"
    $summary = (Get-Content -LiteralPath $notesFile -Encoding utf8 -First 1).Trim()
    if ([string]::IsNullOrEmpty($summary) -or [Text.Encoding]::UTF8.GetByteCount($summary) -gt 1024) {
        throw 'The first line of the release notes must be 1 to 1024 bytes.'
    }
    if ($Publish) {
        $commit = Invoke-ReleaseTool git @('rev-parse','HEAD')
        Assert-ReleaseTarget $commit
    }
    Remove-Item Env:SUCHUAN_LIVE_UPDATE,Env:SUCHUAN_RELEASE_DIR -ErrorAction SilentlyContinue
    $env:CGO_ENABLED = '0'
    $env:GOWORK = 'off'
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    Invoke-ReleaseTool go @('mod','download')
    Invoke-ReleaseTool go @('mod','verify')
    Invoke-ReleaseTool go @('vet','./...')
    Invoke-ReleaseTool go @('test','-count=1','-timeout','180s','./...')
    & ./build.ps1 -Version $Version
    & ./build-mac.ps1 -Version $Version
    $dir = (Resolve-Path -LiteralPath "dist/$tag").Path
    Invoke-ReleaseTool go @('run','./cmd/publisher','-sign','-notes',$summary)
    Invoke-ReleaseTool go @('run','./cmd/publisher')
    $env:SUCHUAN_RELEASE_DIR = $dir
    Invoke-ReleaseTool go @('test','-count=1','-run','^TestReleaseAssets$','-v','./internal/update')
    $assets = @('Suchuan-Windows-x64.exe','Suchuan-Windows-x64.zip','Suchuan-macOS-arm64.zip','updates.json')
    $paths = @($assets | ForEach-Object { Join-Path $dir $_ })
    Get-FileHash -LiteralPath $paths -Algorithm SHA256 | ForEach-Object {
        $_.Hash.ToLowerInvariant()+'  '+[IO.Path]::GetFileName($_.Path)
    } | Set-Content -LiteralPath "$dir/SHA256SUMS.txt" -Encoding utf8NoBOM
    $paths += "$dir/SHA256SUMS.txt"
    if (-not $Publish) {
        Write-Host "Verified local release in $dir"
        return
    }
    Assert-ReleaseTarget $commit
    # A failed upload or digest check leaves a draft, never a partial Latest.
    Invoke-ReleaseTool gh (@('release','create',$tag,'--repo',$repo,'--draft','--target',$commit,'--title',"速传 $tag",'--notes-file',$notesFile) + $paths)
    $id = Invoke-ReleaseTool gh @('release','view',$tag,'--repo',$repo,'--json','databaseId','--jq','.databaseId')
    $draft = Invoke-ReleaseTool gh @('api',"repos/$repo/releases/$id") | ConvertFrom-Json
    if (-not $draft.draft -or $draft.target_commitish -cne $commit -or $draft.tag_name -cne $tag -or $draft.assets.Count -ne $paths.Count) {
        throw 'Check the draft release before continuing.'
    }
    foreach ($path in $paths) {
        $name = [IO.Path]::GetFileName($path)
        $item = @($draft.assets | Where-Object name -CEQ $name)
        $digest = 'sha256:' + (Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash.ToLowerInvariant()
        if ($item.Count -ne 1 -or $item[0].state -ne 'uploaded' -or $item[0].digest -cne $digest) {
            throw "Draft asset verification failed for $name"
        }
    }
    Invoke-ReleaseTool gh @('release','edit',$tag,'--repo',$repo,'--draft=false','--latest')
    $env:SUCHUAN_LIVE_UPDATE = '1'
    Invoke-ReleaseTool go @('test','-count=1','-timeout','7m','-run','^TestReleaseAssets$','-v','./internal/update')
} finally {
    Remove-Item Env:SUCHUAN_RELEASE_DIR,Env:SUCHUAN_LIVE_UPDATE -ErrorAction SilentlyContinue
    Pop-Location
}
