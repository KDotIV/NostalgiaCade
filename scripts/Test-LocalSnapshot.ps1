# Contract tests use synthetic bytes and fake Docker inspection responses only.
[CmdletBinding()]
param()
$ErrorActionPreference = 'Stop'
. "$PSScriptRoot/LocalSnapshot.Common.ps1"
$fixtureRoot = Join-Path $localSnapshotRepository ('.cache/snapshot-contract-tests/' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $fixtureRoot -Force | Out-Null
$script:snapshotChecks = 0
function Expect-SnapshotFailure([scriptblock]$Action, [string]$Message) {
    $errorText = ''
    try { $null = & $Action } catch { $errorText = $_.Exception.Message }
    if ($errorText -notlike "*$Message*") { throw "Expected '$Message', received '$errorText'." }
    $script:snapshotChecks++
}
function New-PackageFixture([string]$Name) {
    $directory = Join-Path $fixtureRoot $Name
    New-Item -ItemType Directory -Path $directory | Out-Null
    [IO.File]::WriteAllBytes((Join-Path $directory 'catalog.dump'), [Text.Encoding]::ASCII.GetBytes('PGDMPsynthetic-contract-data'))
    $manifest = Get-Content -LiteralPath (Join-Path $localSnapshotRepository 'build/local-snapshot.example.json') -Raw | ConvertFrom-Json -AsHashtable
    $manifest.dump.bytes = (Get-Item -LiteralPath (Join-Path $directory 'catalog.dump')).Length
    $manifest.dump.sha256 = (Get-FileHash -LiteralPath (Join-Path $directory 'catalog.dump') -Algorithm SHA256).Hash.ToLowerInvariant()
    $manifest | ConvertTo-Json -Depth 4 | Set-Content -LiteralPath (Join-Path $directory 'manifest.json')
    return $directory
}
$valid = New-PackageFixture 'valid'
$package = Read-LocalSnapshotPackage $valid
if ($package.Manifest.snapshotId -cne 'qa-catalog-2026-12-06') { throw 'Valid snapshot contract failed.' }
$script:snapshotChecks++
foreach ($scenario in @('checksum','traversal','downloads','version','extra-field','bad-time')) {
    $directory = New-PackageFixture $scenario
    $manifestPath = Join-Path $directory 'manifest.json'
    $manifest = Get-Content -LiteralPath $manifestPath -Raw | ConvertFrom-Json -AsHashtable
    $expected = switch ($scenario) {
        'checksum' { $manifest.dump.sha256 = 'f' * 64; 'checksum mismatch' }
        'traversal' { $manifest.dump.file = '../catalog.dump'; 'dump identity' }
        'downloads' { $manifest.downloadsDisabled = $false; 'downloadsDisabled=true' }
        'version' { $manifest.postgresMajor = 99; 'PostgreSQL major' }
        'extra-field' { $manifest['connectionString'] = 'synthetic'; 'manifest fields' }
        'bad-time' { $manifest.createdUtc = 'yesterday'; 'ISO UTC' }
    }
    $manifest | ConvertTo-Json -Depth 4 | Set-Content -LiteralPath $manifestPath
    Expect-SnapshotFailure { Read-LocalSnapshotPackage $directory } $expected
}
$extra = New-PackageFixture 'extra-file'
Set-Content -LiteralPath (Join-Path $extra 'ignored.txt') -Value 'synthetic'
Expect-SnapshotFailure { Read-LocalSnapshotPackage $extra } 'exactly manifest.json'
$missing = New-PackageFixture 'missing-dump'
Remove-Item -LiteralPath (Join-Path $missing 'catalog.dump')
Expect-SnapshotFailure { Read-LocalSnapshotPackage $missing } 'exactly manifest.json'
$badMagic = New-PackageFixture 'bad-magic'
[IO.File]::WriteAllBytes((Join-Path $badMagic 'catalog.dump'), [Text.Encoding]::ASCII.GetBytes('NOT A POSTGRES ARCHIVE'))
$manifestPath = Join-Path $badMagic 'manifest.json'
$manifest = Get-Content -LiteralPath $manifestPath -Raw | ConvertFrom-Json -AsHashtable
$manifest.dump.bytes = (Get-Item -LiteralPath (Join-Path $badMagic 'catalog.dump')).Length
$manifest.dump.sha256 = (Get-FileHash -LiteralPath (Join-Path $badMagic 'catalog.dump') -Algorithm SHA256).Hash.ToLowerInvariant()
$manifest | ConvertTo-Json -Depth 4 | Set-Content -LiteralPath $manifestPath
Expect-SnapshotFailure { Read-LocalSnapshotPackage $badMagic } 'custom archive format'
Expect-SnapshotFailure { Read-LocalSnapshotState (Join-Path $fixtureRoot 'state.json') } 'inside this checkout'

# State and ownership checks do not invoke Docker: inspect calls are substituted
# with exact synthetic responses. No SQL, database or real container is used.
$instance = [guid]::NewGuid().ToString('N')
$stateDirectory = Join-Path $localSnapshotCache $instance
New-Item -ItemType Directory -Path $stateDirectory -Force | Out-Null
Set-Content -LiteralPath (Join-Path $stateDirectory 'credentials.clixml') -Value 'synthetic-not-a-credential'
$statePath = Join-Path $stateDirectory 'state.json'
$stateData = [ordered]@{
    version = 1; instanceId = $instance; containerId = ('a' * 64); containerName = "ncade-local-snapshot-$instance"
    relayContainerId = ('d' * 64); relayContainerName = "ncade-local-snapshot-$instance-relay"
    networkId = ('b' * 64); networkName = "ncade-local-snapshot-$instance"; host = '127.0.0.1'; port = 40123
    database = 'ncade_snapshot'; username = 'ncade_snapshot'; credentialsFile = 'credentials.clixml'
    snapshotId = 'synthetic'; schemaVersion = 'synthetic-v1'; sourceCommit = ('c' * 40); postgresMajor = 16
    downloadsDisabled = $true; createdUtc = '2026-12-06T12:00:00Z'; status = 'ready'
}
$stateData | ConvertTo-Json | Set-Content -LiteralPath $statePath
$state = Read-LocalSnapshotState $statePath
$script:snapshotChecks++
$stateData.host = 'qa.example.invalid'
$stateData | ConvertTo-Json | Set-Content -LiteralPath $statePath
Expect-SnapshotFailure { Read-LocalSnapshotState $statePath } 'connection state'
$stateData.host = '127.0.0.1'
$stateData.credentialsFile = '../../elsewhere'
$stateData | ConvertTo-Json | Set-Content -LiteralPath $statePath
Expect-SnapshotFailure { Read-LocalSnapshotState $statePath } 'connection state'
function Invoke-LocalSnapshotDocker {
    param([string[]]$Arguments, [string]$Failure)
    if ($Arguments -contains '{{.Endpoints.docker.Host}}') { return 'npipe:////./pipe/dockerDesktopLinuxEngine' }
    if ($Arguments -contains '{{.Id}}|{{.Name}}|{{index .Config.Labels "com.ncade.local-snapshot"}}') {
        if ($Arguments[-1] -ceq $state.relayContainerId) { return "$($state.relayContainerId)|/$($state.relayContainerName)|$script:ownerLabel" }
        return "$($state.containerId)|/$($state.containerName)|$script:ownerLabel"
    }
    if ($Arguments -contains '{{.Id}}|{{.Name}}|{{index .Labels "com.ncade.local-snapshot"}}|{{.Internal}}') { return "$($state.networkId)|$($state.networkName)|$($state.instanceId)|true" }
    if ($Arguments -contains '{{.Id}}') { return ('e' * 64) }
    if ($Arguments -contains '{{json .NetworkSettings.Networks}}') {
        $memberships = @{ $state.networkName = @{ NetworkID = $state.networkId } }
        if ($Arguments[-1] -ceq $state.relayContainerId -or $script:dbExtraNetwork) { $memberships['bridge'] = @{ NetworkID = ('e' * 64) } }
        return ($memberships | ConvertTo-Json -Compress)
    }
    if ($Arguments -contains '{{json .HostConfig.PortBindings}}') {
        if ($Arguments[-1] -ceq $state.containerId) { return '{}' }
        return (@{ '5432/tcp' = @(@{ HostIp = $script:bindIP; HostPort = '' }) } | ConvertTo-Json -Compress -Depth 4)
    }
    if ($Arguments[3] -like '*"entrypoint"*') {
        return (@{
            entrypoint = @('/ncade-relay'); command = @('-target', $script:relayTarget, '-listen', ':5432'); user = '65534'; readOnly = $true; capDrop = @('ALL')
            mounts = @(@{ Type = 'bind'; Destination = '/ncade-relay'; RW = $false; Source = (Join-Path $stateDirectory 'ncade-snapshot-relay') })
        } | ConvertTo-Json -Compress -Depth 5)
    }
    if ($Arguments -contains '{{.State.Running}}') { return 'true' }
    if ($Arguments -contains '{{json .NetworkSettings.Ports}}') { return '{"5432/tcp":[{"HostIp":"127.0.0.1","HostPort":"40123"}]}' }
    throw 'Unexpected fake Docker invocation.'
}
$script:ownerLabel = $state.instanceId
$script:relayTarget = "$($state.containerName):5432"
$script:bindIP = '127.0.0.1'
$script:dbExtraNetwork = $false
$priorDockerHost = $env:DOCKER_HOST
$priorDockerContext = $env:DOCKER_CONTEXT
try {
    $env:DOCKER_HOST = $null; $env:DOCKER_CONTEXT = $null
    Assert-LocalSnapshotResources $state
    $script:snapshotChecks++
    $script:ownerLabel = 'unrelated'
    Expect-SnapshotFailure { Assert-LocalSnapshotResources $state } 'ownership mismatch'
    $script:ownerLabel = $state.instanceId
    $script:dbExtraNetwork = $true
    Expect-SnapshotFailure { Assert-LocalSnapshotResources $state } 'unexpected network membership'
    $script:dbExtraNetwork = $false
    $script:relayTarget = 'external.example.invalid:5432'
    Expect-SnapshotFailure { Assert-LocalSnapshotResources $state } 'fixed target'
    $script:relayTarget = "$($state.containerName):5432"
    $script:bindIP = '0.0.0.0'
    Expect-SnapshotFailure { Assert-LocalSnapshotResources $state } 'published ports'
    $script:bindIP = '127.0.0.1'
    $env:DOCKER_HOST = 'tcp://remote.example.invalid:2376'
    Expect-SnapshotFailure { Assert-LocalDockerContext } 'remote DOCKER_HOST'
} finally { $env:DOCKER_HOST = $priorDockerHost; $env:DOCKER_CONTEXT = $priorDockerContext }
Write-Output "Local snapshot contract checks passed: $script:snapshotChecks. No Docker workload was started."
