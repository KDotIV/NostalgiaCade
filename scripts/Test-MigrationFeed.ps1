# Run the real package workflow against synthetic SQL and a fake Azure CLI.
# No private source assets, credentials, Azure service or database are needed.
[CmdletBinding()]
param()
$ErrorActionPreference = 'Stop'
$fixtureRoot = [IO.Path]::GetFullPath((Join-Path $PSScriptRoot ('../.cache/migration-feed-tests/' + [guid]::NewGuid().ToString('N'))))
$fixtureScripts = Join-Path $fixtureRoot 'scripts'
$fixtureBuild = Join-Path $fixtureRoot 'build'
$source = Join-Path $fixtureRoot 'source'
$prepared = Join-Path $fixtureRoot 'prepared'
$fakeBin = Join-Path $fixtureRoot 'fake-bin'
$trace = Join-Path $fixtureRoot 'azure-calls.jsonl'
$utf8 = [Text.UTF8Encoding]::new($false)
$script:checks = 0
$script:invocations = 0
$environmentNames = @('PATH', 'NCADE_MIGRATION_FEED_CONFIG', 'NCADE_POSTGRES_DSN', 'PGPASSWORD', 'AZURE_DEVOPS_EXT_PAT', 'MIGRATION_FEED_TEST_TRACE', 'MIGRATION_FEED_TEST_PACKAGES', 'MIGRATION_FEED_TEST_MODE')
$priorEnvironment = @{}
foreach ($name in $environmentNames) { $priorEnvironment[$name] = [Environment]::GetEnvironmentVariable($name, 'Process') }
$priorExitCode = $global:LASTEXITCODE
New-Item -ItemType Directory -Path $fixtureScripts,$fixtureBuild,$source,$fakeBin -Force | Out-Null
foreach ($scriptName in @('Private-Migrations.ps1', 'MigrationFeed.Common.ps1', 'Migration-Feed.ps1')) {
    Copy-Item -LiteralPath (Join-Path $PSScriptRoot $scriptName) -Destination $fixtureScripts
}
$helper = Join-Path $fixtureScripts 'Migration-Feed.ps1'
$privateHelper = Join-Path $fixtureScripts 'Private-Migrations.ps1'
$configPath = Join-Path $fixtureBuild 'migration-feed.lock.json'
$files = @()
foreach ($dialect in @('postgres','sqlite')) {
    New-Item -ItemType Directory -Path (Join-Path $source $dialect) -Force | Out-Null
    foreach ($number in @(1,2)) {
        $path = "$dialect/$($number.ToString('000'))_fixture.sql"
        $body = "-- Synthetic $dialect migration $number.`nSELECT $number;`n"
        $digest = [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData($utf8.GetBytes($body))).ToLowerInvariant()
        [IO.File]::WriteAllText((Join-Path $source $path),$body,$utf8)
        $files += @{path=$path;sha256=$digest}
    }
}
@{version=1;files=$files} | ConvertTo-Json -Depth 6 | Set-Content -LiteralPath (Join-Path $fixtureBuild 'migrations.lock.json') -Encoding utf8
[IO.File]::WriteAllText((Join-Path $source 'do-not-publish.txt'),'unrelated backup content',$utf8)
$packages = @{}
foreach ($dialect in @('sqlite','postgres')) {
    $lines = @($files | Where-Object { $_.path.StartsWith($dialect + '/') } | Sort-Object { $_.path } | ForEach-Object { "$($_.path):$($_.sha256)`n" }) -join ''
    $digest = [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData($utf8.GetBytes($lines))).ToLowerInvariant()
    $packages[$dialect] = @{name="ncade-migrations-$dialect";version='3.0.0';migrationSetSha256=$digest}
}
$config = @{version=1;provider='azure-artifacts';organization='https://dev.azure.com/ncade-tests';project='NCade';feed='ncade-private';scope='project';packages=$packages}
$config | ConvertTo-Json -Depth 6 | Set-Content -LiteralPath $configPath -Encoding utf8

