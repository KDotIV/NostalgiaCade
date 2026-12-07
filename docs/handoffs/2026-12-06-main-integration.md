# Main update and startup reconciliation — 2026-12-06

## Result

Local `main` was fast-forwarded from `dd13392` to `0f7b3ca25fffc3ab25c8ef53d11f5dad09626fde`, matching the refreshed `origin/main` (zero ahead/behind). The pending launcher changes were reapplied and reconciled with upstream's desktop-owned onboarding. New work remains uncommitted on `main`; no branch was created and nothing was pushed or deployed.

The user's ongoing preference is to work on `main`. This is recorded in root `AGENTS.md`. The earlier [context review](2026-12-06-context-review.md) describes the pre-update checkout; use this note for integration status and [alpha readiness](../alpha-readiness.md) for the remaining product work.

## Preservation and recovery

- Before the update, 17 files were copied outside the checkout and SHA-256 verified: the pending launcher/docs/configuration files, context notes and nine private SQL files.
- Recovery directory: `%TEMP%\NostalgiaCade-reconcile-b52172c106d64946a7af2969327b5002`. It contains the original files, `manifest.json` and `local-work.patch`. It contains private SQL; keep it private.
- A Git recovery stash remains with message `NCade preserved local launcher and context before 2026-12-06 main update`. Its changes have already been reconciled; do not blindly reapply it. Unchanged SQL was preserved separately, not by the stash.
- All nine private SQL files were restored after upstream removed their tracked versions. They are byte-identical to the verified originals and now ignored by Git. They were not re-added to source control.
- The existing ignored `.ncade.local.json` is unchanged and still selects `C:\.ncade`. No cabinet database, save, emulator profile, firmware, ROM source or operator credential was modified. `D:\ROMS.bk` was not touched.
- The launcher example is preserved and has a narrow `.gitignore` exception so it ships in a fresh checkout. Other ignored examples/private assets remain ignored.
- README/development/MVP notes now distinguish the active-suite player UI, current API capabilities and remaining alpha work. The operator guide labels the absent emulator-only QA JSON as a separately supplied private bundle instead of linking to a missing file.

## Startup behavior

`scripts/Run.ps1` keeps `-DataDir`, `-NoBuild` and `-SetupOnly` while adopting upstream's normal startup flow:

1. Resolve the local state directory using explicit `-DataDir`, process `NCADE_DATA_DIR`, repository `.ncade.local.json`, saved Windows user `NCADE_DATA_DIR`, then the application default.
2. Resolve relative paths once and build unless `-NoBuild` was requested.
3. Normal launch opens the desktop directly. The desktop opens its bundled `admin --onboard` terminal for an unconfigured/empty cabinet; there is no preceding storage gate.
4. Explicit `-SetupOnly` runs only `ncade --data-dir <selected> setup --if-needed`, preserving interactive errors and never starting the desktop or a suite installation.
5. Restore the prior process data-directory setting on success or failure. Do not persist a new user/machine setting.

Saved-user fallback uses a separate variable before assigning the validated `DataDir` parameter, so an absent saved value can reach the default. Local JSON must be an object containing only a nonempty `dataDir` string; singleton arrays and extra fields are rejected.

The desktop and CLI continue to use their existing saved-user setting behavior when launched directly. Repository-local JSON is a development launcher preference, not an installed-app or server configuration mechanism.

## Validation

| Check | Result |
| --- | --- |
| `scripts/Test-Run.ps1` | 21 scenarios passed using disposable repositories, fake build/desktop commands and a tiny Go CLI fixture |
| Launcher coverage | Normal/explicit storage-only dispatch, build/NoBuild, override precedence, available saved-user/default fallback, relative paths, invalid JSON and environment restoration on failures |
| API vet | Passed for `internal/apihost`, `internal/catalogapi`, `internal/postgres` |
| Go tests | Passed for `internal/apihost`, `internal/catalogapi`, `internal/catalogclient`, `internal/processenv`; PostgreSQL integration opt-in variables cleared |
| `scripts/Build-AzureApi.ps1` | Passed; ZIP entries verified as exactly `ncade-api.exe` and `web.config` |
| Preservation | Nine SQL files byte-identical and ignored; local cabinet preference unchanged |
| Source checks | PowerShell parsing and `git diff --check` passed; stash conflicts resolved |
| Full desktop/core build | Blocked by three missing private migration files listed below |

`scripts/Test.ps1` now invokes the launcher regression checks, so the existing Windows desktop CI job will cover them. API/Docker/Azure configuration, build and deployment scripts, workflow definitions and database code are unchanged relative to the updated upstream. Only local packaging was exercised; no live Azure health, schema, host settings or deployment was tested. Real cabinet launch/gameplay was not rerun.

## Remaining local build prerequisite

The upstream manifest expects 12 private migrations. These three are still absent:

- `internal/database/migrations/postgres/005_catalog_cleanup.sql`
- `internal/database/migrations/postgres/006_game_registration.sql`
- `internal/database/migrations/sqlite/006_game_metadata.sql`

No matching bundle was found in the searched repository/source, Documents, Downloads or Codex worktree locations, and neither migration-bundle environment variable was present. The user was asked for the authorized V3 ZIP/folder location. Do not reconstruct the SQL or bypass the manifest/build check. Once available, import and check with `scripts/Private-Migrations.ps1`, then run the full build/test workflow on isolated storage/databases. `-NoBuild` is only appropriate for existing binaries known to match this revision; old binaries do not validate the integrated code.

## Next implementation

The target alpha is an installed desktop that accepts a supplied operator API key, guides paths and suite selection through the CLI, obtains an authoritative backend installation plan and leaves a playable station. Current onboarding still asks for prepared JSON. The main next feature is an operator suite-plan API plus CLI suite selector, followed by installation/retry integration, verified content, installer packaging and clean-machine acceptance. The [alpha checklist](../alpha-readiness.md) gives acceptance criteria and retains the full five-by-20 catalog, central management, peripherals and LAN multiplayer requirements; multiplayer remains last.
