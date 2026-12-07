#requires -Version 7.0
# Private historical schema used only by isolated PostgreSQL upgrade tests.
# This is a separate package, not a canonical migration or a QA snapshot.
[CmdletBinding()]
param(
    [ValidateSet('Restore', 'Prepare', 'Publish')][string]$Action = 'Restore',
    [string]$ConfigPath,
    [string]$SourcePath,
    [string]$DestinationPath,
    [string]$OutputDirectory,
    [switch]$ForceDownload
)
$ErrorActionPreference = 'Stop'
. "$PSScriptRoot/MigrationFeed.Common.ps1"
$repository = Split-Path $PSScriptRoot -Parent
if (-not $ConfigPath) { $ConfigPath = Join-Path $repository 'build/postgres-test-fixtures.lock.json' }
if (-not $SourcePath) { $SourcePath = Join-Path $repository 'internal/database/testdata/legacy_pilot.sql' }
if (-not $DestinationPath) { $DestinationPath = Join-Path $repository 'internal/database/testdata/legacy_pilot.sql' }
$SourcePath = [IO.Path]::GetFullPath($SourcePath)
$DestinationPath = [IO.Path]::GetFullPath($DestinationPath)
if ($ForceDownload -and $Action -ne 'Restore') { throw '-ForceDownload applies only to Restore.' }
if ($OutputDirectory -and $Action -eq 'Restore') { throw '-OutputDirectory applies only to Prepare or Publish.' }

$config = Read-MigrationFeedJson $ConfigPath
Assert-MigrationFeedFields $config @('version', 'provider', 'organization', 'project', 'feed', 'scope', 'package') 'PostgreSQL fixture configuration'
if (($config.version -isnot [long] -and $config.version -isnot [int]) -or $config.version -ne 1 -or $config.provider -cne 'azure-artifacts' -or $config.scope -cnotin @('project', 'organization')) { throw 'Unsupported PostgreSQL fixture configuration.' }
foreach ($field in @('organization', 'project', 'feed')) {
    if ($null -ne $config.$field -and $config.$field -isnot [string]) { throw "Invalid fixture feed $field." }
}
$package = $config.package
Assert-MigrationFeedFields $package @('name', 'version', 'filename', 'sha256', 'bytes') 'PostgreSQL fixture package pin'
if ($package.name -isnot [string] -or $package.name.Length -gt 100 -or $package.name -cnotmatch '^[a-z0-9]+(?:[-_.][a-z0-9]+)*$') { throw 'Invalid fixture package name.' }
if ($package.version -isnot [string] -or $package.version.Length -gt 100 -or $package.version -cnotmatch '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-[a-z0-9]+(?:[.-][a-z0-9]+)*)?$') { throw 'Fixture packages require an exact lowercase semantic version.' }
if ($package.filename -isnot [string] -or $package.filename -cne 'legacy_pilot.sql' -or $package.sha256 -isnot [string] -or $package.sha256 -cnotmatch '^[0-9a-f]{64}$' -or ($package.bytes -isnot [long] -and $package.bytes -isnot [int]) -or $package.bytes -le 0 -or $package.bytes -gt 65536) { throw 'Invalid PostgreSQL fixture file pin.' }

function Read-VerifiedFixture([string]$Path) {
    Assert-MigrationFeedPlainPath $Path
    if (-not (Test-Path -LiteralPath $Path)) { throw 'Private PostgreSQL test fixture is missing. Run ./scripts/Postgres-TestFixtures.ps1 -Action Restore after authenticating to the private artifact feed.' }
    $item = Get-Item -LiteralPath $Path -Force
    if ($item.PSIsContainer -or $item.Length -gt 131072) { throw 'Invalid PostgreSQL test fixture file.' }
    try {
        $raw = [IO.File]::ReadAllBytes($item.FullName)
        $text = [Text.UTF8Encoding]::new($false, $true).GetString($raw)
        $bytes = [Text.UTF8Encoding]::new($false).GetBytes($text.Replace("`r`n", "`n"))
    } catch { throw 'Invalid UTF-8 PostgreSQL test fixture.' }
    $digest = [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData($bytes)).ToLowerInvariant()
    if ($bytes.Length -ne $package.bytes -or $digest -cne $package.sha256) { throw 'PostgreSQL fixture checksum mismatch; changed local files are never overwritten. Preserve the edit separately and restore the pinned private fixture.' }
    return ,$bytes
}

function Test-LocalFixture([string]$Path) {
    Assert-MigrationFeedPlainPath $Path
    if (-not (Test-Path -LiteralPath $Path)) { return $false }
    [void](Read-VerifiedFixture $Path)
    return $true
}

