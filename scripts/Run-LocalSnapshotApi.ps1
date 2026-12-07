[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$StatePath,
    [ValidateRange(0,65535)][int]$Port = 0,
    [switch]$NoBuild,
    [switch]$CheckOnly,
    [switch]$CopyOperatorKey
)
$ErrorActionPreference = 'Stop'
if (-not $IsWindows) { throw 'Local snapshot credentials require PowerShell 7 on Windows.' }
. "$PSScriptRoot/LocalSnapshot.Common.ps1"
$state = Read-LocalSnapshotState -StatePath $StatePath
Assert-LocalSnapshotResources -State $state
$repository = Split-Path $PSScriptRoot -Parent
if (-not $NoBuild) { & "$PSScriptRoot/Build.ps1" -Target Api }
$executable = Join-Path $repository 'artifacts/bin/ncade-api.exe'
if (-not (Test-Path -LiteralPath $executable -PathType Leaf)) { throw 'Build the API with scripts/Build.ps1 -Target Api before using -NoBuild.' }

$stateDirectory = Split-Path ([IO.Path]::GetFullPath($StatePath)) -Parent
$databaseCredentials = Import-Clixml -LiteralPath (Join-Path $stateDirectory $state.credentialsFile)
if ($databaseCredentials.DatabasePassword -isnot [Security.SecureString]) { throw 'Invalid local snapshot credentials.' }
$keyFile = Join-Path $stateDirectory 'api.credentials.clixml'
Assert-SnapshotPlainPath $keyFile
if (-not (Test-Path -LiteralPath $keyFile)) {
    $keys = [pscustomobject]@{
        AdminKey = (ConvertTo-SecureString ([Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32))) -AsPlainText -Force)
        OperatorKey = (ConvertTo-SecureString ([Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32))) -AsPlainText -Force)
    }
    $keys | Export-Clixml -LiteralPath $keyFile
}
$keys = Import-Clixml -LiteralPath $keyFile
if ($keys.AdminKey -isnot [Security.SecureString] -or $keys.OperatorKey -isnot [Security.SecureString]) { throw 'Invalid local API credentials.' }
$databasePassword = [Net.NetworkCredential]::new('', $databaseCredentials.DatabasePassword).Password
$adminKey = [Net.NetworkCredential]::new('', $keys.AdminKey).Password
$operatorKey = [Net.NetworkCredential]::new('', $keys.OperatorKey).Password
if ($adminKey.Length -lt 32 -or $operatorKey.Length -lt 32 -or $adminKey -eq $operatorKey) { throw 'Invalid local API keys.' }
if ($Port -eq 0) {
    $probe = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback, 0)
    try { $probe.Start(); $Port = $probe.LocalEndpoint.Port } finally { $probe.Stop() }
}
$url = "http://127.0.0.1:$Port"
$start = [Diagnostics.ProcessStartInfo]::new($executable)
$start.UseShellExecute = $false
$start.CreateNoWindow = $true
# Never forward the operator's QA/production configuration or database defaults.
foreach ($name in @($start.Environment.Keys)) {
    if ($name -like 'NCADE_*' -or $name -like 'PG*' -or $name -in @('AZURE_DEVOPS_EXT_PAT', 'SYSTEM_ACCESSTOKEN')) { [void]$start.Environment.Remove($name) }
}
$start.Environment['NCADE_POSTGRES_DSN'] = "postgres://ncade_snapshot:$([Uri]::EscapeDataString($databasePassword))@127.0.0.1:$($state.port)/ncade_snapshot?sslmode=disable"
$start.Environment['NCADE_ADMIN_TOKEN'] = $adminKey
$start.Environment['NCADE_ADMIN_SUBJECT'] = 'local-snapshot'
$start.Environment['NCADE_OPERATOR_TOKEN'] = $operatorKey
$start.Environment['NCADE_API_LISTEN'] = "127.0.0.1:$Port"
$start.Environment['NCADE_API_LOCAL_SNAPSHOT'] = 'true'
$process = $null
try {
    $process = [Diagnostics.Process]::Start($start)
    $ready = $false
    $deadline = [DateTime]::UtcNow.AddSeconds(25)
    while ([DateTime]::UtcNow -lt $deadline) {
        if ($process.HasExited) { throw 'Local snapshot API exited before readiness. Check snapshot compatibility and local logs.' }
        try {
            $response = Invoke-WebRequest -Uri "$url/health/ready" -TimeoutSec 2 -SkipHttpErrorCheck -NoProxy -MaximumRedirection 0
            if ($response.StatusCode -eq 200) {
                # Authenticated metadata access also proves this is our instance,
                # rather than a different process racing to occupy the port.
                $response = Invoke-WebRequest -Uri "$url/v1/catalog/genres" -Headers @{ Authorization = "Bearer $operatorKey" } -TimeoutSec 2 -SkipHttpErrorCheck -NoProxy -MaximumRedirection 0
                if ($response.StatusCode -eq 200) { $ready = $true; break }
            }
        } catch { }
        Start-Sleep -Milliseconds 250
    }
    if (-not $ready) { throw 'Snapshot API readiness failed. Verify that the sanitized snapshot matches this application revision.' }
    Write-Host "Local snapshot API: $url (metadata only; downloads and writes disabled)"
    if ($CopyOperatorKey) {
        Set-Clipboard -Value $operatorKey
        Write-Host 'The local-only operator key is on the clipboard. Clear the clipboard after use.'
    }
    if ($CheckOnly) {
        foreach ($request in @(
            @{ Method = 'Get'; Path = '/v1/catalog/emulators' },
            @{ Method = 'Post'; Path = '/v1/admin/artifacts' },
            @{ Method = 'Post'; Path = '/v1/operator/artifacts/00000000-0000-0000-0000-000000000001/download-ticket' }
        )) {
            $response = Invoke-WebRequest -Uri ($url + $request.Path) -Method $request.Method -Headers @{ Authorization = "Bearer $adminKey" } -TimeoutSec 3 -SkipHttpErrorCheck -NoProxy -MaximumRedirection 0
            if ($response.StatusCode -ne 403) { throw 'Local snapshot API did not enforce its metadata-only boundary.' }
        }
        Write-Output 'Snapshot API checks passed: ready, authenticated metadata, blocked writes and remote delivery.'
    } else {
        Write-Host 'Press Ctrl+C to stop this local API. The disposable database remains until Stop-LocalSnapshot.ps1.'
        $process.WaitForExit()
        if ($process.ExitCode) { throw 'The local snapshot API exited with an error.' }
    }
} finally {
    # This process object was created here and only serves a read-only disposable
    # snapshot. Never act on a PID read from a user cabinet or a saved endpoint.
    if ($null -ne $process) {
        if (-not $process.HasExited) { $process.Kill(); [void]$process.WaitForExit(5000) }
        $process.Dispose()
    }
    $start.Environment.Clear()
    $databasePassword = $adminKey = $operatorKey = $null
}
