# Repository context review — 2026-12-06

## Scope and checkout state

Reviewed recent commits, implementation handoff documentation and CI evidence. No application code, installations, databases or Azure resources were changed. Added this note and the root `AGENTS.md`; no earlier agent instruction file or dedicated handoff was found in the repository/ancestor search or reviewed upstream tree.

| Item | Reviewed state |
| --- | --- |
| Local branch/HEAD | `main` at `dd13392b10707d39499c33dba68fab08d8adb8cc` (November 10) |
| Refreshed `origin/main` | `0f7b3ca25fffc3ab25c8ef53d11f5dad09626fde` (December 5) |
| Difference | Local branch is 16 commits behind, zero ahead; 136 changed files upstream |
| Existing uncommitted work | `.gitignore`, `docs/development.md`, `docs/operator-cli.md`, `scripts/Run.ps1`, new `examples/run.local.example.json` |
| Existing local launcher configuration | Ignored `.ncade.local.json` selects `C:\.ncade` |

The existing work was preserved. Fetching updated remote references; it did not merge or replace the working tree. Unless explicitly marked local, implementation findings below refer to **`0f7b3ca`**, not the older on-disk source. Inspect unavailable local files with `git show 0f7b3ca:<path>`.

## Recent changes

| Commits | Result |
| --- | --- |
| `ff003ec`, `63193ce` | Catalog/API restructuring, PostgreSQL catalog cleanup, independent Azure-friendly API and private SQL distribution |
| `ed0580f`, `9186bec`, `73c18d7` and their merges | Protected private-build CI, Windows short-path source scanning and endpoint-publication retry |
| `f6cc14c` | Azure deployment configuration |
| `e92b0f3`, `c97d04a` | Private Google Drive artifact relay and simplified admin game registration |
| `0e93de1`, `52d991f` | Active-suite desktop carousel, operator API enrollment and terminal onboarding |
| `e2c92f5`, `51da3e0`, `0f7b3ca` | Docker metadata dependency, tracked synthetic fixtures and archive registration/extraction |

The main handoff sources were the implementation docs listed in `AGENTS.md`. No separate, current repository handoff existed, so this note records the cross-document reconciliation.

## Current implementation

**Runtime and data authority.** C# Avalonia remains the cabinet frontend; the Go core owns local SQLite, IPC, installations and emulator sessions. The separate `ncade-api` uses PostgreSQL for catalog metadata and artifact associations. Earlier remote installation-reporting/management guidance has been superseded by catalog cleanup. Local journals remain installation truth. `ncade-pilot` is a trusted administration bridge that queries PostgreSQL directly, not the intended deployed cabinet data-access path.

**Hosted API and delivery.** Admin and operator bearer tokens have different permissions. Only admin routes create artifacts or force emulator refresh. Drive service-account credentials stay on the API host; folder ancestry is verified per request. HMAC download tickets expire after 24 hours. The relay limits concurrent streams to four and transfer duration to 30 minutes. Tickets are bearer capabilities, not device identities. Go request logging excludes raw URLs.

**Registration.** Trusted admin game registration inspects Drive metadata for the filename, checksum and byte count, creates/associates catalog records transactionally and uses a draft suite. The current simplified DTO no longer requires separate legal-evidence/approval inputs. Stored `approved` status means accepted from the trusted admin; it does not establish an independent verification process. Local imports remain separate from catalog publication authority.

**Archives.** ZIP, 7z, RAR and tar+gzip variants are supported download containers. Validation includes safe paths/types, duplicate names, entry/size limits and ZIP CRC. Extraction must produce exactly one supported self-contained launch image; its actual hash/size are recorded and the transport archive is removed. This does not provide format conversion, multi-file BIN/CUE support, multiple playable images or archived RPCS3 folders. External PS3 directories remain local references.

