# Exercise the real target-selection scripts with fake tools in disposable
# repositories. This needs no migration assets, Docker, GUI or database access.
[CmdletBinding()]
param()
$ErrorActionPreference = 'Stop'
$sourceRoot = Split-Path $PSScriptRoot -Parent
$fixtureRoot = Join-Path $sourceRoot ('.cache/build-target-tests/' + [guid]::NewGuid().ToString('N'))
$priorExitCode = $global:LASTEXITCODE
$priorLocation = (Get-Location).Path
$environmentNames = @('NCADE_BUILD_TEST_TRACE', 'NCADE_BUILD_TEST_FAIL_MIGRATION', 'NCADE_BUILD_TEST_FAIL_BUILD', 'NCADE_BUILD_TEST_FAIL_GO', 'NCADE_BUILD_TEST_FAIL_DOTNET', 'NCADE_BUILD_TEST_LOCKED_NAME', 'NCADE_TEST_POSTGRES_DSN', 'NCADE_TEST_CATALOG', 'NCADE_TEST_CORE_PATH', 'NCADE_TEST_SCREENSHOTS')
$priorEnvironment = @{}
foreach ($name in $environmentNames) { $priorEnvironment[$name] = [Environment]::GetEnvironmentVariable($name, 'Process') }
$script:passed = 0

function Assert-Equal($Actual, $Expected, [string]$Message) {
    if ($Actual -cne $Expected) { throw "$Message (expected '$Expected', received '$Actual')." }
}
function Record-Call([string]$Name, [object[]]$Arguments) {
    [pscustomobject]@{
        name = $Name
        arguments = @($Arguments)
        postgresOptIn = (-not [string]::IsNullOrEmpty($env:NCADE_TEST_POSTGRES_DSN))
        catalogOptIn = (-not [string]::IsNullOrEmpty($env:NCADE_TEST_CATALOG))
    } | ConvertTo-Json -Compress | Add-Content -LiteralPath $env:NCADE_BUILD_TEST_TRACE
}
function go {
    Record-Call 'go' @($args)
    $result = if ($args[0] -eq $env:NCADE_BUILD_TEST_FAIL_GO) { 17 } else { 0 }
    Set-Variable -Name LASTEXITCODE -Value $result -Scope 1
}
function dotnet {
    Record-Call 'dotnet' @($args)
    $result = if ($env:NCADE_BUILD_TEST_FAIL_DOTNET -eq '1') { 19 } else { 0 }
    Set-Variable -Name LASTEXITCODE -Value $result -Scope 1
}
function Get-Process {
    param([string[]]$Name, $ErrorAction)
    Record-Call 'process-check' @($Name)
    $lockedName = $env:NCADE_BUILD_TEST_LOCKED_NAME
    if ($lockedName -and $lockedName -in $Name) {
        [pscustomobject]@{ ProcessName = $lockedName; Id = 42; Path = (Join-Path (Get-Location).Path "artifacts/bin/$lockedName.exe") }
    }
}
function New-Fixture([string]$Name, [switch]$TestScript) {
    $fixture = Join-Path $fixtureRoot $Name
    $scripts = Join-Path $fixture 'scripts'
    New-Item -ItemType Directory -Path $scripts -Force | Out-Null
    Set-Content -LiteralPath (Join-Path $scripts 'Environment.ps1') -Value @'
$ErrorActionPreference = 'Stop'
$repoRoot = Split-Path $PSScriptRoot -Parent
'@
    if ($TestScript) {
        Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'Test.ps1') -Destination (Join-Path $scripts 'Test.ps1')
        Set-Content -LiteralPath (Join-Path $scripts 'Build.ps1') -Value @'
param([string]$Target)
Record-Call 'build-target' @($Target)
if ($env:NCADE_BUILD_TEST_FAIL_BUILD -eq '1') { throw 'Synthetic build failure.' }
'@
        foreach ($helper in @('Test-BuildTargets', 'Test-MigrationScopes', 'Test-MigrationFeed', 'Test-PostgresTestFixtures', 'Test-PrivateAdminTools', 'Test-LocalSnapshot', 'Test-Run', 'Test-Postgres')) {
            Set-Content -LiteralPath (Join-Path $scripts ($helper + '.ps1')) -Value ("Record-Call '$helper' @()")
        }
        Set-Content -LiteralPath (Join-Path $scripts 'Test-PrivateMigrations.ps1') -Value @'
param([string]$Dialect = 'all')
Record-Call 'Test-PrivateMigrations' @($Dialect)
'@
    } else {
        Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'Build.ps1') -Destination (Join-Path $scripts 'Build.ps1')
        Set-Content -LiteralPath (Join-Path $scripts 'Migration-Feed.ps1') -Value @'
