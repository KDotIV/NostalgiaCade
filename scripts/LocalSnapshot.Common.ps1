# Helpers shared by local snapshot setup, API launch and teardown. No remote
# connection strings or credentials are read from the user's environment.
$localSnapshotRepository = Split-Path $PSScriptRoot -Parent
$localSnapshotCache = [IO.Path]::GetFullPath((Join-Path $localSnapshotRepository '.cache/local-snapshots'))
$localSnapshotLabel = 'com.ncade.local-snapshot'

function Assert-SnapshotPlainPath([string]$Path) {
    $candidate = [IO.Path]::GetFullPath($Path)
    while ($candidate) {
        if (Test-Path -LiteralPath $candidate) {
            $item = Get-Item -LiteralPath $candidate -Force
            if ($item.Attributes -band [IO.FileAttributes]::ReparsePoint) { throw 'Snapshot paths must not traverse links or junctions.' }
        }
        $parent = [IO.Path]::GetDirectoryName($candidate)
        if ($parent -eq $candidate) { break }
        $candidate = $parent
    }
}

function Assert-SnapshotKeys($Object, [string[]]$Keys, [string]$Description) {
    if ($Object -isnot [Collections.IDictionary] -or $Object.Count -ne $Keys.Count) { throw "Invalid $Description fields." }
    foreach ($key in $Keys) { if (-not $Object.Contains($key)) { throw "Invalid $Description fields." } }
}

function Invoke-LocalSnapshotDocker {
    param(
        [Parameter(Mandatory)][string[]]$Arguments,
        [Parameter(Mandatory)][string]$Failure,
        [string]$InputText,
        [hashtable]$Environment = @{},
        [int]$TimeoutSeconds = 120
    )
    # Docker Desktop may expose both docker.exe and an extensionless shim.
    # ProcessStartInfo needs one executable path, never an array joined to text.
    $commandName = if ($IsWindows) { 'docker.exe' } else { 'docker' }
    $command = Get-Command $commandName -CommandType Application -ErrorAction Stop | Select-Object -First 1
    $start = [Diagnostics.ProcessStartInfo]::new($command.Source)
    $start.UseShellExecute = $false
    $start.CreateNoWindow = $true
    $start.RedirectStandardOutput = $true
    $start.RedirectStandardError = $true
    $start.RedirectStandardInput = $true
    foreach ($argument in $Arguments) { $start.ArgumentList.Add($argument) }
    foreach ($key in @($start.Environment.Keys)) {
        if ($key -like 'NCADE_*' -or $key -in @('PGPASSWORD','PGPASSFILE','PGSERVICE','PGSERVICEFILE','PGHOST','PGDATABASE','PGUSER','AZURE_DEVOPS_EXT_PAT','SYSTEM_ACCESSTOKEN')) { [void]$start.Environment.Remove($key) }
    }
    foreach ($key in $Environment.Keys) { $start.Environment[$key] = $Environment[$key] }
    $process = [Diagnostics.Process]::new()
    $process.StartInfo = $start
    try {
        if (-not $process.Start()) { throw $Failure }
        $stdout = $process.StandardOutput.ReadToEndAsync()
        $stderr = $process.StandardError.ReadToEndAsync()
        if ($InputText) { $process.StandardInput.Write($InputText) }
        $process.StandardInput.Close()
        if (-not $process.WaitForExit($TimeoutSeconds * 1000)) {
            $process.Kill($true)
            $process.WaitForExit()
            throw "$Failure (Docker command timed out.)"
        }
        $output = $stdout.GetAwaiter().GetResult()
        # Restore failures can contain SQL or data. Never print Docker stderr.
        $null = $stderr.GetAwaiter().GetResult()
        if ($process.ExitCode -ne 0) { throw $Failure }
        return $output.Trim()
    } finally { $start.Environment.Clear(); $process.Dispose() }
}

function Assert-LocalDockerContext {
    # Context inspection is client-side. Reject remote endpoints before any
    # image/container/database operation can reach a daemon.
    $explicitHost = [Environment]::GetEnvironmentVariable('DOCKER_HOST', 'Process')
    $explicitContext = [Environment]::GetEnvironmentVariable('DOCKER_CONTEXT', 'Process')
    $localPipe = '^npipe:////\./pipe/[A-Za-z0-9_.-]+$'
    if ($explicitHost -and $explicitHost -cnotmatch $localPipe) { throw 'Snapshot tools require a local Docker Desktop named-pipe endpoint; remote DOCKER_HOST is rejected.' }
    if ($explicitHost -and -not $explicitContext) { return }
    $endpoint = Invoke-LocalSnapshotDocker -Arguments @('context','inspect','--format','{{.Endpoints.docker.Host}}') -Failure 'Cannot determine the active Docker context.'
    if ($endpoint -cnotmatch $localPipe) { throw 'Snapshot tools require a local Docker Desktop named-pipe context; SSH/TCP/remote endpoints are rejected.' }
}

