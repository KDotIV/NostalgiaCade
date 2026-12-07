# Private migration assets

SQL is supplied privately and ignored by Git. This placeholder lets public
checkouts compile the independent API without shipping database provisioning SQL.
Desktop builds require only the verified SQLite bundle and use the
`ncade_desktop` build tag. Trusted administration and full migration builds
require the complete verified bundle; see
[private migration delivery](../../../docs/private-migrations.md). Snapshot-backed
API tests restore a received PostgreSQL artifact without replaying these migrations;
see [local snapshots](../../../docs/local-snapshots.md).

Do not edit applied migrations. Add a numbered migration, update the private
bundle and its public checksum manifest together, then run the database tests.
