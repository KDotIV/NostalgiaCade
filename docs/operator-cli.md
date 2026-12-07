# Local installation and play

The older `Install-CatalogSuite.ps1` administration bridge mentioned below is an
optional [private admin tool](private-admin-tools.md). Normal operator onboarding
uses the bundled CLI and does not require that package or feed credentials.

The Go core owns imports, downloads, managed suite switching and emulator sessions. The desktop presents the active suite in a controller-first carousel. Storage, suite selection and emulator administration use the keyboard-only operator terminal.

## First launch

```powershell
./scripts/Run.ps1
```

This builds and opens the desktop. On an unconfigured or empty cabinet, the desktop opens `ncade admin --onboard` once per launch. The normal guide verifies the operator API connection, asks for storage paths, lists published installable suites from the backend, and walks through emulator prerequisites and installation. No prepared JSON or PostgreSQL connection is required. A canceled or failed wizard leaves the terminal open for correction; `exit` returns to the player screen.

Press **Ctrl+Shift+F10** to reopen the administrator terminal, including while a game is in the foreground. This shortcut has no controller binding. The terminal accepts NCade commands such as `onboard`, `paths`, `games`, `emulator`, `genre`, `operation`, `session`, `help` and `exit`; it does not evaluate PowerShell commands. The shortcut separates player controls from administration; access still relies on the trusted Windows account.

### Catalog connection: configure once

Launch the desktop normally; no credential script is required. Onboarding and
`emulator catalog/install` automatically load the current Windows user's saved
API connection. On a new cabinet, the wizard asks once for the API URL (Azure QA
is the default) and the distributed **operator API key**, entered without echo.
It verifies access before saving. `api configure` in the administrator terminal
replaces the connection; `api status` verifies it without showing the key.

The URL and key are encrypted together with Windows DPAPI in
`%LOCALAPPDATA%/NCade/Operator/catalog.credential`, outside cabinet content folders.
Deleting an emulator/content installation does not remove this connection.
Enroll each Windows user/machine separately; copying the encrypted file to another
machine is not provisioning. Existing Azure helper credentials are recognized as
a compatibility fallback only when no operator credential has been saved.

Explicit `NCADE_CATALOG_API_URL` and `NCADE_CATALOG_API_TOKEN` overrides remain
available for automation. Supply both or clear both; the CLI never combines a
new URL with a saved secret. Linux tooling uses these environment values from a
secret manager; it does not save plaintext credentials. API keys are not included
in setup JSON, manifests, player settings, IPC requests or child-process environments.

The operator key can read catalog data and request artifact download tickets. It
cannot create artifacts, inspect arbitrary Drive files or force release refreshes.
Only distribute the operator key, keeping the Sengoku Admin key with the API owner.
This is currently a shared operator key: replacing the server's `NCADE_OPERATOR_TOKEN`
revokes it for every cabinet, which must then run `api configure` with the new key.
Existing download tickets retain their normal expiry unless the signing key is
also rotated. Azure IP restrictions still apply to operator requests.

Run `onboard` in the operator terminal (or `ncade onboard` standalone) to choose a suite. The menu shows game and import counts. The backend must have an eligible selected release published by a Sengoku Admin; an empty menu is an actionable publication error, not permission to install a draft. The signed plan fixes the release, game editions, artifact hashes/sizes and emulator packages. Download tickets are obtained by the operator process immediately before the game operation and are never part of the signed plan.

The guide collects required local game paths, hashes those files, and displays storage paths, download hosts, package versions, download sizes and BIOS/firmware prerequisites before preparation. Existing cabinet paths stay unchanged; reviewed download hosts are added to the existing allowlist. It installs and prepares the exact emulator packages, then invokes native BIOS/firmware onboarding as needed. Supply your own required BIOS, PS3 firmware PUP, Switch keys and firmware; the cloud plan describes prerequisites without distributing them. Complete and close native emulator windows before continuing. Dolphin needs no separate BIOS. Cloud Eden onboarding conservatively requires both keys and firmware, including for a suite containing NRO homebrew.

