# Private Google Drive artifacts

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

1. Authenticate as Sengoku Admin and call `GET /v1/admin/drive/files/{fileId}`.
   It returns filename, byte count, available SHA-256 and canonical URL, after
   checking folder membership. Compute SHA-256 independently if Drive omits it.
2. Send the usual fields to `POST /v1/admin/artifacts`, with `url` set to that
   Drive file URL. Size and available Drive checksum are checked before insertion.
   Approved games still require permission evidence, an edition association and
   a playable filename. A ZIP/7z archive does not become a playable game image.
3. Call `POST /v1/admin/artifacts/{id}/download-ticket` for an approved artifact.
   The response includes an artifact-specific URL valid for 24 hours, expiry,
   size and checksum. No Google token or admin token is included.
4. GET that URL without admin authentication. The API checks the ticket, current
   PostgreSQL approval/source/integrity fields, and Drive folder/file metadata.
   HEAD and one `Range: bytes=start-end` or `bytes=start-` are also supported.
   The cabinet verifies the complete file's size and SHA-256 before installation.

The relay streams through the existing API with four concurrent transfer slots,
a 30-minute maximum transfer time, and a 30-second stalled-write deadline. IIS's
request timeout is 31 minutes; ordinary JSON requests retain their short timeout.
A busy relay returns 503 with Retry-After. Rotating the signing key revokes all
tickets. Changing an artifact's approval, source or integrity metadata also
invalidates its ticket. This uses existing App Service bandwidth.

## Suite installation

The trusted `ncade-pilot` operator resolves selected Drive artifacts while building
a suite plan. Set `NCADE_CATALOG_API_URL` and `NCADE_CATALOG_API_TOKEN` in that
operator process, or let the Windows script load the existing encrypted token:

```powershell
# Use the existing root and preserve any other required download hosts.
./artifacts/bin/ncade.exe setup --root '<existing-cabinet-root>' `
  --download-host '<API-hostname>'
./scripts/Install-CatalogSuite.ps1 -Root '<existing-cabinet-root>' `
  -Genre racing -Cabinet demo -ApiTarget Azure -AvailableOnly
# Add -Apply after reviewing the plan, as in the existing workflow.
```

`-ApiTarget Local` uses local credentials; the default `Environment` uses injected
values. Only scoped URLs enter the manifest. Go and C# launchers remove server
credentials from child core/emulator environments. Existing direct downloads and
local imports are unchanged. Build a fresh plan to renew expired links; the demo
does not add unattended cabinet login. Firmware/save artifacts can be downloaded
by ID, while suite selection continues to select approved game artifacts only.

See Google's documentation for [binary downloads and byte ranges](https://developers.google.com/workspace/drive/api/guides/manage-downloads)
and [service-account key handling](https://docs.cloud.google.com/iam/docs/best-practices-for-managing-service-account-keys).
