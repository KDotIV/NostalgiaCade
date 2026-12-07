[CmdletBinding()]
param([Parameter(Mandatory)][string]$PackageDirectory)
$ErrorActionPreference = 'Stop'
if (-not $IsWindows) { throw 'Local snapshot credential storage requires PowerShell 7 on Windows.' }
. "$PSScriptRoot/LocalSnapshot.Common.ps1"

# Validate the entire package before creating containers, volumes or state.
$package = Read-LocalSnapshotPackage $PackageDirectory
Assert-LocalDockerContext
$engine = Invoke-LocalSnapshotDocker -Arguments @('info','--format','{{.OSType}}') -Failure 'Docker Desktop must be running with the Linux engine.'
if ($engine -cne 'linux') { throw 'Local snapshots require Docker Linux containers.' }
$instance = [guid]::NewGuid().ToString('N')
$name = "ncade-local-snapshot-$instance"
$directory = Join-Path $localSnapshotCache $instance
Assert-SnapshotPlainPath $directory
New-Item -ItemType Directory -Path $directory -Force | Out-Null
$statePath = Join-Path $directory 'state.json'
$containerId = $null
$relayContainerId = $null
$relayName = "$name-relay"
$relayPath = Join-Path $directory 'ncade-snapshot-relay'
$networkId = $null
$stagedDump = Join-Path $directory 'catalog.dump'
$dumpLock = $null
$restorePassword = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32)).ToLowerInvariant()
$runtimePassword = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32)).ToLowerInvariant()
$image = "postgres:$($package.Manifest.postgresMajor)-bookworm"
$ready = $false
try {
    # Freeze a verified private staging copy before Docker sees the archive.
    # A concurrent change to the input package must not bypass its checksum.
    $source = [IO.File]::Open($package.DumpPath, [IO.FileMode]::Open, [IO.FileAccess]::Read, [IO.FileShare]::Read)
    try {
        $destination = [IO.File]::Open($stagedDump, [IO.FileMode]::CreateNew, [IO.FileAccess]::Write, [IO.FileShare]::None)
        try { $source.CopyTo($destination) } finally { $destination.Dispose() }
    } finally { $source.Dispose() }
    $dumpLock = [IO.File]::Open($stagedDump, [IO.FileMode]::Open, [IO.FileAccess]::Read, [IO.FileShare]::Read)
    if ($dumpLock.Length -ne $package.Manifest.dump.bytes -or (Get-FileHash -LiteralPath $stagedDump -Algorithm SHA256).Hash.ToLowerInvariant() -cne $package.Manifest.dump.sha256) { throw 'Snapshot package changed before restore.' }
    Build-LocalSnapshotRelay $relayPath
    # Pulling a versioned official image is the only external access performed by
    # this script. SQL restore runs on a newly created internal-only network.
    $null = Invoke-LocalSnapshotDocker -Arguments @('pull',$image) -Failure 'Could not obtain the versioned PostgreSQL Docker image.' -TimeoutSeconds 300
    $networkId = Invoke-LocalSnapshotDocker -Arguments @('network','create','--internal','--label',"$localSnapshotLabel=$instance",$name) -Failure 'Could not create the isolated snapshot network.'
    if ($networkId -cnotmatch '^[0-9a-f]{64}$') { throw 'Docker returned an unexpected network identity.' }
    $containerId = Invoke-LocalSnapshotDocker -Arguments @(
        'create','--name',$name,'--label',"$localSnapshotLabel=$instance",'--network',$networkId,
        '--memory','1g','--cpus','2','--pids-limit','256',
        '--mount','type=volume,target=/var/lib/postgresql',
        '--env','PGDATA=/var/lib/postgresql/ncade-data','--env','POSTGRES_DB=ncade_snapshot',
        '--env','POSTGRES_USER=ncade_restore','--env','POSTGRES_PASSWORD',$image
    ) -Environment @{ POSTGRES_PASSWORD = $restorePassword } -Failure 'Could not create the disposable snapshot database.'
    if ($containerId -cnotmatch '^[0-9a-f]{64}$') { throw 'Docker returned an unexpected container identity.' }
    $null = Invoke-LocalSnapshotDocker -Arguments @('start',$containerId) -Failure 'Could not start the snapshot database.'
    $databaseReady = $false
    for ($attempt = 0; $attempt -lt 60; $attempt++) {
        try {
            $null = Invoke-LocalSnapshotDocker -Arguments @('exec',$containerId,'pg_isready','-U','ncade_restore','-d','ncade_snapshot') -Failure 'Snapshot database is initializing.' -TimeoutSeconds 5
            $databaseReady = $true
            break
        } catch { Start-Sleep -Milliseconds 500 }
    }
    if (-not $databaseReady) { throw 'Snapshot database did not become ready.' }
    $null = Invoke-LocalSnapshotDocker -Arguments @('cp',$stagedDump,"${containerId}:/tmp/catalog.dump") -Failure 'Could not copy the verified snapshot to its disposable container.'
    $null = Invoke-LocalSnapshotDocker -Arguments @('exec',$containerId,'pg_restore','--username=ncade_restore','--dbname=ncade_snapshot','--no-owner','--no-acl','--exit-on-error','--single-transaction','/tmp/catalog.dump') -Failure 'Snapshot restore failed. Check that the trusted archive matches its declared PostgreSQL version and catalog schema.' -TimeoutSeconds 300
    # This is a local role created after restoration. No QA roles or passwords
    # are imported, and the API receives SELECT access only.
    $roleSql = @"
CREATE ROLE ncade_snapshot LOGIN PASSWORD '$runtimePassword' NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION;
REVOKE ALL ON DATABASE ncade_snapshot FROM PUBLIC;
GRANT CONNECT ON DATABASE ncade_snapshot TO ncade_snapshot;
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
GRANT USAGE ON SCHEMA catalog TO ncade_snapshot;
GRANT SELECT ON ALL TABLES IN SCHEMA catalog TO ncade_snapshot;
ALTER ROLE ncade_snapshot SET default_transaction_read_only = on;
"@
    $null = Invoke-LocalSnapshotDocker -Arguments @('exec','-i',$containerId,'psql','-X','--username=ncade_restore','--dbname=ncade_snapshot','--set=ON_ERROR_STOP=1') -InputText $roleSql -Failure 'Could not provision the local read-only catalog role.'
    $null = Invoke-LocalSnapshotDocker -Arguments @('exec',$containerId,'rm','--','/tmp/catalog.dump') -Failure 'Could not remove the temporary in-container archive.'
    # Docker does not publish ports for internal-only containers. The trusted
    # relay has one fixed target and bridges host loopback to the isolated DB;
    # the database itself never joins an externally routed network.
    if ($relayPath.Contains(',')) { throw 'Snapshot relay paths containing commas are unsupported by Docker mount syntax.' }
    $relayContainerId = Invoke-LocalSnapshotDocker -Arguments @(
        'create','--name',$relayName,'--label',"$localSnapshotLabel=$instance",'--network','bridge',
        '--publish','127.0.0.1::5432','--memory','64m','--cpus','1','--pids-limit','64',
        '--read-only','--cap-drop','ALL','--user','65534','--security-opt','no-new-privileges',
        '--mount',"type=bind,source=$relayPath,target=/ncade-relay,readonly",
        '--entrypoint','/ncade-relay',$image,'-target',"${name}:5432",'-listen',':5432'
    ) -Failure 'Could not create the restricted fixed-target database relay.'
    if ($relayContainerId -cnotmatch '^[0-9a-f]{64}$') { throw 'Docker returned an unexpected relay identity.' }
    $null = Invoke-LocalSnapshotDocker -Arguments @('network','connect',$networkId,$relayContainerId) -Failure 'Could not attach the fixed-target relay to its database network.'
    $null = Invoke-LocalSnapshotDocker -Arguments @('start',$relayContainerId) -Failure 'Could not start the fixed-target snapshot relay.'
    $published = Invoke-LocalSnapshotDocker -Arguments @('inspect','--format','{{json .NetworkSettings.Ports}}',$relayContainerId) -Failure 'Could not discover the local database relay port.' | ConvertFrom-Json -AsHashtable
    if (@($published['5432/tcp']).Count -ne 1 -or $published['5432/tcp'][0].HostIp -cne '127.0.0.1') { throw 'Docker did not assign a loopback-only snapshot relay port.' }
    $port = [int]$published['5432/tcp'][0].HostPort
    [pscustomobject]@{ DatabasePassword = (ConvertTo-SecureString $runtimePassword -AsPlainText -Force) } | Export-Clixml -LiteralPath (Join-Path $directory 'credentials.clixml')
    [ordered]@{
        version = 1; instanceId = $instance; containerId = $containerId; containerName = $name
        relayContainerId = $relayContainerId; relayContainerName = $relayName
        networkId = $networkId; networkName = $name; host = '127.0.0.1'; port = $port
        database = 'ncade_snapshot'; username = 'ncade_snapshot'; credentialsFile = 'credentials.clixml'
        snapshotId = $package.Manifest.snapshotId; schemaVersion = $package.Manifest.schemaVersion
        sourceCommit = $package.Manifest.sourceCommit; postgresMajor = $package.Manifest.postgresMajor
        downloadsDisabled = $true; createdUtc = [DateTimeOffset]::UtcNow.ToString('o'); status = 'ready'
    } | ConvertTo-Json | Set-Content -LiteralPath $statePath -Encoding utf8
    $state = Read-LocalSnapshotState $statePath
    Assert-LocalSnapshotResources $state
    $ready = $true
    [pscustomobject]@{ StatePath = $statePath }
} finally {
    if ($null -ne $dumpLock) { $dumpLock.Dispose() }
    if (Test-Path -LiteralPath $stagedDump -PathType Leaf) { Remove-Item -LiteralPath $stagedDump }
    $restorePassword = $null; $runtimePassword = $null; $roleSql = $null
    if (-not $ready) {
        # Only exact IDs created by this invocation are eligible for rollback.
        # Recheck labels even here; never use a broad name/volume prune.
        foreach ($failedContainer in @($relayContainerId,$containerId)) { if ($failedContainer -cmatch '^[0-9a-f]{64}$') {
            try {
                $identity = Invoke-LocalSnapshotDocker -Arguments @('inspect','--format','{{index .Config.Labels "com.ncade.local-snapshot"}}',$failedContainer) -Failure 'Could not inspect failed snapshot container.'
                if ($identity -ceq $instance) { $null = Invoke-LocalSnapshotDocker -Arguments @('rm','--force','--volumes',$failedContainer) -Failure 'Could not clean up failed snapshot container.' }
            } catch { Write-Warning 'A failed snapshot container may remain; inspect only the instance identified by this setup directory.' }
        } }
        if ($networkId -cmatch '^[0-9a-f]{64}$') {
            try {
                $identity = Invoke-LocalSnapshotDocker -Arguments @('network','inspect','--format','{{index .Labels "com.ncade.local-snapshot"}}',$networkId) -Failure 'Could not inspect failed snapshot network.'
                if ($identity -ceq $instance) { $null = Invoke-LocalSnapshotDocker -Arguments @('network','rm',$networkId) -Failure 'Could not clean up failed snapshot network.' }
            } catch { Write-Warning 'A failed snapshot network may remain; inspect only the instance identified by this setup directory.' }
        }
    }
}
