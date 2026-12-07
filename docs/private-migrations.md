# Private migration delivery

Migration SQL is private and ignored. Preserve authorized SQL before updating an
older checkout where tracked SQL is deleted. The repository-history cleanup is
tracked in the [privacy handoff](handoffs/2026-12-06-repository-privacy.md); a rewrite
cannot revoke copies in other clones or remove GitHub's cached/pull-request refs.

The public repository contains only a placeholder and
`build/migrations.lock.json`, which records filenames and normalized SHA-256
checksums. The private bundle contains twelve current PostgreSQL/SQLite migration
files. It contains no database passwords. Keep bundles in access-controlled
storage and supply them only to trusted build/deployment jobs.

Normal developer delivery uses [Azure Artifacts Universal Packages](artifact-feeds.md).
The repository pins dialect-specific package versions, and build scripts restore
missing assets after feed authentication. The ZIP import/export commands below
remain the validated package payload format and bootstrap/recovery tools; users
should not need to locate a private ZIP for each checkout.

Migration assets and test-data snapshots are different inputs. A sanitized
PostgreSQL schema/data snapshot can initialize disposable Docker PostgreSQL for
local API tests without these migration files. See [local snapshots](local-snapshots.md).
The desktop initializes a separate SQLite database and needs its matching SQLite
assets. Fresh-database and upgrade tests continue to require canonical migrations.

The historical PostgreSQL upgrade fixture is a separate private package:
`ncade-test-fixtures-postgres` version `1.0.0`, pinned in
`build/postgres-test-fixtures.lock.json`. Run
`./scripts/Postgres-TestFixtures.ps1 -Action Restore` after feed authentication.
`Test-Postgres.ps1` and protected PostgreSQL CI do this automatically. Existing
verified files work offline; edited files fail verification and are never replaced.
The package contains the unchanged `legacy_pilot.sql` and its metadata. API and
desktop builds do not need it. Synthetic snapshot SQL remains public.
The V3 ZIP fallback does not contain this fixture; PostgreSQL CI still needs the
feed-read credential for its separate fixture-restore step when using that fallback.

| Build/test target | Migration prerequisite |
| --- | --- |
| `Build.ps1 -Target Api`, `Test.ps1 -Target Api` | None |
| `Build.ps1 -Target Desktop`, `Test.ps1 -Target Desktop` | SQLite only |
| `Build.ps1 -Target Admin` / `All`, `Test.ps1 -Target Migrations` / `All` | Complete bundle |

Build/test defaults remain `All` to retain existing CI coverage. `Run.ps1` selects
`Desktop` explicitly. Cabinet Go binaries use the `ncade_desktop` build tag and
embed only SQLite assets, even when PostgreSQL SQL exists in the checkout.

```powershell
# On an authorized machine with the SQL already present:
./scripts/Private-Migrations.ps1 -Action Check
./scripts/Private-Migrations.ps1 -Action Export -ArchivePath artifacts/private/ncade-migrations.zip

# On another authorized checkout, after receiving the bundle privately:
./scripts/Private-Migrations.ps1 -Action Import -ArchivePath <private-bundle.zip>
./scripts/Test.ps1 -Target All -Postgres

# Desktop-only: accept either a complete SQLite bundle or the full bundle.
./scripts/Private-Migrations.ps1 -Action Import -Dialect sqlite -ArchivePath <private-bundle.zip>
./scripts/Test.ps1 -Target Desktop
```

Export refuses to overwrite an existing archive. Import checks every path and
checksum, rejects extra/missing/duplicate entries, and preserves edited local SQL.
It verifies the complete bundle before writing. Line endings normalize to LF,
matching the migration ledger. Build fails early with an actionable error if any
required migration is absent or changed. It never downloads SQL from a public URL.

`-Dialect all|sqlite|postgres` defaults to `all`. Scoped Check/Export ignores the
other dialect; scoped Import validates every supplied entry but writes only the
selected dialect. Exact scoped bundles and complete all-dialect bundles are
accepted; partially mixed archives are rejected. Default exports are
`artifacts/private/ncade-migrations.zip`, `ncade-migrations-sqlite.zip`, or
`ncade-migrations-postgres.zip`. `Test-MigrationScopes.ps1` exercises these rules
with synthetic assets and does not require any private SQL.

For a new migration, retain immutable applied files, add a numbered SQL file,
update the checksum manifest with the normalized SHA-256 of the new file, export
a new private bundle, and run integration tests before deployment. Keep earlier
bundles for rebuilding earlier application versions.

## Recover from an existing SQL backup

