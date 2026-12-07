#requires -Version 7.0
[CmdletBinding()]
param(
    [ValidateSet('Restore', 'Prepare', 'Publish')][string]$Action = 'Restore',
    [string]$ConfigPath,
    [string]$SourceRoot,
    [string]$DestinationRoot,
    [string]$OutputDirectory,
    [switch]$ForceDownload
)
$ErrorActionPreference = 'Stop'
. "$PSScriptRoot/MigrationFeed.Common.ps1"
$repository = Split-Path $PSScriptRoot -Parent
if (-not $ConfigPath) { $ConfigPath = Join-Path $repository 'build/private-admin-tools.lock.json' }
if (-not $SourceRoot) { $SourceRoot = $repository }
if (-not $DestinationRoot) { $DestinationRoot = $repository }
$SourceRoot = [IO.Path]::GetFullPath($SourceRoot)
$DestinationRoot = [IO.Path]::GetFullPath($DestinationRoot)
if ($ForceDownload -and $Action -ne 'Restore') { throw '-ForceDownload applies only to Restore.' }
if ($OutputDirectory -and $Action -eq 'Restore') { throw '-OutputDirectory applies only to Prepare or Publish.' }

# The allowlist is deliberately independent of the lock file: neither a modified
# pin nor remote metadata can authorize writes elsewhere in the checkout.
$allowedPaths = @(
    'scripts/Install-CatalogSuite.ps1',
    'scripts/Manage-CatalogApi.ps1',
    'scripts/Refresh-EmulatorCatalog.ps1',
    'scripts/Set-CatalogConnection.ps1',
    'scripts/Set-DriveAuthentication.ps1'
)
$config = Read-MigrationFeedJson $ConfigPath
Assert-MigrationFeedFields $config @('version', 'provider', 'organization', 'project', 'feed', 'scope', 'package', 'files') 'private admin tools configuration'
if (($config.version -isnot [int] -and $config.version -isnot [long]) -or $config.version -ne 1 -or $config.provider -isnot [string] -or $config.provider -cne 'azure-artifacts' -or $config.scope -isnot [string] -or $config.scope -cnotin @('project', 'organization')) { throw 'Invalid private admin tools configuration.' }
foreach ($field in @('organization', 'project', 'feed')) {
    if ($null -ne $config.$field -and $config.$field -isnot [string]) { throw 'Invalid private admin tools feed coordinates.' }
}
Assert-MigrationFeedFields $config.package @('name', 'version') 'private admin tools package pin'
if ($config.package.name -isnot [string] -or $config.package.name -cne 'ncade-admin-tools' -or $config.package.version -isnot [string] -or $config.package.version.Length -gt 100 -or $config.package.version -cnotmatch '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-[a-z0-9]+(?:[.-][a-z0-9]+)*)?$') { throw 'Private admin tools require an exact ncade-admin-tools package version.' }
if ($config.files -isnot [array] -or $config.files.Count -ne $allowedPaths.Count) { throw 'Private admin tools must pin exactly the five approved helpers.' }
$entries = [Collections.Generic.Dictionary[string,object]]::new([StringComparer]::Ordinal)
foreach ($file in $config.files) {
    Assert-MigrationFeedFields $file @('path', 'sha256', 'bytes') 'private admin tools file pin'
    if ($file.path -isnot [string] -or $allowedPaths -cnotcontains $file.path -or $entries.ContainsKey($file.path) -or $file.sha256 -isnot [string] -or $file.sha256 -cnotmatch '^[0-9a-f]{64}$' -or ($file.bytes -isnot [int] -and $file.bytes -isnot [long]) -or $file.bytes -le 0 -or $file.bytes -gt 1MB) { throw 'Invalid private admin tools file pin; unexpected paths, sizes and duplicate files are rejected.' }
    $entries.Add($file.path, $file)
}