function Read-VerifiedFixturePackage([string]$Directory) {
    Assert-MigrationFeedPlainPath $Directory
    $entries = @(Get-ChildItem -LiteralPath $Directory -Force)
    if ($entries.Count -ne 2 -or @($entries | Where-Object { $_.PSIsContainer -or $_.Name -cnotin @('package.json', $package.filename) }).Count) { throw 'Fixture package must contain exactly package.json and the pinned SQL fixture.' }
    foreach ($entry in $entries) { Assert-MigrationFeedPlainPath $entry.FullName }
    $metadata = Read-MigrationFeedJson (Join-Path $Directory 'package.json')
    Assert-MigrationFeedFields $metadata @('version', 'name', 'packageVersion', 'filename', 'sha256', 'bytes') 'fixture package metadata'
    foreach ($field in @('name', 'packageVersion', 'filename', 'sha256')) {
        if ($metadata.$field -isnot [string]) { throw 'Invalid fixture package metadata field.' }
    }
    if (($metadata.version -isnot [long] -and $metadata.version -isnot [int]) -or $metadata.version -ne 1 -or $metadata.name -cne $package.name -or $metadata.packageVersion -cne $package.version -or $metadata.filename -cne $package.filename -or $metadata.sha256 -cne $package.sha256 -or ($metadata.bytes -isnot [long] -and $metadata.bytes -isnot [int]) -or $metadata.bytes -ne $package.bytes) { throw 'Fixture package metadata does not match the exact package pin.' }
    return ,(Read-VerifiedFixture (Join-Path $Directory $package.filename))
}

function Get-FixtureAzureArguments([string]$Operation, [string]$Directory) {
    $arguments = @('artifacts', 'universal', $Operation, '--organization', $config.organization, '--scope', $config.scope, '--feed', $config.feed, '--name', $package.name, '--version', $package.version, '--path', $Directory, '--detect', 'false', '--output', 'none', '--only-show-errors')
    if ($config.scope -eq 'project') { $arguments += @('--project', $config.project) }
    return $arguments
}

if ($Action -eq 'Restore') {
    # Fail on changed files before authenticating, downloading or writing.
    if ((Test-LocalFixture $DestinationPath) -and -not $ForceDownload) {
        Write-Host 'PostgreSQL test fixture already verified; no feed download needed.'
        return
    }
    [void](Assert-MigrationFeedPrivate $config)
    $stage = Join-Path $repository ('.cache/postgres-test-fixtures/' + [Guid]::NewGuid().ToString('N'))
    Assert-MigrationFeedPlainPath $stage
    New-Item -ItemType Directory -Path $stage -Force | Out-Null
    Invoke-MigrationFeedAzure -Arguments (Get-FixtureAzureArguments 'download' $stage) -Operation "download of $($package.name) $($package.version)"
    $bytes = Read-VerifiedFixturePackage $stage
    # Complete package preflight precedes writes into the real checkout.
    if (-not (Test-LocalFixture $DestinationPath)) {
        $parent = Split-Path $DestinationPath -Parent
        Assert-MigrationFeedPlainPath $parent
        New-Item -ItemType Directory -Path $parent -Force | Out-Null
        $temporary = Join-Path $parent ('.fixture-' + [Guid]::NewGuid().ToString('N') + '.tmp')
        try {
            $stream = [IO.File]::Open($temporary, [IO.FileMode]::CreateNew, [IO.FileAccess]::Write, [IO.FileShare]::None)
            try { $stream.Write($bytes, 0, $bytes.Length) } finally { $stream.Dispose() }
            Assert-MigrationFeedPlainPath $DestinationPath
            # Never replace a file created or edited while the download ran.
            [IO.File]::Move($temporary, $DestinationPath)
        } finally {
            if (Test-Path -LiteralPath $temporary) { Remove-Item -LiteralPath $temporary }
        }
    }
    Write-Host "Restored verified PostgreSQL test fixture from $($package.name) $($package.version)."
    return
}

$bytes = Read-VerifiedFixture $SourcePath
if (-not $OutputDirectory) { $OutputDirectory = Join-Path $repository ('artifacts/private/postgres-test-fixtures/' + [Guid]::NewGuid().ToString('N')) }
$OutputDirectory = [IO.Path]::GetFullPath($OutputDirectory)
Assert-MigrationFeedPlainPath $OutputDirectory
if (Test-Path -LiteralPath $OutputDirectory) { throw 'Fixture package output already exists. Choose a new directory to preserve prior artifacts.' }
if ($Action -eq 'Publish') { [void](Assert-MigrationFeedPrivate $config) }
New-Item -ItemType Directory -Path $OutputDirectory -Force | Out-Null
[IO.File]::WriteAllBytes((Join-Path $OutputDirectory $package.filename), $bytes)
$metadata = [ordered]@{ version = 1; name = $package.name; packageVersion = $package.version; filename = $package.filename; sha256 = $package.sha256; bytes = $package.bytes }
$metadata | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $OutputDirectory 'package.json') -Encoding utf8
[void](Read-VerifiedFixturePackage $OutputDirectory)
if ($Action -eq 'Publish') {
    Invoke-MigrationFeedAzure -Arguments (Get-FixtureAzureArguments 'publish' $OutputDirectory) -Operation "publish of $($package.name) $($package.version)"
    Write-Host "Published $($package.name) $($package.version)."
}
Write-Host "Prepared private PostgreSQL test fixture package: $OutputDirectory"
[pscustomobject]@{ PackageDirectory = $OutputDirectory; Published = ($Action -eq 'Publish') }
