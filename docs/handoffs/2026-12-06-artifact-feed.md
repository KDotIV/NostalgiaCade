# Versioned migration artifact feed — December 6, 2026

The user clarified that [backup recovery](2026-12-06-migration-recovery.md) is only
bootstrap: future checkouts must retrieve required private files from artifact
feeds. They selected Azure Artifacts Universal Packages and supplied
`https://dev.azure.com/BattleLedger/Sengoku/_artifacts/feed/sengoku-private`.

This note records implementation and initial feed validation against `0f7b3ca`
plus the pending integration changes. Its CI-pending and uncommitted statements
describe that stage. The [CI feed rollout handoff](2026-12-06-ci-feed-rollout.md)
tracks subsequent authorization, GitHub configuration and clean-checkout evidence.
Those changes are now pushed to `main` as `3366a9a`; the protected feed path is
enabled. The fresh-checkout automatic restore, build and desktop tests have
passed. Hosted feed validation also passed in run `47733998350`: all five jobs
succeeded, with actual Azure Artifacts restore and skipped V3 fallback on both
Windows and Linux. Consult the newer handoff for the exact evidence.

## Implementation

- `build/migration-feed.lock.json` pins that project feed, separate
  `ncade-migrations-sqlite` and `ncade-migrations-postgres` version `3.0.0`, and
  hashes of each dialect's canonical file/hash set.
- `Migration-Feed.ps1` prepares, explicitly publishes and restores packages.
  Package payloads contain only dialect-specific `migrations.zip` and strict
  metadata. Every SQL entry still passes the original canonical checksum checks.
- Desktop builds automatically restore SQLite when required files are missing.
  Admin/All restores both; API targets never contact the feed. Verified local
  files support offline builds; edited or unknown local SQL is rejected.
- Restore stages and validates all requested packages before importing. Feed
  metadata must identify the configured private project/feed; public or unknown
  visibility, deleted feeds and views are rejected. `-ForceDownload` permits
  explicit remote revalidation even with existing matching local assets.
- Azure CLI runs hidden with structured arguments; PATs stay in environment/login
  storage and raw child output is suppressed. Feed credentials are filtered from
  cabinet/core/emulator, operator terminal and snapshot helper processes.
- CI has an opt-in feed restore path and a separate protected manual publisher.
  Existing `private-build` review/default-branch restrictions remain. V3 secret
  bootstrap stays available until feed activation. App Service packaging and
  deployment files are unchanged.

## Initial verification and activation status

Canonical preparation and local no-network reuse passed. Synthetic tests passed
120 assertions covering pins, dialect separation, private-feed metadata, tampering,
edited-file preservation, all-package preflight and credential redaction. These
use a fake Azure CLI and do not prove actual package availability.

The integrated `Test.ps1 -Target Desktop` also passed after feed integration:
20 build/target scenarios, 36 scoped-migration assertions plus round trips,
120 feed assertions, 20 snapshot contract checks, 21 launcher scenarios, selected
Go vet/tests, and all 24 C#/IPC tests. The build reported zero warnings/errors.
Both workflow YAML files parsed. Public-feed tests have a Unix executable fake-CLI
path as well as the validated Windows path; actual Linux CI execution remains
unverified. Native operator-terminal visibility after explicit environment
filtering was not manually exercised. Private SQL remains ignored and the nine
original files still match their recovery preservation hashes.

## Live publication and fresh restore completed

After the user signed in through `az devops login`, the feed returned its identity
and private `Sengoku` project. Azure CLI spells the visibility enum `Private`;
validation now accepts casing variants while still rejecting public/unknown
visibility. The updated synthetic suite passed 127 assertions.

Both immutable packages were published successfully on December 6:

| Package | Version | Verified SQL files |
| --- | --- | --- |
| `ncade-migrations-sqlite` | `3.0.0` | 6 |
| `ncade-migrations-postgres` | `3.0.0` | 6 |

Real authenticated downloads into a new empty directory passed every canonical
checksum. SQLite was restored first and checked for six files with no PostgreSQL
subtree. PostgreSQL was then restored and the complete twelve-file check passed.
A repeat all-dialect restore verified local assets and performed no download.
The ignored proof directory is
`.cache/feed-proof/4030de21756943558ce48d3216a62e57`; `verification.json` records
the feed coordinates, exact package pins, counts and UTC verification time.
The published local payloads are in ignored
`artifacts/private/migration-feed/bbbca752998345ac8d1eb2531c8b6498`.

The initial live attempt exposed a separate first-use tooling delay: Azure CLI's
roughly 80 MB `ArtifactTool_win-x64_0.2.582` download exceeded the wrapper timeout.
A stack-only diagnostic located the wait in the official tool updater's download,
before package upload. The exact Microsoft-provided release was downloaded with
bounded resumable HTTPS requests, its ZIP paths/size/CRC verified, and copied into
Azure CLI's normal user tool cache without replacing existing content. No installed
CLI source was patched and no TLS checks were disabled. Publication and readback
then completed using the normal repository commands, without a tool-path override.
The diagnostic helpers emitted only selected stages, error categories, Microsoft
hostnames and source stack frames; they did not save or print raw HTTP output or
the signed tool URL.

At the end of this initial validation, feed availability and clean-directory
restore were proven, while GitHub CI activation and the source commit/push were
still pending. Local Azure login had not configured GitHub secrets or synchronized
other checkouts. No token was requested in chat. See the
[CI feed rollout handoff](2026-12-06-ci-feed-rollout.md) for the later authorized
work and its current evidence, and [setup and operation](../artifact-feeds.md)
for the normal workflow.

The changes were then uncommitted in the active `repos\NostalgiaCade` checkout on
`main`. Other checkouts require the committed source changes plus feed
authentication; the updated build scripts automatically restore missing required
migrations, without a manual ZIP import. Preserve each checkout's own pending work
when synchronizing it. Real cabinet storage and QA/production databases were not
touched. Sanitized QA snapshot production/publication remains a separate task.