$fakeAzureScript = @'
param()
$ErrorActionPreference = 'Stop'
$arguments = @($args)
[pscustomobject]@{
    arguments = $arguments
    cabinetSecretPresent = (-not [string]::IsNullOrEmpty($env:NCADE_POSTGRES_DSN))
    postgresSecretPresent = (-not [string]::IsNullOrEmpty($env:PGPASSWORD))
    feedAuthenticationPresent = ($env:AZURE_DEVOPS_EXT_PAT -eq 'synthetic-feed-authentication')
} | ConvertTo-Json -Compress -Depth 5 | Add-Content -LiteralPath $env:MIGRATION_FEED_TEST_TRACE
function Argument([string]$Name) {
    $index = [Array]::IndexOf($arguments, $Name)
    if ($index -lt 0 -or $index + 1 -ge $arguments.Count) { throw 'Fake CLI received incomplete arguments.' }
    return [string]$arguments[$index+1]
}
if ($env:MIGRATION_FEED_TEST_MODE -eq 'authentication-failure') {
    [Console]::Out.WriteLine('synthetic-secret-that-must-not-escape')
    [Console]::Error.WriteLine('synthetic-secret-that-must-not-escape')
    exit 73
}
if (($arguments[0..2] -join ' ') -eq 'devops invoke --area') {
    $project = @{id='ec7581b8-0ac2-45e1-a1a2-93c6fd2e4a9d';name='NCade';visibility='private'}
    if ($env:MIGRATION_FEED_TEST_MODE -eq 'public') { $project.visibility='public' }
    if ($env:MIGRATION_FEED_TEST_MODE -eq 'public-title-case') { $project.visibility='Public' }
    if ($env:MIGRATION_FEED_TEST_MODE -eq 'private-title-case') { $project.visibility='Private' }
    if ($env:MIGRATION_FEED_TEST_MODE -eq 'unknown-visibility') { [void]$project.Remove('visibility') }
    if ($env:MIGRATION_FEED_TEST_MODE -eq 'wrong-project') { $project.name='different-project';$project.id='different-id' }
    $feed = @{id='90af8f1c-3e87-493d-b186-2324ab81c310';name='ncade-private';project=$project;isDeleted=$false;viewId='00000000-0000-0000-0000-000000000000'}
    if ($env:MIGRATION_FEED_TEST_MODE -eq 'wrong-feed') { $feed.name='different-feed';$feed.id='different-id' }
    if ($env:MIGRATION_FEED_TEST_MODE -eq 'deleted') { $feed.deletedDate='2026-01-01T00:00:00Z' }
    if ($env:MIGRATION_FEED_TEST_MODE -eq 'deleted-flag') { $feed.isDeleted=$true }
    if ($env:MIGRATION_FEED_TEST_MODE -eq 'view') { $feed.view=@{id='view-id';name='release'} }
    if ($env:MIGRATION_FEED_TEST_MODE -eq 'view-id') { $feed.viewId='5cae90de-e9a1-423d-a131-6a482cbbf5cf' }
    $feed | ConvertTo-Json -Depth 6 -Compress
    exit 0
}
if (($arguments[0..2] -join ' ') -eq 'artifacts universal download') {
    $name = Argument '--name'
    $dialect = if ($name -eq 'ncade-migrations-sqlite') {'sqlite'} elseif ($name -eq 'ncade-migrations-postgres') {'postgres'} else {throw 'Unexpected package name.'}
    $destination = Argument '--path'
    New-Item -ItemType Directory -Path $destination -Force | Out-Null
    foreach ($file in Get-ChildItem -LiteralPath (Join-Path $env:MIGRATION_FEED_TEST_PACKAGES $dialect) -Force) {
        Copy-Item -LiteralPath $file.FullName -Destination $destination -Recurse
    }
    exit 0
}
if (($arguments[0..2] -join ' ') -eq 'artifacts universal publish') {
    if (-not (Test-Path -LiteralPath (Join-Path (Argument '--path') 'migrations.zip'))) { throw 'Publish payload missing.' }
    exit 0
}
throw 'Unexpected fake Azure CLI operation.'
'@
$fakeAzurePath = Join-Path $fakeBin $(if ($IsWindows) { 'az.ps1' } else { 'az' })
if ($IsWindows) {
    [IO.File]::WriteAllText($fakeAzurePath,$fakeAzureScript,$utf8)
} else {
    # Unix command lookup requires an executable named az, not merely az.ps1.
    # Use the resolved PowerShell interpreter and LF-only, BOM-free contents.
    $testPwsh = (Get-Command pwsh -CommandType Application -ErrorAction Stop | Select-Object -First 1).Source
    if (-not [IO.Path]::IsPathRooted($testPwsh) -or $testPwsh -match '\s') { throw 'The Unix fake CLI requires an absolute PowerShell interpreter path without whitespace.' }
    [IO.File]::WriteAllText($fakeAzurePath,"#!$testPwsh`n" + $fakeAzureScript.Replace("`r`n","`n"),$utf8)
    $mode = [IO.UnixFileMode]::UserRead -bor [IO.UnixFileMode]::UserWrite -bor [IO.UnixFileMode]::UserExecute -bor [IO.UnixFileMode]::GroupRead -bor [IO.UnixFileMode]::GroupExecute -bor [IO.UnixFileMode]::OtherRead -bor [IO.UnixFileMode]::OtherExecute
    [IO.File]::SetUnixFileMode($fakeAzurePath,$mode)
}

