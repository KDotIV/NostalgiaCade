[CmdletBinding()]
param(
    [ValidateNotNullOrEmpty()][string]$DataDir,
    [switch]$NoBuild,
    [switch]$SetupOnly
)

. "$PSScriptRoot/Environment.ps1"
$priorDataDir = $env:NCADE_DATA_DIR
try {
    # This preference belongs only to the local launcher. Build, deployment,
    # catalog tools and distributed clients retain their existing configuration.
    $source = '-DataDir'
    if (-not $PSBoundParameters.ContainsKey('DataDir')) {
        if (-not [string]::IsNullOrWhiteSpace($priorDataDir)) {
            $DataDir = $priorDataDir
            $source = 'NCADE_DATA_DIR'
        } else {
            $localSettingsPath = Join-Path $repoRoot '.ncade.local.json'
            if (Test-Path -LiteralPath $localSettingsPath) {
                try {
                    $settings = Get-Content -LiteralPath $localSettingsPath -Raw | ConvertFrom-Json -NoEnumerate -ErrorAction Stop
                    $keys = @($settings.PSObject.Properties.Name)
                    if ($settings -isnot [pscustomobject] -or $keys.Count -ne 1 -or $keys[0] -ne 'dataDir' -or $settings.dataDir -isnot [string] -or [string]::IsNullOrWhiteSpace($settings.dataDir)) {
                        throw 'Expected a JSON object containing only a nonempty dataDir string.'
                    }
                } catch {
                    throw "Invalid local launcher settings at $localSettingsPath. Use examples/run.local.example.json or specify -DataDir explicitly."
                }
                $DataDir = $settings.dataDir
                $source = '.ncade.local.json'
            } else {
                $savedDataDir = [Environment]::GetEnvironmentVariable('NCADE_DATA_DIR', 'User')
                if ([string]::IsNullOrWhiteSpace($savedDataDir)) {
                    $DataDir = Join-Path ([Environment]::GetFolderPath('LocalApplicationData')) 'NostalgiaCade'
                    $source = 'default'
                } else {
                    $DataDir = $savedDataDir
                    $source = 'saved user NCADE_DATA_DIR'
                }
            }
        }
    }
    if ([string]::IsNullOrWhiteSpace($DataDir)) { throw 'Choose a nonempty cabinet data directory.' }
    # Resolve once: the desktop and its onboarding CLI must use the same database,
    # including when the caller supplies a relative path.
    $DataDir = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($DataDir)
    Write-Host "Local cabinet data: $DataDir ($source)"
    if (-not $NoBuild) { & "$PSScriptRoot/Build.ps1" -Target Desktop }

    $env:NCADE_DATA_DIR = $DataDir
    if ($SetupOnly) {
        $cli = Join-Path $repoRoot 'artifacts/bin/ncade.exe'
        if (-not (Test-Path -LiteralPath $cli -PathType Leaf)) { throw 'The local CLI is missing. Run scripts/Build.ps1 -Target Desktop or omit -NoBuild.' }
        # Explicit storage-only diagnostics retain the interactive guide and its
        # native error output. Normal startup belongs to desktop admin --onboard.
        & $cli --data-dir $DataDir setup --if-needed
        $setupExit = $LASTEXITCODE
        if ($setupExit) {
            throw "Storage setup did not complete for '$DataDir' (CLI exit code $setupExit). See the CLI message above. Use -DataDir to select an existing cabinet. Core log (if created): $(Join-Path $DataDir 'core.log')."
        }
        Write-Host "Storage ready: $DataDir"
        return
    }
    # The desktop opens its bundled onboarding terminal for empty/unconfigured
    # cabinets. Do not put a second storage gate in front of that workflow.
    dotnet run --project "$repoRoot/src/NostalgiaCade.Desktop" --no-build
    if ($LASTEXITCODE) { throw "Desktop exited with code $LASTEXITCODE for '$DataDir'." }
} finally {
    # Do not persist a machine/user-wide path or alter Azure catalog credentials.
    $env:NCADE_DATA_DIR = $priorDataDir
}