Before game installation, a second confirmation shows the current revision, removal/reclaim plan and required space. Old managed games are removed first only after emulator preparation and prerequisite checks pass. Saves, settings, firmware, emulator packages and source files are preserved. Identical installed emulator packages are reused. A manually registered or different-version package cannot silently satisfy the release's pin; an existing portable-profile version conflict requires deliberate operator resolution and is not overwritten.

Completion means the local core verified the active release, its completed switch operation, installed content and exact emulator/profile readiness. It is not evidence of gameplay compatibility, input calibration or performance; those still require testing on the cabinet. A PS3 folder game uses its EBOOT.BIN as a local reference and requires the complete source folder to remain intact.

### Verify installation and onboarding

From the repository's PowerShell terminal, inspect the intended cabinet explicitly:

```powershell
./artifacts/bin/ncade.exe --data-dir 'C:\.ncade' api status
./artifacts/bin/ncade.exe --data-dir 'C:\.ncade' paths
./artifacts/bin/ncade.exe --data-dir 'C:\.ncade' emulator list
./artifacts/bin/ncade.exe --data-dir 'C:\.ncade' emulator status --id pcsx2
./artifacts/bin/ncade.exe --data-dir 'C:\.ncade' games
./artifacts/bin/ncade.exe --data-dir 'C:\.ncade' session
```

Replace the data directory for another cabinet, and the emulator ID for another
adapter. These commands inspect state without submitting an installation or
switch; local queries can start the core if it is stopped. `api status` checks
the current Windows user's saved connection or environment override, not a
separate credential stored in that cabinet directory.

Check that `paths` reports `configured: true` and the intended folders, the
emulator has the expected version with `prepared: true`, `ready: true` and no
`missing` prerequisites, and `games` lists the expected suite entries with
`available: true`. These flags do not test whether a controller is connected or
its bindings work. `session` reports the tracked process and exit status; a
running process does not prove that a game rendered or accepted input.

Use the operation ID printed by onboarding to inspect installation progress:

```powershell
./artifacts/bin/ncade.exe --data-dir 'C:\.ncade' operation show --id OPERATION_ID |
    ConvertFrom-Json | Select-Object id, kind, state, phase, error
Get-Content -LiteralPath 'C:\.ncade\core.log' -Tail 80
```

A suite switch should reach `state: completed` and `phase: ready`. The log helps
diagnose core startup/runtime errors; an empty or quiet log alone is not success.
The selected operation fields omit the raw `result`. Download requests in the
local operation journal can contain signed URLs; redact those and credentials
before sharing raw diagnostic files.

For a previously completed installation, `onboard --resume` rechecks the signed
release, completed operation, installed content and emulator prerequisites:

```powershell
./artifacts/bin/ncade.exe --data-dir 'C:\.ncade' onboard --resume
```

**Resume is not a read-only status command.** An incomplete checkpoint can resume
installation, and a completed check updates the checkpoint. Use the inspection
commands above first; use resume when continuing work or deliberately rerunning
completion checks. Rendering, controller response and graceful exit still need
a game-session test. See the [Drive QA validation handoff](handoffs/2026-12-06-drive-suite-onboarding.md)
for observed runs and their remaining acceptance gaps.

### Resume or use an advanced bundle

Run `onboard --resume` after an interruption. A cabinet-local `suite-onboarding.json` checkpoint records the signed plan, local imports and operation identities; it contains no operator key or game download tickets. One guide at a time may own that cabinet. Resume checks the same API origin, release digest and signing public key, reconnects to already-submitted operations, and verifies final readiness even if the checkpoint says completed. Do not edit the checkpoint to select a different release.

