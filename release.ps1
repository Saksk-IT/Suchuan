#requires -Version 7.0
# Optional cross-platform wrapper. All build, signing and publishing runs on GitHub.
[CmdletBinding()]
param(
    [string]$Version = (Get-Content -Raw -LiteralPath "$PSScriptRoot/internal/update/VERSION").Trim(),
    [switch]$Publish
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
$repo = 'Saksk-IT/Suchuan'

Push-Location -LiteralPath $PSScriptRoot
try {
    $branch = git branch --show-current
    if ($LASTEXITCODE -ne 0 -or $branch -cne 'main') { throw 'Switch to main before dispatching.' }
    $changes = git status --porcelain
    if ($LASTEXITCODE -ne 0 -or $changes) { throw 'Check your local changes before dispatching.' }
    $head = git rev-parse HEAD
    if ($LASTEXITCODE -ne 0) { throw 'Cannot resolve HEAD.' }
    if ($Version -cne (Get-Content -Raw -LiteralPath 'internal/update/VERSION').Trim()) {
        throw 'The specified version differs from internal/update/VERSION.'
    }
    $remote = gh api "repos/$repo/commits/main" --jq '.sha'
    if ($LASTEXITCODE -ne 0 -or $remote -cne $head) { throw 'Sync main before dispatching.' }
    $intent = $Publish.IsPresent.ToString().ToLowerInvariant()
    gh workflow run release.yml --repo $repo --ref main -f "version=$Version" -f "expected_sha=$head" -f "publish=$intent"
    if ($LASTEXITCODE -ne 0) { throw 'Could not confirm dispatch. Check the Actions page before retrying.' }
    Write-Host "Dispatched v$Version at $head (publish=$intent). Check the run before reporting success."
} finally {
    Pop-Location
}
