# Development guide

Shared build/test tooling stays in Git. Optional administration helpers are
[private package assets](private-admin-tools.md); restore them before using
`Set-CatalogConnection.ps1` or other admin helpers mentioned below.

Updated December 6, 2026 for the player view, suite onboarding, catalog metadata delivery and local launcher reconciliation. This document describes executable behavior; the other architecture documents also include future milestones. See the [operator workflow and examples](operator-cli.md) and [alpha readiness requirements](alpha-readiness.md).

## Project map

| Path | Responsibility |
| --- | --- |
| `src/NostalgiaCade.Desktop` | Avalonia/XAML and MVVM presentation; no database or installation policy |
| `src/NostalgiaCade.Client` | C# IPC framing, version checks, discovery and process lifecycle |
| `cmd/ncade-core` | Go composition root; lock, database, endpoint and IPC server |
| `cmd/ncade-api`, `internal/apihost` | Thin HTTP entry point, environment configuration, health probes and shutdown |
| `internal/catalogapi`, `internal/postgres` | Admin catalog handlers and remote connection pooling |
| `internal/suiteplan`, `internal/catalogclient` | SQL-free signed suite-plan contract, authenticated catalog reads and scoped download tickets |
| `internal/core` | Cabinet status/catalog queries |
| `internal/library` | Storage setup, imports/downloads, durable switching and Dolphin/DuckStation/PCSX2/RPCS3/Eden sessions |
| `internal/gamemetadata` | Shared typed presentation metadata carried from catalog editions to local games |
| `internal/cli`, `cmd/ncade` | Operator commands and first-run console guide; mutations go through IPC |
| `internal/ipc` | Transport, framing and JSON-RPC dispatch |
| `internal/database` | SQLite/PostgreSQL adapters and embedded migration runner |
| `cmd/ncade-migrate` | Explicit migration CLI for development/deployment tooling |
| `tests/NostalgiaCade.Tests` | C# protocol, real Go-process integration and Avalonia UI tests |

The unused root Cobra scaffold was removed. Each `cmd/<name>` is a separate executable in the same Go module, following the [Go project layout guide](go-project-layout.md). Use `go run ./cmd/ncade-api` for the API or the scripts below for the desktop.

## Build and run

Open `NostalgiaCade.slnx` for C# development. The Go module remains at the repository root. Use PowerShell 7 on Windows x64:

```powershell
./scripts/Build.ps1 -Target Desktop
./scripts/Run.ps1
```

To reopen an existing local cabinet, use `./scripts/Run.ps1 -DataDir 'C:\.ncade'`. The launcher prints the selected application-state directory and passes it to the desktop and its onboarding CLI. Selection precedence is `-DataDir`, the process `NCADE_DATA_DIR`, a repository-root `.ncade.local.json`, the saved Windows user `NCADE_DATA_DIR`, then the usual `%LOCALAPPDATA%/NostalgiaCade` default. Copy `examples/run.local.example.json` to `.ncade.local.json` and edit `dataDir` to remember a local preference. This file is Git-ignored, accepts only the local directory setting, and is read only by `Run.ps1`; build, PostgreSQL migration/catalog tools and Azure deployment configuration do not read it. The launcher restores the previous process `NCADE_DATA_DIR` when it exits.

Normal startup opens the desktop directly, allowing its first-run `admin --onboard` flow to handle storage and suite setup. Use `-NoBuild` with compatible existing binaries, or `-NoBuild -SetupOnly` to run/check only the storage guide without opening the desktop. The storage-only option retains the CLI error and identifies the selected data directory and diagnostic log on failure. Selecting an existing library's data directory skips an already-completed storage guide; entering its content folders into another cabinet's guide does not move or adopt that library.

`Build.ps1 -Target Desktop` builds `ncade-core.exe`, `ncade.exe` and the desktop, requiring only SQLite migrations. `-Target Api` builds only `ncade-api.exe` without private SQL. `-Target Admin` builds migration/catalog/pilot tools and requires the complete bundle; `-Target All` retains the former combined build and remains the default for compatibility. `Run.ps1` selects `Desktop` explicitly. Only core and operator CLI are copied into the desktop's `core` subdirectory under `src/NostalgiaCade.Desktop/bin/Debug/net10.0`; cabinet executables use `ncade_desktop` to embed only SQLite assets. Keep that folder beside the desktop. A direct .NET build without first building Go cannot produce a runnable cabinet bundle.

Build targets that need SQL first restore their pinned dialect packages from the [private artifact feed](artifact-feeds.md) when assets are missing. A verified complete local migration tree needs no feed connection. Authenticate once with Azure CLI/Azure DevOps; never put a PAT in the repository, command arguments or cabinet configuration. Package versions and migration checksums are reviewed source inputs. `Test-MigrationFeed.ps1` verifies the restore/publish contract using synthetic packages and a fake Azure CLI; it does not prove live publication.

