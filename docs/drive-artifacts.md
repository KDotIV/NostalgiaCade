# Private Google Drive artifacts

The administration helpers used below are distributed through the private feed.
Run `./scripts/Private-AdminTools.ps1 -Action Restore` first; see
[private admin tools](private-admin-tools.md). Never put credential files in Git.

The API reads binary files within one configured ROMs folder, including its
descendants. PostgreSQL retains the existing artifact fields and a canonical
Drive file URL. No new table or migration is needed. Credentials stay on the API
host; cabinets receive short-lived links for individual approved artifacts.

## Identity and configuration

Create a dedicated Google Cloud project, enable Drive API, and create a service
account with **no project IAM roles**. Share only ROMs with its email as **Viewer**.
Do not share My Drive, grant Editor, enable domain-wide delegation, or make files
public. The service requests `drive.readonly` and checks folder ancestry before
each download. Shortcuts, native Google documents, trashed files and files outside
the folder are rejected. Removing a file from the folder revokes future requests.

The demo uses a service-account key in encrypted host settings. Keep the key out
of Git, migrations, Postman and CI artifacts. Windows uses DPAPI with an
owner/SYSTEM-only directory; Azure uses App Service settings. Key Vault references
can replace inline settings. Workload identity federation is a future alternative
to the long-lived key; it is not provisioned by this demo.

| Environment variable | Purpose |
| --- | --- |
| `NCADE_DRIVE_SERVICE_ACCOUNT_JSON` | Service-account JSON injected as a secret |
| `NCADE_DRIVE_FOLDER_ID` | Allowed root folder ID |
| `NCADE_API_PUBLIC_URL` | API origin for download links; never derived from request headers |
| `NCADE_DOWNLOAD_SIGNING_KEY` | Separate random secret, at least 32 characters; never reuse the admin token |

Set all four or leave all four absent to disable Drive integration. The same
contract works locally, in containers, and on the existing Azure App Service.
The Windows helper reads either private JSON or a DPAPI CLIXML record with a
`Credentials` SecureString containing that JSON:

```powershell
./scripts/Set-DriveAuthentication.ps1 -CredentialsPath '<private-key-file>' `
  -FolderId '<ROMs-folder-id>' -PublicUrl 'http://127.0.0.1:8090'