For a failed game transfer, resume requests fresh tickets and submits a new attempt after reviewing the current local removal plan. Already verified artifacts can be reused, including a copied import whose original removable media is no longer present. It does not replace the pinned release with the latest version. Withdrawn or changed content, missing imports without a retained copy and changed prerequisites produce an error for operator correction. Referenced games always require their original files. After removal, failure can leave the suite in maintenance; previous ROMs are not restored automatically. Closing the CLI does not cancel core work; use `operation cancel --id ID` when an explicit cancellation is needed.

The first plan's signing key is trusted through the authenticated HTTPS API; resume pins that key and digest. This is not separately provisioned offline publisher trust. Scoped download URLs still exist in the protected local core operation journal until its normal retention/cleanup; treat that database as sensitive and redact it from support exports.

Prepared bundles remain an explicit advanced/offline path: `onboard --config PATH` accepts an existing setup bundle, version 1 manifest or complete `ncade-pilot --action plan` JSON. It does not provide the cloud wizard's publication, signature or automatic ticket-refresh guarantees. See [Drive suite planning](drive-artifacts.md) for that administration workflow.

The guide first asks how to organize storage:

1. **One root folder:** enter an absolute local path such as `C:/.ncade` or `D:/ROMS.bk/ncade`. Setup creates `Emulators`, `ROMs`, `Firmware`, `Saves`, `Settings`, and `Cache` subfolders there.
2. **Individual folders:** choose each of those six paths separately, including on different local drives.

No content location is preselected. The guide validates the paths, shows the resolved layout, then asks for confirmation. Conflicts identify both folders and let you retry in the same guide. Content folders cannot equal or contain one another; sharing a parent is allowed. Network shares, drive roots and links/junctions are rejected. Each writable content folder receives a cabinet ownership marker.

The application database, log and connection files stay in `%LOCALAPPDATA%/NostalgiaCade` unless `NCADE_DATA_DIR` or the CLI's `--data-dir` selects another location. The guide displays that location too. It may be the parent of the six content folders, but it cannot be inside any of them. For a new cabinet with **application state and content all under one root**, set the state location before starting, then choose option 1 and enter that same root:

```powershell
$env:NCADE_DATA_DIR = 'C:/.ncade'
./scripts/Run.ps1
```

Use the same `NCADE_DATA_DIR` on subsequent launches and for both the desktop and CLI. Changing it selects a different cabinet database; it does not relocate an existing installation.

For the development launcher, `./scripts/Run.ps1 -DataDir 'C:\.ncade'` selects the existing cabinet for the desktop and its onboarding terminal. To remember it per checkout, copy `examples/run.local.example.json` to the Git-ignored `.ncade.local.json` at the repository root. Precedence is explicit `-DataDir`, process `NCADE_DATA_DIR`, local JSON, saved Windows user `NCADE_DATA_DIR`, then the application default. This JSON preference affects only `Run.ps1`; direct executable launches use their normal flag/environment settings. Build and Azure/PostgreSQL tooling do not read the local JSON.

Normal launch lets the desktop open `admin --onboard`; it does not run a separate storage guide first. `./scripts/Run.ps1 -NoBuild -SetupOnly` checks/runs storage setup without opening the desktop or installing a suite. `-NoBuild` requires existing binaries compatible with this checkout. The launcher restores the prior process data-directory setting when it exits.

On Windows, save the cabinet selection once with
`[Environment]::SetEnvironmentVariable('NCADE_DATA_DIR', 'C:\.ncade', 'User')`.
The desktop and CLI read this saved user setting when there is no process override,
including when Explorer or an IDE still has an older environment. Subsequent
desktop launches need no script. The CLI's explicit `--data-dir` takes priority.
Use the database that owns the content folders; an existing root cannot be claimed
by a second cabinet database. Changing ownership markers is not a migration.

### Emulator and firmware setup without games

The private QA bundle `examples/setup-emulators-only.json` is supplied separately and is not included in a fresh checkout. Obtain that reviewed bundle before using the command below, or prepare an explicit setup bundle following the supported CLI contract. The QA bundle targets `C:/.ncade` and installs the reviewed Dolphin, DuckStation, PCSX2, RPCS3 and Eden packages. It creates emulator, ROM, firmware, save, settings and cache folders, then prepares each isolated emulator profile. It never submits a game import or suite switch, and preserves existing games and saves.

