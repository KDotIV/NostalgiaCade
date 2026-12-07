[CmdletBinding()]
param(
    [ValidateSet('Debug','Release')][string]$Configuration = 'Debug',
    [ValidateSet('Desktop','Api','Admin','All')][string]$Target = 'All'
)
. "$PSScriptRoot/Environment.ps1"
Push-Location $repoRoot
try {
    $includeDesktop = $Target -in @('Desktop', 'All')
    $goBinaries = switch ($Target) {
        'Desktop' { @('ncade-core', 'ncade') }
        'Api' { @('ncade-api') }
        'Admin' { @('ncade-migrate', 'ncade-catalog', 'ncade-pilot') }
        'All' { @('ncade-core', 'ncade', 'ncade-migrate', 'ncade-catalog', 'ncade-api', 'ncade-pilot') }
    }
    if ($Target -eq 'Desktop') {
        & "$PSScriptRoot/Migration-Feed.ps1" -Action Restore -Dialect sqlite
        & "$PSScriptRoot/Private-Migrations.ps1" -Action Check -Dialect sqlite
    } elseif ($Target -ne 'Api') {
        & "$PSScriptRoot/Migration-Feed.ps1" -Action Restore -Dialect all
        & "$PSScriptRoot/Private-Migrations.ps1" -Action Check -Dialect all
    }

    # Check only outputs selected for this build. API work must not require
    # stopping a desktop or importing its schema assets.
    $buildOutputs = @(([IO.Path]::GetFullPath((Join-Path $repoRoot 'artifacts/bin')) + [IO.Path]::DirectorySeparatorChar))
    $processNames = @($goBinaries)
    if ($includeDesktop) {
        $buildOutputs += ([IO.Path]::GetFullPath((Join-Path $repoRoot "src/NostalgiaCade.Desktop/bin/$Configuration")) + [IO.Path]::DirectorySeparatorChar)
        $processNames += 'NostalgiaCade.Desktop'
    }
    $lockedProcesses = @(Get-Process -Name $processNames -ErrorAction SilentlyContinue | Where-Object {
        $candidatePath = $_.Path
        $candidatePath -and ($buildOutputs | Where-Object { $candidatePath.StartsWith($_, [StringComparison]::OrdinalIgnoreCase) })
    })
    if ($lockedProcesses.Count) {
        $details = ($lockedProcesses | ForEach-Object { "$($_.ProcessName) (PID $($_.Id))" }) -join ', '
        throw "Build output is in use by $details. Close NCade/admin windows and finish active games or operations. For an idle leftover core, run artifacts/bin/ncade.exe --data-dir <cabinet-state-directory> shutdown, then rebuild."
    }
    New-Item -ItemType Directory -Force -Path artifacts/bin | Out-Null
    foreach ($binary in $goBinaries) {
        $goArguments = @('build', '-trimpath')
        if ($binary -in @('ncade-core', 'ncade')) {
            # Cabinet releases contain SQLite assets only, even when this
            # checkout also has the private PostgreSQL administration bundle.
            $goArguments += @('-tags', 'ncade_desktop')
        }
        $goArguments += @('-o', "artifacts/bin/$binary.exe", "./cmd/$binary")
        & go @goArguments
        if ($LASTEXITCODE) { throw "Go build failed for $binary." }
    }
    if ($includeDesktop) {
        dotnet build NostalgiaCade.slnx -c $Configuration
        if ($LASTEXITCODE) { throw '.NET build failed.' }
    }
} finally { Pop-Location }
