# NostalgiaCade

NostalgiaCade is being designed as a managed arcade library for commercial cabinets and venues. Operators select a curated genre locally or through a central dashboard; a Go application core installs its dependencies, guides hardware setup, and launches games through supported emulators.

**Status: backend suite publication and operator API-key → CLI suite selection → local installation are implemented as of December 6, 2026.** The Avalonia desktop connects to the Go core over a Windows named pipe. The first-run guide selects paths and a published suite, prepares pinned emulator packages and BIOS/firmware, then installs verified game content with old-game removal first. Operators can import/reference games and launch/exit Dolphin, DuckStation, PCSX2, RPCS3 and Eden. Installation resumes through durable local operations; normal onboarding needs no prepared JSON or database credentials. Signed installer delivery, hosted catalog publication and clean-machine acceptance remain [alpha release requirements](docs/alpha-readiness.md). No ROMs, BIOS, keys or emulator binaries are included in the repository.

## Run locally

Desktop source builds require authorized [SQLite migration assets](docs/private-migrations.md); PostgreSQL migrations are reserved for administration/full migration checks.
Missing assets restore from the version-pinned [private Azure Artifacts feed](docs/artifact-feeds.md) after developer authentication. API builds need neither the feed nor private SQL.
SQL is ignored by Git. Preserve existing authorized copies before updating an older checkout whose tracked SQL is deleted upstream, then import/check the matching private bundle.
The standalone API builds without private SQL. Local API data can come from a [sanitized snapshot restored into Docker](docs/local-snapshots.md), without QA/production credentials. See [API hosting](docs/api-hosting.md),
[Go project structure](docs/go-project-layout.md), and [API requests](docs/catalog-admin-api.md).

On Windows x64, install PowerShell 7, the .NET 10 SDK (10.0.402 or a compatible later patch), and Go with automatic toolchain download enabled. The repository selects Go 1.26.11. The first build downloads dependencies from official registries.

```powershell
./scripts/Run.ps1
```

On an empty/unconfigured cabinet, the desktop opens the CLI onboarding guide. Follow the [operator guide](docs/operator-cli.md) to enter the supplied operator API key, choose storage and a published suite, and complete emulator/firmware setup. Use `onboard --resume` after interruption. The player carousel displays the active suite; `Ctrl+Alt+Home` returns from a game and `Ctrl+Shift+F10` opens the operator terminal. To reopen an existing cabinet, use `./scripts/Run.ps1 -DataDir 'C:\.ncade'`. The development build requires the .NET runtime; a signed installer remains release work.

```powershell
./scripts/Test.ps1 -Target Api       # No private migrations
./scripts/Test.ps1 -Target Desktop   # SQLite assets only; native desktop/IPC checks
./scripts/Test.ps1 -Target All -Postgres # Full canonical migration coverage, isolated local cluster
./scripts/Test-SnapshotIntegration.ps1  # Opt-in Docker snapshot/API test with synthetic data
```

PostgreSQL is optional for running the desktop. The database test requires a complete PostgreSQL 16+ installation. See [development and migration instructions](docs/development.md) and the [IPC contract](docs/ipc-v1.md).

## Implemented scope

- C# Avalonia 12 / .NET 10 active-suite carousel, game details, connection errors and cabinet/controller navigation.
- Go process lifecycle, single core per data directory, named-pipe handshake, bounded messages, deadlines, reconnect and crash recovery.
- Transactional, checksummed SQLite/PostgreSQL migrations; five genre records with 20 planned entries each, without invented game data.
- Build/run/test scripts, dependency lock files and CI workflow.
- User-selected storage roots; copy/reference imports and approved-host HTTPS downloads with size/hash verification.
- Durable remove-first switching, retry/cancel, persistent-data preservation and shared-file retention.
- Five launch adapters, isolated native settings sessions, BIOS/firmware onboarding and process recovery; desktop game selection and Play/Exit controls.
- Verified ZIP/7z package installation for DuckStation, PCSX2, Dolphin, RPCS3 and Eden; admin-side PostgreSQL catalog publication/export using environment configuration.
- PostgreSQL-backed CLI installation, source preflight, explicit partial-test selection, five 20-entry draft collections from 1990–2015, local source hashing, prerequisite metadata and installation reporting. See the [E2E guide](docs/postgres-e2e.md).

Per-game/cabinet/peripheral validation, automatic hardware/per-game tuning, cloud suite selection, central dashboard, multi-user identity and installer packaging remain subsequent work. The API is documented on the existing Azure Windows App Service; local startup changes do not alter that workflow. Admin and operator API keys have separate permissions, with catalog publication restricted to Sengoku-Admin. See [API setup and requests](docs/catalog-admin-api.md). The separate LAN multiplayer server remains the final MVP feature milestone.

## Design documents

- [Alpha readiness and remaining MVP requirements](docs/alpha-readiness.md)
- [Architecture and technology decisions](docs/architecture.md)
- [Operator CLI: setup, imports, downloads, switching and play](docs/operator-cli.md)
- [Emulator installation, remote catalog and configuration research](docs/emulators.md)
- [PostgreSQL-backed E2E installation](docs/postgres-e2e.md)
- [100-game candidate research and source availability](docs/catalog-research.md)
- [Frontend and UX](docs/frontend-ux.md)
- [Go desktop core and installation lifecycle](docs/local-core.md)
- [Go backend, PostgreSQL model, and fleet management](docs/backend-data.md)
- [Venue multiplayer architecture and research plan](docs/multiplayer.md)
- [Per-game multiplayer case-study template](docs/research/multiplayer-case-study-template.md)
- [MVP scope, catalog curation, validation, and open decisions](docs/mvp-plan.md)

Confirmed direction: C# interfaces, Go application/backend logic, PostgreSQL catalog, local and central operator controls, free play, and five genres with 20 catalog entries each. Content comes from user imports and authorized homebrew/freeware sources. Genre changes remove the previous genre's unneeded managed game files before downloading replacements.

A separate LAN-only venue multiplayer server is included as the final MVP feature milestone. Same-cabinet co-op works without a network; supported cross-cabinet sessions require per-game research. Only Sengoku-Admin can add games to the shared catalog; users can maintain local-only game entries independently.

No database credentials belong in this repository or a distributed client. Trusted admin tools read `NCADE_POSTGRES_DSN`; the cabinet uses local SQLite and operator API access. Implementation tests use disposable local databases. A Sengoku Admin must publish an eligible selected suite release before it appears in normal onboarding. The pilot catalog covers five emulator packages and 100 draft games; this does not establish current live availability or title compatibility. Migration 005 consolidates pilot metadata into the catalog and removes remote fleet/reporting and cabinet-state copies. The manually provisioned foundation uses a separate cleanup ledger without invented migration history. See the E2E guide before applying database migrations.