For realistic local catalog data, use the [sanitized snapshot workflow](local-snapshots.md). It restores a received package into isolated Docker PostgreSQL and launches a local metadata-only API without QA/production credentials or migration replay. This is separate from native cabinet SQLite and fresh-schema/upgrade migration tests.

`Environment.ps1` puts dependency/build caches in ignored `.cache`, enables Go toolchain selection, and disables .NET/Avalonia build telemetry. NuGet dependencies use lock files; Go uses `go.sum`. Do not commit caches, database files, logs, binaries or secrets. Release builds use `./scripts/Build.ps1 -Configuration Release`; installer signing and size measurements remain release work.

## Player view and administrator entry

The Avalonia player view uses native vector frames, a three-card carousel and a right-side details panel. It displays only the active suite, with a glowing START action for available games and UNAVAILABLE otherwise. No suite picker, settings menu or controller administrator action is exposed. Game return, graceful exit and confirmed game switching remain available to players.

Ctrl+Shift+F10 opens the bundled `ncade admin` terminal. Windows registers the chord globally so it also works from a running emulator; the window handles the same chord when focused. First launch on an unconfigured or empty cabinet opens `admin --onboard` once. The default wizard verifies the saved operator API key (or prompts for enrollment), collects paths, lists eligible published suites, verifies a frozen signed plan, prepares exact emulator packages and required BIOS/firmware, then asks for remove-first installation confirmation. `onboard --resume` reconnects using saved operation keys and refreshes expired game capabilities on a new attempt without changing the pinned release. `onboard --config PATH` retains advanced prepared-bundle onboarding. Neither the player UI nor core receives the operator key or connects to PostgreSQL.

Cloud onboarding has separate contracts and tests: `internal/suiteplan` canonicalizes/signs plans, `internal/catalogapi` publishes and validates them against current artifact eligibility, `internal/catalogclient` rejects changed plans and unsafe tickets, and `internal/cli/cloud.go` coordinates durable core operations. `library.verify` confirms the exact active release, completed operation, inventory and emulator prerequisites at completion/resume; it is not a full disk checksum scan or a gameplay test. `scripts/Test-Postgres.ps1` runs `TestPostgresSuitePublication` in its disposable local database. These tests never need QA access. The metadata-only snapshot API intentionally rejects installation-plan discovery and delivery.

Catalog edition details flow through the pilot manifest, SQLite's `local_games.metadata_json`, IPC and the C# contracts into `GameCard`. The existing artifact/edition relationship remains authoritative. SQLite migration 006 adds the offline snapshot; it is delivered in private bundle V3. The operator's `genre metadata` command refreshes this snapshot without reinstalling games. Optional cover images are bounded to 8 MiB each and 100 cached files; missing artwork uses native title cards. Browsing and launching remain available offline.

## Local state and process lifecycle

The application-state directory defaults to `%LOCALAPPDATA%/NostalgiaCade`. Override `NCADE_DATA_DIR` for an isolated cabinet. Setup accepts either one explicit root (expanded into six content subfolders) or individual emulator/ROM/firmware/save/settings/cache paths. The state directory may be their parent or a separate location, but cannot sit inside a content folder. Setup does not move the running database or an existing library; see the [operator guide](operator-cli.md) for a new installation entirely under one root. `NCADE_CORE_PATH` can override the bundled core executable during debugging. Neither setting provides a remote connection.

The core exclusively locks `core.lock`, migrates `cabinet.db`, then publishes `core-endpoint.json` containing a random pipe name, protocol version and process ID. The desktop discovers an existing core or starts its bundled copy. Its connection is serialized and each exchange has a deadline. Refresh reconnects after a failure; a killed core leaves a harmless stale endpoint which a new core replaces. Desktop connections register with the core. Closing the last desktop requests graceful idle shutdown, regardless of which client originally started it. Closing one of several desktops keeps the shared core alive. A lost desktop pipe releases its registration; after a short reconnect grace period, an idle orphan exits automatically. Active games/operations defer shutdown until finished. CLI-only cores retain explicit shutdown. The desktop never kills a process based on a discovery-file PID.

The next desktop can reattach to a core retained for active work after a UI crash. Shutdown is rejected while a mutation/game is active. CLI work continues after disconnection. Dolphin sessions survive core crashes and recover using PID plus creation time; ambiguous launches stay blocked for explicit operator reconciliation.

Windows named-pipe access is restricted to the current Windows user and rejects remote clients. This is a local transport boundary, not venue/operator authentication. The prototype assumes a trusted Windows login; it is not a locked-down cabinet. Future privileged device setup must use a separate narrow elevation boundary.

## Database migrations

A desktop source build needs the privately supplied, checksum-verified SQLite assets; PostgreSQL files are not a cabinet prerequisite. Admin/all builds and canonical migration tests use the complete bundle. See [private migration delivery](private-migrations.md). API builds and snapshot restore require no private migrations. See [local/Azure hosting](api-hosting.md) and [API requests](catalog-admin-api.md).

