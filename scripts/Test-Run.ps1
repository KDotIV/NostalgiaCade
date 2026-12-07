# Runs the real launcher in disposable repositories with fake build/desktop/CLI
# commands. No cabinet, registry setting, private SQL or Azure service is changed.
[CmdletBinding()]
param()
$ErrorActionPreference = 'Stop'
if (-not $IsWindows) { throw 'Launcher regression checks require PowerShell 7 on Windows.' }

$launcherSource = Join-Path $PSScriptRoot 'Run.ps1'
$repository = Split-Path $PSScriptRoot -Parent
$testRoot = Join-Path $repository ('.cache/launcher-tests/' + [guid]::NewGuid().ToString('N'))
$testEnvironment = @('NCADE_DATA_DIR', 'NCADE_RUN_TEST_TRACE', 'NCADE_RUN_TEST_BUILD_FAIL', 'NCADE_RUN_TEST_DESKTOP_EXIT', 'NCADE_RUN_TEST_CLI_EXIT', 'GOCACHE', 'GOMODCACHE', 'GOTOOLCHAIN', 'GOOS', 'GOARCH', 'CGO_ENABLED')
$priorEnvironment = @{}
foreach ($name in $testEnvironment) { $priorEnvironment[$name] = [Environment]::GetEnvironmentVariable($name, 'Process') }
$priorExitCode = $global:LASTEXITCODE
$script:passed = 0

function Assert-Equal($Actual, $Expected, [string]$Message) {
    if ($Actual -cne $Expected) { throw "$Message (expected '$Expected', received '$Actual')." }
}

# This function shadows the executable only in this test script's child scopes.
# The launcher's arguments and environment are recorded without starting a GUI.
function dotnet {
    [pscustomobject]@{ name = 'desktop'; dataDir = $env:NCADE_DATA_DIR; arguments = @($args) } |
        ConvertTo-Json -Compress | Add-Content -LiteralPath $env:NCADE_RUN_TEST_TRACE
    Set-Variable -Name LASTEXITCODE -Value ([int]$env:NCADE_RUN_TEST_DESKTOP_EXIT) -Scope 1
}

