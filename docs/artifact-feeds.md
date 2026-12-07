# Private migration artifact feed

Private administration helpers and the historical PostgreSQL upgrade fixture use
separate packages in this same feed. See [private admin tools](private-admin-tools.md)
and [private test fixtures](private-migrations.md). Their restoration does not add
private inputs to API-only builds or alter Azure application packaging.

The intended source for fresh developer/CI checkouts is the private
[sengoku-private feed](https://dev.azure.com/BattleLedger/Sengoku/_artifacts/feed/sengoku-private)
in the `BattleLedger` organization and `Sengoku` project. A recovered ZIP supplies
the initial publication; it is not the ongoing distribution mechanism.

Both pinned `3.0.0` packages were published and restored into a fresh directory
on December 6, 2026; all twelve canonical hashes matched. Evidence and remaining
CI activation steps are recorded in the [feed handoff](handoffs/2026-12-06-artifact-feed.md).

`build/migration-feed.lock.json` records the nonsecret feed coordinates and exact
package pins. The initial packages are `ncade-migrations-sqlite` and
`ncade-migrations-postgres`, each at version `3.0.0`. Each Universal Package contains
only `migrations.zip` and `package.json`. The ZIP contains one complete dialect;
metadata binds its dialect, package name/version and migration-set hash. The set
hash is SHA-256 over UTF-8 ordinal-sorted `path:sha256` lines, each ending in LF,
selected from `build/migrations.lock.json`. Restore also verifies every actual SQL
file through `Private-Migrations.ps1` before import.

## Developer setup

Use PowerShell 7 in the checkout containing these scripts. Install Azure CLI and
its Azure DevOps extension, then sign in with an identity granted feed Read access:

```powershell
az extension add --name azure-devops
az login
```

For identities that require PAT authentication, use the interactive hidden prompt
instead of placing a token in command text:

```powershell
az devops login --organization https://dev.azure.com/BattleLedger
```

Use a Packaging Read token for developers/CI restore. Publishing requires a
separate Packaging Read & write identity with Feed Publisher permission. Feed
credentials must not be placed in cabinet API enrollment or database settings.
See Microsoft's [feed connection instructions](https://learn.microsoft.com/en-us/azure/devops/artifacts/universal-packages/project-setup-universal-packages).

The first Universal Package operation also downloads Microsoft's native
ArtifactTool helper. On a slow connection this can exceed the wrapper's timeout;
it is separate from migration package availability. The helper is cached by Azure
CLI for subsequent commands. Do not change package versions, disable TLS checks
or replace canonical migrations to work around a tool bootstrap failure.

Normal desktop commands then restore missing SQLite assets automatically:

```powershell
./scripts/Test.ps1 -Target Desktop
./scripts/Run.ps1 -DataDir 'C:\.ncade'
```

`Build.ps1 -Target Api` and `Test.ps1 -Target Api` never fetch migrations.
Desktop requests SQLite only. Admin/All requests both dialects. Complete matching
local assets are checked and reused without network access; modified or unknown
SQL is rejected. The normal path does not silently fall back to another package,
version, database connection or public download.

For explicit restore or a clean-directory proof without touching cabinet state:

```powershell
./scripts/Migration-Feed.ps1 -Action Restore -Dialect sqlite
$proof = Join-Path '.cache/feed-proof' ([guid]::NewGuid().ToString('N'))
./scripts/Migration-Feed.ps1 -Action Restore -Dialect sqlite -DestinationRoot $proof
./scripts/Private-Migrations.ps1 -Action Check -Dialect sqlite -DestinationRoot $proof
```

Importing SQL assets does not connect to PostgreSQL or apply them to a cabinet.
Starting a cabinet later can apply its pending SQLite migrations normally. Test
data snapshots are a separate workflow; a PostgreSQL snapshot cannot provide
the desktop's SQLite source migrations.

## Initial publication and future versions

An authorized publisher starts with the complete canonical migration source.
Preparation validates it and constructs packages locally without contacting Azure:

```powershell
./scripts/Migration-Feed.ps1 -Action Prepare -Dialect all
```

Publication is an explicit action; normal builds cannot publish:

```powershell
./scripts/Migration-Feed.ps1 -Action Publish -Dialect all
```

The publisher checks the configured feed identity/privacy and validates all
selected packages before any upload. Restore uses the same feed checks. Do not
enable public project/feed visibility or publish private SQL as public GitHub
Actions artifacts. Azure Universal Package versions are immutable; if a version
already exists, verify it by downloading rather than deleting/replacing it.
See Microsoft's [publication instructions](https://learn.microsoft.com/en-us/azure/devops/artifacts/quickstarts/universal-packages)
and [package troubleshooting](https://learn.microsoft.com/en-us/azure/devops/artifacts/troubleshooting).

For a new migration, retain applied SQL unchanged, update the canonical checksum
manifest, and deliberately update the affected dialect's version and set hash in
the feed lock. Prepare, publish and download-verify that version before relying on
it from a new checkout. Keep previously released versions available for older
branches/releases; do not apply automatic retention that deletes pinned packages.
The other dialect need not change when its SQL set is unchanged.

`-ConfigPath` (or `NCADE_MIGRATION_FEED_CONFIG`) can select an explicit nonsecret
feed configuration for a controlled test environment. `-SourceRoot` supports an
authorized canonical backup during Prepare/Publish. These overrides must not be
used to bypass canonical hashes or place credentials in JSON.

## Protected CI

The existing `private-build` environment remains the authorization boundary.
Private jobs still run only from the trusted default branch, never pull requests.
Configure `NCADE_ARTIFACTS_READ_PAT` as an environment secret with Packaging Read
access. After both pinned packages have passed a real download/import, set the
repository variable `NCADE_MIGRATION_FEED_ENABLED` to `true`. The desktop job then
restores SQLite; the full database/Go job restores both dialects. Until activation,
the existing V3 bundle secret supplies private CI exactly as before.

`Publish private migration packages` is a separate manually dispatched,
default-branch-only workflow protected by the same environment reviewer. It uses
`NCADE_ARTIFACTS_PUBLISH_PAT` and validates the trusted V3 secret as its initial
source. When adding new migrations, update that versioned private source and its
workflow reference together with the reviewed lock. No SQL, package, embedded
binary or private Go cache is uploaded as a public CI artifact.

Feed credentials are removed before launching the cabinet core, emulator,
operator terminal and snapshot helper processes. App Service packaging and
deployment configuration remain separate and do not require feed credentials.

## Verification boundary

`Test-MigrationFeed.ps1` uses synthetic SQL, copied fixture scripts and a fake Azure
CLI. It verifies package pins, tampering rejection, offline reuse, dialect scope,
privacy checks and failure preservation without real feed access.

Passing local tests or preparing a package does not establish availability in the
feed. Completion requires a successful real publish (or matching existing package)
and authenticated restore into an empty directory. Record that evidence in the
handoff. Sanitized QA catalog snapshot production/publication remains separate
work under [local snapshots](local-snapshots.md).
