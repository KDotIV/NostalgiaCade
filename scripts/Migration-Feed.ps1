#requires -Version 7.0
[CmdletBinding()]
param(
    [ValidateSet('Restore', 'Prepare', 'Publish')][string]$Action = 'Restore',
    [ValidateSet('all', 'sqlite', 'postgres')][string]$Dialect = 'all',
    [string]$ConfigPath,
    [string]$SourceRoot,
    [string]$DestinationRoot,
    [string]$OutputDirectory,
    [switch]$ForceDownload
)
$ErrorActionPreference = 'Stop'
. "$PSScriptRoot/MigrationFeed.Common.ps1"
$repository = Split-Path $PSScriptRoot -Parent
if (-not $ConfigPath) {
    $ConfigPath = if ($env:NCADE_MIGRATION_FEED_CONFIG) { $env:NCADE_MIGRATION_FEED_CONFIG } else { Join-Path $repository 'build/migration-feed.lock.json' }
}
if (-not $SourceRoot) { $SourceRoot = Join-Path $repository 'internal/database/migrations' }
if (-not $DestinationRoot) { $DestinationRoot = Join-Path $repository 'internal/database/migrations' }
$SourceRoot = [IO.Path]::GetFullPath($SourceRoot)
$DestinationRoot = [IO.Path]::GetFullPath($DestinationRoot)
if ($ForceDownload -and $Action -ne 'Restore') { throw '-ForceDownload applies only to Restore.' }
if ($OutputDirectory -and $Action -eq 'Restore') { throw '-OutputDirectory applies only to Prepare or Publish.' }
$entries = Get-MigrationFeedManifest (Join-Path $repository 'build/migrations.lock.json')
$config = Read-MigrationFeedConfig -ConfigPath $ConfigPath -Entries $entries
$dialects = if ($Dialect -eq 'all') { @('sqlite', 'postgres') } else { @($Dialect.ToLowerInvariant()) }
$privateScript = Join-Path $PSScriptRoot 'Private-Migrations.ps1'

if ($Action -eq 'Restore') {
    # Modified/unexpected local SQL fails before contacting the feed. Correct
    # complete assets make repeat/offline builds independent of feed availability.
    $complete = Test-MigrationFeedLocalAssets -Entries $entries -Dialects $dialects -Root $DestinationRoot
    if ($complete -and -not $ForceDownload) {
        & $privateScript -Action Check -Dialect $Dialect -DestinationRoot $DestinationRoot
        Write-Host "Migration assets already verified ($Dialect); no feed download needed."
        return
    }
    [void](Assert-MigrationFeedPrivate $config)
    $stage = Join-Path $repository ('.cache/migration-feed/' + [Guid]::NewGuid().ToString('N'))
    Assert-MigrationFeedPlainPath $stage
    New-Item -ItemType Directory -Path $stage | Out-Null
    $verifiedRoot = Join-Path $stage 'verified'
    foreach ($selectedDialect in $dialects) {
        $package = $config.packages.$selectedDialect
        $download = Join-Path $stage $selectedDialect
        New-Item -ItemType Directory -Path $download | Out-Null
        $arguments = @('artifacts', 'universal', 'download', '--organization', $config.organization, '--scope', $config.scope, '--feed', $config.feed, '--name', $package.name, '--version', $package.version, '--path', $download, '--detect', 'false', '--output', 'none', '--only-show-errors')
        if ($config.scope -eq 'project') { $arguments += @('--project', $config.project) }
        Invoke-MigrationFeedAzure -Arguments $arguments -Operation "download of $($package.name) $($package.version)"
        Assert-MigrationFeedPackage -Directory $download -Dialect $selectedDialect -Package $package
        # Verify every archive path/hash in disposable staging before any import
        # into the real checkout; all-dialect requests preflight both packages.
        & $privateScript -Action Import -Dialect $selectedDialect -ArchivePath (Join-Path $download 'migrations.zip') -DestinationRoot $verifiedRoot
    }
    [void](Test-MigrationFeedLocalAssets -Entries $entries -Dialects $dialects -Root $DestinationRoot)
    # Export only verified staged assets; a full import validates the entire
    # request before writing and preserves edited destination files.
    $combined = Join-Path $stage 'verified-import.zip'
    & $privateScript -Action Export -Dialect $Dialect -DestinationRoot $verifiedRoot -ArchivePath $combined
    & $privateScript -Action Import -Dialect $Dialect -DestinationRoot $DestinationRoot -ArchivePath $combined
    Write-Host "Restored verified $Dialect migrations from the pinned Azure Artifacts package(s)."
    return
}

# Validate every selected dialect before preparing or publishing any package.
[void](Test-MigrationFeedLocalAssets -Entries $entries -Dialects $dialects -Root $SourceRoot)
& $privateScript -Action Check -Dialect $Dialect -DestinationRoot $SourceRoot
if (-not $OutputDirectory) { $OutputDirectory = Join-Path $repository ('artifacts/private/migration-feed/' + [Guid]::NewGuid().ToString('N')) }
$OutputDirectory = [IO.Path]::GetFullPath($OutputDirectory)
Assert-MigrationFeedPlainPath $OutputDirectory
if (Test-Path -LiteralPath $OutputDirectory) { throw 'Migration package output already exists. Choose a new directory to preserve prior artifacts.' }
if ($Action -eq 'Publish') { [void](Assert-MigrationFeedPrivate $config) }
New-Item -ItemType Directory -Path $OutputDirectory -Force | Out-Null
foreach ($selectedDialect in $dialects) {
    $package = $config.packages.$selectedDialect
    $directory = Join-Path $OutputDirectory $selectedDialect
    New-Item -ItemType Directory -Path $directory | Out-Null
    & $privateScript -Action Export -Dialect $selectedDialect -DestinationRoot $SourceRoot -ArchivePath (Join-Path $directory 'migrations.zip')
    $metadata = [ordered]@{ version = 1; dialect = $selectedDialect; name = $package.name; packageVersion = $package.version; migrationSetSha256 = $package.migrationSetSha256 }
    $metadata | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $directory 'package.json') -Encoding utf8
    Assert-MigrationFeedPackage -Directory $directory -Dialect $selectedDialect -Package $package
}
if ($Action -eq 'Publish') {
    foreach ($selectedDialect in $dialects) {
        $package = $config.packages.$selectedDialect
        $arguments = @('artifacts', 'universal', 'publish', '--organization', $config.organization, '--scope', $config.scope, '--feed', $config.feed, '--name', $package.name, '--version', $package.version, '--path', (Join-Path $OutputDirectory $selectedDialect), '--detect', 'false', '--output', 'none', '--only-show-errors')
        if ($config.scope -eq 'project') { $arguments += @('--project', $config.project) }
        Invoke-MigrationFeedAzure -Arguments $arguments -Operation "publish of $($package.name) $($package.version)"
        Write-Host "Published $($package.name) $($package.version)."
    }
}
Write-Host "Prepared private migration package(s): $OutputDirectory"
[pscustomobject]@{ PackageDirectory = $OutputDirectory; Dialects = $dialects; Published = ($Action -eq 'Publish') }
