#requires -Version 7.0
# Shared validation/transport for private, version-pinned migration packages.
# No database connections are made by this workflow.

function Assert-MigrationFeedPlainPath {
    param([Parameter(Mandatory)][string]$Path)
    $cursor = [IO.Path]::GetFullPath($Path)
    while ($cursor) {
        if (Test-Path -LiteralPath $cursor) {
            $item = Get-Item -LiteralPath $cursor -Force
            if ($item.Attributes -band [IO.FileAttributes]::ReparsePoint) { throw 'Migration feed paths must not contain symbolic links or junctions.' }
        }
        $parent = [IO.Path]::GetDirectoryName($cursor)
        if ($parent -eq $cursor) { break }
        $cursor = $parent
    }
}

function Read-MigrationFeedJson {
    param([Parameter(Mandatory)][string]$Path)
    Assert-MigrationFeedPlainPath $Path
    $item = Get-Item -LiteralPath $Path -Force
    if ($item.PSIsContainer -or $item.Length -gt 65536) { throw 'Invalid migration feed JSON file.' }
    try {
        $raw = [IO.File]::ReadAllText($item.FullName, [Text.UTF8Encoding]::new($false, $true))
        $document = [Text.Json.JsonDocument]::Parse($raw)
        function Assert-UniqueJsonKeys([Text.Json.JsonElement]$Element) {
            if ($Element.ValueKind -eq [Text.Json.JsonValueKind]::Object) {
                $keys = [Collections.Generic.HashSet[string]]::new([StringComparer]::OrdinalIgnoreCase)
                foreach ($property in $Element.EnumerateObject()) {
                    if (-not $keys.Add($property.Name)) { throw 'Duplicate migration feed JSON property.' }
                    Assert-UniqueJsonKeys $property.Value
                }
            } elseif ($Element.ValueKind -eq [Text.Json.JsonValueKind]::Array) {
                foreach ($value in $Element.EnumerateArray()) { Assert-UniqueJsonKeys $value }
            }
        }
        try { Assert-UniqueJsonKeys $document.RootElement } finally { $document.Dispose() }
        return ($raw | ConvertFrom-Json -Depth 20)
    } catch { throw 'Invalid migration feed JSON; check its structure and duplicate properties.' }
}

function Assert-MigrationFeedFields {
    param($Value, [string[]]$Fields, [string]$Label)
    if ($Value -isnot [pscustomobject]) { throw "Invalid $Label object." }
    $names = @($Value.PSObject.Properties.Name)
    if ($names.Count -ne $Fields.Count -or @($names | Where-Object { $Fields -cnotcontains $_ }).Count) { throw "Unexpected or missing $Label fields." }
}

function Get-MigrationFeedManifest {
    param([Parameter(Mandatory)][string]$ManifestPath)
    $manifest = Read-MigrationFeedJson $ManifestPath
    Assert-MigrationFeedFields $manifest @('version', 'files') 'migration manifest'
    if ($manifest.version -isnot [long] -and $manifest.version -isnot [int]) { throw 'Invalid migration manifest version.' }
    if ($manifest.version -ne 1 -or $manifest.files -isnot [array] -or $manifest.files.Count -eq 0) { throw 'Invalid migration manifest.' }
    $entries = [Collections.Generic.Dictionary[string,string]]::new([StringComparer]::Ordinal)
    foreach ($file in $manifest.files) {
        Assert-MigrationFeedFields $file @('path', 'sha256') 'migration manifest entry'
        if ($file.path -isnot [string] -or $file.path -cnotmatch '^(sqlite|postgres)/[0-9]{3}_[a-z0-9_]+\.sql$' -or $file.sha256 -isnot [string] -or $file.sha256 -cnotmatch '^[0-9a-f]{64}$' -or $entries.ContainsKey($file.path)) { throw 'Invalid migration manifest entry.' }
        $entries.Add($file.path, $file.sha256)
    }
    return ,$entries
}

function Get-MigrationSetDigest {
    param([Parameter(Mandatory)]$Entries, [Parameter(Mandatory)][string]$Dialect)
    [string[]]$names = @($Entries.Keys | Where-Object { $_.StartsWith("$Dialect/", [StringComparison]::Ordinal) })
    if (-not $names.Count) { throw "No canonical $Dialect migrations exist." }
    [Array]::Sort($names, [StringComparer]::Ordinal)
    $builder = [Text.StringBuilder]::new()
    foreach ($name in $names) { [void]$builder.Append($name).Append(':').Append($Entries[$name]).Append("`n") }
    $bytes = [Text.UTF8Encoding]::new($false).GetBytes($builder.ToString())
    return [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData($bytes)).ToLowerInvariant()
}

