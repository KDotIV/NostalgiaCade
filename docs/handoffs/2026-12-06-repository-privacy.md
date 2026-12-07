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

The final rewrite identifiers, clean-checkout results and hosted-CI status are
recorded below after those checks complete.