function Invoke-Scenario {
    param(
        [Parameter(Mandatory)][string]$Name,
        [hashtable]$Parameters = @{ NoBuild = $true },
        [AllowNull()][string]$ProcessDataDir = $null,
        [AllowNull()][string]$LocalJson = $null,
        [string]$ExpectedPath,
        [string[]]$ExpectedCalls = @('desktop'),
        [string]$ExpectedError,
        [int]$DesktopExit = 0,
        [int]$CliExit = 0,
        [switch]$BuildFails,
        [switch]$MissingCli
    )
    $fixture = Join-Path $testRoot $Name
    $scripts = Join-Path $fixture 'scripts'
    $binaryDirectory = Join-Path $fixture 'artifacts/bin'
    New-Item -ItemType Directory -Path $scripts, $binaryDirectory -Force | Out-Null
    Copy-Item -LiteralPath $launcherSource -Destination (Join-Path $scripts 'Run.ps1')
    Set-Content -LiteralPath (Join-Path $scripts 'Environment.ps1') -Value @'
$ErrorActionPreference = 'Stop'
$repoRoot = Split-Path $PSScriptRoot -Parent
'@
    Set-Content -LiteralPath (Join-Path $scripts 'Build.ps1') -Value @'
param([string]$Target)
[pscustomobject]@{ name = 'build'; dataDir = $env:NCADE_DATA_DIR; arguments = @($Target) } |
    ConvertTo-Json -Compress | Add-Content -LiteralPath $env:NCADE_RUN_TEST_TRACE
if ($env:NCADE_RUN_TEST_BUILD_FAIL -eq '1') { throw 'Synthetic build failure.' }
'@
    if (-not $MissingCli) { Copy-Item -LiteralPath $fakeCli -Destination (Join-Path $binaryDirectory 'ncade.exe') }
    if ($null -ne $LocalJson -and $LocalJson -ne '') { Set-Content -LiteralPath (Join-Path $fixture '.ncade.local.json') -Value $LocalJson }
    $env:NCADE_DATA_DIR = $ProcessDataDir
    $before = [Environment]::GetEnvironmentVariable('NCADE_DATA_DIR', 'Process')
    $env:NCADE_RUN_TEST_TRACE = Join-Path $fixture 'calls.jsonl'
    $env:NCADE_RUN_TEST_DESKTOP_EXIT = [string]$DesktopExit
    $env:NCADE_RUN_TEST_CLI_EXIT = [string]$CliExit
    $env:NCADE_RUN_TEST_BUILD_FAIL = if ($BuildFails) { '1' } else { '0' }
    $failure = $null
    Push-Location $fixture
    try {
        try { & (Join-Path $scripts 'Run.ps1') @Parameters *> $null }
        catch { $failure = $_.Exception.Message }
        Assert-Equal ([Environment]::GetEnvironmentVariable('NCADE_DATA_DIR', 'Process')) $before "$Name must restore the process data directory"
        if ($ExpectedError) {
            if ($failure -notlike "*$ExpectedError*") { throw "$Name expected '$ExpectedError', received '$failure'." }
        } elseif ($failure) { throw "$Name unexpectedly failed: $failure" }
        $events = @()
        if (Test-Path -LiteralPath $env:NCADE_RUN_TEST_TRACE) {
            $events = @(Get-Content -LiteralPath $env:NCADE_RUN_TEST_TRACE | ForEach-Object { $_ | ConvertFrom-Json })
        }
        Assert-Equal (($events | ForEach-Object { $_.name }) -join ',') ($ExpectedCalls -join ',') "$Name command dispatch"
        foreach ($event in $events) {
            if ($event.name -eq 'build') {
                Assert-Equal ($event.arguments -join '|') 'Desktop' "$Name builds only the desktop target"
                continue
            }
            $resolved = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($ExpectedPath)
            Assert-Equal $event.dataDir $resolved "$Name selected data directory"
            if ($event.name -eq 'cli') {
                Assert-Equal ($event.arguments -join '|') (@('--data-dir', $resolved, 'setup', '--if-needed') -join '|') "$Name CLI arguments"
            } else {
                Assert-Equal $event.arguments.Count 4 "$Name desktop argument count"
                Assert-Equal ($event.arguments[0, 1, 3] -join '|') 'run|--project|--no-build' "$Name desktop arguments"
                Assert-Equal ([IO.Path]::GetFullPath($event.arguments[2])) (Join-Path $fixture 'src/NostalgiaCade.Desktop') "$Name desktop project"
            }
        }
        $script:passed++
        Write-Output "PASS $Name"
    } finally { Pop-Location }
}