function Read-MigrationFeedConfig {
    param([Parameter(Mandatory)][string]$ConfigPath, [Parameter(Mandatory)]$Entries)
    $config = Read-MigrationFeedJson $ConfigPath
    Assert-MigrationFeedFields $config @('version', 'provider', 'organization', 'project', 'feed', 'scope', 'packages') 'migration feed configuration'
    if (($config.version -isnot [long] -and $config.version -isnot [int]) -or $config.version -ne 1 -or $config.provider -cne 'azure-artifacts' -or $config.scope -cnotin @('project', 'organization')) { throw 'Unsupported migration feed configuration.' }
    Assert-MigrationFeedFields $config.packages @('sqlite', 'postgres') 'migration packages'
    foreach ($dialect in @('sqlite', 'postgres')) {
        $package = $config.packages.$dialect
        Assert-MigrationFeedFields $package @('name', 'version', 'migrationSetSha256') 'migration package pin'
        if ($package.name -isnot [string] -or $package.name.Length -gt 100 -or $package.name -cnotmatch '^[a-z0-9]+(?:[-_.][a-z0-9]+)*$') { throw 'Invalid migration package name.' }
        if ($package.version -isnot [string] -or $package.version.Length -gt 100 -or $package.version -cnotmatch '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-[a-z0-9]+(?:[.-][a-z0-9]+)*)?$') { throw 'Migration packages require an exact lowercase semantic version; latest/wildcards/build metadata are not supported.' }
        if ($package.migrationSetSha256 -isnot [string] -or $package.migrationSetSha256 -cnotmatch '^[0-9a-f]{64}$' -or $package.migrationSetSha256 -cne (Get-MigrationSetDigest $Entries $dialect)) { throw "The pinned $dialect migration package does not match build/migrations.lock.json. Publish and pin a matching immutable package version." }
    }
    if ($config.packages.sqlite.name -ceq $config.packages.postgres.name) { throw 'SQLite and PostgreSQL require distinct package names.' }
    # Null endpoints permit offline preparation and already-provisioned builds.
    foreach ($field in @('organization', 'project', 'feed')) {
        if ($null -ne $config.$field -and $config.$field -isnot [string]) { throw "Invalid migration feed $field." }
    }
    return $config
}

function Assert-MigrationFeedEndpoint {
    param([Parameter(Mandatory)]$Config)
    if ([string]::IsNullOrWhiteSpace($Config.organization) -or [string]::IsNullOrWhiteSpace($Config.feed) -or ($Config.scope -eq 'project' -and [string]::IsNullOrWhiteSpace($Config.project))) { throw 'Migration artifact feed is not configured. Set organization, project and feed in build/migration-feed.lock.json (or NCADE_MIGRATION_FEED_CONFIG); see docs/private-migrations.md.' }
    if ($Config.organization -cnotmatch '^https://dev\.azure\.com/[A-Za-z0-9][A-Za-z0-9-]{0,99}/?$') { throw 'Migration feed organization must be an HTTPS dev.azure.com organization URL without credentials or query parameters.' }
    if ($Config.feed -notmatch '^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$' -or $Config.feed.EndsWith('.')) { throw 'Invalid migration feed name or ID; feed views are not supported.' }
    if ($Config.scope -eq 'project') {
        if ($Config.project.Length -gt 128 -or $Config.project -notmatch '^[A-Za-z0-9][A-Za-z0-9 _.-]*$' -or $Config.project.Trim() -cne $Config.project) { throw 'Invalid migration feed project name or ID.' }
    } elseif (-not [string]::IsNullOrEmpty($Config.project)) { throw 'Organization-scoped migration feeds must not specify a project.' }
}

