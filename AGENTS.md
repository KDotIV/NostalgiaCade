# NostalgiaCade agent context

## Start here

- Read `git status --short --branch`, recent history, and the newest relevant note in `docs/handoffs/` before changing code. Preserve unrelated working changes.
- The active checkout for this work is `C:\Users\Brwnber\source\repos\NostalgiaCade`. A separate checkout exists at `C:\Users\Brwnber\source\repos\nCade\NostalgiaCade`; it lacked the snapshot/build split at the initial review. Check each checkout's actual revision and terminal directory before diagnosing missing scripts or unsupported targets. Uncommitted changes are local to one checkout; do not copy over another checkout's work automatically.
- Work on `main` for this project, as requested by the user. Do not create a branch or worktree by default; follow a later explicit user request if this preference changes. Preserve pending changes when updating from upstream.
- `main` was fast-forwarded to `0f7b3ca` on December 6. The launcher changes were reconciled and nine private SQL files restored. See the [integration handoff](docs/handoffs/2026-12-06-main-integration.md) for that update, and [snapshot/build separation](docs/handoffs/2026-12-06-snapshot-build-split.md) for newer local work. The earlier [context review](docs/handoffs/2026-12-06-context-review.md) describes the pre-update checkout and is historical.
- The later [migration recovery handoff](docs/handoffs/2026-12-06-migration-recovery.md) supersedes the missing-SQL blockers in those earlier notes. All twelve canonical migrations were recovered from the user's `ArtifactBckUps` directory and verified against the unchanged manifest.
- The [artifact feed handoff](docs/handoffs/2026-12-06-artifact-feed.md) records automatic restore/publishing and the successful initial package publication/readback. Its earlier CI-pending and uncommitted status is historical; the [CI feed rollout handoff](docs/handoffs/2026-12-06-ci-feed-rollout.md) tracks the current activation, commit/push and clean-checkout validation. Local recovery alone does not complete durable feed distribution.
- The integration changes were committed and pushed to `main` as `3366a9af968bf045c5dd6560ac2d5e64569bbd2d`. A fresh checkout automatically restored SQLite, built successfully and passed the desktop test suite. Feed-backed protected CI is enabled and all five jobs passed in [run 47733998350](https://github.com/KDotIV/NostalgiaCade/actions/runs/47733998350): Windows restored SQLite, Linux restored both dialects, and both skipped the V3 fallback. Read the rollout handoff for the evidence and the targeted retry of an unstarted Windows runner queue.
- Use the actual checked-out revision when editing or testing. If it differs from the handoff, inspect the newer files with `git show <reviewed-ref>:<path>`; do not assume newer commands or schemas exist locally.
- No earlier `AGENTS.md` or dedicated repository handoff was found during that review. The implementation docs were the available handoff material, with drift recorded in the dated note.

## Architecture and current local workflows

- Windows cabinet: C# Avalonia desktop, Go core, local IPC and SQLite. Go owns installation, emulator processes, storage and operation journals; the desktop owns presentation and first-run onboarding entry.
- Hosted Go `cmd/ncade-api` serves the PostgreSQL catalog, admin registration, emulator releases and private Google Drive artifact delivery. It builds independently of SQLite/private migration assets. API startup does not apply database migrations.
- PostgreSQL is the catalog authority. Cabinet installation state and journals remain local. Earlier remote installation-reporting tables and `catalog.pilot_*` guidance were superseded by catalog cleanup; inspect the matching migration contract before database work.
- `cmd/ncade` is the local operator CLI. `cmd/ncade-core` runs the core. `cmd/ncade-catalog` and `cmd/ncade-migrate` are trusted administration tools. `cmd/ncade-pilot` directly accesses PostgreSQL for pilot planning; it is not the production cabinet API protocol. The old root Cobra scaffold was removed upstream.
- The player UI displays the active suite. `Ctrl+Alt+Home` returns to NCade; `Ctrl+Shift+F10` opens the bundled operator terminal. First startup with an empty/unconfigured cabinet opens `admin --onboard`. The terminal accepts NCade commands, not arbitrary shell text.
- Normal `onboard` / `admin --onboard` now enrolls the operator API connection, collects user paths, selects a published backend suite and installs exact emulator/game packages through the local core. `onboard --config PATH` is the explicit advanced/offline JSON path; do not reintroduce a required JSON-path prompt in the normal guide. See the [operator onboarding handoff](docs/handoffs/2026-12-06-operator-suite-onboarding.md).
- `internal/suiteplan` is the SQL-free shared plan/signature contract; `internal/catalogclient` owns authenticated reads and scoped ticket acquisition. API/client/CLI must not import the PostgreSQL pilot planner or private database migrations. Publication uses existing catalog columns; no new migration or startup migration is required.
- Plans freeze exact release/edition/artifact/emulator identities and have Ed25519 signatures. Initial publisher trust comes from the authenticated HTTPS API, not independently provisioned offline keys. `onboard --resume` pins API origin, release digest and public key. Checkpoints omit API keys and game tickets; the existing core operation journal can contain short-lived download URLs and must be treated as sensitive.
- Cloud onboarding holds a cabinet lock, saves stable operation keys before submission and reconciles `operations.byKey` after lost replies. Failed game installs mint fresh tickets under a new operation key while retaining verified content; they never silently select a newer release. Exact emulator pins and required firmware must pass before remove-first switching and again before activation/completion. Preserve stricter cloud Eden prerequisites even for NRO; legacy local NRO behavior is separate.
- Publishing a suite does not change `selected_release_id`. The hosted API needs scoped suite-release publication grants and an admin-published selected release before the menu has entries. No live deployment/publication is implied by local tests. Snapshot API mode blocks install-plan routes as well as writes and downloads.
- The [QA onboarding rollout](docs/handoffs/2026-12-06-qa-onboarding-rollout.md) supersedes the earlier live-deployment-pending note: code `0f1c371` was pushed, all five CI jobs passed, QA was deployed, the five publication columns were granted to `ncade_api_qa`, and a separate selected two-game Platform release was published through the admin API. Its Jak II/Sly 2 sources remain local imports; no game-download readiness or cabinet gameplay acceptance is implied. Existing five 20-game drafts, source permissions and `C:\.ncade` content were preserved.
- The [alpha readiness checklist](docs/alpha-readiness.md) defines the next release target: installed desktop, supplied operator API key, CLI path/suite selection, backend installation plan and a playable station. Do not treat prepared pilot JSON as completion of that journey.
- Local development now separates snapshot-backed API tests, cabinet SQLite initialization and canonical migration tests. Read [local snapshots](docs/local-snapshots.md) before changing that boundary. Developers receive sanitized, versioned catalog artifacts; local setup must not connect to QA/production to obtain test data.
- `scripts/Run.ps1` starts the desktop without a storage gate. `-SetupOnly` explicitly runs only `setup --if-needed`. Local data-directory precedence is `-DataDir`, process environment, ignored `.ncade.local.json`, saved Windows user environment, then the default. This local launcher preference must not enter API packaging/deployment configuration.

## Storage, games and emulator preservation

- Use `C:\.ncade` for this user's existing diagnostics and `D:\ROMS.bk` as the source library when the task calls for real data. These are local test locations, not deployment defaults. Installation paths remain user-defined.
- Preserve saves, settings, firmware, emulators and source ROMs. Genre replacement removes only NCade-owned old game content before acquiring the replacement, after preflight. Failure can leave maintenance/retry state; do not promise rollback to the previous genre.
- External source files and referenced PS3 game folders are not disposable managed downloads. Confirm ownership and resolved paths before deleting or moving content.
- Supported launch adapters are Dolphin, DuckStation, PCSX2, RPCS3 and Eden. A prior successful game launch does not validate a newer build or every title/controller configuration.
- ZIP, 7z, RAR and tar+gzip support is transport extraction for exactly one supported self-contained launch image. It is not image conversion or support for multi-file BIN/CUE sets, multiple games or archived RPCS3 folders. Unknown installed sizes make disk estimates a lower bound.
- Prefer synthetic/disposable test data. Do not reset real saves/settings, switch the user's active suite or terminate a running emulator merely to run routine checks. Use the core's graceful lifecycle for authorized runtime testing.

## Credentials and authorization

- Only Sengoku-Admin may publish catalog games/artifacts. Local imports remain the operator's choice. Accepted admin artifacts are immediately marked approved; there is no separate implemented review workflow.
- Keep PostgreSQL, admin, Drive service-account and signing secrets server-side or in trusted administration environments. Do not hard-code or print secrets, DSNs, DPAPI payloads or signed download URLs. Cabinet child-process environments strip sensitive variables.
- Cabinet API credentials use a distinct operator token and Windows current-user DPAPI storage. Explicit `NCADE_CATALOG_API_URL` / `NCADE_CATALOG_API_TOKEN` overrides must be supplied together; do not mix an overridden endpoint with a saved token.
- Admin/operator API tokens are prototype shared identities. The local admin terminal assumes a trusted Windows login; its shortcut and IPC ownership are not separate operator authentication. Do not describe this as OIDC or per-cabinet/venue identity.
- Drive access is confined to the configured folder and descendants, checked on every download. Cabinets receive scoped 24-hour bearer tickets, not service-account credentials. Preserve scope, expiry, size/hash and archive checks when modifying delivery.

## Private migrations and Azure deployment

- Build targets are `Desktop`, `Api`, `Admin` and `All`; `All` remains the default for compatibility. `Run.ps1` explicitly builds `Desktop`. API builds require no migration files. Desktop builds validate only canonical SQLite assets and use `ncade_desktop` to exclude PostgreSQL SQL from cabinet binaries. Trusted admin/all builds still require the complete migration bundle.
- Migration delivery uses the private Azure Artifacts Universal Packages feed `https://dev.azure.com/BattleLedger/Sengoku/_artifacts/feed/sengoku-private`. Read [artifact feed setup](docs/artifact-feeds.md). `build/migration-feed.lock.json` pins separate SQLite/PostgreSQL package versions and migration-set hashes. Normal builds restore missing required assets via `Migration-Feed.ps1 -Action Restore`; valid local assets work offline, API targets never contact the feed, and modified local SQL is rejected rather than overwritten. Publishing is explicit and must verify private feed metadata before uploading.
- Backup recovery is bootstrap, not the artifact-delivery solution. Do not call feed rollout complete until exact-version remote publication and fresh-directory download/import have passed. QA catalog snapshots remain separate packages/data contracts with a trusted sanitizer/exporter still to implement. End-user cabinets consume embedded SQLite assets, not feed credentials.
- Live publication and fresh-directory restore of both `ncade-migrations-sqlite` and `ncade-migrations-postgres` version `3.0.0` passed on December 6. All twelve canonical hashes matched; SQLite-only restore excluded PostgreSQL, and verified local reuse required no download. Evidence is in the [feed handoff](docs/handoffs/2026-12-06-artifact-feed.md); consult the [CI rollout handoff](docs/handoffs/2026-12-06-ci-feed-rollout.md) for the separate clean-checkout build and hosted-CI status. Azure's visibility enum may be `Private` or `private`; compare it case-insensitively while rejecting unknown/public values.
- `scripts/Private-Migrations.ps1 -Dialect sqlite|postgres|all` scopes Check/Export/Import. A scoped import accepts a complete matching dialect bundle or a complete all-dialect bundle, validates every archive entry and writes only the selected dialect. Do not reconstruct missing SQL, modify deployed hashes or bypass validation to make a build pass.
- All twelve canonical SQL files were recovered and remain ignored in this checkout. The complete matching source was `C:\Users\Brwnber\source\repos\ArtifactBckUps\database\migrations`; a verified copy is in ignored `artifacts/private/ncade-migrations-v3-recovered-2026-12-06.zip`. Recovery retained the nine previously present SQL files byte-for-byte and supplied SQLite 006 plus PostgreSQL 005/006. A PostgreSQL snapshot does not supply SQLite migrations. Keep canonical SQL private and preserve it before checkout operations that could remove tracked copies. A checkout containing the feed implementation automatically restores missing assets for the requested build target after Azure CLI/feed authentication; manual ZIP import is a recovery option, not the normal setup requirement.
- Snapshot packages contain a sanitized PostgreSQL custom-format schema/data dump and strict manifest. Restore only to a new, owned Docker instance; never restore into QA, production or `C:\.ncade\cabinet.db`. Snapshot restore does not replay migration history or change manifest checksums. Keep fresh-install/upgrade migration tests as a separate workflow.
- Local snapshot API mode is explicit (`NCADE_API_LOCAL_SNAPSHOT=true`), loopback-only and metadata-only. It rejects database fallback hosts, inherited Drive configuration, writes, emulator refresh and artifact delivery. The runner uses a fresh read-only database role/local API keys and clears inherited `NCADE_*`/`PG*` values from its child environment. Do not enable live fixture downloads until an explicit local test-asset delivery contract exists.
- Only a trusted producer may access QA to sanitize/export a snapshot; developer receivers consume a private artifact path. The QA exporter/publisher is not implemented yet. Never claim the synthetic Docker test proves live QA data availability or full game-installation E2E.
- Protected CI is enabled with `NCADE_PRIVATE_BUILDS_ENABLED=true` and `NCADE_MIGRATION_FEED_ENABLED=true`; the encrypted `private-build` environment secret `NCADE_ARTIFACTS_READ_PAT` is supplied only to restore steps. The existing `KDotIV` required reviewer and `main`-only environment policy remain in place. The V3 bundle remains the explicit bootstrap/fallback path when feed mode is disabled. The separate manual publisher requires `NCADE_ARTIFACTS_PUBLISH_PAT`, which is not configured and is not needed for normal builds. Keep private migration inputs and binaries/caches embedding them out of public CI artifacts and pull-request jobs.
- The documented Azure host is an existing Windows App Service on an existing plan. `scripts/Build-AzureApi.ps1` packages only `ncade-api.exe` and `web.config`. Preserve the separate Sengoku backend and the current hosting arrangement when changing deployment code.
- Container Apps is an alternative template, not evidence of a deployed environment. GitHub Actions currently builds/tests; it does not deploy. A successful CI run does not prove live Azure settings or schema state.
- Preserve remote PostgreSQL TLS verification, host-side secret injection, API authentication, proxy/TLS checks and network restrictions. Database cleanup is an explicit migration operation, not a startup or diagnostic side effect.

## Verification and reading order

Confirm revision and prerequisites first. Use the narrow target appropriate to the task:

```powershell
# API-only build/tests: no private migration bundle needed.
./scripts/Test.ps1 -Target Api

# Isolated local launcher checks: no private migrations or real cabinet needed.
./scripts/Test-Run.ps1
./scripts/Test-MigrationScopes.ps1
./scripts/Test-LocalSnapshot.ps1

# Desktop checks require only the matching SQLite migration assets.
./scripts/Test.ps1 -Target Desktop

# Opt-in Docker snapshot test: synthetic data, no QA credentials or private SQL.
./scripts/Test-SnapshotIntegration.ps1

# Full checks retain both dialects and the existing CI coverage.
./scripts/Private-Migrations.ps1 -Action Check
./scripts/Test.ps1 -Target All
```

- Toolchain pins live in `go.mod`, `global.json`, project files and `.github/workflows/ci.yml`. Use the repository scripts and locked NuGet restore. On Windows, Go race tests also need the supported C toolchain; CI's public API race checks run on Linux.
- For PostgreSQL integration tests use the explicit test DSN and an isolated disposable database. Do not run them against the user's Azure catalog. Read the scripts before invoking workflows that install content or mutate a database.
- Read `docs/architecture.md`, `docs/development.md`, `docs/operator-cli.md`, `docs/api-hosting.md`, `docs/private-migrations.md`, `docs/catalog-admin-api.md` and `docs/drive-artifacts.md` in the revision being changed. Use `docs/frontend-ux.md`, `docs/local-core.md`, `docs/ipc-v1.md` and `docs/emulators.md` for subsystem details.
- Distinguish implemented behavior, historical manual validation and planned features. Authenticated signed suite plans are implemented; separately provisioned publisher trust, signed installer/update delivery, live alpha catalog acceptance, fleet dashboard and venue/device identities remain incomplete. LAN-only multiplayer remains the final MVP feature milestone; same-cabinet co-op does not require it.
- Keep handoffs dated with reviewed commit, checks actually performed, unresolved gaps and preservation constraints. Update affected docs alongside behavioral changes instead of treating older session conclusions as current validation.
