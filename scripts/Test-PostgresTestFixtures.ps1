#requires -Version 7.0
# Exercise the actual delivery helper using synthetic SQL and a fake Azure CLI.
[CmdletBinding()]
param()
$ErrorActionPreference = 'Stop'
$root = [IO.Path]::GetFullPath((Join-Path $PSScriptRoot ('../.cache/postgres-fixture-tests/' + [Guid]::NewGuid().ToString('N'))))
$helperDirectory = Join-Path $root 'scripts'
$fakeBin = Join-Path $root 'fake-bin'
$prepared = Join-Path $root 'prepared'
$source = Join-Path $root 'source.sql'
$configPath = Join-Path $root 'fixture.lock.json'
$trace = Join-Path $root 'azure-calls.jsonl'
$utf8 = [Text.UTF8Encoding]::new($false)
$body = "-- Disposable test fixture; no application schema.`nSELECT 1;`n"
$bodyBytes = $utf8.GetBytes($body)
$digest = [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData($bodyBytes)).ToLowerInvariant()
$script:checks = 0
$script:invocations = 0
$variables = @('PATH', 'NCADE_POSTGRES_DSN', 'PGPASSWORD', 'AZURE_DEVOPS_EXT_PAT', 'FIXTURE_TEST_TRACE', 'FIXTURE_TEST_PACKAGE', 'FIXTURE_TEST_MODE')
$previous = @{}
foreach ($name in $variables) { $previous[$name] = [Environment]::GetEnvironmentVariable($name, 'Process') }
$previousExitCode = $global:LASTEXITCODE
New-Item -ItemType Directory -Path $helperDirectory,$fakeBin -Force | Out-Null
foreach ($name in @('Postgres-TestFixtures.ps1', 'MigrationFeed.Common.ps1')) { Copy-Item -LiteralPath (Join-Path $PSScriptRoot $name) -Destination $helperDirectory }
$helper = Join-Path $helperDirectory 'Postgres-TestFixtures.ps1'
[IO.File]::WriteAllText($source, $body.Replace("`n", "`r`n"), $utf8)
$config = @{version=1;provider='azure-artifacts';organization='https://dev.azure.com/ncade-tests';project='NCade';feed='ncade-private';scope='project';package=@{name='ncade-test-fixtures-postgres';version='1.0.0';filename='legacy_pilot.sql';sha256=$digest;bytes=$bodyBytes.Length}}
$config | ConvertTo-Json -Depth 6 | Set-Content -LiteralPath $configPath -Encoding utf8
$fakeCode = @'
$ErrorActionPreference = 'Stop'
$arguments = @($args)
[pscustomobject]@{
    arguments=$arguments
    cabinetSecretPresent=(-not [string]::IsNullOrEmpty($env:NCADE_POSTGRES_DSN))
    postgresSecretPresent=(-not [string]::IsNullOrEmpty($env:PGPASSWORD))
    feedAuthenticationPresent=($env:AZURE_DEVOPS_EXT_PAT -eq 'synthetic-feed-authentication')
} | ConvertTo-Json -Depth 5 -Compress | Add-Content -LiteralPath $env:FIXTURE_TEST_TRACE
function Argument([string]$Name) {
    $index=[Array]::IndexOf($arguments,$Name)
    if ($index -lt 0 -or $index + 1 -ge $arguments.Count) { throw 'Incomplete fake CLI arguments.' }
    return [string]$arguments[$index+1]
}
if ($env:FIXTURE_TEST_MODE -eq 'authentication-failure') {
    [Console]::Out.WriteLine('synthetic-secret-that-must-not-escape')
    [Console]::Error.WriteLine('synthetic-secret-that-must-not-escape')
    exit 73
}
if (($arguments[0..2] -join ' ') -eq 'devops invoke --area') {
    $visibility = if ($env:FIXTURE_TEST_MODE -eq 'public') { 'Public' } else { 'Private' }
    @{id='90af8f1c-3e87-493d-b186-2324ab81c310';name='ncade-private';project=@{id='ec7581b8-0ac2-45e1-a1a2-93c6fd2e4a9d';name='NCade';visibility=$visibility};isDeleted=$false;viewId='00000000-0000-0000-0000-000000000000'} | ConvertTo-Json -Depth 6 -Compress
    exit 0
}
if (($arguments[0..2] -join ' ') -eq 'artifacts universal download') {
    foreach ($file in Get-ChildItem -LiteralPath $env:FIXTURE_TEST_PACKAGE -Force) { Copy-Item -LiteralPath $file.FullName -Destination (Argument '--path') -Recurse }
    exit 0
}
if (($arguments[0..2] -join ' ') -eq 'artifacts universal publish') {
    if (-not (Test-Path -LiteralPath (Join-Path (Argument '--path') 'legacy_pilot.sql'))) { throw 'Missing publish payload.' }
    exit 0
}
throw 'Unexpected fake CLI operation.'
'@
$fakePath = Join-Path $fakeBin $(if ($IsWindows) { 'az.ps1' } else { 'az' })
if ($IsWindows) {
    [IO.File]::WriteAllText($fakePath, $fakeCode, $utf8)
} else {
    $interpreter = (Get-Command pwsh -CommandType Application -ErrorAction Stop | Select-Object -First 1).Source
    if (-not [IO.Path]::IsPathRooted($interpreter) -or $interpreter -match '\s') { throw 'Fake CLI requires an absolute PowerShell interpreter without whitespace.' }
    [IO.File]::WriteAllText($fakePath, "#!$interpreter`n" + $fakeCode.Replace("`r`n", "`n"), $utf8)
    [IO.File]::SetUnixFileMode($fakePath, [IO.UnixFileMode]::UserRead -bor [IO.UnixFileMode]::UserWrite -bor [IO.UnixFileMode]::UserExecute -bor [IO.UnixFileMode]::GroupRead -bor [IO.UnixFileMode]::GroupExecute -bor [IO.UnixFileMode]::OtherRead -bor [IO.UnixFileMode]::OtherExecute)
}
function Assert([bool]$Condition, [string]$Message) {
    if (-not $Condition) { throw $Message }
    $script:checks++
}
function Read-Calls {
    if (Test-Path -LiteralPath $trace) { Get-Content -LiteralPath $trace | ForEach-Object { $_ | ConvertFrom-Json } }
}
function Calls([string]$Command) { @(Read-Calls | Where-Object { ($_.arguments[0..2] -join ' ') -eq $Command }) }
function Invoke-Fixture([hashtable]$Parameters, [string]$ExpectedFailure = '') {
    $script:invocations++
    if (-not $Parameters.ContainsKey('ConfigPath')) { $Parameters.ConfigPath = $configPath }
    $outputPath = Join-Path $root "invocation-$script:invocations.log"
    $failure = ''
    try { & $helper @Parameters *> $outputPath } catch { $failure = $_.Exception.Message }
    $output = if (Test-Path -LiteralPath $outputPath) { [IO.File]::ReadAllText($outputPath) } else { '' }
    Assert (($output + $failure) -notmatch 'synthetic-secret-that-must-not-escape|synthetic-feed-authentication') 'CLI output exposed a credential fixture.'
    if ($ExpectedFailure) {
        Assert (-not [string]::IsNullOrEmpty($failure)) 'Expected fixture workflow to fail.'
        Assert ($failure -match $ExpectedFailure) "Expected failure '$ExpectedFailure'; received '$failure'."
    } else { Assert ([string]::IsNullOrEmpty($failure)) "Unexpected fixture workflow failure: $failure" }
}
try {
    $env:PATH = $fakeBin + [IO.Path]::PathSeparator + $env:PATH
    $env:NCADE_POSTGRES_DSN = 'synthetic-cabinet-secret'
    $env:PGPASSWORD = 'synthetic-postgres-secret'
    $env:AZURE_DEVOPS_EXT_PAT = 'synthetic-feed-authentication'
    $env:FIXTURE_TEST_TRACE = $trace
    $env:FIXTURE_TEST_PACKAGE = $prepared
    $env:FIXTURE_TEST_MODE = ''
    Assert ((Get-Command az -CommandType Application,ExternalScript | Select-Object -First 1).Source -eq $fakePath) 'Only the fake Azure CLI may run.'
    Invoke-Fixture @{Action='Prepare';SourcePath=$source;OutputDirectory=$prepared}
    Assert (@(Read-Calls).Count -eq 0) 'Prepare contacted Azure.'
    Assert ((@(Get-ChildItem -LiteralPath $prepared -Force | Sort-Object Name | ForEach-Object Name) -join '|') -ceq 'legacy_pilot.sql|package.json') 'Prepared package contains unrelated files.'
    Assert ([IO.File]::ReadAllText((Join-Path $prepared 'legacy_pilot.sql')) -ceq $body) 'Prepare failed LF normalization.'
    Invoke-Fixture @{Action='Prepare';SourcePath=$source;OutputDirectory=$prepared} 'already exists'
    $destination = Join-Path $root 'restored/legacy_pilot.sql'
    Invoke-Fixture @{Action='Restore';DestinationPath=$destination}
    Assert ([IO.File]::ReadAllText($destination) -ceq $body) 'Restore did not install verified content.'
    $downloads = @(Calls 'artifacts universal download')
    Assert ($downloads.Count -eq 1 -and ($downloads[0].arguments -join '|') -match '--name\|ncade-test-fixtures-postgres\|--version\|1\.0\.0\|') 'Restore did not use the exact package/version.'
    Assert (@(Calls 'artifacts universal publish').Count -eq 0) 'Restore unexpectedly published.'
    foreach ($call in @(Read-Calls)) {
        Assert (-not $call.cabinetSecretPresent -and -not $call.postgresSecretPresent -and $call.feedAuthenticationPresent) 'Azure child environment crossed credential boundaries.'
    }
    $callCount = @(Read-Calls).Count
    $env:FIXTURE_TEST_MODE = 'authentication-failure'
    Invoke-Fixture @{Action='Restore';DestinationPath=$source}
    Assert (@(Read-Calls).Count -eq $callCount) 'Verified local reuse attempted network authentication.'
    Assert ([IO.File]::ReadAllText($source) -ceq $body.Replace("`n", "`r`n")) 'Offline reuse rewrote the source file.'
    $env:FIXTURE_TEST_MODE = ''
    Invoke-Fixture @{Action='Restore';DestinationPath=$source;ForceDownload=$true}
    Assert ([IO.File]::ReadAllText($source) -ceq $body.Replace("`n", "`r`n")) 'Forced remote verification rewrote valid local bytes.'
    [IO.File]::WriteAllText($destination, 'local edited content', $utf8)
    $callCount = @(Read-Calls).Count
    Invoke-Fixture @{Action='Restore';DestinationPath=$destination;ForceDownload=$true} 'checksum mismatch'
    Assert (@(Read-Calls).Count -eq $callCount -and [IO.File]::ReadAllText($destination) -ceq 'local edited content') 'Modified destination was overwritten or contacted the feed.'
    foreach ($mode in @('public', 'authentication-failure')) {
        $env:FIXTURE_TEST_MODE = $mode
        $before = @(Calls 'artifacts universal download').Count
        Invoke-Fixture @{Action='Restore';DestinationPath=(Join-Path $root "rejected-$mode/legacy_pilot.sql")} '.'
        Assert (@(Calls 'artifacts universal download').Count -eq $before) 'Untrusted feed reached download.'
        $before = @(Calls 'artifacts universal publish').Count
        $output = Join-Path $root "rejected-publish-$mode"
        Invoke-Fixture @{Action='Publish';SourcePath=$source;OutputDirectory=$output} '.'
        Assert (@(Calls 'artifacts universal publish').Count -eq $before -and -not (Test-Path -LiteralPath $output)) 'Untrusted feed reached publication/preparation.'
    }
    $env:FIXTURE_TEST_MODE = ''
    $variants = @(
        @{Name='extra';Change={param($p) [IO.File]::WriteAllText((Join-Path $p 'extra.txt'),'unexpected')}},
        @{Name='directory';Change={param($p) New-Item -ItemType Directory -Path (Join-Path $p 'nested') | Out-Null}},
        @{Name='checksum';Change={param($p) [IO.File]::WriteAllText((Join-Path $p 'legacy_pilot.sql'),'modified')}},
        @{Name='invalid-utf8';Change={param($p) [IO.File]::WriteAllBytes((Join-Path $p 'legacy_pilot.sql'),[byte[]]@(255,254))}},
        @{Name='metadata';Change={param($p) $path=Join-Path $p 'package.json';$m=Get-Content -LiteralPath $path -Raw | ConvertFrom-Json;$m.packageVersion='2.0.0';$m | ConvertTo-Json | Set-Content -LiteralPath $path}},
        @{Name='metadata-array';Change={param($p) $path=Join-Path $p 'package.json';$m=Get-Content -LiteralPath $path -Raw | ConvertFrom-Json;$m.name=@($m.name);$m | ConvertTo-Json | Set-Content -LiteralPath $path}},
        @{Name='duplicate-key';Change={param($p) $path=Join-Path $p 'package.json';$raw=Get-Content -LiteralPath $path -Raw;[IO.File]::WriteAllText($path,$raw.Replace('"version": 1','"version": 1, "Version": 1'))}}
    )
    foreach ($case in $variants) {
        $variant = Join-Path $root "package-$($case.Name)"
        Copy-Item -LiteralPath $prepared -Destination $variant -Recurse
        & $case.Change $variant
        $env:FIXTURE_TEST_PACKAGE = $variant
        $target = Join-Path $root "rejected-package-$($case.Name)/legacy_pilot.sql"
        Invoke-Fixture @{Action='Restore';DestinationPath=$target} '.'
        Assert (-not (Test-Path -LiteralPath (Split-Path $target -Parent))) 'Package failed validation after writing destination content.'
    }
    $env:FIXTURE_TEST_PACKAGE = $prepared
    foreach ($case in @(
        @{Name='wildcard';Change={param($c) $c.package.version='*'}},
        @{Name='path';Change={param($c) $c.package.filename='../legacy_pilot.sql'}},
        @{Name='size';Change={param($c) $c.package.bytes='57'}},
        @{Name='unknown';Change={param($c) $c | Add-Member -NotePropertyName extra -NotePropertyValue 'unexpected'}}
    )) {
        $copy = Get-Content -LiteralPath $configPath -Raw | ConvertFrom-Json
        & $case.Change $copy
        $path = Join-Path $root "config-$($case.Name).json"
        $copy | ConvertTo-Json -Depth 6 | Set-Content -LiteralPath $path
        $callCount = @(Read-Calls).Count
        Invoke-Fixture @{Action='Restore';ConfigPath=$path;DestinationPath=(Join-Path $root 'invalid-lock/legacy_pilot.sql')} '.'
        Assert (@(Read-Calls).Count -eq $callCount) 'Invalid pin contacted Azure.'
    }
    Invoke-Fixture @{Action='Publish';SourcePath=$source;OutputDirectory=(Join-Path $root 'published')}
    Assert (@(Calls 'artifacts universal publish').Count -eq 1) 'Explicit publication did not publish exactly once.'
    $callCount = @(Read-Calls).Count
    Invoke-Fixture @{Action='Publish';SourcePath=$destination;OutputDirectory=(Join-Path $root 'bad-source')} 'checksum mismatch'
    Assert (@(Read-Calls).Count -eq $callCount) 'Changed source reached remote publication.'
    Write-Output "PostgreSQL fixture delivery checks passed: $script:checks assertions. Synthetic packages and fake Azure CLI only. Fixtures: $root"
} finally {
    foreach ($name in $variables) { [Environment]::SetEnvironmentVariable($name, $previous[$name], 'Process') }
    $global:LASTEXITCODE = $previousExitCode
}