function Invoke-MigrationFeedAzure {
    [CmdletBinding()]
    param([Parameter(Mandatory)][string[]]$Arguments, [Parameter(Mandatory)][string]$Operation, [switch]$Json)
    $azureCommand = Get-Command az -CommandType Application,ExternalScript -ErrorAction SilentlyContinue | Select-Object -First 1
    if (-not $azureCommand) { throw 'Azure CLI is required to restore/publish migration packages. Install Azure CLI and its azure-devops extension, then authenticate; see docs/private-migrations.md.' }
    $pwshCommand = Get-Command pwsh -CommandType Application -ErrorAction Stop | Select-Object -First 1
    # The child receives structured arguments on stdin. Credentials stay in its
    # environment/login store and never become process arguments or printed logs.
    $childCode = @'
$ErrorActionPreference = 'Stop'
$request = [Console]::In.ReadToEnd() | ConvertFrom-Json
$arguments = @($request.arguments)
$executable = $request.executable
if ([IO.Path]::GetExtension($executable) -ieq '.cmd') {
    # Official Windows MSI az.cmd forwards to this interpreter. Avoid cmd.exe
    # re-parsing project names/paths, including characters in a user's home path.
    $python = [IO.Path]::GetFullPath((Join-Path ([IO.Path]::GetDirectoryName($executable)) '../python.exe'))
    if (-not (Test-Path -LiteralPath $python -PathType Leaf)) { throw 'Unsupported Azure CLI batch launcher; install the official Windows Azure CLI.' }
    $env:AZ_INSTALLER = 'MSI'
    & $python -IBm azure.cli @arguments
} else {
    & $executable @arguments
}
if ($LASTEXITCODE) { exit $LASTEXITCODE }
'@
    $start = [Diagnostics.ProcessStartInfo]::new()
    $start.FileName = $pwshCommand.Source
    $start.UseShellExecute = $false
    $start.CreateNoWindow = $true
    $start.RedirectStandardInput = $true
    $start.RedirectStandardOutput = $true
    $start.RedirectStandardError = $true
    foreach ($argument in @('-NoLogo', '-NoProfile', '-NonInteractive', '-Command', $childCode)) { $start.ArgumentList.Add($argument) }
    foreach ($name in @($start.Environment.Keys)) {
        if ($name -match '^(NCADE_|PG)') { [void]$start.Environment.Remove($name) }
    }
    $start.Environment['AZURE_EXTENSION_USE_DYNAMIC_INSTALL'] = 'no'
    $start.Environment['AZURE_CORE_COLLECT_TELEMETRY'] = 'no'
    $start.Environment['AZURE_CORE_ONLY_SHOW_ERRORS'] = 'true'
    $process = [Diagnostics.Process]::new()
    $process.StartInfo = $start
    $started = $false
    try {
        $started = $process.Start()
        $stdout = $process.StandardOutput.ReadToEndAsync()
        $stderr = $process.StandardError.ReadToEndAsync()
        $request = @{ executable = $azureCommand.Source; arguments = $Arguments } | ConvertTo-Json -Compress -Depth 4
        $process.StandardInput.Write($request)
        $process.StandardInput.Close()
        if (-not $process.WaitForExit(300000)) { $process.Kill($true); $process.WaitForExit(); throw "Azure Artifacts $Operation timed out." }
        $output = $stdout.GetAwaiter().GetResult()
        [void]$stderr.GetAwaiter().GetResult()
        if ($process.ExitCode -ne 0) { throw "Azure Artifacts $Operation failed (exit $($process.ExitCode)). Check Azure CLI/azure-devops installation, sign-in, feed permissions and the pinned package version. No private command output was logged." }
        if ($Json) {
            if ($output.Length -gt 1048576) { throw 'Azure feed metadata exceeds the supported size.' }
            try { return ($output | ConvertFrom-Json -Depth 20) } catch { throw 'Azure Artifacts returned invalid feed metadata.' }
        }
    } finally {
        if ($started -and -not $process.HasExited) { $process.Kill($true); $process.WaitForExit() }
        $start.Environment.Clear()
        $process.Dispose()
    }
}

function Assert-MigrationFeedPrivate {
    param([Parameter(Mandatory)]$Config)
    Assert-MigrationFeedEndpoint $Config
    $routes = @("feedId=$($Config.feed)")
    if ($Config.scope -eq 'project') { $routes += "project=$($Config.project)" }
    $arguments = @('devops', 'invoke', '--area', 'packaging', '--resource', 'feeds', '--route-parameters') + $routes + @('--organization', $Config.organization, '--api-version', '7.1', '--http-method', 'GET', '--output', 'json', '--only-show-errors')
    $feed = Invoke-MigrationFeedAzure -Arguments $arguments -Operation 'feed verification' -Json
    $parsedId = [Guid]::Empty
    if ($feed -isnot [pscustomobject] -or -not [Guid]::TryParse([string]$feed.id, [ref]$parsedId) -or $parsedId -eq [Guid]::Empty -or [string]::IsNullOrWhiteSpace($feed.name)) { throw 'Azure Artifacts returned incomplete feed metadata; refusing private migration transfer.' }
    if ($Config.feed -ine $feed.name -and $Config.feed -ine $feed.id) { throw 'Azure Artifacts returned a different feed than configured.' }
    $hasViewId = -not [string]::IsNullOrWhiteSpace([string]$feed.viewId) -and [string]$feed.viewId -ine [Guid]::Empty.ToString()
    if ($feed.view -or $hasViewId -or $feed.viewName -or $feed.isDeleted -eq $true -or $feed.deletedDate -or $feed.permanentDeletedDate -or $feed.scheduledPermanentDeleteDate) { throw 'Migration transfers require an active feed, not a view or deleted feed.' }
    if ($Config.scope -eq 'project') {
        # Azure CLI returns this enum as either "Private" or "private".
        if ($feed.project -isnot [pscustomobject] -or $feed.project.visibility -isnot [string] -or $feed.project.visibility -ine 'private' -or ($Config.project -ine $feed.project.id -and $Config.project -ine $feed.project.name)) { throw 'Migration packages require a feed in the configured private Azure DevOps project; public or unknown project visibility is rejected.' }
    } elseif ($null -ne $feed.project) { throw 'Expected an organization-scoped feed without a project.' }
    # Azure public feeds are project-scoped in public projects. Organization
    # feeds still require configured membership/ACLs, managed by the feed owner.
    return $feed
}

