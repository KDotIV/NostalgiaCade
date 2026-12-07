# Private administrator helper packages

Private catalog/credential administration helpers are distributed through the
private [sengoku-private Azure Artifacts feed](https://dev.azure.com/BattleLedger/Sengoku/_artifacts/feed/sengoku-private),
separately from migration assets. They are restored to ignored local paths and
must not be committed. Shared build/test scripts and the bootstrap remain tracked.

`build/private-admin-tools.lock.json` pins Universal Package `ncade-admin-tools`
version `1.0.0`, with the exact SHA-256 and byte size of each helper:

- `scripts/Install-CatalogSuite.ps1`
- `scripts/Manage-CatalogApi.ps1`
- `scripts/Refresh-EmulatorCatalog.ps1`
- `scripts/Set-CatalogConnection.ps1`
- `scripts/Set-DriveAuthentication.ps1`

The package contains these five files under `scripts/`, plus `package.json`.
It contains no SQL, credentials, operator settings, binaries or local data.
The lock pins raw bytes, including line endings. Do not normalize or modify a
released helper without publishing and pinning a new immutable version.

## Restore for trusted administrators

Use PowerShell 7, Azure CLI and the Azure DevOps extension. Authenticate using a
feed reader identity; [artifact feed setup](artifact-feeds.md#developer-setup)
documents sign-in and the hidden PAT prompt. Keep credentials out of command text.

```powershell
./scripts/Private-AdminTools.ps1 -Action Restore
```

Restore verifies the private feed and exact package version, validates every
file and metadata field in staging, then creates only missing approved helpers.
Existing files must match the pin; changed local helpers are preserved and cause
an error. Complete valid local copies work offline. Restore never executes any
downloaded helper, contacts PostgreSQL or modifies cabinet storage.

API/Desktop builds do not restore this package and do not require feed access
for administrator helpers. The helpers use the shared scripts in this checkout;
this is a repository administration package, not a standalone cabinet installer.

To verify remote availability without altering existing scripts:

```powershell
$proof = Join-Path '.cache/admin-tools-proof' ([guid]::NewGuid().ToString('N'))
./scripts/Private-AdminTools.ps1 -Action Restore -DestinationRoot $proof
```

`-DestinationRoot` and `-SourceRoot` are repository roots (the script appends
`scripts/`). `-ForceDownload` checks the feed even when local helpers are complete;
it never permits overwriting modified files. An explicit `-ConfigPath` supports
synthetic tests or a reviewed replacement pin; no environment override is inferred.

## Prepare and publish

An authorized publisher starts with all five exact pinned helpers. Preparation
works offline; publication additionally requires Feed Publisher permission and
Packaging Read & write access. The destination must be a private feed.

```powershell
./scripts/Private-AdminTools.ps1 -Action Prepare
./scripts/Private-AdminTools.ps1 -Action Publish
```

Each action creates a new directory under ignored `artifacts/private/admin-tools/`
unless `-OutputDirectory` specifies a new path. Existing output directories are
rejected. `Publish` prepares and validates its own payload before transfer; it
does not execute the helpers. Use the fresh-directory restore above after
publication. Publication and successful remote readback must precede removing
the source copies from version control. A local prepared package alone is not
durable delivery. Never delete or replace an already published package version.

Synthetic validation requires no private package, secrets, SQL or Azure connection:

```powershell
./scripts/Test-PrivateAdminTools.ps1
```

The bootstrap reuses `MigrationFeed.Common.ps1` for endpoint/privacy validation,
JSON/link checks and credential-safe Azure CLI transport. File paths are an
independent fixed allowlist; unexpected entries, directories, links, traversal
paths, duplicate metadata, altered bytes and mismatched versions are rejected.
