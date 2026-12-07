# Drive-backed QA suite and onboarding validation

Reviewed December 6, 2026 (America/New_York), on `main` at
`869fa39b578f3bdfab42528b4aa61979a9120552`. This extends the
[Drive metadata reconciliation](2026-12-06-drive-catalog-metadata.md): artifact
registration and a downloadable QA suite are now complete. Existing-cabinet
onboarding and log-based game boot/exit checks passed; remaining acceptance
limits are recorded below. No schema migration, API deployment or Azure
deployment-workflow change was required for these catalog operations.

## Completed QA work

- Registered 18 new approved game artifacts and enabled the existing Jak II
  artifact for authorized Drive delivery. Jak II's existing local-import source
  was retained. Existing canonical game names and metadata were preserved.
- The resulting 19 preferred game artifacts cover 13 PCSX2 games, three Dolphin
  games and three Eden games. Eight are raw images; eleven are ZIP/7z containers
  holding exactly one supported image. Raw ISO alternatives were preferred for
  Rogue Galaxy and Capcom vs. SNK 2 rather than registering duplicate packages.
- All 40 inventoried console/handheld source files passed the configured Drive
  folder ancestry check and supplied provider SHA-256 values. Bounded ZIP/7z
  directory inspection read 45,279 bytes in total. The 19 selected artifacts
  match reviewed file identities, formats, sizes and hashes; archive
  `installedBytes` records the declared size of the sole playable image. The
  core checks that size and full payload integrity during installation.
- All six pre-existing suite releases were preserved. A separate Racing suite
  was created, selected and published through the existing trusted administration
  and publication workflow. Existing releases were not edited to add downloads.

The published operator-menu entry is **QA Alpha Racing - OutRun 2006 and Midnight
Club II (Drive)**. Its signed plan has SHA-256
`1d76ce0100a753c09457f34fdd5559204fc1f6834a989fda9dcd72567d8dd4a9`.

| Plan item | Published value |
| --- | --- |
| Games | OutRun 2006: Coast 2 Coast; Midnight Club II |
| Sources | Two ticket-backed Drive game downloads; zero local imports |
| Emulator | PCSX2 `v2.8.2`, exact pinned release |
| Game download bytes | 2,828,905,078 |
| Installed game-image bytes | 5,053,808,640 |

Those byte totals describe the games. Emulator acquisition, temporary extraction
space and the core's free-space reserve are additional installation concerns.
PCSX2 BIOS onboarding remains an operator-supplied prerequisite; publishing game
artifacts does not provision or validate a BIOS.

## Delivery and authorization evidence

All 19 artifacts passed authenticated operator metadata readback, scoped ticket
creation, ticket identity/hash/size and expiry checks, a HEAD request and a
one-byte range request. Ticket URLs were required to use the exact HTTPS QA
origin and artifact path; redirects were rejected. HEAD responses matched the
reviewed content length and ETag. Range responses returned HTTP 206 with the
expected `Content-Range` and exactly one byte read per artifact: 19 game bytes
total across this delivery verification.

Anonymous catalog access returned 401. An operator request to the admin Drive
inspection endpoint returned 403. Both authorization probes were reads; no
negative test attempted an admin mutation. These checks prove the catalog,
ticket and bounded relay path, not full game downloads, extraction, emulator
compatibility or gameplay. Provider hashes and archive directory metadata are
not substitutes for the installer's complete integrity verification.

## Cabinet validation

The normal CLI onboarding flow in the existing `C:\.ncade` completed operator
API enrollment, exact emulator/profile validation, both complete game downloads,
archive verification/extraction and activation. The operator key was entered
through the hidden-input path and saved with Windows current-user DPAPI. The
existing PCSX2 package and BIOS were reused. Completion took about 460 seconds;
a deliberate `onboard --resume` then revalidated the completed checkpoint in
0.3 seconds without another installation or any prompts. The release and signed
plan digest matched the reviewed publication in both runs.

The local library reports two available managed Racing games. Both original
external references (The King of Fighters XII and Unicorn Overlord), all five
emulator pins/profiles, and the storage configuration were retained. There were
zero old managed games to remove, so this run does not test removal of a populated
previous suite. Before game launches, an independent SHA-256 comparison found
all 5,449 existing files across Saves, Settings, Firmware and Emulators unchanged,
including routing files and directory inventories. A verified private backup of
those roots and SQLite was taken before onboarding.

After the game tests and normal shutdown, all original save, firmware and
emulator-package files still matched the backup; no protected original file was
removed. PCSX2 added two save files, two firmware runtime files and one settings
file. Two existing settings-area files changed: the emulator log and PCSX2.ini.
The INI retained all ten original keys; nine values were identical, with only
`UI/MainWindowState` changed and `UI/DisplayWindowGeometry` added. BIOS selection,
all four BIOS/memory-card/savestate/cache routing values and other original
configuration values were preserved. These are native runtime/window-state
changes, not a settings reset. Original game references and emulator/profile
database records also remained unchanged.

Both games were launched through NCade and gracefully stopped through `stop`.
PCSX2 logs identify the executing game ELF (OutRun `SLUS_212.74`, Midnight Club II
`SLUS_202.09`) and successful VM, Direct3D 12 graphics and audio initialization.
Both persisted sessions ended with exit code 0; no forced termination was used.
These are boot/lifecycle checks, **not visual or playable-controller acceptance**.
Both logs report `Controller 1 has no input bindings configured.` Native input
configuration is still required. The current `ready` prerequisite flag does not
verify bindings, rendering, frame rate or cabinet hardware calibration.

