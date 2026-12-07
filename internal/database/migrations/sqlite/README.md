# Cabinet SQLite migrations

Supply the canonical SQLite migration files matching `build/migrations.lock.json`
through the private build artifact. Desktop builds check only this dialect and
embed it using the `ncade_desktop` build tag. No PostgreSQL migration is needed
for a cabinet build. This placeholder is not a replacement schema.

QA catalog snapshots provision disposable PostgreSQL instances for local API
testing. They never replace or initialize a real cabinet's SQLite database.