param([string]$Action, [string]$Dialect)
Record-Call 'migration-restore' @($Action, $Dialect)
if ($env:NCADE_BUILD_TEST_FAIL_MIGRATION -eq 'restore') { throw 'Synthetic migration feed failure.' }
'@
        Set-Content -LiteralPath (Join-Path $scripts 'Private-Migrations.ps1') -Value @'
param([string]$Action, [string]$Dialect)
Record-Call 'migration-check' @($Action, $Dialect)
if ($env:NCADE_BUILD_TEST_FAIL_MIGRATION -eq '1') { throw 'Synthetic migration failure.' }
'@
    }
    $env:NCADE_BUILD_TEST_TRACE = Join-Path $fixture 'calls.jsonl'
    return $fixture
}
function Read-Calls {
    if (Test-Path -LiteralPath $env:NCADE_BUILD_TEST_TRACE) {
        Get-Content -LiteralPath $env:NCADE_BUILD_TEST_TRACE | ForEach-Object { $_ | ConvertFrom-Json }
    }
}
function Invoke-BuildCase {
    param([string]$Target, [string[]]$Binaries, [string]$Dialect = '', [switch]$Desktop, [switch]$Default, [string]$ExpectedError = '', [string]$Configuration = 'Debug')
    $fixture = New-Fixture ('build-' + $script:passed)
    $arguments = @{ Configuration = $Configuration }
    if (-not $Default) { $arguments.Target = $Target }
    $failure = ''
    try { & (Join-Path $fixture 'scripts/Build.ps1') @arguments *> $null } catch { $failure = $_.Exception.Message }
    Assert-Equal (Get-Location).Path $priorLocation 'Build restores location'
    if ($ExpectedError) {
        if ($failure -notlike "*$ExpectedError*") { throw "Build $Target expected '$ExpectedError', received '$failure'." }
    } elseif ($failure) { throw "Build $Target unexpectedly failed: $failure" }
    $calls = @(Read-Calls)
    $restores = @($calls | Where-Object name -EQ 'migration-restore')
    if ($Dialect) {
        Assert-Equal $restores.Count 1 'Selected migration restore count'
        Assert-Equal ($restores[0].arguments -join '|') "Restore|$Dialect" 'Selected feed restore dialect'
    } else { Assert-Equal $restores.Count 0 'API must not contact migration feed' }
    $checks = @($calls | Where-Object name -EQ 'migration-check')
    if ($Dialect -and $env:NCADE_BUILD_TEST_FAIL_MIGRATION -ne 'restore') {
        Assert-Equal $checks.Count 1 'Selected migration check count'
        Assert-Equal ($checks[0].arguments -join '|') "Check|$Dialect" 'Selected migration dialect'
    } else { Assert-Equal $checks.Count 0 'No SQL check for API or failed restore' }
    $builds = @($calls | Where-Object { $_.name -eq 'go' })
    if (-not $ExpectedError) {
        Assert-Equal (($builds | ForEach-Object { $_.arguments[-1] }) -join '|') (($Binaries | ForEach-Object { "./cmd/$_" }) -join '|') 'Selected Go binaries'
        foreach ($call in $builds) {
            $cabinet = $call.arguments[-1] -in @('./cmd/ncade-core', './cmd/ncade')
            Assert-Equal ($call.arguments -contains 'ncade_desktop') $cabinet 'Cabinet-only SQLite embed tag'
        }
        $dotnetCalls = @($calls | Where-Object name -EQ 'dotnet')
        Assert-Equal $dotnetCalls.Count ([int][bool]$Desktop) 'Desktop build selection'
        if ($Desktop) { Assert-Equal ($dotnetCalls[0].arguments -join '|') "build|NostalgiaCade.slnx|-c|$Configuration" 'Configuration forwarding' }
    } elseif ($ExpectedError -like '*migration*' -or $ExpectedError -like '*output is in use*') {
        Assert-Equal $builds.Count 0 'Fail before compiling'
    }
    $script:passed++
    Write-Output "PASS build $Target $ExpectedError"
}
function Invoke-TestCase {
    param([string]$Target, [string]$BuildTarget, [switch]$Desktop, [switch]$Private, [switch]$Postgres, [switch]$Default, [string]$ExpectedError = '')
    $fixture = New-Fixture ('test-' + $script:passed) -TestScript
    $env:NCADE_TEST_POSTGRES_DSN = 'synthetic-preserved-value'
    $env:NCADE_TEST_CATALOG = 'synthetic-preserved-value'
    $env:NCADE_TEST_CORE_PATH = 'synthetic-core'
    $env:NCADE_TEST_SCREENSHOTS = 'synthetic-preview'
    $arguments = @{}
    if (-not $Default) { $arguments.Target = $Target }
    if ($Postgres) { $arguments.Postgres = $true }
    $failure = ''
    try { & (Join-Path $fixture 'scripts/Test.ps1') @arguments *> $null } catch { $failure = $_.Exception.Message }
    Assert-Equal (Get-Location).Path $priorLocation 'Tests restore location'
    Assert-Equal $env:NCADE_TEST_POSTGRES_DSN 'synthetic-preserved-value' 'Tests restore database opt-in'
    Assert-Equal $env:NCADE_TEST_CATALOG 'synthetic-preserved-value' 'Tests restore catalog opt-in'
    Assert-Equal $env:NCADE_TEST_CORE_PATH 'synthetic-core' 'Tests restore core override'
    Assert-Equal $env:NCADE_TEST_SCREENSHOTS 'synthetic-preview' 'Tests restore screenshot override'
    if ($ExpectedError) {
        if ($failure -notlike "*$ExpectedError*") { throw "Test $Target expected '$ExpectedError', received '$failure'." }
    } elseif ($failure) { throw "Test $Target unexpectedly failed: $failure" }
    $calls = @(Read-Calls)
    foreach ($call in $calls) {
        Assert-Equal $call.postgresOptIn $false 'Inherited PostgreSQL access must be cleared'
        Assert-Equal $call.catalogOptIn $false 'Inherited catalog integration access must be cleared'
    }
    if (-not $ExpectedError) {
        $build = @($calls | Where-Object name -EQ 'build-target')
        Assert-Equal $build.Count 1 'One build target'
        Assert-Equal ($build[0].arguments -join '|') $BuildTarget 'Test-to-build target mapping'
        Assert-Equal @($calls | Where-Object name -EQ 'Test-PrivateMigrations').Count ([int][bool]$Private) 'Private bundle test selection'
        if ($Private) {
            $expectedDialect = if ($Target -eq 'Desktop') { 'sqlite' } else { 'all' }
            $privateCall = @($calls | Where-Object name -EQ 'Test-PrivateMigrations')[0]
            Assert-Equal ($privateCall.arguments -join '|') $expectedDialect 'Private bundle test dialect'
        }
        Assert-Equal @($calls | Where-Object name -EQ 'Test-MigrationScopes').Count 1 'Synthetic scope checks included'
        Assert-Equal @($calls | Where-Object name -EQ 'Test-MigrationFeed').Count 1 'Synthetic artifact feed checks included'
        Assert-Equal @($calls | Where-Object name -EQ 'Test-PostgresTestFixtures').Count 1 'Synthetic PostgreSQL fixture delivery checks included'
        Assert-Equal @($calls | Where-Object name -EQ 'Test-PrivateAdminTools').Count 1 'Synthetic private administrator helper checks included'
        Assert-Equal @($calls | Where-Object name -EQ 'Test-LocalSnapshot').Count 1 'Snapshot contract checks included without Docker integration'
        Assert-Equal @($calls | Where-Object name -EQ 'Test-Run').Count ([int][bool]$Desktop) 'Launcher test selection'
        Assert-Equal @($calls | Where-Object name -EQ 'Test-Postgres').Count ([int][bool]$Postgres) 'Explicit PostgreSQL selection'
        Assert-Equal @($calls | Where-Object name -EQ 'dotnet').Count ([int][bool]$Desktop) 'C# test selection'
        $goTests = @($calls | Where-Object { $_.name -eq 'go' -and $_.arguments[0] -eq 'test' })
        Assert-Equal $goTests.Count 1 'One selected Go test run'
        Assert-Equal ($goTests[0].arguments -contains 'ncade_desktop') ($Target -eq 'Desktop') 'Desktop test embed tag'
        Assert-Equal ($goTests[0].arguments -contains './...') ($Target -eq 'All') 'Full suite is preserved only for All'
        if ($Target -eq 'Api') { Assert-Equal ($goTests[0].arguments -contains './internal/database') $false 'API avoids migration tests' }
        if ($Target -eq 'Migrations') { Assert-Equal ($goTests[0].arguments -join '|') 'test|./internal/database' 'Migration tests remain focused' }
    }
    $script:passed++
    Write-Output "PASS test $Target $ExpectedError"
}

