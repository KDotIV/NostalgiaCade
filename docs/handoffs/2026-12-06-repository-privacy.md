# Repository privacy and dependency cleanup

Reviewed December 6, 2026 (America/New_York), starting at `b0aca33` on `main`.
The review covered the ten commits from November 29 through December 6 and
their active dependencies. The user clarified that private/admin helpers should
leave Git, while shared build/test/restore tooling remains tracked.

## Reviewed changes

- Removed the unused pilot API forwarding wrapper, an unreachable empty-path
  branch in advanced JSON onboarding, and five write-only desktop diagnostics.
  Normal cloud onboarding, explicit `--config`, IPC contracts and launch behavior
  remain supported. Age alone was not treated as evidence of redundancy.
- Removed five private administration helpers from tracking, retaining the local
  originals. `ncade-admin-tools` version `1.0.0` now provides exact-byte copies
  through the existing private Azure Artifacts feed. See [restoration](../private-admin-tools.md).
- Moved the historical PostgreSQL upgrade fixture to
  `ncade-test-fixtures-postgres` version `1.0.0`, retaining its normalized checksum
  and upgrade coverage. Protected PostgreSQL CI and the isolated local test
  runner restore it. The old `internal/pilot/schema.sql` is the same historical
  schema under a previous name, so both paths belong in history cleanup.
- Added private-path checks for current tracked files and reachable history,
  plus checksum-pinned Gitleaks scanning with redacted reports. Six scanner
  matches were reviewed: five game identifiers and an inert folder-ID argument
  in a negative credential test. Narrow line/path exceptions preserve detection
  of actual credentials in those same files. No live credential was confirmed
  by this scan; this is not proof that no copy was ever exposed elsewhere.
- Canonical migration hashes/versions, API packaging and Azure hosting remain
  unchanged. No QA/production mutation, cabinet operation, emulator launch or
  access to source ROMs was performed for this cleanup.

## Private delivery and local validation

Both new packages were published to `sengoku-private` and downloaded into new
directories with exact pin verification. Local copies of all twelve canonical
migrations, the legacy fixture and five helpers were preserved with raw SHA-256
checksums. The ignored `.cache/history-audit/` directory holds recovery evidence
and must never be uploaded as a public artifact.

Validation includes synthetic package rejection tests, build/test target checks,
Go CLI/pilot/catalog client tests, a zero-warning desktop build and both existing
headless desktop tests. An isolated loopback PostgreSQL cluster passed cleanup,
migrations, emulator catalog, pilot and API publication tests and was stopped.
The Windows restricted-token limitation required an approved unsandboxed test
run; no remote database was used.

A clean export of the rewritten tree contained no private assets. Its API build
passed with deliberately invalid feed configuration and no SQL restoration. Its
desktop build automatically restored SQLite from the feed and compiled with zero
warnings/errors; PostgreSQL SQL and admin helpers were not required. The separate
fixture restored with its exact hash into the export. Extended desktop test
results are recorded in ignored `.cache/history-audit/clean-validation.json` when
the run finishes; do not infer a complete test pass merely from the build result.

## History rewrite and other checkouts

The removal set is sixteen historical paths: nine canonical migration files,
two names of the historical fixture and five administration helpers. A verified
private Git bundle preserves recovery material. The isolated mirror includes
`main` and three closed pull-request refs; there are no remote tags or other
branch heads. The rewrite must preserve the reviewed final tree and use a lease
against the observed remote head when updating `main`.

GitHub's `refs/pull/1/head`, `refs/pull/2/head` and `refs/pull/3/head` are not writable
by an ordinary push. Rewriting `main` therefore does not complete removal from
GitHub's retained pull-request refs, cached views, forks or other clones. A
repository owner must coordinate the remaining host-side cleanup with GitHub
Support. See GitHub's [sensitive-data removal guidance](https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/removing-sensitive-data-from-a-repository).
Do not claim those copies are gone without verification; rewriting Git also does
not revoke any exposed credential.

After the rewrite, old handoff commit IDs and CI/deployment SHAs describe the
historical execution, not the new ancestry. Keep that distinction when diagnosing
QA, whose deployed binary was not changed by this task. Preserve uncommitted
work/private assets in the other checkout at
`C:\Users\Brwnber\source\repos\nCade\NostalgiaCade`, then replace or carefully
rebase that checkout onto cleaned `main`. Never merge the old history back or
force-push it. This task does not erase someone else's clone or private backups.

## Published rewrite and recovery boundaries

The reviewed cleanup commit was `fb3dbab` before filtering and `5a027a4` afterward;
their final trees are identical. The first changed original commit is
`048f0668dbd3b5ec2921f75c8e5d3ab9c5509f95`. The cleaned `main` was pushed with an
exact lease against `b0aca334535e8ab5d8ff55c04cb9f1548468e23e`. GitHub accepted the
existing administrator bypass; repository/environment protections were not
changed. This checkout's branch ref was then aligned without a checkout/reset or
any private-file deletion. All eighteen preserved private files remained identical.

The isolated mirror's complete ref set passed private-path and redacted secret
checks. GitHub's [Repository privacy run 47745575175](https://github.com/KDotIV/NostalgiaCade/actions/runs/47745575175)
also passed on the rewritten main. Foundation checks for that commit are in
[run 47745575184](https://github.com/KDotIV/NostalgiaCade/actions/runs/47745575184);
the existing protected environment was approved for that exact commit. Its
final status must be checked separately from the local evidence above.

Local `refs/stash` preserves the earlier launcher/context update, and the editor
has private recovery refs under `refs/codex/turn-diffs/`. They were intentionally
not erased or published. The local path guard defaults to the index, HEAD and
all branches/tags/remotes; `--include-local-recovery-refs` expands it to every ref
and is always used by CI. A strict local audit therefore still reports private
recovery material until its owner deliberately retires those backups. Recovery
bundles and commit maps also remain in ignored `.cache/history-audit/`.

A draft host-cleanup request is saved privately at
`.cache/history-audit/github-cleanup-request.md`. It has not been sent. The three
GitHub pull-request refs still need host-side cleanup; independent copies and
the second checkout remain outside this published-main rewrite.