function Build-LocalSnapshotRelay([string]$Destination) {
    $go = Get-Command go.exe -CommandType Application -ErrorAction Stop | Select-Object -First 1
    $start = [Diagnostics.ProcessStartInfo]::new($go.Source)
    $start.UseShellExecute = $false; $start.CreateNoWindow = $true
    $start.RedirectStandardOutput = $true; $start.RedirectStandardError = $true
    $start.WorkingDirectory = $localSnapshotRepository
    foreach ($argument in @('build','-mod=readonly','-trimpath','-o',$Destination,'./cmd/ncade-snapshot-relay')) { $start.ArgumentList.Add($argument) }
    foreach ($key in @($start.Environment.Keys)) { if ($key -like 'NCADE_*' -or $key -like 'PG*' -or $key -in @('AZURE_DEVOPS_EXT_PAT','SYSTEM_ACCESSTOKEN')) { [void]$start.Environment.Remove($key) } }
    $start.Environment['GOOS'] = 'linux'; $start.Environment['GOARCH'] = 'amd64'; $start.Environment['CGO_ENABLED'] = '0'
    $start.Environment['GOTOOLCHAIN'] = 'auto'
    $start.Environment['GOCACHE'] = Join-Path $localSnapshotRepository '.cache/go-build'
    $start.Environment['GOMODCACHE'] = Join-Path $localSnapshotRepository '.cache/go-mod'
    $process = [Diagnostics.Process]::new(); $process.StartInfo = $start
    try {
        if (-not $process.Start()) { throw 'Could not build the fixed-target snapshot relay.' }
        $stdout = $process.StandardOutput.ReadToEndAsync(); $stderr = $process.StandardError.ReadToEndAsync()
        if (-not $process.WaitForExit(180000)) { $process.Kill($true); $process.WaitForExit(); throw 'Snapshot relay build timed out.' }
        $null = $stdout.GetAwaiter().GetResult(); $null = $stderr.GetAwaiter().GetResult()
        if ($process.ExitCode) { throw 'Snapshot relay build failed. Verify the repository Go toolchain and dependency cache.' }
    } finally { $start.Environment.Clear(); $process.Dispose() }
}