The desktop build passed with zero warnings/errors and the application opened
against the installed station. Desktop visual verification was unavailable
because Computer Use was not approved; the user closed NCade after testing.
The CLI and emulator logs supplied the recorded evidence.

**December 7 follow-up:** the user deferred full end-to-end onboarding with a
physical controller to a later session. This remains an explicit MVP completion
blocker, not a passed or waived test. See the [controller acceptance blocker](../alpha-readiness.md#open-blocker-controller-end-to-end-onboarding-acceptance)
for the required onboarding, bindings, gameplay, return/switch/exit and persistence
checks. Continue that hands-on acceptance when the user is ready; no additional
controller test was performed when recording this deferral.

A fresh isolated cabinet at `C:\.ncade\E2E\drive-alpha` completed a second normal
onboarding run in 489 seconds: explicit root-path selection, fresh PCSX2 package
acquisition, copying the operator-supplied BIOS, both full downloads/extractions,
and suite activation. Completed-checkpoint verification passed in 0.4 seconds
without prompts or reinstallation, matching the same release and signed digest.
OutRun also booted from that new emulator/profile according to its game ELF,
graphics and audio log markers. It exited with code 0 after the user confirmed
PCSX2's native shutdown prompt. This is an operator-assisted graceful exit,
not prompt-free player switching; the prompt must be addressed before claiming
an unattended cabinet flow. Both test cores and all tested emulators were closed
normally at the end.

This run reuses the same Windows user's enrolled operator credential. It is a
fresh cabinet-data test, not a clean Windows-user enrollment or a distributed
desktop-installer test. Native controller configuration was deliberately left
for operator completion; no original settings were reset. The separate test
cabinet remains available for inspection; it is not a new default storage path.

Continue with the normal operator flow described in
[operator onboarding](../operator-cli.md), using the supplied operator API key at
the hidden prompt and the published Racing menu entry above. Resume an interrupted
installation with `onboard --resume`; do not silently substitute a newer release.
Preserve source ROMs, saves, settings, firmware and emulator installations. Any
remove-first suite transition must remain limited to NCade-owned game content.
See [CLI verification instructions](../operator-cli.md#verify-installation-and-onboarding)
for status commands and the difference between inspection and resume.

## Remaining game-format and adapter gaps

Eight additional titles have supported emulator families but their current Drive
packaging cannot use the implemented managed-install path:

| Platform | Titles | Observed packaging and required follow-up |
| --- | --- | --- |
| PS3 | Persona 4 Arena Ultimax; The King of Fighters XIII; Dead or Alive 5 Ultimate | Each ZIP contains a single PS3 ISO. These are **not folder archives**, correcting the earlier assumption. RPCS3 currently requires a local reference to a boot file inside a complete game folder. Managed PS3 ISO installation is not implemented. |
| PS1 | Soul Blade; Vagrant Story; Final Fantasy VII | ZIPs contain BIN/CUE pairs, which current transport extraction does not convert. DuckStation's managed path requires supported self-contained packaging such as CHD/PBP. Final Fantasy VII also has three separate disc archives; disc selection/switching requires explicit handling. |
| PS2 | Tekken Tag Tournament | Its ZIP contains BIN/CUE, not ISO/CHD. A reviewed supported image or a separately implemented conversion workflow is needed. |
| Switch | Xenoblade Chronicles X: Definitive Edition | Three `.7z.001`/`.002`/`.003` volumes. Current extraction does not join multipart archives; a complete supported artifact is needed. |

Seven further titles require adapters that NCade does not currently implement:
six DS titles (Pokémon SoulSilver, Diamond, HeartGold, Black, Black 2 and the DS
Final Fantasy IV remake), plus Fire Emblem Echoes: Shadows of Valentia for 3DS.

The 55 arcade catalog titles/content editions also remain metadata-only: 31 Sega
Model 2 title families and 24 Sega Model 3 editions, represented by 84 nested
ROM-set ZIPs across two collection archives. Both platforms lack NCade launch
adapters. Multi-game collection extraction, clone/shared-ROM dependencies,
per-game controls and linked-cabinet behavior require separate implementation
and validation. Registering metadata does not make these collections installable.

No held title was silently substituted into the published Racing suite. The
other 17 registered games still need full-download and runtime validation.
Visual gameplay/controller acceptance for the two Racing games, distributed
installer acceptance and the remaining [alpha gates](../alpha-readiness.md)
remain open. LAN-only multiplayer remains the final feature milestone.

## Private evidence and preservation boundary

Private registration plans, artifact/source identities, checksums, helper scripts
and delivery reports remain under ignored `.cache/drive-install/` and
`.cache/drive-reconcile/`. Relevant reports include
`console-artifact-eligibility.json`, `registration-results.json`,
`delivery-verification.json`, `qa-racing-publication.json` and
`catalog-final-verification.json`, `onboarding-initial-result.json`,
`onboarding-resume-result.json`, `onboarding-fresh-initial-result.json`,
`onboarding-fresh-resume-result.json`, `runtime-verification.json` and
`fresh-runtime-verification.json`. The verified
backup and per-file comparisons are in the access-restricted
`station-backup-v3` directory. They are not durable artifact-feed snapshots
and must not be committed or published as CI artifacts.

This handoff intentionally omits private Drive/artifact identifiers, connection
strings, API keys, service-account material and signed URLs. Cabinet credentials
remain operator credentials; PostgreSQL and trusted administration secrets stay
outside cabinet configuration and tracked source. Do not add the private
inventory or verification helpers to Git when committing these documentation
updates.