**Onboarding and UX.** The desktop presents the active suite, with no player genre/settings picker. `Ctrl+Alt+Home` returns from a game; keyboard-only `Ctrl+Shift+F10` opens the NCade admin terminal. Empty/unconfigured startup opens `admin --onboard`, which handles storage plus an operator-provided JSON setup/manifest/pilot plan. Cabinet API credentials are saved using Windows current-user DPAPI. Explicit API URL/token overrides must be paired. Local admin access assumes the Windows user is trusted; the shortcut is not an authentication boundary.

**Session lifecycle.** Desktop attachment is tracked over IPC. Idle shutdown, reconnect grace periods and active-operation/session guards replace assumptions that every desktop can kill its core process. Use graceful core operations and do not kill an endpoint PID based on its presence alone.

**Azure.** The documented deployment is an existing Windows App Service, with the API package containing only `ncade-api.exe` and `web.config`. PostgreSQL/admin/Drive/signing secrets belong in host settings or appropriate secret references. The API does not migrate databases at startup. The Container Apps template remains an alternative, and CI is build/test automation rather than deployment automation. Live resource configuration was not inspected in this review.

Useful pinned implementation references: [API routes](https://github.com/KDotIV/NostalgiaCade/blob/0f7b3ca/internal/catalogapi/server.go), [artifact registration](https://github.com/KDotIV/NostalgiaCade/blob/0f7b3ca/internal/catalogapi/artifacts.go), [download tickets](https://github.com/KDotIV/NostalgiaCade/blob/0f7b3ca/internal/catalogapi/downloads.go), [archive validation](https://github.com/KDotIV/NostalgiaCade/blob/0f7b3ca/internal/library/game_archives.go), [admin onboarding](https://github.com/KDotIV/NostalgiaCade/blob/0f7b3ca/internal/cli/admin.go), [pilot planning](https://github.com/KDotIV/NostalgiaCade/blob/0f7b3ca/internal/pilot/plan.go), [hosting guidance](https://github.com/KDotIV/NostalgiaCade/blob/0f7b3ca/docs/api-hosting.md).

## Integration gaps and prerequisites

1. **Preserve private SQL before updating this checkout.** Upstream removes the nine SQL files still tracked by local HEAD. A checkout can delete these files even though the newer ignore rules exclude SQL. Preserve the authorized originals outside the checkout before integration; do not assume Git will leave them on disk. Full builds now require the matching V3 private bundle, checked against `build/migrations.lock.json`. API-only builds are independent of that bundle.

   The local nine files match the latest manifest after newline normalization. The following three expected files are absent:

   - `internal/database/migrations/postgres/005_catalog_cleanup.sql`
   - `internal/database/migrations/postgres/006_game_registration.sql`
   - `internal/database/migrations/sqlite/006_game_metadata.sql`

   Obtain the authorized bundle rather than reconstructing SQL. Use `Private-Migrations.ps1 -Action Check` after integration/import. A successful private CI import does not put the bundle on this workstation. No cleanup or migration was run against Azure during this review.

2. **Reconcile the pending launcher fix with desktop-owned onboarding.** The uncommitted local `Run.ps1` change addresses local path selection and the old storage gate. Upstream now launches the desktop directly, which owns `admin --onboard`. Both CLI and desktop also support the saved Windows user `NCADE_DATA_DIR` when no process override exists. Preserve explicit/local path selection where needed, but do not carry the old pre-desktop setup gate wholesale into the newer flow. This review does not itself resolve or retest the original local startup error.

3. **Complete the cloud suite setup workflow.** Onboarding currently needs prepared JSON. `ncade-pilot` accepts draft suites and accesses PostgreSQL directly. A user-facing cloud genre picker, signed production manifests and device enrollment are not implemented. The error in `internal/pilot/plan.go` directing callers to a “production signed-manifest workflow” describes a future path, not an available alternative.

4. **Verify hosted logging configuration.** `docs/drive-artifacts.md` requires disabling IIS query/error tracing so signed URLs are not captured. The tracked App Service Bicep and `web.config` do not enforce that setting. Application log redaction alone does not prove the host meets this requirement; inspect actual Azure settings during deployment validation.

5. **Keep remove-first failure behavior explicit.** Archive `installedBytes=0` yields a lower-bound disk plan with `unmeasuredArchives`. After preflight, old managed games are removed before replacement download/extraction. Oversize or extraction failure leaves maintenance/retry state; there is no automatic restoration of the previous genre. Saves/settings/emulators/firmware and external originals remain protected.

6. **Separate catalog coverage from gameplay validation.** The 100-title, 20-per-genre catalog is a draft, not 100 validated installations. Five PS3 records still need verified regional title IDs/dates according to the handoff docs. Covers/metadata, physical cabinet controls and peripherals, installer signing, fleet/dashboard/identity work and LAN-only multiplayer remain open. Multiplayer remains the final MVP feature milestone. Prior RPCS3/Eden success in `C:\.ncade` is historical evidence, not a December-build gameplay test.

## Documentation drift to reconcile after integration

| Source at `0f7b3ca` | Gap |
| --- | --- |
| `README.md` | Describes Library/System, player genre selection and future cloud hosting rather than the current active-suite UI and documented App Service deployment |
| `docs/mvp-plan.md` | Says the 100-title shortlist has not been populated; it now exists as draft catalog data |
| `docs/development.md`, `docs/mvp-plan.md` | Retain Dolphin-only descriptions despite five emulator adapters |
| `docs/postgres-e2e.md`, `docs/backend-data.md` | Describe hosted deployment as future work |
| `docs/development.md` | Session wording says changes are unpushed/unrun in Actions; the reviewed remote commit has successful CI evidence below |
| README/development/API documentation | Links `postman/README.md`, absent from the tracked upstream tree |
| `docs/operator-cli.md` | Links `examples/setup-emulators-only.json`, absent from the tracked upstream tree |

Upstream ignores `postman/*` and `examples/*`. Required shareable templates should be tracked with narrow exceptions, or documented explicitly as private handoff assets. Do not imply an ignored local file ships in a fresh clone. Existing local development/operator docs were left untouched to preserve the pending launcher work and avoid applying newer architectural wording to the older implementation prematurely.

## Verification performed

- Refreshed remote history and compared local/upstream trees; reviewed relevant source and docs with two independent read-only audits.
- Checked the 12-file upstream private migration manifest against local files: nine present/matching, three absent. No private SQL contents or credentials were copied into documentation.
- Inspected GitHub Actions [Foundation checks run 23](https://github.com/KDotIV/NostalgiaCade/actions/runs/47604880557) for full SHA `0f7b3ca25fffc3ab25c8ef53d11f5dad09626fde`. All five jobs completed successfully: desktop, PostgreSQL, API/container, Linux source scan and Windows source scan. Private migration import and substantive desktop/PostgreSQL steps succeeded; these jobs were not skipped.
- CI desktop covers locked restore plus `scripts/Test.ps1` (build, IPC and rendering). PostgreSQL covers Go race tests and explicit catalog publication/artifact integration tests. API coverage includes Docker build, vet and public API race tests without private migration assets.
- No new local executable tests, Azure deployment/health checks, real content installation, emulator launch or game-input checks were performed for this documentation-only review. CI does not establish those outcomes.

## Next implementation handoff

1. Preserve the current uncommitted launcher work and authorized SQL, then integrate the reviewed upstream in a controlled change. Do not discard either to make an update succeed.
2. Obtain/import/check the matching private migration bundle; keep SQL and secrets private. Reconcile launcher path selection with the newer onboarding flow.
3. Run checks appropriate to the integrated changes using isolated test storage/databases. Use the current scripts and toolchain pins; do not point destructive integration tests at Azure or the user's library.
4. Correct the stale docs and missing template contract in the integrated tree. Then complete the cabinet cloud-suite setup workflow and separately validate live host settings and a real installation.

Current preservation constraints: retain saves/settings/emulators/firmware in `C:\.ncade`, retain source content in `D:\ROMS.bk`, and preserve the existing Azure hosting arrangement. These local paths must not become hard-coded deployment defaults.
