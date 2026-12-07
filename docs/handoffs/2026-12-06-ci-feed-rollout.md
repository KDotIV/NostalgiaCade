# GitHub CI artifact feed rollout — December 6, 2026

The user explicitly authorized configuring GitHub CI to use the private artifact
feed, committing and pushing the pending session changes to `main`, and verifying
that a clean checkout builds without manually importing migrations. This follows
the [initial feed publication and readback](2026-12-06-artifact-feed.md).

The reviewed baseline is `0f7b3ca`, with launcher, build/snapshot separation and
artifact-feed changes in the active `C:\Users\Brwnber\source\repos\NostalgiaCade`
checkout. Record the resulting commit and validation evidence below when those
operations finish; the baseline does not identify a completed rollout commit.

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

## Work still pending at this handoff

- Configure and validate the protected read credential
  `NCADE_ARTIFACTS_READ_PAT`, then activate the feed path with
  `NCADE_MIGRATION_FEED_ENABLED=true`. The existing local Azure login is not a
  GitHub Actions credential. Use the PAT only for the restore steps.
- Commit and push the reviewed session changes to `main`, preserving the private
  SQL and unrelated local work. Record the final commit after this succeeds.
- Build a fresh checkout with no pre-imported SQL and record automatic feed
  restore plus build/test results. Verify the desktop's SQLite-only scope and
  the API's independence from private migration assets.
- Run and inspect the hosted workflow at that commit, including the protected
  jobs after their environment approval. A queued or approval-waiting job is not
  a passing run. Record workflow links and any unresolved failures.

These pending items are deliberately not reported as complete. The separate
manual publisher uses `NCADE_ARTIFACTS_PUBLISH_PAT`; it does not need to republish
the already verified immutable `3.0.0` packages to prove CI restore.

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
