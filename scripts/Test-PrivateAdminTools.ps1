# Synthetic package tests: no private helper content, credentials or Azure access.
#requires -Version 7.0
[CmdletBinding()]
param()
$ErrorActionPreference = 'Stop'
$fixture = [IO.Path]::GetFullPath((Join-Path $PSScriptRoot ('../.cache/private-admin-tools-tests/' + [guid]::NewGuid().ToString('N'))))
$fixtureScripts = Join-Path $fixture 'scripts'
$source = Join-Path $fixture 'source'
$prepared = Join-Path $fixture 'prepared'
$fakeBin = Join-Path $fixture 'fake-bin'
$trace = Join-Path $fixture 'azure-calls.jsonl'
$utf8 = [Text.UTF8Encoding]::new($false)
$script:checks = 0
New-Item -ItemType Directory -Path $fixtureScripts,(Join-Path $source 'scripts'),$fakeBin -Force | Out-Null
foreach ($name in @('Private-AdminTools.ps1', 'MigrationFeed.Common.ps1')) { Copy-Item -LiteralPath (Join-Path $PSScriptRoot $name) -Destination $fixtureScripts }
$helper = Join-Path $fixtureScripts 'Private-AdminTools.ps1'
$files = foreach ($name in @('Install-CatalogSuite.ps1','Manage-CatalogApi.ps1','Refresh-EmulatorCatalog.ps1','Set-CatalogConnection.ps1','Set-DriveAuthentication.ps1')) {
    $body = "# Synthetic helper $name`r`nthrow 'must never execute'`r`n"
    $bytes = $utf8.GetBytes($body)
    [IO.File]::WriteAllBytes((Join-Path $source "scripts/$name"), $bytes)
    @{path="scripts/$name";sha256=[Convert]::ToHexString([Security.Cryptography.SHA256]::HashData($bytes)).ToLowerInvariant();bytes=$bytes.Length}
}
[IO.File]::WriteAllText((Join-Path $source 'scripts/do-not-publish.ps1'),'private unrelated fixture',$utf8)
$config = @{version=1;provider='azure-artifacts';organization='https://dev.azure.com/ncade-tests';project='NCade';feed='ncade-private';scope='project';package=@{name='ncade-admin-tools';version='1.0.0'};files=@($files)}
$configPath = Join-Path $fixture 'config.json'
$config | ConvertTo-Json -Depth 6 | Set-Content -LiteralPath $configPath -Encoding utf8
$fakeCode = @'
param()
$ErrorActionPreference = 'Stop'
$arguments = @($args)
@{arguments=$arguments;privateSecretPresent=([bool]$env:NCADE_POSTGRES_DSN -or [bool]$env:PGPASSWORD);feedAuthenticationPresent=($env:AZURE_DEVOPS_EXT_PAT -eq 'synthetic-feed-authentication')} | ConvertTo-Json -Compress -Depth 4 | Add-Content -LiteralPath $env:ADMIN_TOOLS_TEST_TRACE
function Argument([string]$Name) { return [string]$arguments[[Array]::IndexOf($arguments,$Name)+1] }
if ($env:ADMIN_TOOLS_TEST_MODE -eq 'failure') { [Console]::Error.WriteLine('synthetic-secret-must-not-escape'); exit 73 }
if (($arguments[0..2] -join ' ') -eq 'devops invoke --area') {
    $visibility = if ($env:ADMIN_TOOLS_TEST_MODE -eq 'public') {'public'} else {'Private'}
    @{id='90af8f1c-3e87-493d-b186-2324ab81c310';name='ncade-private';project=@{id='ec7581b8-0ac2-45e1-a1a2-93c6fd2e4a9d';name='NCade';visibility=$visibility}} | ConvertTo-Json -Compress -Depth 4
    exit 0
}
if (($arguments[0..2] -join ' ') -eq 'artifacts universal download') {
    foreach ($item in Get-ChildItem -LiteralPath $env:ADMIN_TOOLS_TEST_PACKAGE -Force) { Copy-Item -LiteralPath $item.FullName -Destination (Argument '--path') -Recurse }
    exit 0
}
if (($arguments[0..2] -join ' ') -eq 'artifacts universal publish') {
    if (-not (Test-Path -LiteralPath (Join-Path (Argument '--path') 'package.json'))) { throw 'Missing publish metadata.' }
    exit 0
}
throw 'Unexpected fake Azure operation.'
'@
$fakeAzure = Join-Path $fakeBin $(if ($IsWindows) {'az.ps1'} else {'az'})
if ($IsWindows) { [IO.File]::WriteAllText($fakeAzure, $fakeCode, $utf8) } else {
    $pwsh = (Get-Command pwsh -CommandType Application | Select-Object -First 1).Source
    if ($pwsh -match '\s') { throw 'Fixture requires a PowerShell interpreter path without spaces on Unix.' }
    [IO.File]::WriteAllText($fakeAzure, "#!$pwsh`n" + $fakeCode.Replace("`r`n","`n"), $utf8)
    [IO.File]::SetUnixFileMode($fakeAzure, [IO.UnixFileMode]::UserRead -bor [IO.UnixFileMode]::UserWrite -bor [IO.UnixFileMode]::UserExecute)
}
$names = @('PATH','NCADE_POSTGRES_DSN','PGPASSWORD','AZURE_DEVOPS_EXT_PAT','ADMIN_TOOLS_TEST_TRACE','ADMIN_TOOLS_TEST_PACKAGE','ADMIN_TOOLS_TEST_MODE')
$prior = @{}
foreach ($name in $names) { $prior[$name] = [Environment]::GetEnvironmentVariable($name,'Process') }
$priorExitCode = $global:LASTEXITCODE
function Assert([bool]$Condition, [string]$Message) { if (-not $Condition) { throw $Message }; $script:checks++ }
function Calls { if (Test-Path -LiteralPath $trace) { Get-Content -LiteralPath $trace | ForEach-Object { $_ | ConvertFrom-Json } } }
function Invoke-Helper([hashtable]$Parameters,[string]$Failure='') {
    if (-not $Parameters.ContainsKey('ConfigPath')) { $Parameters.ConfigPath=$configPath }
    $errorText = ''
    $output = try { (& $helper @Parameters 6>&1 | Out-String) } catch { $errorText=$_.Exception.Message; '' }
    Assert (($errorText + $output) -notmatch 'synthetic-secret-must-not-escape|synthetic-feed-authentication') 'Private command output leaked.'
    if ($Failure) { Assert ($errorText -match $Failure) "Expected '$Failure', got '$errorText'." } else { Assert (-not $errorText) "Unexpected failure: $errorText" }
}
function Assert-Files([string]$Root) {
    foreach ($file in $files) { Assert ((Get-FileHash -LiteralPath (Join-Path $Root $file.path) -Algorithm SHA256).Hash.ToLowerInvariant() -ceq $file.sha256) 'Restored bytes differ from the pin.' }
}
function Variant([string]$Name,[scriptblock]$Change) {
    $directory = Join-Path $fixture $Name
    Copy-Item -LiteralPath $prepared -Destination $directory -Recurse
    & $Change $directory
    return $directory
}
try {
    $env:PATH=$fakeBin+[IO.Path]::PathSeparator+$env:PATH
    $env:NCADE_POSTGRES_DSN='synthetic-cabinet-secret';$env:PGPASSWORD='synthetic-database-secret';$env:AZURE_DEVOPS_EXT_PAT='synthetic-feed-authentication'
    $env:ADMIN_TOOLS_TEST_TRACE=$trace;$env:ADMIN_TOOLS_TEST_PACKAGE=$prepared;$env:ADMIN_TOOLS_TEST_MODE=''
    Assert ((Get-Command az -CommandType Application,ExternalScript | Select-Object -First 1).Source -eq $fakeAzure) 'Test must use only the fake Azure CLI.'
    Invoke-Helper @{Action='Prepare';SourceRoot=$source;OutputDirectory=$prepared}
    Assert (@(Calls).Count -eq 0) 'Prepare contacted Azure.'
    Assert (@(Get-ChildItem -LiteralPath (Join-Path $prepared 'scripts') -File).Count -eq 5) 'Package included unrelated source content.'
    Assert-Files $prepared
    $destination=Join-Path $fixture 'restored'
    Invoke-Helper @{Action='Restore';DestinationRoot=$destination}
    Assert-Files $destination
    $calls=@(Calls)
    Assert ($calls.Count -eq 2) 'Restore should verify the feed then download once.'
    Assert (($calls[1].arguments -join '|') -match '--name\|ncade-admin-tools\|--version\|1\.0\.0\|') 'Restore did not request the exact pinned package.'
    foreach ($call in $calls) { Assert (-not $call.privateSecretPresent -and $call.feedAuthenticationPresent) 'Azure child credential isolation failed.' }
    Invoke-Helper @{Action='Restore';DestinationRoot=$destination}
    Assert (@(Calls).Count -eq 2) 'Verified local helpers should work offline.'
    $edited=Join-Path $destination $files[0].path
    [IO.File]::WriteAllText($edited,'preserve changed helper',$utf8)
    Invoke-Helper @{Action='Restore';DestinationRoot=$destination} 'changed|invalid'
    Assert (@(Calls).Count -eq 2) 'Changed local helpers must fail before contacting Azure.'
    Assert ([IO.File]::ReadAllText($edited) -ceq 'preserve changed helper') 'Restore overwrote a local helper.'

    foreach ($variant in @(
        @{Name='tampered';Change={param($d) [IO.File]::WriteAllText((Join-Path $d 'scripts/Manage-CatalogApi.ps1'),'changed content')}},
        @{Name='unexpected';Change={param($d) [IO.File]::WriteAllText((Join-Path $d 'unexpected.ps1'),'extra')}},
        @{Name='nested';Change={param($d) New-Item -ItemType Directory -Path (Join-Path $d 'scripts/nested') | Out-Null}},
        @{Name='metadata';Change={param($d) $p=Join-Path $d 'package.json';$m=Get-Content -LiteralPath $p -Raw|ConvertFrom-Json;$m.files[0].path='../outside.ps1';$m|ConvertTo-Json -Depth 6|Set-Content -LiteralPath $p}},
        @{Name='metadata-array';Change={param($d) $p=Join-Path $d 'package.json';$m=Get-Content -LiteralPath $p -Raw|ConvertFrom-Json;$m.name=@('ncade-admin-tools');$m|ConvertTo-Json -Depth 6|Set-Content -LiteralPath $p}},
        @{Name='duplicate-json';Change={param($d) [IO.File]::WriteAllText((Join-Path $d 'package.json'),'{"version":1,"version":1}')}}
    )) {
        $env:ADMIN_TOOLS_TEST_PACKAGE=Variant $variant.Name $variant.Change
        $target=Join-Path $fixture ('target-'+$variant.Name)
        Invoke-Helper @{Action='Restore';DestinationRoot=$target} 'package|helper|JSON|pin|changed'
        Assert (-not (Test-Path -LiteralPath $target)) 'Invalid remote package wrote destination content before full verification.'
    }
    $env:ADMIN_TOOLS_TEST_PACKAGE=$prepared
    $badConfig=Join-Path $fixture 'traversal.json'
    $copy=Get-Content -LiteralPath $configPath -Raw|ConvertFrom-Json;$copy.files[0].path='../outside.ps1';$copy|ConvertTo-Json -Depth 6|Set-Content -LiteralPath $badConfig
    Invoke-Helper @{Action='Restore';DestinationRoot=(Join-Path $fixture 'bad-pin');ConfigPath=$badConfig} 'pin'
    $copy=Get-Content -LiteralPath $configPath -Raw|ConvertFrom-Json;$copy.package.name=@('ncade-admin-tools');$copy|ConvertTo-Json -Depth 6|Set-Content -LiteralPath $badConfig
    Invoke-Helper @{Action='Restore';DestinationRoot=(Join-Path $fixture 'array-pin');ConfigPath=$badConfig} 'exact'
    $env:ADMIN_TOOLS_TEST_MODE='public'
    Invoke-Helper @{Action='Publish';SourceRoot=$source;OutputDirectory=(Join-Path $fixture 'public-publish')} 'private'
    Assert (@(Calls | Where-Object { ($_.arguments[0..2] -join ' ') -eq 'artifacts universal publish' }).Count -eq 0) 'Publication reached a public feed.'
    $env:ADMIN_TOOLS_TEST_MODE='failure'
    Invoke-Helper @{Action='Restore';DestinationRoot=(Join-Path $fixture 'auth-failure')} 'failed'
    $env:ADMIN_TOOLS_TEST_MODE=''
    Invoke-Helper @{Action='Publish';SourceRoot=$source;OutputDirectory=(Join-Path $fixture 'published')}
    Assert (@(Calls | Where-Object { ($_.arguments[0..2] -join ' ') -eq 'artifacts universal publish' }).Count -eq 1) 'Explicit publication did not upload once.'
    # Junctions are available on Windows without symbolic-link privileges.
    $linked=Join-Path $fixture 'linked-destination'
    New-Item -ItemType Directory -Path $linked | Out-Null
    $linkType=if ($IsWindows) {'Junction'} else {'SymbolicLink'}
    New-Item -ItemType $linkType -Path (Join-Path $linked 'scripts') -Target (Join-Path $source 'scripts') | Out-Null
    Invoke-Helper @{Action='Restore';DestinationRoot=$linked} 'links|junctions'
    Write-Host "Private admin tools checks passed: $script:checks assertions; synthetic files and fake Azure only."
} finally {
    foreach ($name in $names) { [Environment]::SetEnvironmentVariable($name,$prior[$name],'Process') }
    $global:LASTEXITCODE=$priorExitCode
}
