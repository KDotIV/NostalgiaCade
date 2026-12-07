# GitHub CI artifact feed rollout — December 6, 2026

The user explicitly authorized configuring GitHub CI to use the private artifact
feed, committing and pushing the pending session changes to `main`, and verifying
that a clean checkout builds without manually importing migrations. This follows
the [initial feed publication and readback](2026-12-06-artifact-feed.md).

The reviewed baseline was `0f7b3ca`. The launcher, build/snapshot separation and
artifact-feed changes were committed and pushed to `main` as
[`3366a9af968bf045c5dd6560ac2d5e64569bbd2d`](https://github.com/KDotIV/NostalgiaCade/commit/3366a9af968bf045c5dd6560ac2d5e64569bbd2d)
from `C:\Users\Brwnber\source\repos\NostalgiaCade`. The main push used the user's
existing administrator bypass; branch protection configuration was not changed.

## Verified before CI activation

- Both `ncade-migrations-sqlite` and `ncade-migrations-postgres` version `3.0.0`
  were published to the private `BattleLedger/Sengoku/sengoku-private` feed and
  downloaded into a fresh directory. All twelve canonical hashes matched.
- SQLite-only restore produced six SQL files without PostgreSQL content. Reusing
  the verified local assets did not require another download. These checks prove
  package availability and integrity, not a clean-checkout build or hosted CI.
- GitHub's `private-build` environment has required reviewer `KDotIV` and a
  `main`-only deployment branch policy. Retain these protections when enabling the
  feed; private migrations and embedded binaries must remain outside public
  artifacts and pull-request jobs.
- The source/private-asset review found no material blocker. Canonical SQL,
  generated migration packages, snapshot dumps, DPAPI files, `.cache` and
  `artifacts` remain excluded from Git. No credential was copied into these docs.

## Protected CI activation

The user supplied the read PAT through hidden input. It is now encrypted in the
`private-build` environment as `NCADE_ARTIFACTS_READ_PAT`, and both repository
variables `NCADE_PRIVATE_BUILDS_ENABLED` and `NCADE_MIGRATION_FEED_ENABLED` are
`true`. The workflow exposes the PAT only to restore steps. No token was written
to source, documentation or command text.

The existing `KDotIV` required reviewer and `main`-only environment policy were
preserved. Protected jobs were approved for the exact reviewed commit above.
The separate manual publisher secret `NCADE_ARTIFACTS_PUBLISH_PAT` is not
configured; normal restore/build jobs do not need it, and no republication of the
immutable `3.0.0` packages was needed.

## Fresh-checkout validation passed

The clone at `.cache/clean-3366a9a` started at the exact pushed commit with zero
canonical SQL files. Running `Test.ps1 -Target Desktop` automatically downloaded
and restored the six SQLite migrations from the pinned feed package. The build
completed with zero warnings and errors, and the script checks passed. No manual
SQL import was performed.

Only public Go module and NuGet dependency downloads were reused through local
junctions. No compiled output or private migration assets were copied from the
original checkout. This proves a clean source/private-asset checkout, not a cold
dependency-download benchmark.

The complete `Test.ps1 -Target Desktop` run passed: selected Go vet/tests, all
24 C#/IPC tests, 127 feed assertions, 20 build-target scenarios, 36 migration-scope
assertions, 20 snapshot-contract checks and 21 launcher scenarios. The ignored
receipt is `.cache/clean-3366a9a/.cache/clean-checkout-proof.json`.

## Hosted workflow passed

The initial [push run 47733548145](https://github.com/KDotIV/NostalgiaCade/actions/runs/47733548145)
targets commit `3366a9af968bf045c5dd6560ac2d5e64569bbd2d`. All five jobs passed.
This run captured the repository variable
before feed activation and used the V3 bundle fallback. Its private-job results
therefore cannot count as hosted artifact-feed proof.

A new [workflow dispatch 47733998350](https://github.com/KDotIV/NostalgiaCade/actions/runs/47733998350)
targets the same reviewed commit after feed activation. All five jobs passed:

| Job | Verified result |
| --- | --- |
| Windows desktop | Downloaded the pinned SQLite package; V3 fallback skipped; locked restore, desktop build and IPC tests passed. |
| Linux PostgreSQL | Downloaded both pinned packages; V3 fallback skipped; migration and Go race checks passed against the disposable CI database. |
| Windows source scan | Source scanning and synthetic feed-contract checks passed without private SQL. |
| Linux source scan | Source scanning and Unix synthetic feed-contract checks passed without private SQL. |
| API container | Deployable container build and public API checks passed without migration assets. |

The first Windows scheduling attempt remained queued for more than ten minutes
with no assigned runner or executed steps. A targeted retry kept the other four
successful results, requested the existing environment approval again, and ran
successfully. No build failure, workflow weakening or source-code fix was needed
for that retry. The final result is attempt 2 of the linked run.

The ignored metadata receipt is `.cache/ci-feed-proof.json`. It contains the
reviewed commit, run URL, job conclusions and feed/fallback step results, with no
credentials or SQL. These results validate code commit `3366a9a`; the following
documentation-only commit records the completed evidence.

## Preservation checks

All twelve canonical migration checks passed, and the nine original raw SQL
hashes were rechecked unchanged. Canonical SQL remains ignored.
The user-facing cabinet paths, saves, settings and source ROMs were not used for
these checks. Private feed inputs and resulting binaries/caches were not added to
the public repository.

## Checkout and preservation guidance

A checkout containing the updated build scripts automatically restores missing
migrations for its requested target after Azure CLI/feed authentication. Manual
ZIP import remains a recovery option. Check the source revision before diagnosing
a missing script in the separate `repos\nCade\NostalgiaCade` checkout; do not copy
over its local work automatically.

This rollout must not use QA/production database credentials, alter deployment
hosting, or touch `C:\.ncade`, source ROMs, saves or emulator settings. App Service
packaging remains separate from CI and does not receive artifact-feed credentials.
Sanitized QA snapshot production/publication and full game-installation E2E remain
separate unfinished work. Native operator-terminal visibility after explicit
environment filtering also remains unverified.
