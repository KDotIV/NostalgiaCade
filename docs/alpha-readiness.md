# Alpha readiness and remaining MVP requirements

Updated December 6, 2026. Implementation baseline: `0f7b3ca`; local startup reconciliation is recorded in the current handoff. This is a delivery checklist, not a claim that the alpha flow or live Azure environment has passed acceptance.

Local development now has [separate build/test targets and a Docker snapshot receiver](local-snapshots.md). API metadata testing needs no private migrations or developer QA access; desktop builds need only canonical SQLite assets. The receiver has passed a synthetic restore/API test. A trusted QA sanitizer/exporter, artifact publication and local downloadable asset fixtures remain to be implemented; this does not complete the alpha installation journey below.

The complete matching migration bundle has since been recovered from the user's backup and imported into the active checkout; see the [recovery handoff](handoffs/2026-12-06-migration-recovery.md). Missing SQL is no longer a local source-build prerequisite blocker. Release packaging, signing and private artifact distribution remain open under A1.

## Target operator experience

An operator installs the Windows desktop application, launches it, enters the supplied **operator API key** in the first-run CLI guide, chooses storage paths and an available suite, reviews prerequisites and disk use, and confirms installation. The backend authorizes the requests and supplies the suite's reviewed installation data. The local core installs and verifies the required emulators, permitted game content and supplied firmware, then activates the suite. The player can launch games, return to NCade and change games; restarting the machine retains configuration and progress.

The normal path must not require a repository checkout, Go/.NET SDK, PostgreSQL credentials, admin API key, manually edited JSON or a developer-generated pilot plan. Operator-assisted native emulator/firmware/vendor steps remain acceptable when the guide clearly identifies and verifies them. Local imports remain available for content that is not downloadable.

The installation alpha is a release gate within the larger MVP. The original five 20-entry collections, four-cabinet management, guided hardware support and separate LAN multiplayer server remain requirements. An early station alpha must not be described as full MVP completion; multiplayer remains the final MVP feature milestone.

## Capabilities already available to reuse

| Area | Implemented foundation | Remaining distinction |
| --- | --- | --- |
| Desktop and core | Avalonia player carousel, Go core, named-pipe IPC, SQLite and durable operations | A development build is not a distributable installer |
| Operator API access | Separate operator/admin route permissions; hidden key entry, access check and Windows DPAPI credential storage | Shared operator key is not individual operator/device identity |
| Catalog and delivery | Suite/genre/game reads, emulator manifests, artifact metadata and scoped Drive download tickets | No complete operator suite-install-plan API/client flow |
| CLI onboarding | Storage setup, prepared JSON input, emulator installation/configuration and firmware assistance | The operator must currently supply a setup/manifest/pilot-plan file |
| Installation | Hash/size checks, bounded single-image archive extraction, local imports and remove-first switching | Unknown archive expansion sizes and expired tickets need clear recovery in the complete cloud workflow |
| Gameplay | Five emulator adapters, return shortcut/controller combinations and confirmed graceful game change | Current-build compatibility, physical controls and prompt-free player experience need real acceptance evidence |

Sources: [operator workflow](operator-cli.md), [API contract](catalog-admin-api.md), [CLI wizard](../internal/cli/admin.go), [API routes](../internal/catalogapi/server.go), [catalog client](../internal/catalogclient/credentials.go), [pilot planner](../internal/pilot/plan.go), [gameplay UX](frontend-ux.md).

## P0: required before distributing the station alpha

Complete these in order where they depend on one another. Existing primitives should be extended rather than replaced.

| ID | Work remaining | Acceptance evidence |
| --- | --- | --- |
| A1 | **Reproducible release build and Windows installer.** Restore the matching private migration bundle, pin dependencies and package the desktop with core/operator executables and necessary runtime dependencies. Sign the distributable and include required notices. | A clean Windows 11 x64 machine installs from one executable and starts without developer tooling. Installed binaries include required SQLite migrations; users never receive PostgreSQL administration tools or server secrets. Install, repair, upgrade and uninstall have a documented data-retention policy and preserve saves/settings by default. |
| A2 | **Operator suite-plan API.** Add an authenticated way to obtain a complete, versioned installation plan for one eligible suite release. Include exact editions, artifact identities/checksums/sizes, emulator requirements, firmware/input prerequisites, metadata and missing/import-only entries. Define publication/eligibility and manifest authenticity rules. | An operator can list eligible suites and obtain a consistent plan without direct database access. Incomplete/draft content is not silently presented as ready. Invalid/stale releases are rejected; non-admin publication is denied. Persisted manifests have a defined integrity/version contract; download tickets are not described as signed manifests. |
| A3 | **CLI suite selection.** Replace the required JSON-path prompt in the normal first-run path with API enrollment and a keyboard menu of eligible suites. Keep file-based onboarding as an explicit advanced/offline option. | Supplied key → verified access → user-defined root or individual paths → suite choice → prerequisite review → confirmation works from the installed app. Invalid key, blocked network, empty catalog, cancel and retry give actionable messages. No key is echoed, logged, passed in process arguments or embedded in a manifest. |
| A4 | **Complete installation orchestration.** Connect the server plan to existing emulator/firmware/game operations. Obtain or refresh artifact tickets through the operator process when needed, including retry after expiration. Pin the resolved release throughout the operation. | Installation continues or restarts safely after CLI/UI restart and network failure. A retry does not duplicate destructive work. Server acceptance is distinguished from local completion; the suite becomes ready only after local verification and prerequisites succeed. The core and emulators do not receive the operator API key. |
| A5 | **Publish an installable alpha catalog.** Review every suite offered in the alpha for complete sources or explicit import requirements, compatible image formats, exact emulator/firmware requirements, usable controls and measured disk use. | Every entry advertised as playable has exact-edition launch/input/exit evidence on a declared hardware profile. Unavailable content is explained before installation. PS3 folder references and unsupported multi-file archives are handled explicitly. A draft 100-title list is not reported as 100 working games. |
| A6 | **Storage and failure acceptance.** Define the cabinet game budget and OS reserve; measure or conservatively bound archive expansion before promising capacity. Exercise interrupted removal, download, extraction and activation. | Old NCade-owned games are removed first as requested. Saves, settings, firmware, emulators and original imports survive. Full disk, corrupt downloads, oversized/unsafe archives and power loss leave a recoverable maintenance state. The guide explains that the previous suite is not restored automatically. |
| A7 | **Finish the player and operator handoff.** Validate game launch, return, focus, fullscreen protection, input and graceful exit on the shipping build. Resolve native prompts or explicitly limit affected titles in the alpha. | Each offered game can be selected, launched and changed using its declared cabinet/controller controls. An unexpected emulator confirmation does not strand a player; the known Eden exit prompt needs an implemented solution or a clearly documented operator-assisted limitation. Running/configuration sessions block conflicting installation. Same-cabinet play works offline. |
| A8 | **Azure and support readiness.** Verify the existing App Service's operator token, permissions, HTTPS/network rules, database grants/schema, Drive folder access, relay limits and logging configuration. Provide key replacement/revocation and redacted diagnostic instructions. | A new pilot machine reaches the approved API without admin/database credentials. Signed URLs and keys do not appear in application, IIS, proxy or diagnostic output. Large transfers and four-cabinet contention are tested. Health failures are actionable. Deploy/rollback and backup-restore procedures are exercised without altering the separate Sengoku service. |
| A9 | **Clean-machine end-to-end acceptance.** Run the operator journey using the actual signed installer and hosted API, then repeat on the four pilot cabinets. | Record build, catalog release, machine/controls, duration, storage and outcome. Reboot, offline launch, key replacement, interrupted install/retry and a second-suite remove-first switch pass with retained saves/settings. No developer-only JSON or database access is needed. |