For a fresh E2E installation with state and content under the same root, build first, then run:

```powershell
./scripts/Build.ps1
$env:NCADE_DATA_DIR = 'C:/.ncade'
./scripts/Install-CatalogSuite.ps1 -Root 'C:/.ncade' -SetupConfig ./examples/setup-emulators-only.json -ApiTarget Azure
```

Confirm with `yes`. The example references private QA catalog artifacts for the PS1 SCPH7001 BIOS, PS2 SCPH70012 BIOS, PS3 update PUP, and Switch 21.0 keys/21.0.1 firmware ZIPs. The operator process obtains fresh scoped download tickets; the core checks the configured host, byte count and SHA-256, extracts the selected firmware files, and imports them without adding games. Temporary downloads are removed. RPCS3 still opens its native PUP installer: finish installation and close its window before continuing. An already prepared RPCS3 firmware tree is reused. Dolphin requires no separate BIOS.

For local sources, replace `artifactId` with `path`; a blank path prompts for a file/folder. Supported kinds are `bios`, `switch-keys`, `switch-firmware`, `ps3-flash` (local extracted folder), and `ps3-pup`. Sources must be separate from installation destinations; identical imports are reused and conflicting files are preserved. ZIPs can contain one BIOS binary, one `prod.keys`, or one directory of NCA files. Paths, links, duplicate names and extraction sizes are checked before writing.

`configureEmulators: false` prepares storage routing and imports supplied firmware without opening each emulator's settings UI. Set it to `true` to also walk through native configuration. No firmware binaries, key contents, credentials or expiring URLs are included in this JSON. `-ApiTarget Azure` loads your existing encrypted operator credential without putting it in arguments or forwarding it to the core/emulators. The API supplies the emulator catalog; an explicit `emulators` object in a bundle or `emulator --catalog <file>` supports an intentional offline snapshot. Other workstations need their own operator API credentials. Firmware structure checks do not prove compatibility with every game.

Deleting content folders alone does not clear the old default database in `%LOCALAPPDATA%/NostalgiaCade`. Use the fresh state location above consistently. To inspect the built desktop without rebuilding over the CLI-started core, run:

```powershell
./src/NostalgiaCade.Desktop/bin/Debug/net10.0/NostalgiaCade.Desktop.exe
```

An empty cabinet offers suite onboarding; cancel the guide to inspect the empty player view. The last desktop closes its idle core. For a CLI-only test, finish with `./artifacts/bin/ncade.exe shutdown` before rebuilding.

For scripted setup, supply a root directly, or edit the [root example](../examples/setup-root.example.json) or [individual-path example](../examples/setup.example.json):

```powershell
./artifacts/bin/ncade.exe setup --root 'D:/ROMS.bk/ncade'
# Alternative: choose paths and download hosts in a JSON file.
./artifacts/bin/ncade.exe setup --config ./my-setup.json
./artifacts/bin/ncade.exe paths
```

An empty `downloadHosts` list disables downloads. Add exact reviewed distribution hostnames when needed. With `--root`, use `--download-host host.example.org` (repeat or comma-separate for multiple hosts); omitting it preserves the existing allowlist. Setup can update this allowlist while keeping the existing paths. Established paths cannot be silently reassigned: relocation needs a future workflow that moves data and inventory together. Do not edit ownership markers to simulate a move.

## Register Dolphin

Place your reviewed Dolphin distribution, including its supporting files, inside the chosen emulators folder:

```powershell
./artifacts/bin/ncade.exe emulator add --id dolphin --exe 'D:/Cabinet/Emulators/Dolphin/Dolphin.exe' --version 'YOUR-REVIEWED-VERSION'
```