try {
    New-Item -ItemType Directory -Path $testRoot -Force | Out-Null
    $env:GOCACHE = Join-Path $repository '.cache/go-build'
    $env:GOMODCACHE = Join-Path $repository '.cache/go-mod'
    $env:GOTOOLCHAIN = 'auto'
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $env:CGO_ENABLED = '0'
    $fakeCli = Join-Path $testRoot 'fake-cli.exe'
    Push-Location $repository
    try {
        & go build -o $fakeCli (Join-Path $PSScriptRoot 'testdata/run-cli/main.go')
        if ($LASTEXITCODE) { throw 'Could not build the standard-library launcher CLI fixture.' }
    } finally { Pop-Location }

    $explicit = Join-Path $testRoot 'explicit cabinet'
    $processPath = Join-Path $testRoot 'process cabinet'
    $localPath = Join-Path $testRoot 'local cabinet'
    $localJson = @{ dataDir = $localPath } | ConvertTo-Json -Compress
    Invoke-Scenario -Name 'explicit-overrides-environment-and-invalid-json' -Parameters @{ NoBuild = $true; DataDir = $explicit } -ProcessDataDir $processPath -LocalJson '{broken' -ExpectedPath $explicit
    Invoke-Scenario -Name 'process-overrides-local-json' -ProcessDataDir $processPath -LocalJson $localJson -ExpectedPath $processPath
    Invoke-Scenario -Name 'local-preference' -LocalJson $localJson -ExpectedPath $localPath
    Invoke-Scenario -Name 'relative-path' -Parameters @{ NoBuild = $true; DataDir = './cabinet with spaces' } -ExpectedPath './cabinet with spaces'

    # Read the user's saved fallback without modifying the registry. The fake
    # commands only record this path; no directory at that location is touched.
    $savedUserPath = [Environment]::GetEnvironmentVariable('NCADE_DATA_DIR', 'User')
    $fallback = if ([string]::IsNullOrWhiteSpace($savedUserPath)) {
        Join-Path ([Environment]::GetFolderPath('LocalApplicationData')) 'NostalgiaCade'
    } else { $savedUserPath }
    Invoke-Scenario -Name 'saved-user-or-platform-default' -ExpectedPath $fallback
    Invoke-Scenario -Name 'normal-launch-needs-no-storage-cli' -MissingCli -LocalJson $localJson -ExpectedPath $localPath
    Invoke-Scenario -Name 'build-before-desktop' -Parameters @{ DataDir = $explicit } -ExpectedPath $explicit -ExpectedCalls @('build', 'desktop')
    Invoke-Scenario -Name 'storage-only' -Parameters @{ NoBuild = $true; SetupOnly = $true; DataDir = $explicit } -ProcessDataDir $processPath -ExpectedPath $explicit -ExpectedCalls @('cli')
    Invoke-Scenario -Name 'build-before-storage-only' -Parameters @{ SetupOnly = $true; DataDir = $explicit } -ExpectedPath $explicit -ExpectedCalls @('build', 'cli')
    Invoke-Scenario -Name 'storage-only-needs-cli' -Parameters @{ NoBuild = $true; SetupOnly = $true; DataDir = $explicit } -MissingCli -ExpectedCalls @() -ExpectedError 'CLI is missing'
    Invoke-Scenario -Name 'desktop-error-restores-environment' -Parameters @{ NoBuild = $true; DataDir = $explicit } -ProcessDataDir $processPath -ExpectedPath $explicit -DesktopExit 7 -ExpectedError 'Desktop exited with code 7'
    Invoke-Scenario -Name 'setup-error-restores-environment' -Parameters @{ NoBuild = $true; SetupOnly = $true; DataDir = $explicit } -ProcessDataDir $processPath -ExpectedPath $explicit -CliExit 9 -ExpectedCalls @('cli') -ExpectedError 'CLI exit code 9'
    Invoke-Scenario -Name 'build-error-restores-environment' -Parameters @{ DataDir = $explicit } -ProcessDataDir $processPath -BuildFails -ExpectedCalls @('build') -ExpectedError 'Synthetic build failure'

    foreach ($badJson in @('{broken', 'null', '[]', '[{"dataDir":"test"}]', '{"dataDir":42}', '{"dataDir":"  "}', '{"dataDir":"test","token":"synthetic"}')) {
        Invoke-Scenario -Name ('invalid-json-' + $script:passed) -LocalJson $badJson -ExpectedCalls @() -ExpectedError 'Invalid local launcher settings'
    }
    Invoke-Scenario -Name 'whitespace-explicit-path' -Parameters @{ NoBuild = $true; DataDir = ' ' } -ExpectedCalls @() -ExpectedError 'nonempty cabinet data directory'
    Write-Output "Launcher checks passed: $script:passed scenarios. All artifacts remain in $testRoot"
} finally {
    foreach ($name in $testEnvironment) { [Environment]::SetEnvironmentVariable($name, $priorEnvironment[$name], 'Process') }
    $global:LASTEXITCODE = $priorExitCode
}