function Assert([bool]$Condition,[string]$Message) {
    if (-not $Condition) { throw $Message }
    $script:checks++
}
function Read-Calls {
    if (Test-Path -LiteralPath $trace) { Get-Content -LiteralPath $trace | ForEach-Object { $_ | ConvertFrom-Json } }
}
function Calls([string]$Command) {
    @(Read-Calls | Where-Object { ($_.arguments[0..2] -join ' ') -eq $Command })
}
function Invoke-Feed([hashtable]$Parameters,[string]$ExpectedFailure = '') {
    $script:invocations++
    $outputPath = Join-Path $fixtureRoot "invocation-$script:invocations.log"
    $failure = ''
    try { & $helper @Parameters *> $outputPath } catch { $failure = $_.Exception.Message }
    $output = if (Test-Path -LiteralPath $outputPath) { [IO.File]::ReadAllText($outputPath) } else { '' }
    Assert (($output + $failure) -notmatch 'synthetic-secret-that-must-not-escape|synthetic-feed-authentication') 'CLI error or output exposed a credential fixture.'
    if ($ExpectedFailure) {
        Assert (-not [string]::IsNullOrEmpty($failure)) "Expected package workflow invocation $script:invocations ($($Parameters.Action)) to fail."
        Assert ($failure -match $ExpectedFailure) "Expected failure '$ExpectedFailure'; received '$failure'."
    } else {
        Assert ([string]::IsNullOrEmpty($failure)) "Unexpected package workflow failure: $failure"
    }
}
function New-ConfigVariant([string]$Name,[scriptblock]$Change) {
    $copy = Get-Content -LiteralPath $configPath -Raw | ConvertFrom-Json
    & $Change $copy
    $path = Join-Path $fixtureBuild "$Name.json"
    $copy | ConvertTo-Json -Depth 8 | Set-Content -LiteralPath $path -Encoding utf8
    return $path
}
function New-PackageVariant([string]$Name,[scriptblock]$Change) {
    $root = Join-Path $fixtureRoot "packages-$Name"
    New-Item -ItemType Directory -Path $root -Force | Out-Null
    foreach ($dialect in @('sqlite','postgres')) { Copy-Item -LiteralPath (Join-Path $prepared $dialect) -Destination $root -Recurse }
    & $Change (Join-Path $root 'sqlite')
    return $root
}