function Test-MigrationFeedLocalAssets {
    param([Parameter(Mandatory)]$Entries, [Parameter(Mandatory)][string[]]$Dialects, [Parameter(Mandatory)][string]$Root)
    Assert-MigrationFeedPlainPath $Root
    $complete = $true
    $utf8 = [Text.UTF8Encoding]::new($false, $true)
    foreach ($dialect in $Dialects) {
        $directory = Join-Path $Root $dialect
        Assert-MigrationFeedPlainPath $directory
        if (Test-Path -LiteralPath $directory) {
            foreach ($file in Get-ChildItem -LiteralPath $directory -File -Recurse -Filter '*.sql') {
                Assert-MigrationFeedPlainPath $file.FullName
                $relative = [IO.Path]::GetRelativePath($Root, $file.FullName).Replace('\', '/')
                if (-not $Entries.ContainsKey($relative)) { throw "Migration is absent from the checksum manifest: $relative" }
            }
        }
        foreach ($name in @($Entries.Keys | Where-Object { $_.StartsWith("$dialect/", [StringComparison]::Ordinal) })) {
            $path = Join-Path $Root $name
            Assert-MigrationFeedPlainPath $path
            if (-not (Test-Path -LiteralPath $path)) { $complete = $false; continue }
            $item = Get-Item -LiteralPath $path
            if ($item.PSIsContainer -or $item.Length -gt 1MB) { throw "Invalid local migration: $name" }
            $bytes = $utf8.GetBytes($utf8.GetString([IO.File]::ReadAllBytes($path)).Replace("`r`n", "`n"))
            $hash = [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData($bytes)).ToLowerInvariant()
            if ($hash -cne $Entries[$name]) { throw "Preserving modified local migration: $name. Resolve it before restoring from the feed." }
        }
    }
    return $complete
}

function Assert-MigrationFeedPackage {
    param([Parameter(Mandatory)][string]$Directory, [Parameter(Mandatory)][string]$Dialect, [Parameter(Mandatory)]$Package)
    Assert-MigrationFeedPlainPath $Directory
    $files = @(Get-ChildItem -LiteralPath $Directory -Force)
    if ($files.Count -ne 2 -or @($files | Where-Object { $_.PSIsContainer -or $_.Name -cnotin @('migrations.zip', 'package.json') }).Count) { throw 'Migration package must contain exactly migrations.zip and package.json.' }
    foreach ($file in $files) { Assert-MigrationFeedPlainPath $file.FullName }
    $metadata = Read-MigrationFeedJson (Join-Path $Directory 'package.json')
    Assert-MigrationFeedFields $metadata @('version', 'dialect', 'name', 'packageVersion', 'migrationSetSha256') 'migration package metadata'
    foreach ($field in @('dialect', 'name', 'packageVersion', 'migrationSetSha256')) {
        if ($metadata.$field -isnot [string]) { throw 'Invalid migration package metadata type.' }
    }
    if (($metadata.version -isnot [long] -and $metadata.version -isnot [int]) -or $metadata.version -ne 1 -or $metadata.dialect -cne $Dialect -or $metadata.name -cne $Package.name -or $metadata.packageVersion -cne $Package.version -or $metadata.migrationSetSha256 -cne $Package.migrationSetSha256) { throw 'Migration package metadata does not match the checked-in package pin.' }
    $archive = Get-Item -LiteralPath (Join-Path $Directory 'migrations.zip')
    if ($archive.Length -gt 20MB -or $archive.Length -eq 0) { throw 'Invalid migration package archive size.' }
    # The general importer also accepts full recovery ZIPs. Feed packages have a
    # narrower contract: a desktop SQLite package must never carry PostgreSQL.
    $stream = [IO.File]::OpenRead($archive.FullName)
    $zip = $null
    try {
        $zip = [IO.Compression.ZipArchive]::new($stream, [IO.Compression.ZipArchiveMode]::Read)
        if ($zip.Entries.Count -eq 0) { throw 'Empty migration feed archive.' }
        foreach ($entry in $zip.Entries) {
            if (-not $entry.FullName.StartsWith("$Dialect/", [StringComparison]::Ordinal)) { throw 'Migration feed package contains another dialect or unexpected archive path.' }
        }
    } finally {
        if ($zip) { $zip.Dispose() }
        $stream.Dispose()
    }
}