For a controlled alpha, the supplied shared operator key can remain the authentication mechanism. Document its scope: revoking it affects every cabinet using it, and it cannot attribute actions to an individual operator. Individually revocable operator keys are the next improvement when the pilot needs separation; OIDC and a complete fleet identity service are not prerequisites for proving this installation journey. The trusted Windows account remains the local operator boundary until separate local authorization is implemented.

The API should keep authoritative catalog planning on the server while execution, progress and file ownership remain in the cabinet core. Do not reintroduce the removed remote installation tables just to connect first-run setup. A future fleet service needs an explicit command/status contract of its own.

## Suggested vertical implementation order

1. Finish local startup integration and establish a reproducible release build with the private migration bundle.
2. Implement A2 and A3 together: one authoritative server plan and the CLI suite selector, reusing existing credential storage.
3. Complete A4–A6 using a small, fully supported validation set, then populate and validate every suite that the alpha will offer. The validation set does not reduce the final five-by-20 catalog requirement.
4. Complete packaging, player controls and operational checks (A1, A7, A8), then run A9 from the installed application.

## Full MVP work retained after the station-alpha gate

| Requirement | Remaining work and completion evidence |
| --- | --- |
| **Five collections of 20 reviewed entries** | Racing, Fighting, Action Adventure, Platform and Hack and Slash, prioritizing suitable 1990–2015 arcade/console editions. Finish metadata, regional IDs, source/import status, compatibility, controller mapping and sustained gameplay evidence. Player availability must reflect actual readiness, not catalog presence. |
| **Four-cabinet local and central management** | Central dashboard, cabinet enrollment/status, venue/operator permissions, command delivery, idempotency, audit and conflict handling. Local and remote changes must serialize; busy/offline cabinets must not appear ready. Preserve Sengoku-Admin-only shared publication and independent local imports. |
| **Guided peripheral and performance profiles** | Obtain wheel/pedal/controller models, implement detection/calibration/vendor steps and tested mappings, and publish measured requirements per game/emulator profile. Include the provided reference laptop and any advertised lower tier; do not equate a launch with smooth gameplay. |
| **Release and operations maturity** | Signed update delivery, recovery/restore drills, migration compatibility, redacted support export, dependency notices, shared-save reset with explicit confirmation, physical cabinet input/accessibility checks and clear operator documentation. |
| **LAN-only multiplayer, implemented last** | Per-game studies for native LAN, emulator netplay or replacement lobby/backend; a separate venue server; compatible game/emulator/settings checks, participant reservation, input/save ownership and failure recovery. Demonstrate supported linked-cabinet modes where feasible and keep same-cabinet co-op independent. Prove Internet independence and external/guest access denial over IPv4/IPv6, without public discovery, relay or port-mapping fallbacks. |

The full MVP still requires final integrated four-cabinet acceptance after multiplayer. Full-screen prototype operation remains the current shell; OS kiosk lockdown is planned for deployment. Payments, timed paid sessions and public player accounts/cloud saves remain outside MVP scope.

## Decisions needed before claiming release readiness

- Supported alpha suite releases/editions and their downloadable versus local-import content.
- Cabinet storage budget and OS reserve; venue bandwidth and concurrent-download policy.
- Exact peripheral models and the supported Windows/hardware matrix.
- Pilot venue/network arrangement and permitted API access ranges.
- Distribution/signing ownership, update channel and support/recovery owner.

These decisions need not delay the suite-plan API and CLI selector. See [the original MVP acceptance matrix](mvp-plan.md#acceptance-matrix), [venue multiplayer requirements](multiplayer.md), [Azure hosting](api-hosting.md) and [private build prerequisites](private-migrations.md) for the retained requirements.
