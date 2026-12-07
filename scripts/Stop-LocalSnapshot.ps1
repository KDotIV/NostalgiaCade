[CmdletBinding()]
param([Parameter(Mandatory)][string]$StatePath)
$ErrorActionPreference = 'Stop'
. "$PSScriptRoot/LocalSnapshot.Common.ps1"
$state = Read-LocalSnapshotState $StatePath -AllowStopped
if ($state.status -ceq 'stopped') { Write-Output 'This local snapshot is already stopped.'; return }
Assert-LocalSnapshotResources $state -AllowStopped
# The associated local API should be stopped before tearing down its database.
# No broad Docker prune, host directory deletion or existing database is used.
$null = Invoke-LocalSnapshotDocker -Arguments @('rm','--force','--volumes',$state.relayContainerId) -Failure 'Could not remove the owned snapshot relay.'
$null = Invoke-LocalSnapshotDocker -Arguments @('rm','--force','--volumes',$state.containerId) -Failure 'Could not remove the owned snapshot container.'
$null = Invoke-LocalSnapshotDocker -Arguments @('network','rm',$state.networkId) -Failure 'Could not remove the owned snapshot network.'
$state.status = 'stopped'
$state | ConvertTo-Json | Set-Content -LiteralPath ([IO.Path]::GetFullPath($StatePath)) -Encoding utf8
Write-Output 'Removed the owned local snapshot container, its anonymous volumes and isolated network. Local state remains for diagnostics.'