./scripts/Manage-CatalogApi.ps1 -Action Configure
./scripts/Manage-CatalogApi.ps1 -Action Start
```

For Azure, use its HTTPS origin and add `-AzureAppResourceId
'<existing-App-Service-resource-id>'`. The helper merges settings, preserves the
signing key on repeat runs, and creates no Azure resources. Deploy the rebuilt ZIP
to that same app. No automatic local startup is installed.

Loopback HTTP is suitable for Postman. Cabinet downloads require HTTPS. The
App Service's existing IP restrictions still apply; explicitly allow a remote
cabinet's egress IP when needed. Disable IIS HTTP query logging, failed-request
tracing and detailed-error tracing for signed links. Application logs omit raw
URLs, query strings, bodies and credentials. Treat signed URLs as temporary secrets.

## Add and retrieve artifacts

1. Upload the game into ROMs and obtain its Drive file ID or sharing link.
2. Send the game name, suite release ID, download bytes, genre, console/emulator,
   format and Drive reference to `POST /v1/admin/artifacts`. See the
   [minimal request](catalog-admin-api.md#add-a-game-artifact). The API reads
   filename/checksum from Drive and creates the game and suite links atomically.
   Admin submissions need no legal-evidence URL or separate approval field.
3. Call `POST /v1/admin/artifacts/{id}/download-ticket`. The response includes
   a scoped download URL valid for 24 hours, expiry, size and checksum.
4. GET the URL without admin authentication. HEAD and one byte range are supported.
   The cabinet verifies the download size/hash. Game ZIP, 7z, RAR and tar+gzip archives
   are measured and extracted into one supported launch image; the archive is
   removed afterward. Saves, settings and local imports retain their preservation
   rules. Passwords, external volumes and multiple playable images are unsupported.

The relay streams through the existing API with four concurrent transfer slots,
a 30-minute maximum transfer time, and a 30-second stalled-write deadline. IIS's
request timeout is 31 minutes; ordinary JSON requests retain their short timeout.
A busy relay returns 503 with Retry-After. Rotating the signing key revokes all
tickets. Changing an artifact's approval, source or integrity metadata also
invalidates its ticket. This uses existing App Service bandwidth.

## Suite installation

Normal desktop onboarding now uses the operator CLI and the hosted API. The
operator enters the supplied key through hidden input, verifies the connection,
chooses storage paths and selects an eligible published suite. The CLI retrieves
that exact release's signed plan, handles required local imports and emulator/
firmware steps, and confirms installation through the existing local core. No
repository checkout, database credential or generated pilot-plan JSON is part of
this normal station flow. See [operator onboarding](operator-cli.md).

An administrator must first publish a reviewed draft using
`POST /v1/admin/suite-releases/{id}/publish`; publication does not change the
suite's existing selected-release pointer. The menu lists only selected,
published releases whose frozen plans remain valid. Missing game content is
explicitly marked for local import, including complete RPCS3 folders. Published
plans freeze exact artifacts and emulator packages; the CLI never resolves a
different release just because the selected suite or newest emulator changes.
See [suite publication](catalog-admin-api.md#publish-and-install-a-suite-release)
for grants, signing and eligibility.

The plan carries stable artifact IDs, hashes, sizes and Drive file identities.
The operator process obtains fresh short-lived tickets and verifies their
integrity metadata against those pins before sending a working manifest to the
core. Tickets do not enter the canonical signed plan. On resume, the CLI checks
the same release and its persisted digest before refreshing capabilities; it
does not regenerate a plan from the latest catalog. A withdrawn release or
changed/revoked artifact stops installation. API keys stay in the operator
process and DPAPI credential store; the core and emulators receive no key.
The core may retain its scoped download URLs in its local operation
journal, so diagnostic output must continue to omit signed URLs.

The trusted `ncade-pilot` workflow remains an **advanced development option** for
draft-catalog tests and prepared files. It automatically loads the Windows
operator connection enrolled by `ncade api configure`. Paired
`NCADE_CATALOG_API_URL` and `NCADE_CATALOG_API_TOKEN` can override it for automation.
The optional Windows wrapper still supports explicit local/Azure credentials:

```powershell
# Use the existing root and preserve any other required download hosts.
./artifacts/bin/ncade.exe setup --root '<existing-cabinet-root>' `
  --download-host '<API-hostname>'
./scripts/Install-CatalogSuite.ps1 -Root '<existing-cabinet-root>' `
  -Genre racing -Cabinet demo -ApiTarget Azure -AvailableOnly
# Add -Apply after reviewing the plan, as in the existing workflow.
```

`-ApiTarget Local` uses local credentials; the default `Environment` uses injected
values, or the saved connection when neither is set. Only scoped URLs enter the manifest. Go and C# launchers remove server
credentials from child core/emulator environments. For this older prepared-file
workflow, build a fresh pilot plan to renew expired links. That differs from the
normal published-release workflow, which resumes the pinned plan and refreshes
only its capabilities. Both use the saved operator key rather than an unattended
identity login. Firmware/save artifacts can still be downloaded by ID; suite
game downloads select only approved game artifacts. Direct downloads and local
imports retain their existing verification and preservation rules.

The new suite contract, publication and eligibility checks have passed synthetic
unit/HTTP tests and an isolated PostgreSQL integration test. They do not prove
that QA has published an installable suite or that a real four-cabinet deployment
has passed acceptance. No QA/production database or real cabinet content was used
for those tests; the separate App Service deployment workflow is unchanged.

See Google's documentation for [binary downloads and byte ranges](https://developers.google.com/workspace/drive/api/guides/manage-downloads)
and [service-account key handling](https://docs.cloud.google.com/iam/docs/best-practices-for-managing-service-account-keys).