try {
    $env:NCADE_BUILD_TEST_FAIL_MIGRATION = '0'
    $env:NCADE_BUILD_TEST_FAIL_BUILD = '0'
    $env:NCADE_BUILD_TEST_FAIL_GO = ''
    $env:NCADE_BUILD_TEST_FAIL_DOTNET = '0'
    $env:NCADE_BUILD_TEST_LOCKED_NAME = ''
    Invoke-BuildCase -Target Api -Binaries @('ncade-api')
    Invoke-BuildCase -Target Desktop -Binaries @('ncade-core', 'ncade') -Dialect sqlite -Desktop -Configuration Release
    Invoke-BuildCase -Target Admin -Binaries @('ncade-migrate', 'ncade-catalog', 'ncade-pilot') -Dialect all
    Invoke-BuildCase -Target All -Binaries @('ncade-core', 'ncade', 'ncade-migrate', 'ncade-catalog', 'ncade-api', 'ncade-pilot') -Dialect all -Desktop -Default
    $env:NCADE_BUILD_TEST_LOCKED_NAME = 'ncade-core'
    Invoke-BuildCase -Target Api -Binaries @('ncade-api')
    Invoke-BuildCase -Target Desktop -Dialect sqlite -ExpectedError 'Build output is in use'
    $env:NCADE_BUILD_TEST_LOCKED_NAME = ''
    $env:NCADE_BUILD_TEST_FAIL_MIGRATION = '1'
    Invoke-BuildCase -Target Desktop -Dialect sqlite -ExpectedError 'Synthetic migration failure'
    Invoke-BuildCase -Target Api -Binaries @('ncade-api')
    $env:NCADE_BUILD_TEST_FAIL_MIGRATION = '0'
    $env:NCADE_BUILD_TEST_FAIL_MIGRATION = 'restore'
    Invoke-BuildCase -Target Desktop -Dialect sqlite -ExpectedError 'Synthetic migration feed failure'
    Invoke-BuildCase -Target Api -Binaries @('ncade-api')
    $env:NCADE_BUILD_TEST_FAIL_MIGRATION = '0'
    $env:NCADE_BUILD_TEST_FAIL_GO = 'build'
    Invoke-BuildCase -Target Api -ExpectedError 'Go build failed for ncade-api'
    $env:NCADE_BUILD_TEST_FAIL_GO = ''
    $env:NCADE_BUILD_TEST_FAIL_DOTNET = '1'
    Invoke-BuildCase -Target Desktop -Dialect sqlite -ExpectedError '.NET build failed'
    $env:NCADE_BUILD_TEST_FAIL_DOTNET = '0'

    Invoke-TestCase -Target Api -BuildTarget Api
    Invoke-TestCase -Target Desktop -BuildTarget Desktop -Desktop -Private
    Invoke-TestCase -Target Migrations -BuildTarget Admin -Private
    Invoke-TestCase -Target Migrations -BuildTarget Admin -Private -Postgres
    Invoke-TestCase -Target All -BuildTarget All -Private -Desktop -Postgres -Default
    Invoke-TestCase -Target Api -Postgres -ExpectedError '-Postgres requires'
    $env:NCADE_BUILD_TEST_FAIL_BUILD = '1'
    Invoke-TestCase -Target Api -ExpectedError 'Synthetic build failure'
    $env:NCADE_BUILD_TEST_FAIL_BUILD = '0'
    $env:NCADE_BUILD_TEST_FAIL_GO = 'test'
    Invoke-TestCase -Target Desktop -ExpectedError 'Go tests failed'
    $env:NCADE_BUILD_TEST_FAIL_GO = ''
    Write-Output "Build/test target checks passed: $script:passed scenarios. Fixtures: $fixtureRoot"
} finally {
    foreach ($name in $environmentNames) { [Environment]::SetEnvironmentVariable($name, $priorEnvironment[$name], 'Process') }
    $global:LASTEXITCODE = $priorExitCode
}