function Read-LocalSnapshotPackage([string]$PackageDirectory) {
    $directory = [IO.Path]::GetFullPath($PackageDirectory)
    Assert-SnapshotPlainPath $directory
    if (-not (Test-Path -LiteralPath $directory -PathType Container)) { throw 'Snapshot package directory was not found.' }
    $entries = @(Get-ChildItem -LiteralPath $directory -Force)
    if ($entries.Count -ne 2 -or @($entries | Where-Object { $_.PSIsContainer -or $_.Name -cnotin @('manifest.json','catalog.dump') }).Count) {
        throw 'Snapshot package must contain exactly manifest.json and catalog.dump.'
    }
    foreach ($entry in $entries) { Assert-SnapshotPlainPath $entry.FullName }
    $manifestPath = Join-Path $directory 'manifest.json'
    if ((Get-Item -LiteralPath $manifestPath).Length -gt 64KB) { throw 'Snapshot manifest exceeds 64 KiB.' }
    try { $manifest = Get-Content -LiteralPath $manifestPath -Raw | ConvertFrom-Json -AsHashtable -NoEnumerate -ErrorAction Stop }
    catch { throw 'Snapshot manifest is not valid JSON.' }
    Assert-SnapshotKeys $manifest @('version','snapshotId','postgresMajor','sourceCommit','schemaVersion','createdUtc','sanitizationVersion','downloadsDisabled','dump') 'snapshot manifest'
    Assert-SnapshotKeys $manifest.dump @('file','bytes','sha256') 'snapshot dump'
    if ($manifest.version -isnot [long] -or $manifest.version -ne 1 -or $manifest.postgresMajor -isnot [long] -or $manifest.postgresMajor -notin @(16,17,18)) { throw 'Unsupported snapshot format or PostgreSQL major version.' }
    if ($manifest.snapshotId -isnot [string] -or $manifest.snapshotId -cnotmatch '^[a-z0-9][a-z0-9-]{0,63}$' -or $manifest.sourceCommit -isnot [string] -or $manifest.sourceCommit -cnotmatch '^[0-9a-f]{40}$') { throw 'Invalid snapshot identity or source commit.' }
    foreach ($field in @('schemaVersion','sanitizationVersion')) {
        if ($manifest[$field] -isnot [string] -or $manifest[$field] -cnotmatch '^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$') { throw "Invalid snapshot $field." }
    }
    $created = [DateTimeOffset]::MinValue
    # PowerShell 7.5 converts ISO dates automatically; earlier 7.x retains text.
    if ($manifest.createdUtc -is [datetime]) {
        if ($manifest.createdUtc.Kind -ne [DateTimeKind]::Utc) { throw 'Snapshot createdUtc must be an ISO UTC timestamp.' }
        $manifest.createdUtc = $manifest.createdUtc.ToString('o')
    }
    if ($manifest.createdUtc -isnot [string] -or $manifest.createdUtc -notmatch '^\d{4}-\d{2}-\d{2}T.+Z$' -or -not [DateTimeOffset]::TryParse($manifest.createdUtc, [Globalization.CultureInfo]::InvariantCulture, [Globalization.DateTimeStyles]::None, [ref]$created)) { throw 'Snapshot createdUtc must be an ISO UTC timestamp.' }
    if ($manifest.downloadsDisabled -isnot [bool] -or -not $manifest.downloadsDisabled) { throw 'This receiver requires downloadsDisabled=true for metadata-only snapshots.' }
    if ($manifest.dump.file -cne 'catalog.dump' -or $manifest.dump.bytes -isnot [long] -or $manifest.dump.bytes -lt 5 -or $manifest.dump.bytes -gt 1GB -or $manifest.dump.sha256 -isnot [string] -or $manifest.dump.sha256 -cnotmatch '^[0-9a-f]{64}$') { throw 'Invalid snapshot dump identity, size or checksum.' }
    $dump = Join-Path $directory 'catalog.dump'
    if ((Get-Item -LiteralPath $dump).Length -ne $manifest.dump.bytes -or (Get-FileHash -LiteralPath $dump -Algorithm SHA256).Hash.ToLowerInvariant() -cne $manifest.dump.sha256) { throw 'Snapshot dump size or checksum mismatch.' }
    $stream = [IO.File]::OpenRead($dump)
    try { $magic = [byte[]]::new(5); if ($stream.Read($magic, 0, 5) -ne 5 -or [Text.Encoding]::ASCII.GetString($magic) -cne 'PGDMP') { throw 'Snapshot must use PostgreSQL custom archive format.' } }
    finally { $stream.Dispose() }
    return [pscustomobject]@{ Manifest = $manifest; DumpPath = $dump; Directory = $directory }
}

function Read-LocalSnapshotState {
    param([string]$StatePath, [switch]$AllowStopped)
    $path = [IO.Path]::GetFullPath($StatePath)
    $directory = Split-Path $path -Parent
    $instance = Split-Path $directory -Leaf
    if ($instance -cnotmatch '^[0-9a-f]{32}$' -or -not $path.Equals((Join-Path (Join-Path $localSnapshotCache $instance) 'state.json'), [StringComparison]::OrdinalIgnoreCase)) { throw 'Snapshot state must be inside this checkout .cache/local-snapshots/<instance>/state.json.' }
    Assert-SnapshotPlainPath $path
    if (-not (Test-Path -LiteralPath $path -PathType Leaf) -or (Get-Item -LiteralPath $path).Length -gt 64KB) { throw 'Snapshot state is missing or oversized.' }
    try { $state = Get-Content -LiteralPath $path -Raw | ConvertFrom-Json -AsHashtable -NoEnumerate -ErrorAction Stop }
    catch { throw 'Snapshot state is not valid JSON.' }
    Assert-SnapshotKeys $state @('version','instanceId','containerId','containerName','relayContainerId','relayContainerName','networkId','networkName','host','port','database','username','credentialsFile','snapshotId','schemaVersion','sourceCommit','postgresMajor','downloadsDisabled','createdUtc','status') 'snapshot state'
    if ($state.version -isnot [long] -or $state.version -ne 1 -or $state.instanceId -cne $instance -or $state.containerId -isnot [string] -or $state.containerId -cnotmatch '^[0-9a-f]{64}$' -or $state.networkId -isnot [string] -or $state.networkId -cnotmatch '^[0-9a-f]{64}$' -or $state.containerName -cne "ncade-local-snapshot-$instance" -or $state.networkName -cne "ncade-local-snapshot-$instance") { throw 'Invalid snapshot resource identity.' }
    if ($state.relayContainerId -isnot [string] -or $state.relayContainerId -cnotmatch '^[0-9a-f]{64}$' -or $state.relayContainerId -ceq $state.containerId -or $state.relayContainerName -cne "ncade-local-snapshot-$instance-relay") { throw 'Invalid snapshot relay identity.' }
    if ($state.host -cne '127.0.0.1' -or $state.port -isnot [long] -or $state.port -lt 1024 -or $state.port -gt 65535 -or $state.database -cne 'ncade_snapshot' -or $state.username -cne 'ncade_snapshot' -or $state.credentialsFile -cne 'credentials.clixml' -or $state.postgresMajor -notin @(16,17,18) -or $state.downloadsDisabled -isnot [bool] -or -not $state.downloadsDisabled -or ($state.status -cne 'ready' -and -not ($AllowStopped -and $state.status -ceq 'stopped'))) { throw 'Invalid snapshot connection state.' }
    Assert-SnapshotPlainPath (Join-Path $directory $state.credentialsFile)
    Assert-SnapshotPlainPath (Join-Path $directory 'ncade-snapshot-relay')
    if (-not (Test-Path -LiteralPath (Join-Path $directory $state.credentialsFile) -PathType Leaf)) { throw 'Snapshot local credentials are missing.' }
    return [pscustomobject]$state
}

