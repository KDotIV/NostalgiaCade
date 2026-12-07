# Local development from catalog snapshots

Local API work can restore a sanitized QA catalog artifact into disposable Docker PostgreSQL without receiving QA/production database credentials. Snapshot setup does not replay PostgreSQL migrations and does not read `NCADE_POSTGRES_DSN` from the developer's environment. The native Windows desktop still creates its own SQLite database; a PostgreSQL snapshot does not replace that schema or a real cabinet database.

This first slice supports **metadata-only** API exploration and validation. Download tickets, emulator refresh, artifact publication and other delivery/write routes are disabled by local snapshot API mode. It does not yet supply a downloadable game/emulator fixture service or prove the complete installation E2E workflow.

## Artifact contract

Obtain a package from the trusted QA export/release process through private artifact storage. The receiver does not connect to QA or create exports. A package directory must contain exactly:

```text
manifest.json
catalog.dump
```

`catalog.dump` is a PostgreSQL **custom-format** schema-and-data archive, up to 1 GiB. The producer must export a catalog compatible with the stated application/schema revision. The [manifest example](../build/local-snapshot.example.json) is a template: its byte count and all-zero checksum are placeholders, not a valid supplied snapshot.

The manifest records version `1`, a stable `snapshotId`, PostgreSQL major version `16`, `17` or `18`, a full source commit, schema version, UTC creation time, sanitization version, `downloadsDisabled: true`, and the dump's exact filename, bytes and SHA-256. No arbitrary archive paths, extra package files or secret fields are accepted. The receiver verifies structure, file identity, size, checksum and archive header before creating a database. These checks establish package integrity; they do not independently authenticate its publisher or prove its sanitization.

The producing pipeline must sanitize before publication:

- Retain useful catalog relationships and representative edge cases, with consistent IDs.
- Remove personal/operational identifiers, credentials, signed URLs and environment-specific secret material. Replace real private asset endpoints with controlled fixtures or inert references.
- Export the approved catalog and compatible baseline only. Do not include QA role passwords, ownership requirements or extensions/functions that depend on QA services.
- Restore-test the artifact before release, record the matching PostgreSQL/app/schema versions, and distribute it through access-controlled artifact storage. A dump is executable database content and must come from the trusted producer.

The receiver cannot derive the canonical migration files or their history from a snapshot. Fresh-schema/upgrade migration tests remain a distinct workflow using the verified migration assets.

## Start the disposable database and local API

Requires PowerShell 7 on Windows x64, the repository's Go toolchain and Docker Desktop's local Linux engine. SSH/TCP Docker contexts and remote `DOCKER_HOST` overrides are rejected before resource operations. From the repository root:

```powershell
$snapshot = ./scripts/Start-LocalSnapshot.ps1 -PackageDirectory 'C:\Private\ncade-qa-snapshot'
./scripts/Run-LocalSnapshotApi.ps1 -StatePath $snapshot.StatePath -CheckOnly

# Keep the metadata API running; explicitly copy its local-only operator key.
./scripts/Run-LocalSnapshotApi.ps1 -StatePath $snapshot.StatePath -CopyOperatorKey
```

The API runner builds only `ncade-api` unless `-NoBuild` is supplied. Its check mode verifies readiness, authenticated catalog reads and blocked write/delivery routes. Interactive mode prints a loopback API URL, creates separate local API keys, and stays attached until stopped. Use the displayed local URL and local operator key for an isolated client configuration. Do not overwrite a real cabinet's enrolled API connection merely to test the snapshot.

The receiver pulls the official `postgres:<major>-bookworm` image and creates a new uniquely named database container, anonymous data volumes and an internal Docker network. No host cabinet/ROM folders are mounted. Restore runs with `--no-owner --no-acl --exit-on-error --single-transaction`; fresh local roles replace QA ownership/access rules. The API role has catalog SELECT access and defaults to read-only transactions. The database joins only the internal network and has no published ports or externally routed network.

Docker does not publish ports for internal-only containers. A second restricted container therefore runs NCade's small Go TCP relay, compiled for Linux in the ignored instance directory. It reuses the PostgreSQL image, mounts only that executable read-only, runs as an unprivileged user with capabilities removed and a read-only root filesystem, and connects to the internal network plus Docker's existing bridge. Its only destination is the owned database on port 5432, fixed when launched; clients cannot choose a target. The relay publishes one random `127.0.0.1` port for the native local API. The database retains its external-network isolation. No general proxy or host networking mode is enabled.

Local handoff files live under ignored `.cache/local-snapshots/<instance>/`:

- `state.json`: nonsecret database/relay/network identities, loopback connection coordinates and snapshot version information.
- `credentials.clixml`: a randomly generated local database password protected with Windows current-user DPAPI.
- `api.credentials.clixml`: separate local API keys created by the API runner, also DPAPI-protected.

Do not commit these files or copy encrypted credentials between Windows users/machines. No secret or connection string is printed by the scripts, and restore stderr is suppressed because PostgreSQL errors can contain SQL/data. The API runner clears inherited database/NCade configuration from its child environment before setting the local connection. It accepts no Drive configuration in local snapshot mode.

## Stop and repeat

Stop the local API first with Ctrl+C, then:

```powershell
./scripts/Stop-LocalSnapshot.ps1 -StatePath $snapshot.StatePath
```

Teardown verifies both containers' exact IDs, names, ownership labels, network membership, relay fixed-target/runtime/bind-mount configuration and loopback port binding before deleting the owned containers and their anonymous volumes/internal network. Docker's existing bridge is never removed. Teardown also accepts an owned stopped relay; it never uses Docker prune and never deletes host cabinet folders. Nonsecret state, the relay executable and encrypted local credential files remain in the ignored cache for inspection; a second stop of an already stopped instance is a no-op. Starting again creates a fresh disposable database rather than mutating a prior instance.

## Verification and remaining work

If `Test-SnapshotIntegration.ps1` cannot be found or `Test.ps1 -Target Api` asks for real SQLite migrations, check that your terminal is in the checkout containing the snapshot/build split. An older `Test.ps1` has no `Target` parameter and still invokes the full build. Uncommitted changes in another checkout are not available through `git pull`. Verify the script exists with `Test-Path ./scripts/Test-SnapshotIntegration.ps1` and inspect the supported parameters with `(Get-Command ./scripts/Test.ps1).Parameters.Keys`. Use `./scripts/Test.ps1` or `.\scripts\Test.ps1`; `.scripts/Test.ps1` is a different, incorrect path.

`./scripts/Test-LocalSnapshot.ps1` checks package/state rejection cases and Docker ownership validation using synthetic data and fake Docker responses. It requires neither private SQL nor a Docker workload and runs in the normal target-based test script.

`./scripts/Test-SnapshotIntegration.ps1` is the separate, opt-in real Docker test. It creates a tiny synthetic source database with no network, generates a custom-format dump/package, restores it through the receiver, verifies the SELECT-only role and local API restrictions, then removes the owned databases/relay/network. It does not require private migrations or a QA snapshot. The first run downloads the PostgreSQL image; the API and relay use the pinned Go toolchain. Its December 6 run passed; see the [handoff](handoffs/2026-12-06-snapshot-build-split.md) for the exact validation limits.

The QA-side sanitizer/export job, authenticated artifact publication/download, supported fixture asset delivery and full installation E2E remain follow-up work. Until that producer supplies a real package, only synthetic snapshot validation can be claimed. Snapshot metadata/API tests do not establish emulator compatibility, migration correctness, or live Azure readiness. Existing Azure deployment scripts and migration jobs retain their separate responsibilities.