try {
    $env:PATH = $fakeBin + [IO.Path]::PathSeparator + $env:PATH
    $env:NCADE_MIGRATION_FEED_CONFIG = $null
    $env:NCADE_POSTGRES_DSN = 'synthetic-cabinet-secret'
    $env:PGPASSWORD = 'synthetic-postgres-secret'
    $env:AZURE_DEVOPS_EXT_PAT = 'synthetic-feed-authentication'
    $env:MIGRATION_FEED_TEST_TRACE = $trace
    $env:MIGRATION_FEED_TEST_PACKAGES = $prepared
    $env:MIGRATION_FEED_TEST_MODE = ''
    Assert ((Get-Command az -CommandType Application,ExternalScript | Select-Object -First 1).Source -eq $fakeAzurePath) 'Test must resolve only the fake Azure CLI.'

    Invoke-Feed @{Action='Prepare';Dialect='all';SourceRoot=$source;OutputDirectory=$prepared;ConfigPath=$configPath}
    Assert (@(Read-Calls).Count -eq 0) 'Prepare must not contact Azure.'
    foreach ($dialect in @('sqlite','postgres')) {
        $directory = Join-Path $prepared $dialect
        $names = @(Get-ChildItem -LiteralPath $directory -Force | ForEach-Object Name | Sort-Object)
        Assert (($names -join '|') -ceq 'migrations.zip|package.json') 'Package shipped unrelated source files.'
        $zip = [IO.Compression.ZipFile]::OpenRead((Join-Path $directory 'migrations.zip'))
        try { $entries = @($zip.Entries | ForEach-Object FullName) } finally { $zip.Dispose() }
        Assert ($entries.Count -eq 2 -and @($entries | Where-Object { -not $_.StartsWith($dialect + '/') }).Count -eq 0) 'Package archive crossed dialect boundaries.'
    }

    $sqliteTarget = Join-Path $fixtureRoot 'restored-sqlite'
    Invoke-Feed @{Action='Restore';Dialect='sqlite';DestinationRoot=$sqliteTarget;ConfigPath=$configPath}
    & $privateHelper -Action Check -Dialect sqlite -DestinationRoot $sqliteTarget | Out-Null
    Assert (-not (Test-Path -LiteralPath (Join-Path $sqliteTarget 'postgres'))) 'SQLite restore wrote PostgreSQL assets.'
    $downloads = @(Calls 'artifacts universal download')
    Assert ($downloads.Count -eq 1) 'SQLite restore should download one package.'
    Assert (($downloads[0].arguments -join '|') -match '--name\|ncade-migrations-sqlite\|') 'Restore selected the wrong package.'
    Assert (($downloads[0].arguments -join '|') -match '--version\|3\.0\.0\|') 'Restore did not pin an exact version.'
    Assert (@(Calls 'artifacts universal publish').Count -eq 0) 'Restore published a package.'
    foreach ($call in @(Read-Calls)) {
        Assert (-not $call.cabinetSecretPresent -and -not $call.postgresSecretPresent) 'Azure child inherited cabinet or PostgreSQL credentials.'
        Assert $call.feedAuthenticationPresent 'Azure child lost its explicit feed authentication.'
    }
    $callCount = @(Read-Calls).Count
    Invoke-Feed @{Action='Restore';Dialect='sqlite';DestinationRoot=$sqliteTarget;ConfigPath=$configPath}
    Assert (@(Read-Calls).Count -eq $callCount) 'Verified local assets should not contact Azure again.'

    $allTarget = Join-Path $fixtureRoot 'restored-all'
    Invoke-Feed @{Action='Restore';Dialect='all';DestinationRoot=$allTarget;ConfigPath=$configPath}
    & $privateHelper -Action Check -DestinationRoot $allTarget | Out-Null
    Assert (Test-Path -LiteralPath (Join-Path $allTarget 'postgres/002_fixture.sql')) 'All restore omitted PostgreSQL.'

    $badConfigurations = @(
        @{Name='wildcard';Change={param($c) $c.packages.sqlite.version='3.*'}},
        @{Name='digest';Change={param($c) $c.packages.sqlite.migrationSetSha256=('0'*64)}},
        @{Name='http';Change={param($c) $c.organization='http://dev.azure.com/ncade-tests'}},
        @{Name='untrusted-host';Change={param($c) $c.organization='https://example.com/ncade-tests'}},
        @{Name='organization-query';Change={param($c) $c.organization='https://dev.azure.com/ncade-tests?token=unexpected'}}
    )
    foreach ($case in $badConfigurations) {
        $badConfig = New-ConfigVariant $case.Name $case.Change
        $callCount = @(Read-Calls).Count
        Invoke-Feed @{Action='Restore';Dialect='sqlite';DestinationRoot=(Join-Path $fixtureRoot "invalid-$($case.Name)");ConfigPath=$badConfig} '.'
        Assert (@(Read-Calls).Count -eq $callCount) 'Invalid feed configuration contacted Azure.'
    }
    $unconfigured = New-ConfigVariant 'unconfigured' {param($c) $c.organization=$null;$c.project=$null;$c.feed=$null}
    Invoke-Feed @{Action='Restore';Dialect='sqlite';DestinationRoot=(Join-Path $fixtureRoot 'missing-config');ConfigPath=$unconfigured} 'configur|organization|feed'
    $callCount = @(Read-Calls).Count
    Invoke-Feed @{Action='Restore';Dialect='sqlite';DestinationRoot=$sqliteTarget;ConfigPath=$unconfigured}
    Assert (@(Read-Calls).Count -eq $callCount) 'Existing verified assets should work without feed coordinates.'

    $editedFile = Join-Path $sqliteTarget 'sqlite/001_fixture.sql'
    [IO.File]::WriteAllText($editedFile,'preserve local changes',$utf8)
    Invoke-Feed @{Action='Restore';Dialect='sqlite';DestinationRoot=$sqliteTarget;ConfigPath=$configPath} 'checksum|modified|changed'
    Assert ([IO.File]::ReadAllText($editedFile) -ceq 'preserve local changes') 'Restore overwrote edited local SQL.'

    $env:MIGRATION_FEED_TEST_MODE = 'private-title-case'
    $titleCaseTarget = Join-Path $fixtureRoot 'private-title-case'
    Invoke-Feed @{Action='Restore';Dialect='sqlite';DestinationRoot=$titleCaseTarget;ConfigPath=$configPath}
    Assert (Test-Path -LiteralPath (Join-Path $titleCaseTarget 'sqlite/002_fixture.sql')) 'Azure CLI Private enum spelling must allow verified private feed restore.'

    foreach ($mode in @('public','public-title-case','unknown-visibility','wrong-project','wrong-feed','deleted','deleted-flag','view','view-id','authentication-failure')) {
        $env:MIGRATION_FEED_TEST_MODE = $mode
        $countBefore = @(Calls 'artifacts universal download').Count
        Invoke-Feed @{Action='Restore';Dialect='sqlite';DestinationRoot=(Join-Path $fixtureRoot "rejected-$mode");ConfigPath=$configPath} '.'
        Assert (@(Calls 'artifacts universal download').Count -eq $countBefore) 'An untrusted/unavailable feed reached package download.'
    }
    $env:MIGRATION_FEED_TEST_MODE = ''

    $allDialectArchive = Join-Path $fixtureRoot 'all-dialects.zip'
    & $privateHelper -Action Export -DestinationRoot $source -ArchivePath $allDialectArchive | Out-Null
    $variants = @(
        @{Name='extra-file';Change={param($p) [IO.File]::WriteAllText((Join-Path $p 'extra.txt'),'unexpected')}},
        @{Name='other-dialect';Change={param($p) Copy-Item -LiteralPath $allDialectArchive -Destination (Join-Path $p 'migrations.zip') -Force}},
        @{Name='metadata';Change={param($p) $metadataPath=Join-Path $p 'package.json';$m=Get-Content $metadataPath -Raw | ConvertFrom-Json;$m.packageVersion='9.0.0';$m | ConvertTo-Json -Depth 6 | Set-Content $metadataPath}},
        @{Name='checksum';Change={param($p)
            $archive=Join-Path $p 'migrations.zip';$zip=[IO.Compression.ZipFile]::Open($archive,[IO.Compression.ZipArchiveMode]::Update)
            try {$zip.GetEntry('sqlite/002_fixture.sql').Delete();$writer=[IO.StreamWriter]::new($zip.CreateEntry('sqlite/002_fixture.sql').Open());try {$writer.Write('tampered')}finally{$writer.Dispose()}}finally{$zip.Dispose()}
        }}
    )
    foreach ($case in $variants) {
        $env:MIGRATION_FEED_TEST_PACKAGES = New-PackageVariant $case.Name $case.Change
        $destination = Join-Path $fixtureRoot "rejected-package-$($case.Name)"
        Invoke-Feed @{Action='Restore';Dialect='sqlite';DestinationRoot=$destination;ConfigPath=$configPath} '.'
        Assert (-not (Test-Path -LiteralPath (Join-Path $destination 'sqlite/001_fixture.sql'))) 'Rejected package installed any SQL.'
    }
    $env:MIGRATION_FEED_TEST_PACKAGES = $prepared

    $invalidPostgres = New-PackageVariant 'all-invalid-postgres' {param($p)}
    $postgresMetadata = Join-Path $invalidPostgres 'postgres/package.json'
    $metadata = Get-Content -LiteralPath $postgresMetadata -Raw | ConvertFrom-Json
    $metadata.packageVersion = '9.0.0'
    $metadata | ConvertTo-Json -Depth 6 | Set-Content -LiteralPath $postgresMetadata
    $env:MIGRATION_FEED_TEST_PACKAGES = $invalidPostgres
    $allInvalidTarget = Join-Path $fixtureRoot 'reject-all-before-import'
    Invoke-Feed @{Action='Restore';Dialect='all';DestinationRoot=$allInvalidTarget;ConfigPath=$configPath} '.'
    Assert (-not (Test-Path -LiteralPath (Join-Path $allInvalidTarget 'sqlite/001_fixture.sql'))) 'All restore imported SQLite before validating the PostgreSQL package.'
    $env:MIGRATION_FEED_TEST_PACKAGES = $prepared

    $env:NCADE_MIGRATION_FEED_CONFIG = $configPath
    Invoke-Feed @{Action='Restore';Dialect='sqlite';DestinationRoot=(Join-Path $fixtureRoot 'environment-config')}
    $env:NCADE_MIGRATION_FEED_CONFIG = $null
    Invoke-Feed @{Action='Publish';Dialect='all';SourceRoot=$source;OutputDirectory=(Join-Path $fixtureRoot 'publish');ConfigPath=$configPath}
    Assert (@(Calls 'artifacts universal publish').Count -eq 2) 'Explicit publication did not publish exactly the two pinned packages.'
    $publishedCount = @(Calls 'artifacts universal publish').Count
    [IO.File]::WriteAllText((Join-Path $source 'postgres/002_fixture.sql'),'bad publication source',$utf8)
    Invoke-Feed @{Action='Publish';Dialect='all';SourceRoot=$source;OutputDirectory=(Join-Path $fixtureRoot 'bad-publish');ConfigPath=$configPath} 'checksum|mismatch|modified'
    Assert (@(Calls 'artifacts universal publish').Count -eq $publishedCount) 'Publication partially published before validating every source dialect.'
    Write-Output "Migration feed checks passed: $script:checks assertions. Synthetic packages and fake Azure CLI only. Fixtures: $fixtureRoot"
} finally {
    foreach ($name in $environmentNames) { [Environment]::SetEnvironmentVariable($name,$priorEnvironment[$name],'Process') }
    $global:LASTEXITCODE = $priorExitCode
}