SQL files are embedded in the core and migration CLI. SQLite migrations run before pipe discovery, with WAL, foreign keys and a busy timeout. Tables cover genres, settings, games, artifacts, operations/steps, active-suite state, emulator profiles and play sessions. Migration 003 upgrades the foundation without editing its applied files, retaining existing local rows and permitting multiple entries to share one artifact.

PostgreSQL migrations retain catalog tables for emulators/releases, artifacts/sources/dependencies, games/editions, genres/suites and onboarding. Migration 005 consolidates pilot metadata and removes management/reporting tables and accidental remote copies of cabinet state. Local SQLite remains unchanged. Large payloads stay at download URLs or in object storage.

Seeds create five genres. Runtime Sengoku-Admin authorization uses a server-configured bearer credential in the new [catalog API](catalog-admin-api.md), independent of PostgreSQL login names. Administrative CLI tools remain restricted by database credentials.

To migrate an explicitly selected local SQLite file, ensure its parent directory exists:

```powershell
./artifacts/bin/ncade-migrate.exe --database sqlite --path ./artifacts/dev-cabinet.db
```

For PostgreSQL, supply a Go/pgx-compatible PostgreSQL URI or keyword DSN through `NCADE_POSTGRES_DSN`, then run:

```powershell
./artifacts/bin/ncade-migrate.exe --database postgres
```

The CLI does not accept an Npgsql-style semicolon connection string. Remote environments must use TLS with hostname/certificate verification (`sslmode=verify-full`) and a separately provisioned migration identity. `Set-CatalogConnection.ps1` accepts a hidden password and constructs the URL without printing it. Never paste credentials into tracked files or distribute them with the cabinet. The CLI does not provision an Azure server, network rules, users or credentials. For Azure's manually created foundation, use `--database postgres --cleanup-catalog` after a backup. The cleanup records its own checksum and preserves the old pilot ledger without replaying historical DDL. See [PostgreSQL E2E installation](postgres-e2e.md).

Migrations run in lexical filename order in one transaction. SQLite uses `BEGIN IMMEDIATE`; PostgreSQL holds a transaction-scoped advisory lock. `schema_migrations` records version and SHA-256 after normalizing line endings. A failed migration rolls back the batch; repeated runs are no-ops. Changed applied files or unknown schema versions fail startup. After a migration is deployed, add a new numbered file rather than changing the old one. This is a forward-only runner: back up before deployment, and use a new repair migration or a verified backup restore. Application rollback cannot assume a schema downgrade is safe.

## Verification

```powershell
./scripts/Test-Run.ps1         # Isolated launcher checks; no private SQL or cabinet needed
./scripts/Test.ps1 -Target Api
./scripts/Test.ps1 -Target Desktop
./scripts/Test-SnapshotIntegration.ps1 # Opt-in Docker, synthetic dump; no private SQL
./scripts/Test.ps1 -Target All
./scripts/Test-Postgres.ps1
# For a nonstandard local PostgreSQL installation:
./scripts/Test-Postgres.ps1 -PostgresBin 'D:/PostgreSQL/16/bin'
```

The PostgreSQL script initializes a fresh cluster under `.cache/postgres-tests/<guid>`, binds an ephemeral loopback port, creates `ncade_test_foundation`, runs checks and stops the server in `finally`. Its trust authentication is solely for synthetic localhost test data. It does not use an existing service/data directory. Logs and cluster files remain in the ignored cache for diagnosis.

Tests cover migration upgrade/rollback/checksums, constraints, IPC behavior, setup/import, remove-first ordering, retention, cancellation and recovery. A synthetic Win32 process tests Dolphin argument boundaries, graceful exit and reconnecting a live game after a core crash. UI checks render populated XAML using Avalonia's headless Skia backend and save previews to `artifacts/preview`. The fixture executable is built by Test.ps1 and is never bundled with the desktop.

Upstream `0f7b3ca` passed all five jobs in [Foundation checks run 23](https://github.com/KDotIV/NostalgiaCade/actions/runs/47604880557), including private migration import, desktop/IPC/rendering and isolated PostgreSQL checks. The local launcher now has 21 disposable-fixture regression scenarios, also invoked by `Test.ps1`; they cover dispatch, path precedence, invalid configuration and environment restoration without opening a real cabinet. See the [integration handoff](handoffs/2026-12-06-main-integration.md) for local validation and the missing migration prerequisite. Physical cabinet gamepad/peripheral, emulator focus and installer tests remain required; headless rendering does not establish those capabilities.

Framework references: [Avalonia headless testing](https://docs.avaloniaui.net/docs/testing/setting-up-the-headless-platform), [Avalonia xUnit integration](https://docs.avaloniaui.net/docs/testing/headless-xunit), [go-winio](https://github.com/microsoft/go-winio), [pgx](https://github.com/jackc/pgx).
