# Snapshot development and build separation — 2026-12-06

## Implemented distinction

The user requested local development from received QA snapshot artifacts without developer QA/production database access. The implementation now separates:

1. **API and snapshot tests:** build the API with no migration assets; restore a trusted sanitized schema/data snapshot into disposable Docker PostgreSQL. Do not replay canonical migrations during snapshot setup.
2. **Desktop provisioning:** build cabinet core/CLI with only matching SQLite assets. The `ncade_desktop` Go tag embeds only the SQLite tree. A PostgreSQL snapshot never replaces or initializes `C:\.ncade\cabinet.db`.
3. **Canonical migration tests:** keep fresh-schema and upgrade coverage, immutable hashes and explicit isolated databases. Admin/migration tools still require the appropriate private schema assets.

Work remains uncommitted on `main`, based on upstream `0f7b3ca`. The user's earlier launcher changes and context docs remain preserved. No QA/production connection, Azure deployment or real cabinet operation occurred.

## Build and migration interfaces

| Command | Scope |
| --- | --- |
| `Build.ps1 -Target Api` | Only `ncade-api`; no SQL prerequisite |
| `Build.ps1 -Target Desktop` | Core, operator CLI and C#; validates/embeds SQLite only |
| `Build.ps1 -Target Admin` | Trusted migration/catalog/pilot tools; full bundle |
| `Build.ps1 -Target All` | Combined build; compatibility default |
| `Test.ps1 -Target Api` | API/client tests and synthetic workflow checks, no private SQL |
| `Test.ps1 -Target Desktop` | SQLite-scoped checks, tagged cabinet tests and C#/IPC |
| `Test.ps1 -Target Migrations` / `All` | Canonical migration/full coverage; `-Postgres` adds the isolated native PostgreSQL test cluster |

`Run.ps1` explicitly requests `Desktop`. `Test.ps1` defaults to `All`, retaining the existing CI behavior. Test targets clear/restore inherited PostgreSQL integration opt-ins. Standalone `Test-Postgres.ps1` validates only the PostgreSQL dialect.

`Private-Migrations.ps1` accepts `-Dialect all|sqlite|postgres` (default `all`). Scoped Check/Export operates only on the chosen dialect. Scoped Import accepts an exact scoped archive or a complete all-dialect archive; every entry is verified before writing only selected files. Unexpected/partial/duplicate/tampered archives and edited selected local files remain rejected. No canonical migration or checksum was synthesized or changed.

## Snapshot receiver and local API

See [local snapshots](../local-snapshots.md) and [manifest template](../../build/local-snapshot.example.json) for the package contract and commands. The receiver accepts exactly `manifest.json` plus `catalog.dump`, verifies declared identity/size/hash/custom-format header, and stages a locked verified copy before restoration. Package trust/sanitization must come from the authorized producer; checksums alone do not prove either.

Start/Stop scripts accept only a local named-pipe Docker context. Each restore creates a new internal network, PostgreSQL container and fixed-target relay, all labeled with a unique ownership ID. Docker does not publish ports for an internal-only database network, so a small standard-library Go relay provides a loopback-published port while PostgreSQL itself remains internal-only. The relay forwards only to its one generated database name; it has a read-only root, no Linux capabilities and a nonroot user. No cabinet/ROM folders are mounted.

The API uses a fresh SELECT-only database role and distinct local admin/operator keys. Credentials are Windows current-user DPAPI protected in ignored instance state. The runner clears inherited `NCADE_*`/`PG*` variables, passes local configuration only to its child, and does not modify saved operator credentials. `NCADE_API_LOCAL_SNAPSHOT=true` requires a loopback listener, single loopback database connection and no Drive delivery configuration. It blocks writes, emulator refresh and all artifact delivery. Existing Azure behavior is unchanged when this explicit local mode is absent.

The first slice is deliberately metadata-only. It does not provide game/emulator fixture downloads or a complete station-installation E2E test. A snapshot export cannot by itself make QA URLs safe to consume; the trusted producer must remove/replace sensitive/live references.

## Validation completed

- Real `Test.ps1 -Target Api` passed, including eight package groups, 18 build/test dispatch scenarios, 36 scoped-migration assertions plus dialect round-trip checks, and 20 snapshot package/state/ownership checks.
- Existing 21 launcher scenarios passed with the explicit Desktop target.
- Desktop embedded-asset boundary test passed: no PostgreSQL files in `ncade_desktop` builds.
- Snapshot API unit checks passed, including rejection of remote PostgreSQL fallback hosts and blocked write/download/refresh routes. Defaults/Azure configuration tests also passed.
- Relay binary round-trip/half-close test passed.
- `Test-SnapshotIntegration.ps1 -NoBuild` passed using a synthetic PostgreSQL custom dump: restore, authenticated API reads, read-only DB role, restricted local API and owned teardown. Docker inspection confirmed no snapshot/fixture containers or owned networks remained.
- `Build-AzureApi.ps1` passed; package still contains exactly `ncade-api.exe` and `web.config`. Azure deployment templates/scripts, Dockerfile and GitHub workflow definitions are unchanged.
- The nine original private SQL files remain byte-identical to the pre-integration backup and ignored by Git. No real saves, settings, emulator profiles, firmware or ROMs were modified.

No real QA snapshot was received or exported. No full desktop build/gameplay test was run: `sqlite/006_game_metadata.sql` remains absent. Missing PostgreSQL 005/006 now affects admin/full migration work only. A matching canonical SQLite artifact or trusted prebuilt desktop/core is still required for desktop execution at the current schema revision.

## Next work

- Implement the trusted QA-side sanitizer/export job and authenticated artifact publication/retention. Developers should consume that output rather than receive QA credentials.
- Publish a matching SQLite build artifact independently of PostgreSQL data snapshots.
- Define controlled synthetic/redistributable asset delivery for installation E2E before enabling downloads in a separate explicit fixture mode.
- Continue the operator suite-plan API and CLI selector in the [alpha checklist](../alpha-readiness.md). Keep migration tests separate and LAN multiplayer last.
