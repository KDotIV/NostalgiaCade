# Exercise the actual migration helper using a copied synthetic manifest and SQL.
# No real private migration, database, cabinet or environment secret is required.
[CmdletBinding()]
param()
$ErrorActionPreference='Stop'
$testRoot=Join-Path $PSScriptRoot ('../.cache/migration-scope-tests/'+[guid]::NewGuid().ToString('N'))
$scripts=Join-Path $testRoot 'scripts'
$source=Join-Path $testRoot 'internal/database/migrations'
$manifestDirectory=Join-Path $testRoot 'build'
New-Item -ItemType Directory -Path $scripts,$manifestDirectory -Force | Out-Null
Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'Private-Migrations.ps1') -Destination $scripts
Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'Test-PrivateMigrations.ps1') -Destination $scripts
$helper=Join-Path $scripts 'Private-Migrations.ps1'
$utf8=[Text.UTF8Encoding]::new($false)
$files=@()
foreach ($dialect in @('postgres','sqlite')) {
    New-Item -ItemType Directory -Path (Join-Path $source $dialect) -Force | Out-Null
    foreach ($number in @(1,2)) {
        $name="$dialect/$($number.ToString('000'))_fixture.sql"
        $body="-- Synthetic $dialect fixture $number only.`nSELECT $number;`n"
        $bytes=$utf8.GetBytes($body)
        $hash=[Convert]::ToHexString([Security.Cryptography.SHA256]::HashData($bytes)).ToLowerInvariant()
        # Source CRLF proves export/import and checks normalize line endings.
        [IO.File]::WriteAllText((Join-Path $source $name),$body.Replace("`n","`r`n"),$utf8)
        $files+=@{path=$name;sha256=$hash}
    }
}
@{version=1;files=$files} | ConvertTo-Json -Depth 4 | Set-Content -LiteralPath (Join-Path $manifestDirectory 'migrations.lock.json')
$script:checks=0
function Assert([bool]$Condition,[string]$Message) {
    if (-not $Condition) { throw $Message }
    $script:checks++
}
function Expect-Failure([scriptblock]$Action,[string]$Expected) {
    $message=''
    try { & $Action | Out-Null } catch { $message=$_.Exception.Message }
    Assert ($message -like "*$Expected*") "Expected '$Expected'; received '$message'."
}
function Assert-Entries([string]$Archive,[string[]]$Names) {
    $zip=[IO.Compression.ZipFile]::OpenRead($Archive)
    try { $actual=@($zip.Entries | ForEach-Object FullName | Sort-Object) }
    finally { $zip.Dispose() }
    Assert (($actual -join ',') -ceq (($Names | Sort-Object) -join ',')) 'Export contained the wrong dialect entries.'
}
function New-ArchiveVariant([string]$Scenario) {
    $path=Join-Path $testRoot "$Scenario.zip"
    Copy-Item -LiteralPath $full -Destination $path
    $stream=[IO.File]::Open($path,[IO.FileMode]::Open)
    $zip=[IO.Compression.ZipArchive]::new($stream,[IO.Compression.ZipArchiveMode]::Update)
    try {
        switch ($Scenario) {
            'unselected-checksum' {
                $zip.GetEntry('postgres/001_fixture.sql').Delete()
                $writer=[IO.StreamWriter]::new($zip.CreateEntry('postgres/001_fixture.sql').Open())
                try { $writer.Write('tampered unselected entry') } finally { $writer.Dispose() }
            }
            'missing-selected' { $zip.GetEntry('sqlite/002_fixture.sql').Delete() }
            'mixed-partial' { $zip.GetEntry('postgres/002_fixture.sql').Delete() }
            'traversal' { $null=$zip.CreateEntry('../outside.sql') }
            'duplicate' { $null=$zip.CreateEntry('sqlite/001_fixture.sql') }
            'wrong-case' {
                $zip.GetEntry('sqlite/001_fixture.sql').Delete()
                $null=$zip.CreateEntry('SQLite/001_fixture.sql')
            }
        }
    } finally { $zip.Dispose(); $stream.Dispose() }
    return $path
}

Add-Type -AssemblyName System.IO.Compression.FileSystem
$full=Join-Path $testRoot 'full.zip'
& $helper -Action Export -ArchivePath $full | Out-Null
Assert-Entries $full @($files | ForEach-Object path)
foreach ($dialect in @('all','sqlite','postgres')) {
    # Retain all prior real-bundle import/export regression cases, using only
    # our disposable fixture manifest in this suite.
    & (Join-Path $scripts 'Test-PrivateMigrations.ps1') -Dialect $dialect | Out-Null
    $script:checks++
}