A backup folder containing the canonical `sqlite/` and `postgres/` trees can be
verified and exported without copying unrelated backed-up source files. For Check
and Export, `-DestinationRoot` selects the source migration tree and does not
modify it:

```powershell
$migrationBackup = 'C:\Private\database\migrations' # Use the actual backup path.
./scripts/Private-Migrations.ps1 -Action Check -DestinationRoot $migrationBackup
./scripts/Private-Migrations.ps1 -Action Export -DestinationRoot $migrationBackup `
  -ArchivePath artifacts/private/ncade-migrations-recovered.zip
./scripts/Private-Migrations.ps1 -Action Import -Dialect sqlite `
  -ArchivePath artifacts/private/ncade-migrations-recovered.zip
./scripts/Test.ps1 -Target Desktop
```

This verifies the backup against the current checkout's manifest and imports only
SQLite. Omit `-Dialect sqlite` on Import when restoring the complete bundle for
trusted administration work. Import copies migration assets; it neither connects
to PostgreSQL nor applies migrations to an existing cabinet. Keep the resulting
ZIP private and ignored by Git. See the [December 6 recovery handoff](handoffs/2026-12-06-migration-recovery.md)
for this checkout's recovered bundle location.

## Private CI bootstrap and feed transition

The normal distribution path is the version-pinned private feed described in
[artifact feeds](artifact-feeds.md). Enable `NCADE_MIGRATION_FEED_ENABLED` only
after publication and a fresh-directory readback have passed. The V3 secret
below remains the initial publisher source and compatibility fallback while
feed access is being enabled; it is not the developer download mechanism.

The workflow always builds/tests the independent API without SQL. On November 11,
2026, `KDotIV/NostalgiaCade` was configured with the `private-build` environment,
an exact `main` branch restriction, `KDotIV` as required reviewer, and the
environment-only `NCADE_MIGRATIONS_ZIP_BASE64` secret. The repository variable
`NCADE_PRIVATE_BUILDS_ENABLED` enables the desktop and database jobs. Both jobs
must explicitly reference `environment: private-build` to access that secret.

The desktop metadata update uses the versioned environment secret
`NCADE_MIGRATIONS_ZIP_BASE64_V3` (12 migrations, including SQLite 006). Its workflow maps that value to the same import
environment variable. The original and V2 secrets remain available to earlier commits;
SQL and ZIP contents are never added to the public repository.

For a new repository, reproduce these settings:

1. Create a protected GitHub environment named `private-build`, restrict it to
   the trusted default branch, and require approval for its secrets.
2. Store the base64-encoded ZIP as its `NCADE_MIGRATIONS_ZIP_BASE64_V3` secret. Base64
   is transport encoding; GitHub's secret storage/access controls provide privacy.
3. Set the repository variable `NCADE_PRIVATE_BUILDS_ENABLED` to `true`.

For each trusted `main` run, open **Actions → Foundation checks → Review
deployments**, select `private-build`, and approve it after reviewing the commit.
The owner may approve their own run, which is necessary for this single-owner
repository. Approval releases both private jobs; pull requests do not qualify.

To prepare the value locally without printing SQL/base64 into a terminal log:

```powershell
$bundle = [IO.File]::ReadAllBytes((Resolve-Path artifacts/private/ncade-migrations.zip))
Set-Clipboard -Value ([Convert]::ToBase64String($bundle))
# Paste into the protected environment secret, then clear the clipboard.
```

The jobs run only for the default branch on push/manual dispatch. Pull requests
never receive this bundle. Go caching is disabled in private jobs because compiled
packages embed SQL. Do not upload private SQL, the archive, or binaries
embedding it as public CI artifacts. The current ZIP is small enough for a secret;
move to authenticated private artifact storage if the bundle grows beyond GitHub's
secret size limit. Use a versioned environment secret when the manifest changes,
then update the workflow's secret reference in the same commit as the manifest.
This keeps earlier commits buildable. Verify the matching checksum manifest before
approving the next run; never use a repository-wide migration secret.

See GitHub's [environment protection](https://docs.github.com/en/actions/how-tos/deploy/configure-and-manage-deployments/manage-environments)
and [secret limits](https://docs.github.com/en/actions/reference/security/secrets).

The local desktop needs its SQLite schema to install and run; authorized binaries
embed migration assets. Embedded SQL can be recovered from distributed binaries.
Keeping source assets private controls source distribution, not database access.
Runtime credentials, network access, least-privilege grants and validated handlers
remain the deployed security boundaries. A public checkout alone intentionally
cannot build a complete working desktop until its owner supplies this bundle.