The core pins the executable's SHA-256. Changes require deliberate re-registration before launch. Alternatively, `ncade emulator install --id dolphin` downloads a reviewed official package and registers it automatically. DuckStation, PCSX2, RPCS3 and Eden also have launch/configuration adapters. Run `emulator onboard --id <id>` for isolated profile and BIOS/firmware setup. `emulator configure --id <id>` opens native settings for controls/graphics; `stop` closes that tracked session. See [emulator onboarding and configuration](emulators.md) for local firmware imports and the RPCS3 PUP installer. Use `emulator add --adapter <adapter>` when registering an external distribution inside the selected emulator root; DuckStation/Eden portable isolation requires an installed reviewed package.

The adapter uses batch/exec/user switches and temporary command-line configuration, without rewriting controller settings. GameCube memory cards/GCI saves and Wii NAND/SD data use the chosen saves root. Dolphin's user directory uses `settings/<profile-id>`; native state saves and caches that Dolphin keeps there also remain persistent. Both roots survive switches. Existing external Dolphin profiles/saves are not automatically moved or merged. Configure Dolphin input against the same user directory.

HLE and skipped GameCube boot-ROM startup mean this Dolphin raw-file flow needs no external BIOS. Installed WAD titles and their NAND cleanup are not supported; Wii NAND/system data stays with the protected saves.