function Assert-LocalSnapshotResources {
    param($State, [switch]$AllowStopped)
    Assert-LocalDockerContext
    $containerFormat = '{{.Id}}|{{.Name}}|{{index .Config.Labels "com.ncade.local-snapshot"}}'
    $container = Invoke-LocalSnapshotDocker -Arguments @('container','inspect','--format',$containerFormat,$State.containerId) -Failure 'Snapshot container cannot be inspected; no resource was removed.'
    if ($container -cne "$($State.containerId)|/$($State.containerName)|$($State.instanceId)") { throw 'Snapshot container ownership mismatch; no resource was removed.' }
    $relay = Invoke-LocalSnapshotDocker -Arguments @('container','inspect','--format',$containerFormat,$State.relayContainerId) -Failure 'Snapshot relay cannot be inspected; no resource was removed.'
    if ($relay -cne "$($State.relayContainerId)|/$($State.relayContainerName)|$($State.instanceId)") { throw 'Snapshot relay ownership mismatch; no resource was removed.' }
    $networkFormat = '{{.Id}}|{{.Name}}|{{index .Labels "com.ncade.local-snapshot"}}|{{.Internal}}'
    $network = Invoke-LocalSnapshotDocker -Arguments @('network','inspect','--format',$networkFormat,$State.networkId) -Failure 'Snapshot network cannot be inspected; no resource was removed.'
    if ($network -cne "$($State.networkId)|$($State.networkName)|$($State.instanceId)|true") { throw 'Snapshot network ownership/isolation mismatch; no resource was removed.' }
    $memberships = Invoke-LocalSnapshotDocker -Arguments @('container','inspect','--format','{{json .NetworkSettings.Networks}}',$State.containerId) -Failure 'Cannot verify snapshot network membership.' | ConvertFrom-Json -AsHashtable
    if ($memberships.Count -ne 1 -or -not $memberships.Contains($State.networkName) -or $memberships[$State.networkName].NetworkID -cne $State.networkId) { throw 'Snapshot container has unexpected network membership.' }
    $databasePorts = Invoke-LocalSnapshotDocker -Arguments @('container','inspect','--format','{{json .HostConfig.PortBindings}}',$State.containerId) -Failure 'Cannot verify database network isolation.' | ConvertFrom-Json -AsHashtable
    if ($null -ne $databasePorts -and $databasePorts.Count -ne 0) { throw 'Snapshot database must not publish ports directly.' }
    $relayMemberships = Invoke-LocalSnapshotDocker -Arguments @('container','inspect','--format','{{json .NetworkSettings.Networks}}',$State.relayContainerId) -Failure 'Cannot verify relay network membership.' | ConvertFrom-Json -AsHashtable
    if ($relayMemberships.Count -ne 2 -or -not $relayMemberships.Contains('bridge') -or -not $relayMemberships.Contains($State.networkName) -or $relayMemberships[$State.networkName].NetworkID -cne $State.networkId) { throw 'Snapshot relay has unexpected network membership.' }
    $bridgeId = Invoke-LocalSnapshotDocker -Arguments @('network','inspect','--format','{{.Id}}','bridge') -Failure 'Cannot inspect the local Docker bridge.'
    if ($relayMemberships['bridge'].NetworkID -cne $bridgeId) { throw 'Snapshot relay bridge does not match the local Docker bridge.' }
    $relayConfigFormat = '{"entrypoint":{{json .Config.Entrypoint}},"command":{{json .Config.Cmd}},"user":{{json .Config.User}},"readOnly":{{json .HostConfig.ReadonlyRootfs}},"capDrop":{{json .HostConfig.CapDrop}},"mounts":{{json .Mounts}}}'
    $relayConfig = Invoke-LocalSnapshotDocker -Arguments @('container','inspect','--format',$relayConfigFormat,$State.relayContainerId) -Failure 'Cannot verify fixed-target relay configuration.' | ConvertFrom-Json -AsHashtable
    $relayPath = Join-Path (Join-Path $localSnapshotCache $State.instanceId) 'ncade-snapshot-relay'
    $expectedCommand = @('-target',"$($State.containerName):5432",'-listen',':5432') -join '|'
    if (($relayConfig.entrypoint -join '|') -cne '/ncade-relay' -or ($relayConfig.command -join '|') -cne $expectedCommand -or $relayConfig.user -cne '65534' -or $relayConfig.readOnly -ne $true -or ($relayConfig.capDrop -join '|') -cne 'ALL') { throw 'Snapshot relay must retain its fixed target and restricted runtime.' }
    $binds = @($relayConfig.mounts | Where-Object Type -CEQ 'bind')
    if ($binds.Count -ne 1) { throw 'Snapshot relay must bind only its owned executable.' }
    # Reusing the PostgreSQL image also creates its declared anonymous volume;
    # it is unrelated to the relay and removed together with the container.
    $extraMounts = @($relayConfig.mounts | Where-Object Type -CNE 'bind')
    $imageVolume = if ($State.postgresMajor -ge 18) { '/var/lib/postgresql' } else { '/var/lib/postgresql/data' }
    if ($extraMounts.Count -gt 1 -or @($extraMounts | Where-Object { $_.Type -cne 'volume' -or $_.Destination -cne $imageVolume -or $_.Name -cnotmatch '^[0-9a-f]{64}$' }).Count) { throw 'Snapshot relay has unexpected storage mounts.' }
    $mount = $binds[0]
    # Docker Desktop may normalize bind-source separators but must retain the
    # exact generated instance file, never a broader host directory.
    $normalizedSource = $mount.Source.Replace('\','/').TrimEnd('/')
    $normalizedPath = $relayPath.Replace('\','/').TrimEnd('/')
    $acceptedSources = @($normalizedPath)
    if ($normalizedPath -match '^([A-Za-z]):/(.+)$') {
        $drive = $Matches[1].ToLowerInvariant(); $tail = $Matches[2]
        $acceptedSources += @("/run/desktop/mnt/host/$drive/$tail", "/host_mnt/$drive/$tail")
    }
    if ($mount.Type -cne 'bind' -or $mount.Destination -cne '/ncade-relay' -or $mount.RW -ne $false -or $normalizedSource -notin $acceptedSources) { throw 'Snapshot relay bind mount does not match the owned executable.' }
    $ports = Invoke-LocalSnapshotDocker -Arguments @('container','inspect','--format','{{json .HostConfig.PortBindings}}',$State.relayContainerId) -Failure 'Cannot verify snapshot relay port binding.' | ConvertFrom-Json -AsHashtable
    if ($ports.Count -ne 1 -or @($ports['5432/tcp']).Count -ne 1 -or $ports['5432/tcp'][0].HostIp -cne '127.0.0.1') { throw 'Snapshot container has unexpected published ports.' }
    $running = Invoke-LocalSnapshotDocker -Arguments @('container','inspect','--format','{{.State.Running}}',$State.containerId) -Failure 'Cannot inspect snapshot runtime status.'
    $relayRunning = Invoke-LocalSnapshotDocker -Arguments @('container','inspect','--format','{{.State.Running}}',$State.relayContainerId) -Failure 'Cannot inspect snapshot relay status.'
    if ($running -cne 'true' -or $relayRunning -cne 'true') {
        if ($AllowStopped -and $running -cin @('true','false') -and $relayRunning -cin @('true','false')) { return }
        throw 'Snapshot container is not running.'
    }
    $published = Invoke-LocalSnapshotDocker -Arguments @('container','inspect','--format','{{json .NetworkSettings.Ports}}',$State.relayContainerId) -Failure 'Cannot inspect snapshot assigned port.' | ConvertFrom-Json -AsHashtable
    if (@($published['5432/tcp']).Count -ne 1 -or $published['5432/tcp'][0].HostIp -cne '127.0.0.1' -or $published['5432/tcp'][0].HostPort -ne [string]$State.port) { throw 'Snapshot assigned port does not match local state.' }
}