foreach ($dialect in @('sqlite','postgres')) {
    $target=Join-Path $testRoot "only-$dialect"
    & $helper -Action Import -Dialect $dialect -ArchivePath $full -DestinationRoot $target | Out-Null
    $other=if ($dialect -eq 'sqlite') { 'postgres' } else { 'sqlite' }
    Assert (-not (Test-Path -LiteralPath (Join-Path $target $other))) 'Scoped import wrote an unselected dialect.'
    & $helper -Action Check -Dialect $dialect -DestinationRoot $target | Out-Null
    Expect-Failure { & $helper -Action Check -DestinationRoot $target } 'Private migration missing'
    $scoped=Join-Path $testRoot "$dialect.zip"
    & $helper -Action Export -Dialect $dialect -ArchivePath $scoped -DestinationRoot $target | Out-Null
    Assert-Entries $scoped @($files | Where-Object { $_.path.StartsWith($dialect+'/') } | ForEach-Object path)
    $reimport=Join-Path $testRoot "reimport-$dialect"
    & $helper -Action Import -Dialect $dialect -ArchivePath $scoped -DestinationRoot $reimport | Out-Null
    & $helper -Action Check -Dialect $dialect -DestinationRoot $reimport | Out-Null
    $script:checks++
    # Known edits and unexpected files in the *other* dialect do not affect
    # scoped check/export/import, and must never be overwritten.
    $otherDirectory=Join-Path $target $other
    New-Item -ItemType Directory -Path $otherDirectory -Force | Out-Null
    $otherFile=Join-Path $otherDirectory '001_fixture.sql'
    [IO.File]::WriteAllText($otherFile,'preserve unselected local edit',$utf8)
    [IO.File]::WriteAllText((Join-Path $otherDirectory '999_other.sql'),'other scope',$utf8)
    & $helper -Action Check -Dialect $dialect -DestinationRoot $target | Out-Null
    & $helper -Action Export -Dialect $dialect -ArchivePath (Join-Path $testRoot "$dialect-with-other-edits.zip") -DestinationRoot $target | Out-Null
    & $helper -Action Import -Dialect $dialect -ArchivePath $full -DestinationRoot $target | Out-Null
    Assert ([IO.File]::ReadAllText($otherFile) -ceq 'preserve unselected local edit') 'Import changed unselected local SQL.'
    $unexpected=Join-Path (Join-Path $target $dialect) '999_unknown.sql'
    [IO.File]::WriteAllText($unexpected,'unexpected in selected scope',$utf8)
    Expect-Failure { & $helper -Action Check -Dialect $dialect -DestinationRoot $target } 'absent from the checksum manifest'
    Expect-Failure { & $helper -Action Import -Dialect $dialect -ArchivePath $full -DestinationRoot $target } 'absent from the checksum manifest'
}

foreach ($scenario in @('unselected-checksum','missing-selected','mixed-partial','traversal','duplicate','wrong-case')) {
    $bad=New-ArchiveVariant $scenario
    $target=Join-Path $testRoot "reject-$scenario"
    $expected=switch($scenario) {
        'unselected-checksum' {'checksum mismatch'}
        'missing-selected' {'incomplete'}
        'mixed-partial' {'mixes scopes'}
        default {'unexpected, duplicate'}
    }
    Expect-Failure { & $helper -Action Import -Dialect sqlite -ArchivePath $bad -DestinationRoot $target } $expected
    Assert (-not (Test-Path -LiteralPath $target)) "Invalid $scenario archive wrote files."
}

foreach ($dialect in @('all','sqlite','postgres')) {
    & $helper -Action Export -Dialect $dialect | Out-Null
    $filename=if ($dialect -eq 'all') {'ncade-migrations.zip'} else {"ncade-migrations-$dialect.zip"}
    Assert (Test-Path -LiteralPath (Join-Path $testRoot "artifacts/private/$filename")) "Wrong default archive name for $dialect."
    Expect-Failure { & $helper -Action Export -Dialect $dialect } 'already exists'
}
Write-Output "Migration scope checks passed: $script:checks assertions plus all/sqlite/postgres round-trip security regressions. Fixtures: $testRoot"