function Assert-AdminToolFile([string]$Root, [string]$Name) {
    $path = Join-Path $Root $Name
    Assert-MigrationFeedPlainPath $path
    $item = Get-Item -LiteralPath $path -Force
    $pin = $entries[$Name]
    if ($item.PSIsContainer -or $item.Length -ne $pin.bytes -or (Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash.ToLowerInvariant() -cne $pin.sha256) {
        throw "Preserving changed or invalid private admin helper: $Name. Restore never overwrites differing local files."
    }
}
function Test-AdminToolsLocal([string]$Root) {
    Assert-MigrationFeedPlainPath $Root
    $complete = $true
    foreach ($name in $allowedPaths) {
        $path = Join-Path $Root $name
        Assert-MigrationFeedPlainPath $path
        if (Test-Path -LiteralPath $path) { Assert-AdminToolFile $Root $name } else { $complete = $false }
    }
    return $complete
}
function Assert-AdminToolsPackage([string]$Directory) {
    Assert-MigrationFeedPlainPath $Directory
    # Inspect one directory level at a time, before traversing it. Never follow
    # package-supplied links; no archive extraction or arbitrary paths are used.
    $rootItems = @(Get-ChildItem -LiteralPath $Directory -Force)
    foreach ($item in $rootItems) { Assert-MigrationFeedPlainPath $item.FullName }
    if ($rootItems.Count -ne 2 -or @($rootItems | Where-Object { $_.Name -cnotin @('package.json', 'scripts') }).Count) { throw 'Private admin package must contain only package.json and scripts.' }
    $scriptDirectory = Join-Path $Directory 'scripts'
    if (-not (Test-Path -LiteralPath $scriptDirectory -PathType Container)) { throw 'Private admin package scripts directory is missing.' }
    $scriptItems = @(Get-ChildItem -LiteralPath $scriptDirectory -Force)
    if ($scriptItems.Count -ne $allowedPaths.Count) { throw 'Private admin package contains an unexpected or missing helper.' }
    foreach ($item in $scriptItems) {
        Assert-MigrationFeedPlainPath $item.FullName
        if ($item.PSIsContainer -or $allowedPaths -cnotcontains ('scripts/' + $item.Name)) { throw 'Private admin package contains an unexpected helper or directory.' }
    }
    $metadata = Read-MigrationFeedJson (Join-Path $Directory 'package.json')
    Assert-MigrationFeedFields $metadata @('version', 'name', 'packageVersion', 'files') 'private admin package metadata'
    if (($metadata.version -isnot [int] -and $metadata.version -isnot [long]) -or $metadata.version -ne 1 -or $metadata.name -isnot [string] -or $metadata.name -cne $config.package.name -or $metadata.packageVersion -isnot [string] -or $metadata.packageVersion -cne $config.package.version -or $metadata.files -isnot [array] -or $metadata.files.Count -ne $allowedPaths.Count) { throw 'Private admin package metadata does not match the checked-in pin.' }
    $seen = [Collections.Generic.HashSet[string]]::new([StringComparer]::Ordinal)
    foreach ($file in $metadata.files) {
        Assert-MigrationFeedFields $file @('path', 'sha256', 'bytes') 'private admin package file'
        if ($file.path -isnot [string] -or -not $entries.ContainsKey($file.path) -or -not $seen.Add($file.path) -or $file.sha256 -isnot [string] -or $file.sha256 -cne $entries[$file.path].sha256 -or ($file.bytes -isnot [int] -and $file.bytes -isnot [long]) -or $file.bytes -ne $entries[$file.path].bytes) { throw 'Private admin package file metadata does not match the checked-in pin.' }
    }
    if (-not (Test-AdminToolsLocal $Directory)) { throw 'Private admin package is incomplete.' }
}
function Copy-AdminToolsMissing([string]$From, [string]$To) {
    if (-not (Test-AdminToolsLocal $From)) { throw 'Private admin tools source is incomplete.' }
    [void](Test-AdminToolsLocal $To)
    foreach ($name in $allowedPaths) {
        $destination = Join-Path $To $name
        Assert-MigrationFeedPlainPath $destination
        if (Test-Path -LiteralPath $destination) { Assert-AdminToolFile $To $name; continue }
        New-Item -ItemType Directory -Path ([IO.Path]::GetDirectoryName($destination)) -Force | Out-Null
        Assert-MigrationFeedPlainPath $destination
        # Write a sibling then rename without overwrite, so failed writes cannot
        # strand a partial helper that blocks the next restore. Preserve raw bytes.
        $bytes = [IO.File]::ReadAllBytes((Join-Path $From $name))
        $pin = $entries[$name]
        if ($bytes.Length -ne $pin.bytes -or [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData($bytes)).ToLowerInvariant() -cne $pin.sha256) { throw 'Private admin source changed during copy.' }
        $temporary = $destination + '.' + [Guid]::NewGuid().ToString('N') + '.partial'
        Assert-MigrationFeedPlainPath $temporary
        $stream = [IO.File]::Open($temporary, [IO.FileMode]::CreateNew, [IO.FileAccess]::Write, [IO.FileShare]::None)
        try {
            try { $stream.Write($bytes, 0, $bytes.Length); $stream.Flush($true) } finally { $stream.Dispose() }
            Assert-MigrationFeedPlainPath $destination
            [IO.File]::Move($temporary, $destination, $false)
        } finally {
            if (Test-Path -LiteralPath $temporary -PathType Leaf) { Remove-Item -LiteralPath $temporary }
        }
    }
    [void](Test-AdminToolsLocal $To)
}
function Invoke-AdminToolsTransfer([string]$Verb, [string]$Directory) {
    $arguments = @('artifacts', 'universal', $Verb, '--organization', $config.organization, '--scope', $config.scope, '--feed', $config.feed, '--name', $config.package.name, '--version', $config.package.version, '--path', $Directory, '--detect', 'false', '--output', 'none', '--only-show-errors')
    if ($config.scope -eq 'project') { $arguments += @('--project', $config.project) }
    Invoke-MigrationFeedAzure -Arguments $arguments -Operation "$Verb of private admin tools $($config.package.version)"
}

if ($Action -eq 'Restore') {
    $complete = Test-AdminToolsLocal $DestinationRoot
    if ($complete -and -not $ForceDownload) { Write-Host 'Private admin helpers already verified; no feed download needed.'; return }
    [void](Assert-MigrationFeedPrivate $config)
    $stage = Join-Path $repository ('.cache/private-admin-tools/' + [Guid]::NewGuid().ToString('N'))
    Assert-MigrationFeedPlainPath $stage
    New-Item -ItemType Directory -Path $stage | Out-Null
    Invoke-AdminToolsTransfer 'download' $stage
    Assert-AdminToolsPackage $stage
    Copy-AdminToolsMissing $stage $DestinationRoot
    Write-Host "Restored verified private admin helpers $($config.package.version). No helper was executed."
    return
}

if (-not (Test-AdminToolsLocal $SourceRoot)) { throw 'Private admin tools source is incomplete.' }
if (-not $OutputDirectory) { $OutputDirectory = Join-Path $repository ('artifacts/private/admin-tools/' + [Guid]::NewGuid().ToString('N')) }
$OutputDirectory = [IO.Path]::GetFullPath($OutputDirectory)
Assert-MigrationFeedPlainPath $OutputDirectory
if (Test-Path -LiteralPath $OutputDirectory) { throw 'Package output already exists; choose a new directory to preserve prior artifacts.' }
if ($Action -eq 'Publish') { [void](Assert-MigrationFeedPrivate $config) }
New-Item -ItemType Directory -Path $OutputDirectory | Out-Null
Copy-AdminToolsMissing $SourceRoot $OutputDirectory
[ordered]@{version=1;name=$config.package.name;packageVersion=$config.package.version;files=$config.files} | ConvertTo-Json -Depth 6 | Set-Content -LiteralPath (Join-Path $OutputDirectory 'package.json') -Encoding utf8
Assert-AdminToolsPackage $OutputDirectory
if ($Action -eq 'Publish') { Invoke-AdminToolsTransfer 'publish' $OutputDirectory; Write-Host "Published $($config.package.name) $($config.package.version)." }
Write-Host "Prepared private admin tools package: $OutputDirectory"
[pscustomobject]@{ PackageDirectory = $OutputDirectory; Published = ($Action -eq 'Publish') }
