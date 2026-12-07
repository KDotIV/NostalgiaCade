# Opt-in real Docker test. All SQL/data below are synthetic and disposable.
[CmdletBinding()]
param([switch]$NoBuild)
$ErrorActionPreference = 'Stop'
if (-not $IsWindows) { throw 'Snapshot integration checks require PowerShell 7 on Windows.' }
. "$PSScriptRoot/LocalSnapshot.Common.ps1"
Assert-LocalDockerContext
if (-not $NoBuild) { & "$PSScriptRoot/Build.ps1" -Target Api }
$testId = [guid]::NewGuid().ToString('N')
$fixtureName = "ncade-snapshot-fixture-$testId"
$testDirectory = Join-Path $localSnapshotRepository ".cache/snapshot-tests/$testId"
$packageDirectory = Join-Path $testDirectory 'package'
New-Item -ItemType Directory -Path $packageDirectory -Force | Out-Null
$fixtureId = $null
$restored = $null
try {
    $null = Invoke-LocalSnapshotDocker -Arguments @('pull','postgres:16-bookworm') -Failure 'Cannot obtain the PostgreSQL integration-test image.' -TimeoutSeconds 300
    # No network or published port; SQL enters through docker exec's stdin.
    $fixtureId = Invoke-LocalSnapshotDocker -Arguments @(
        'run','--detach','--name',$fixtureName,'--label',"com.ncade.snapshot-fixture=$testId",'--network','none',
        '--mount','type=tmpfs,destination=/var/lib/postgresql/data',
        '--env','POSTGRES_HOST_AUTH_METHOD=trust','--env','POSTGRES_USER=fixture','--env','POSTGRES_DB=fixture','postgres:16-bookworm'
    ) -Failure 'Cannot create the disposable synthetic source database.'
    if ($fixtureId -cnotmatch '^[0-9a-f]{64}$') { throw 'Unexpected synthetic container identity.' }
    $ready = $false
    for ($attempt = 0; $attempt -lt 60; $attempt++) {
        try {
            $null = Invoke-LocalSnapshotDocker -Arguments @('exec',$fixtureId,'pg_isready','-U','fixture','-d','fixture') -Failure 'Synthetic database is initializing.' -TimeoutSeconds 5
            $ready = $true
            break
        } catch { Start-Sleep -Milliseconds 500 }
    }
    if (-not $ready) { throw 'Synthetic source database did not become ready.' }
    $sql = Get-Content -LiteralPath (Join-Path $PSScriptRoot 'testdata/snapshots/catalog.sql') -Raw
    $null = Invoke-LocalSnapshotDocker -Arguments @('exec','-i',$fixtureId,'psql','-X','-U','fixture','-d','fixture','-v','ON_ERROR_STOP=1') -InputText $sql -Failure 'Synthetic catalog creation failed.'
    $null = Invoke-LocalSnapshotDocker -Arguments @('exec',$fixtureId,'pg_dump','-U','fixture','-d','fixture','-Fc','-f','/tmp/catalog.dump') -Failure 'Synthetic dump generation failed.'
    $dump = Join-Path $packageDirectory 'catalog.dump'
    $null = Invoke-LocalSnapshotDocker -Arguments @('cp',"${fixtureId}:/tmp/catalog.dump",$dump) -Failure 'Synthetic dump copy failed.'
    [ordered]@{
        version = 1; snapshotId = 'synthetic-catalog'; postgresMajor = 16
        sourceCommit = ('0' * 40); schemaVersion = 'synthetic-api-contract-v1'
        createdUtc = [DateTime]::UtcNow.ToString('o'); sanitizationVersion = 'synthetic-no-qa-v1'
        downloadsDisabled = $true
        dump = @{ file = 'catalog.dump'; bytes = (Get-Item -LiteralPath $dump).Length; sha256 = (Get-FileHash -LiteralPath $dump -Algorithm SHA256).Hash.ToLowerInvariant() }
    } | ConvertTo-Json -Depth 4 | Set-Content -LiteralPath (Join-Path $packageDirectory 'manifest.json') -Encoding utf8

    $restored = & "$PSScriptRoot/Start-LocalSnapshot.ps1" -PackageDirectory $packageDirectory
    $state = Read-LocalSnapshotState -StatePath $restored.StatePath
    Assert-LocalSnapshotResources -State $state
    $count = Invoke-LocalSnapshotDocker -Arguments @('exec',$state.containerId,'psql','-X','-U','ncade_snapshot','-d','ncade_snapshot','-Atc','SELECT count(*) FROM catalog.genres') -Failure 'Cannot read restored synthetic data.'
    if ($count -cne '1') { throw 'Restored synthetic row count differs.' }
    $writeRejected = $false
    try {
        $null = Invoke-LocalSnapshotDocker -Arguments @('exec',$state.containerId,'psql','-X','-U','ncade_snapshot','-d','ncade_snapshot','-v','ON_ERROR_STOP=1','-c',"DELETE FROM catalog.genres WHERE id='synthetic'") -Failure 'Read-only snapshot rejected writes.'
    } catch { $writeRejected = $_.Exception.Message -eq 'Read-only snapshot rejected writes.' }
    if (-not $writeRejected) { throw 'Snapshot API role unexpectedly allowed writes.' }
    & "$PSScriptRoot/Run-LocalSnapshotApi.ps1" -StatePath $restored.StatePath -NoBuild -CheckOnly
    & "$PSScriptRoot/Stop-LocalSnapshot.ps1" -StatePath $restored.StatePath
    $restored = $null
    Write-Output 'Snapshot integration passed: custom dump restore, metadata API, read-only role, isolated resources and owned teardown. No private migrations or QA access used.'
} finally {
    if ($null -ne $restored) { & "$PSScriptRoot/Stop-LocalSnapshot.ps1" -StatePath $restored.StatePath }
    if ($fixtureId -cmatch '^[0-9a-f]{64}$') {
        $label = Invoke-LocalSnapshotDocker -Arguments @('inspect','--format','{{index .Config.Labels "com.ncade.snapshot-fixture"}}',$fixtureId) -Failure 'Could not verify synthetic container ownership for cleanup.'
        if ($label -cne $testId) { throw 'Synthetic container ownership mismatch; preserving the container.' }
        $null = Invoke-LocalSnapshotDocker -Arguments @('rm','--force','--volumes',$fixtureId) -Failure 'Could not remove the owned synthetic source container.'
    }
}
