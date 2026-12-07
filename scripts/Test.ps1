[CmdletBinding()]
param(
    [switch]$Postgres,
    [ValidateSet('Api','Desktop','Migrations','All')][string]$Target = 'All'
)
. "$PSScriptRoot/Environment.ps1"
if ($Postgres -and $Target -notin @('Migrations', 'All')) {
    throw '-Postgres requires -Target Migrations or -Target All; snapshot-backed API testing is a separate workflow.'
}
$testVariables = @('NCADE_TEST_POSTGRES_DSN', 'NCADE_TEST_CATALOG', 'NCADE_TEST_CORE_PATH', 'NCADE_TEST_SCREENSHOTS')
$priorTestEnvironment = @{}
foreach ($name in $testVariables) { $priorTestEnvironment[$name] = [Environment]::GetEnvironmentVariable($name, 'Process') }
Push-Location $repoRoot
try {
    # Unit/desktop checks must not inherit a database integration opt-in. The
    # explicit PostgreSQL script below provisions and owns its isolated cluster.
    $env:NCADE_TEST_POSTGRES_DSN = $null
    $env:NCADE_TEST_CATALOG = $null
    $buildTarget = if ($Target -eq 'Migrations') { 'Admin' } else { $Target }
    & "$PSScriptRoot/Build.ps1" -Target $buildTarget
    & "$PSScriptRoot/Test-BuildTargets.ps1"
    & "$PSScriptRoot/Test-MigrationScopes.ps1"
    & "$PSScriptRoot/Test-MigrationFeed.ps1"
    & "$PSScriptRoot/Test-PostgresTestFixtures.ps1"
    & "$PSScriptRoot/Test-PrivateAdminTools.ps1"
    & "$PSScriptRoot/Test-LocalSnapshot.ps1"

    $goPackages = @(switch ($Target) {
        'Api' { @('./internal/apihost', './internal/catalogapi', './internal/catalogclient', './internal/suiteplan', './internal/drive', './internal/emucatalog', './internal/gamemetadata', './internal/postgres', './internal/processenv') }
        'Desktop' { @('./cmd/ncade-core', './internal/cli', './internal/core', './internal/ipc', './internal/library', './internal/database', './internal/emucatalog', './internal/catalogclient', './internal/suiteplan', './internal/gamemetadata', './internal/processenv') }
        'Migrations' { @('./internal/database') }
        'All' { @('./...') }
    })
    if ($Target -eq 'Desktop') {
        & "$PSScriptRoot/Test-PrivateMigrations.ps1" -Dialect sqlite
    } elseif ($Target -in @('Migrations', 'All')) {
        & "$PSScriptRoot/Test-PrivateMigrations.ps1"
    }
    if ($Target -in @('Desktop', 'All')) {
        & "$PSScriptRoot/Test-Run.ps1"
    }
    $goTags = @()
    if ($Target -eq 'Desktop') { $goTags = @('-tags', 'ncade_desktop') }
    & go vet @goTags @goPackages
    if ($LASTEXITCODE) { throw 'Go vet failed.' }
    & go test @goTags @goPackages
    if ($LASTEXITCODE) { throw 'Go tests failed.' }

    if ($Target -in @('Desktop', 'All')) {
        go build -ldflags '-H=windowsgui' -o artifacts/bin/ncade-test-emulator.exe ./tests/fixtures/emulator
        if ($LASTEXITCODE) { throw 'Emulator test fixture build failed.' }
        $env:NCADE_TEST_CORE_PATH = Join-Path $repoRoot 'artifacts/bin/ncade-core.exe'
        $env:NCADE_TEST_SCREENSHOTS = Join-Path $repoRoot 'artifacts/preview'
        dotnet test NostalgiaCade.slnx --no-build
        if ($LASTEXITCODE) { throw '.NET / IPC integration tests failed.' }
    }
    if ($Postgres) { & "$PSScriptRoot/Test-Postgres.ps1" }
} finally {
    foreach ($name in $testVariables) { [Environment]::SetEnvironmentVariable($name, $priorTestEnvironment[$name], 'Process') }
    Pop-Location
}
