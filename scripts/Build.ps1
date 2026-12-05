param([ValidateSet('Debug','Release')][string]$Configuration = 'Debug')
. "$PSScriptRoot/Environment.ps1"
Push-Location $repoRoot
try {
    & "$PSScriptRoot/Private-Migrations.ps1" -Action Check
    # Windows cannot replace running executables. Fail before compiling instead
    # of waiting through MSBuild copy retries or terminating active cabinet work.
    $buildOutputs = @(
        ([IO.Path]::GetFullPath((Join-Path $repoRoot 'artifacts/bin')) + [IO.Path]::DirectorySeparatorChar)
        ([IO.Path]::GetFullPath((Join-Path $repoRoot "src/NostalgiaCade.Desktop/bin/$Configuration")) + [IO.Path]::DirectorySeparatorChar)
    )
    $lockedProcesses = @(Get-Process -Name ncade-core,ncade,ncade-api,ncade-catalog,ncade-pilot,ncade-migrate,NostalgiaCade.Desktop -ErrorAction SilentlyContinue | Where-Object {
        $candidatePath = $_.Path
        $candidatePath -and ($buildOutputs | Where-Object { $candidatePath.StartsWith($_, [StringComparison]::OrdinalIgnoreCase) })
    })
    if ($lockedProcesses.Count) {
        $details = ($lockedProcesses | ForEach-Object { "$($_.ProcessName) (PID $($_.Id))" }) -join ', '
        throw "Build output is in use by $details. Close NCade/admin windows and finish active games or operations. For an idle leftover core, run artifacts/bin/ncade.exe --data-dir <cabinet-state-directory> shutdown, then rebuild."
    }
    New-Item -ItemType Directory -Force -Path artifacts/bin | Out-Null
    go build -trimpath -o artifacts/bin/ncade-core.exe ./cmd/ncade-core
    if ($LASTEXITCODE) { throw 'Go core build failed.' }
    go build -trimpath -o artifacts/bin/ncade.exe ./cmd/ncade
    if ($LASTEXITCODE) { throw 'Operator CLI build failed.' }
    go build -trimpath -o artifacts/bin/ncade-migrate.exe ./cmd/ncade-migrate
    if ($LASTEXITCODE) { throw 'Migration tool build failed.' }
    go build -trimpath -o artifacts/bin/ncade-catalog.exe ./cmd/ncade-catalog
    if ($LASTEXITCODE) { throw 'Catalog admin tool build failed.' }
    go build -trimpath -o artifacts/bin/ncade-api.exe ./cmd/ncade-api
    if ($LASTEXITCODE) { throw 'Catalog API build failed.' }
    go build -trimpath -o artifacts/bin/ncade-pilot.exe ./cmd/ncade-pilot
    if ($LASTEXITCODE) { throw 'Pilot E2E operator tool build failed.' }
    dotnet build NostalgiaCade.slnx -c $Configuration
    if ($LASTEXITCODE) { throw '.NET build failed.' }
} finally { Pop-Location }
