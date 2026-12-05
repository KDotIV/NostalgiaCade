# Catalog administration API

`ncade-api.exe` is a trusted admin service, built by `scripts/Build.ps1` or independently with `go build ./cmd/ncade-api`. It is not bundled with the desktop. All catalog/admin routes require `Authorization: Bearer <token>`; health probes are anonymous. Configure `NCADE_ADMIN_TOKEN` with a random secret of at least 32 characters and `NCADE_ADMIN_SUBJECT` with your administrator identity. The service maps that credential to **Sengoku-Admin**; request bodies and role headers cannot assign roles. This is a single-administrator credential, not an OIDC login or a multi-user identity service.

For the configured Windows workflow, use `scripts/Manage-CatalogApi.ps1 -Action Start`. See [local/Azure hosting](api-hosting.md) for encrypted token storage, manual process management, container configuration and deployment. Import the [Postman collection and environments](../postman/README.md) to exercise all completed endpoints.

Set these variables in the server's environment or secret manager, then run:

```powershell
$env:NCADE_POSTGRES_DSN = [Environment]::GetEnvironmentVariable('NCADE_POSTGRES_DSN','User')
$env:NCADE_ADMIN_SUBJECT = 'Sengoku-Admin'
# Supply NCADE_ADMIN_TOKEN securely in this process; never put it in the repository.
./artifacts/bin/ncade-api.exe
```

The default listener is `127.0.0.1:8090`. A listener outside loopback requires `--tls-cert` and `--tls-key`, or explicit `--behind-tls-proxy` with a controlled HTTPS ingress. Use a dedicated runtime database login with catalog schema usage; SELECT on the catalog; INSERT on artifacts, artifact_sources, game_edition_artifacts, games, game_editions, game_genres and suite_games; and UPDATE(id) on game_editions and suite_releases for row locks. Do not distribute database or admin API credentials to cabinets. Both Go and C# child-process launchers strip the administrative environment variables.

## Routes

| Method and path | Result |
| --- | --- |
| `GET /health/live` | Anonymous process liveness |
| `GET /health/ready` | Anonymous database/schema readiness; 503 when unavailable or draining |
| `POST /v1/admin/artifacts` | Registers a Drive game, genre and suite membership atomically; also accepts generic artifact metadata |
| `GET /v1/catalog/artifacts/{id}` | Returns type, byte counts, checksum, format, linked game metadata and a download URL |
| `GET /v1/catalog/emulators` | Latest reviewed Windows/x64 emulator package manifests, including download URLs |
| `GET /v1/catalog/suites` | Suite release IDs, genres, status and current selection |
| `GET /v1/catalog/genres` | Arcade Suite genre identifiers and display order |
| `GET /v1/catalog/games?genre=racing` | Game/edition IDs and genre membership; bounded to 1,000 editions |
| `GET /v1/catalog/emulators/{slug}/onboarding` | Emulator onboarding instructions |
| `GET /v1/admin/drive/files/{fileId}` | Inspect a downloadable file within the configured ROMs folder |
| `POST /v1/admin/artifacts/{id}/download-ticket` | Issue a 24-hour link for an approved Drive artifact |
| `GET /v1/downloads/artifacts/{id}?ticket=...` | Download one artifact using its scoped ticket; HEAD and one byte range are also supported |

Catalog/admin routes currently serve the administrator. The desktop still talks to the local Go core over IPC; trusted catalog tooling builds its installation manifests. These endpoints do not introduce a cabinet authentication protocol.

See [private Drive artifacts](drive-artifacts.md) for folder-only authentication,
local/Azure configuration, expiring links and suite planning. The download route
uses its scoped ticket instead of the admin bearer token.

## Add a game artifact

Upload the game to the configured ROMs folder, then send this JSON to
`POST /v1/admin/artifacts` with the Sengoku Admin bearer token:

```json
{
  "name": "OutRun 2006: Coast 2 Coast",
  "releaseId": "replace-with-the-racing-suite-release-uuid",
  "bytes": 738970149,
  "genreId": "racing",
  "platform": "ps2",
  "emulatorSlug": "pcsx2",
  "format": "7z",
  "driveFileId": "1_WKw7AMwqkXpyTCv7CO6rPxGVwVL1IPO"
}
```

Use `GET /v1/catalog/suites` to find the Arcade Suite release. Its genre must
match `genreId`; select a draft release. Instead of `driveFileId`, `url` may
contain the Drive sharing link. `bytes` is the uploaded file's size, including
compression. No checksum, extracted size, permission status or evidence URL is
required from the admin. Submissions are already approved for NCade use.

The API reads the filename and SHA-256 from Drive, verifies the supplied byte
count and format, and reuses a game with the exact title (case-insensitive) or
matching game key. It creates missing game/edition metadata, associates the genre,
and adds the edition to the release in one transaction. Existing suite emulator
pins are preserved. An unknown release year remains NULL. Ambiguous existing
editions require the optional `editionId`; the API never guesses among revisions.

The release must already exist. Adding to a selected release makes the game
available to that suite's next plan; adding to another draft does not change the
suite's selection. Suites support 1–100 entries. Duplicate kind/checksum pairs
return 409 and roll back all registration changes. Published releases are immutable.

Supported console/emulator pairs are ps1/duckstation, ps2/pcsx2,
gamecube/dolphin, wii/dolphin and switch/eden, with the platform and emulator
release present in the catalog. RPCS3 folder games continue to use local references.

Game archives support `.7z`, `.rar`, `.tar.gz`, `.tgz` and `.tagz`.
Use `format: "tgz"` for tar+gzip (the API also normalizes `tar.gz` and
`tagz`). The cabinet measures the one supported image, checks available space,
extracts and hashes it, then removes the temporary archive. No ISO conversion is
performed. Before the image is inspected, a plan's `requiredBytes` is a lower
bound and `unmeasuredArchives` identifies the remaining size measurements.

Other artifact kinds retain the generic metadata request: `kind`, `bytes`,
`url`, `sha256`, `format`, optional `installedBytes`, and optional
`editionId` plus `filename`. No legal-evidence fields are accepted. Emulator
releases still use `ncade-catalog --action publish` to validate their manifests.

Success returns **201** with the artifact, resolved metadata, edition ID, suite
release and a Location header. Input errors return **400**, authentication errors
**401**, missing catalog records **404**, duplicates/conflicts **409**, oversized
bodies **413**, and incorrect content type **415**. Drive lookup failures return
**502**. No file bytes are uploaded through this endpoint.

## Schema cleanup

Authorized builds import the [private migration bundle](private-migrations.md) first. Fresh databases use `ncade-migrate --database postgres` (migrations 001–006). For an existing manually provisioned foundation, back up first and run:

```powershell
./artifacts/bin/ncade-migrate.exe --database postgres --cleanup-catalog
```

The cleanup uses a transaction, advisory lock, lock timeout and explicit table drops without `CASCADE`. Unexpected dependencies abort it. It consolidates pilot metadata before dropping duplicate tables, keeps onboarding and pinned releases, removes remote fleet/reporting state and accidental remote cabinet tables, and preserves the previous pilot ledger in `catalog.legacy_pilot_migrations`. The manual foundation gets `catalog.cleanup_migrations`; it does not receive invented historical foundation checksums. Original numbered migrations remain immutable.

Back up with PostgreSQL's custom format and validate the archive before applying changes. Restore first to a separate database when recovering, then validate catalog data and grants before switching the service. PostgreSQL documents the supported archive/restore formats in [pg_dump](https://www.postgresql.org/docs/current/app-pgdump.html).

Checks: `scripts/Test.ps1` covers the Go build, vet, unit tests and .NET/IPC/desktop integration; `scripts/Test-Postgres.ps1` covers fresh and legacy migrations, rollback on unexpected dependencies, checksum validation, retained catalog data, publication, admin-submitted download planning and artifact API transactions.