References: [Dolphin command-line options](https://github.com/dolphin-emu/dolphin/blob/master/Source/Core/UICommon/CommandLineParse.cpp), [user directory](https://dolphin-emu.org/docs/guides/controlling-global-user-directory/), [save-path configuration](https://github.com/dolphin-emu/dolphin/blob/master/Source/Core/Core/Config/MainSettings.cpp).

## Import or download

```powershell
./artifacts/bin/ncade.exe import --path 'E:/Imports/Game.rvz' --genre racing --title 'My game'
./artifacts/bin/ncade.exe import --path 'E:/Imports/Homebrew.dol' --genre platform --reference
./artifacts/bin/ncade.exe games
```

Imports copy and verify a single regular file; `--reference` leaves it in place. Both create **persistent local entries** independent of the active genre. Local copies and referenced originals survive switches. No import uploads to PostgreSQL or creates a canonical shared-catalog record.

Choose the profile with `--emulator <id>` (default `dolphin`). Formats are checked against that profile:

| Adapter | Accepted files |
| --- | --- |
| Dolphin | `.iso`, `.gcm`, `.rvz`, `.wbfs`, `.ciso`, `.gcz`, `.dol`, `.elf` |
| DuckStation | `.chd`, `.pbp`, `.exe`, `.ps-exe` |
| PCSX2 | `.iso`, `.chd`, `.cso`, `.gz`, `.elf` |
| RPCS3 | `EBOOT.BIN`, `.elf`, `.self`; local `--reference` imports only |
| Eden | `.nsp`, `.xci`, `.nro` |

Example: `ncade import --emulator rpcs3 --path 'E:/My PS3 game/PS3_GAME/USRDIR/EBOOT.BIN' --genre action-adventure --reference`. Keep that entire game directory intact: the imported boot file is only its launch entry point. RPCS3 folder games are persistent local references, outside managed genre collections. Single-file imports and authorized downloads work for the other adapters. PS1 CUE/BIN sets should first be converted to a self-contained CHD outside the managed library. Playlists, split files, installed WAD/PKG titles, update/DLC inventory and automatic game patching need additional adapter work.

Game `.zip`, `.7z`, `.rar`, `.tar.gz`, `.tgz` and `.tagz` archives can contain one self-contained image supported by the selected emulator. The installer measures the extracted image automatically. Optionally provide `--installed-bytes <exact-image-size>` for local imports or `installedBytes` in a manifest for advance disk planning. `bytes` and SHA-256 describe the archive. The installer verifies the download, extracts and hashes the image, and launches that image without conversion. It rejects multiple playable images, passwords, external volumes, unsafe paths and links. Small accompanying text files are discarded (64 MiB total limit); unpacked content is limited to 128 GiB. ZIP CRC checks also reject corrupt members. Archives cannot be referenced in place or used for RPCS3 folder games or multi-file BIN/CUE disc sets. Plans report `requiredBytes` separately from `acquireBytes`. It is a lower bound until archives counted in `unmeasuredArchives` have been inspected; extraction checks actual free space before writing the image.

For a download, edit [the entry example](../examples/download-entry.example.json) with real size/hash/source/permission evidence, set `authorized` after review, and approve its source/redirect hosts in setup:

```powershell
./artifacts/bin/ncade.exe download --entry ./approved-entry.json --genre platform
```

Examples contain placeholders, not real distribution permission. Authorization records an operator assertion; a hash or free download does not establish permission. These local manifests do not replace the future Sengoku-Admin shared-catalog publication service.

The downloader requires verified HTTPS, approved initial/redirect hosts, exact size and SHA-256. URL credentials, proxies and private/loopback destinations are disallowed. It stages one file at a time beside its destination, then renames after verification. Transport/server failures receive bounded retries; integrity failures stop. Partial transfers restart rather than using unvalidated HTTP ranges. The ROM volume keeps a 1 GiB free-space reserve, checked before and during writing.

## Remove-first genre switching

Edit [the collection example](../examples/genre.example.json). Each entry needs a unique ID, registered emulator profile, filename, expected size/hash and a local or authorized download source. For local metadata, use `Get-FileHash -Algorithm SHA256` and `(Get-Item -LiteralPath $path).Length`; hashes must be lowercase. The prototype accepts 1–100 entries; the curated product target remains 20 per genre.

```powershell
./artifacts/bin/ncade.exe genre plan --manifest ./racing.json
./artifacts/bin/ncade.exe genre switch --manifest ./racing.json
./artifacts/bin/ncade.exe genre switch --manifest ./fighting.json --yes
```

The plan shows revision, replaced suite entries, reclaimable/required bytes and retained artifacts. `--yes` explicitly accepts the removal plan for automation. The core refuses stale plans, simultaneous mutations and switching during a game.

Order: validate inputs/budget → journal intent → mark the old suite unavailable → detach old suite records → remove unneeded inventoried game files → acquire/verify the target → activate. There is no hidden backup of the previous ROM collection. Shared target artifacts and persistent local entries are retained. Cleanup removes individual owned files, never entire genre, emulator, firmware, save or settings folders.

After removal, failure/cancellation can leave the collection in maintenance; it cannot promise rollback. Persistent local entries remain intact. Use the operation ID printed by the CLI:

```powershell
./artifacts/bin/ncade.exe operation show --id OPERATION_ID
./artifacts/bin/ncade.exe operation retry --id OPERATION_ID
./artifacts/bin/ncade.exe operation cancel --id OPERATION_ID
```

Closing the CLI does not cancel core work. Restart marks interrupted operations for explicit retry; completed transfers can be reused. The core cleans partial names only when tied to recorded operations. Missing source media can still prevent completion. Changed inventoried files cause deletion to be refused. Do not manually edit the managed ROM `content` directory.

## Launch and exit

After CLI changes, the desktop refreshes automatically. Left/right browse games within the active suite; Enter or the controller's Start/primary action launches the selection. The orange **START** button glows when available and becomes **UNAVAILABLE** otherwise. There is no player suite picker or settings page. The app checks session state every two seconds and requests focus when the game exits. F11 toggles full screen.

While a game runs, use `Ctrl+Alt+Home` or hold an XInput controller's Back + Start for 1.5 seconds to return to NCade. Choose another game, then **START** → **END GAME AND SWITCH**. Confirmation initially selects **KEEP PLAYING**. Native exit prompts must still be confirmed; NCade waits up to 60 seconds and never forces exit. The next game starts only after the current session exits with code 0. **RESUME GAME** minimizes NCade; **CANCEL NEXT LAUNCH** cancels the replacement, not a delivered close request. Returning to the library does not promise to pause the emulator.

Copy `examples/cabinet-controls.example.json` to your data directory as `cabinet-controls.json` to configure keyboard-encoder/controller return combinations per genre, then restart the desktop. The running game's genre selects the override. XInput menu navigation supports the D-pad and left stick, Start/primary face button to accept, and secondary face button to return. Held buttons must be released before acting on a newly opened dialog. Keyboard encoders use the arrow keys and Enter/Escape. Wheel/DirectInput/raw HID mappings still require hardware-specific integration.

## Refresh game details without installing again

Suite manifests carry edition-specific `metadata`: platform, region, release date/year, player limits, original online capability and optional HTTPS artwork. These details are cached in the local game record; absent values stay unknown. Cover downloads are optional and cached separately from game artifacts.

To update existing suite entries, export a fresh pilot plan, extract its `manifest` object to a JSON file, and run:

```powershell
./artifacts/bin/ncade.exe genre metadata --manifest ./racing-manifest.json
```

This only updates matching installed entries and notifies the desktop. It does not download games, evaluate expired download tickets, switch suites or alter saves. New metadata reaches newly installed games through normal onboarding. See [catalog metadata](catalog-admin-api.md#game-display-metadata) for the existing database relationship.

For RPCS3's isolated profile, block accidental fullscreen changes with:

```powershell
./scripts/Set-Rpcs3CabinetControls.ps1 -DataDirectory C:/.ncade -WhatIf
./scripts/Set-Rpcs3CabinetControls.ps1 -DataDirectory C:/.ncade
```

Close emulators first. The helper backs up `GuiConfigs/CurrentSettings.ini`, then enables ignore-keyboard-hotkeys and ignore-mouse-double-clicks; it preserves render resolution, bindings, saves and unrelated INI content. Restore the reported backup with RPCS3 closed to undo this change. It does not block Windows shortcuts.

```powershell
./artifacts/bin/ncade.exe launch --game GAME_ID
./artifacts/bin/ncade.exe session
./artifacts/bin/ncade.exe stop
./artifacts/bin/ncade.exe stop --force  # Stuck sessions only; unsaved progress may be lost
./artifacts/bin/ncade.exe shutdown
```

Graceful exit sends `WM_CLOSE` only to windows owned by the tracked process. Forced exit uses its held process handle, never an executable-name search. Recovery checks Windows creation time as well as PID. Games survive a core crash, and the next core reconnects while keeping mutations blocked. An ambiguous interrupted launch requires the operator to verify the emulator is closed, then run `ncade session acknowledge --confirm-closed`.

Closing the last desktop stops its idle core, including one started by an earlier CLI/session. Games, configuration sessions and operations continue until finished; the core then exits automatically if no desktop has reconnected. CLI-only cores still use `ncade shutdown`. Register the actual emulator executable; launchers that hand work to another process are outside these adapters. Native settings/firmware dialogs may require operator completion before graceful shutdown can finish; force is never automatic.

## Verification limits

`./scripts/Test.ps1` covers schema upgrades retaining existing profile/game foreign keys, path/source policy, remove-first ordering, retention, cancellation, integrity failure, retry/recovery, both CLI storage layouts and rendered game selection. Synthetic Win32 integration tests exercise all five adapter launch/configure argument shapes, credential stripping, exclusive sessions and graceful exit. Dolphin tests also cover core-crash recovery. Firmware tests cover idempotency, conflict preflight and persistent settings/save preservation. These fixtures do not establish real game compatibility or performance.

The cloud workflow adds signed release-plan verification, authenticated suite discovery, exact package/prerequisite gates, lost-response recovery and fresh tickets on retry. Synthetic tests and an isolated PostgreSQL test validate that contract; they do not certify a live catalog or installed-machine journey. Per-game/peripheral testing, automatic hardware tuning and patch profiles, separately provisioned publisher trust, range resume, path relocation and signed installer packaging remain subsequent work. The multiplayer server remains the final feature milestone.
