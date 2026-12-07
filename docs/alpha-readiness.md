# Alpha readiness and remaining MVP requirements

Updated December 7, 2026. This milestone builds on `1168bf1`: normal CLI onboarding now selects and installs a signed backend suite plan. See the [implementation handoff](handoffs/2026-12-06-operator-suite-onboarding.md). This is a delivery checklist, not a claim that the signed-installer journey or live Azure environment has passed acceptance.

Local development now has [separate build/test targets and a Docker snapshot receiver](local-snapshots.md). API metadata testing needs no private migrations or developer QA access; desktop builds need only canonical SQLite assets. The receiver has passed a synthetic restore/API test. A trusted QA sanitizer/exporter, artifact publication and local downloadable asset fixtures remain to be implemented; this does not complete the alpha installation journey below.

Canonical migration packages are available through the pinned private Azure Artifacts feed, and protected CI has passed clean restoration/build checks; see the [CI feed rollout](handoffs/2026-12-06-ci-feed-rollout.md). Missing SQL and private migration distribution are no longer source-build blockers. Signed release packaging and installer acceptance remain open under A1.

## Target operator experience

An operator installs the Windows desktop application, launches it, enters the supplied **operator API key** in the first-run CLI guide, chooses storage paths and an available suite, reviews prerequisites and disk use, and confirms installation. The backend authorizes the requests and supplies the suite's reviewed installation data. The local core installs and verifies the required emulators, permitted game content and supplied firmware, then activates the suite. The player can launch games, return to NCade and change games; restarting the machine retains configuration and progress.

The normal path must not require a repository checkout, Go/.NET SDK, PostgreSQL credentials, admin API key, manually edited JSON or a developer-generated pilot plan. Operator-assisted native emulator/firmware/vendor steps remain acceptable when the guide clearly identifies and verifies them. Local imports remain available for content that is not downloadable.

The [QA rollout](handoffs/2026-12-06-qa-onboarding-rollout.md) deployed the API, applied the scoped publication grants and verified operator discovery of a signed two-game Platform release using local Jak II/Sly 2 imports. Hosted authorization/publication and all five CI jobs passed. The later [Drive suite validation](handoffs/2026-12-06-drive-suite-onboarding.md) enabled 19 reviewed downloads and a separate selected two-game Racing release. Normal CLI onboarding, full downloads/extraction, activation and resume verification passed in `C:\.ncade`; both games booted and exited cleanly according to logs. Controller bindings are missing, and visual gameplay acceptance, signed-installer and four-cabinet acceptance remain open. The five 20-game drafts and prior Platform release were preserved.

The installation alpha is a release gate within the larger MVP. The original five 20-entry collections, four-cabinet management, guided hardware support and separate LAN multiplayer server remain requirements. An early station alpha must not be described as full MVP completion; multiplayer remains the final MVP feature milestone.

## Open blocker: controller end-to-end onboarding acceptance

**MVP completion is blocked on a full onboarding-to-play test with a physical controller.** On December 7, the user deferred this test to a later session. Keep it open under A7/A9; successful CLI installation, emulator readiness and boot logs do not satisfy it. Resume the hands-on test when the user is ready with the controller and hardware details.

To clear this blocker, record the build, suite release, PC/controller models and bindings, then verify the complete journey: operator API-key enrollment, CLI path/suite selection, emulator/BIOS setup and installation, native controller binding, controller-driven library navigation and gameplay, the mapped return-to-NCade combination, resume/change-game behavior and graceful exit. Verify bindings and saves persist after restarting the station. The CLI onboarding remains keyboard-based; this test verifies the transition to the controller-driven player experience, not controller input in the CLI.

Resolve and retest the observed missing PCSX2 bindings and native shutdown prompt as part of that session; include the known Eden exit-prompt limitation if Eden is in the tested suite. Preserve existing saves/settings and record results without treating process startup as visual/input acceptance. Completing this test does not waive the other alpha or MVP gates.

## Capabilities already available to reuse

| Area | Implemented foundation | Remaining distinction |
| --- | --- | --- |
| Desktop and core | Avalonia player carousel, Go core, named-pipe IPC, SQLite and durable operations | A development build is not a distributable installer |
| Operator API access | Separate operator/admin route permissions; hidden key entry, access check and Windows DPAPI credential storage | Shared operator key is not individual operator/device identity |
| Catalog and delivery | Admin publication, eligible suite discovery, Ed25519 signed frozen plans and scoped download tickets; QA publication and two real game downloads verified | Other registered packages still need full-download/runtime checks; catalog presence does not establish playable compatibility |
| CLI onboarding | Hidden operator enrollment, path choice, backend suite menu, prerequisite review and resume; JSON is explicit advanced input | Requires a published eligible suite; packaged clean-machine acceptance remains open |
| Installation | Exact emulator pins, prerequisite gates, hash/size checks, bounded extraction, imports and remove-first switching; fresh tickets on retry | Unknown archive expansion remains a disclosed lower bound; installation readiness does not certify gameplay |
| Gameplay | Five emulator adapters, return shortcut/controller combinations and confirmed graceful game change | Current-build compatibility, physical controls and prompt-free player experience need real acceptance evidence |

Sources: [operator workflow](operator-cli.md), [API contract](catalog-admin-api.md), [CLI wizard](../internal/cli/admin.go), [API routes](../internal/catalogapi/server.go), [catalog client](../internal/catalogclient/credentials.go), [pilot planner](../internal/pilot/plan.go), [gameplay UX](frontend-ux.md).

## P0: required before distributing the station alpha

Complete these in order where they depend on one another. A2 and A3 are implemented with automated tests; A4's orchestration is implemented with synthetic preservation/recovery tests. Their live acceptance is part of A5, A8 and A9. Existing primitives should be extended rather than replaced.

| ID | Work remaining | Acceptance evidence |
| --- | --- | --- |
| A1 | **Release build and Windows installer — partly complete.** Pinned dependencies and feed-backed clean builds pass. Package the desktop/core/operator and runtime dependencies into a signed distributable with required notices. | A clean Windows 11 x64 machine installs from one executable and starts without developer tooling. Installed binaries include required SQLite migrations; users never receive PostgreSQL administration tools or server secrets. Install, repair, upgrade and uninstall have a documented data-retention policy and preserve saves/settings by default. |
| A2 | **Operator suite-plan API — implemented.** Authenticated discovery and frozen signed plans cover editions, artifacts, emulator pins, prerequisites and explicit imports. Initial publisher trust uses authenticated HTTPS; separate offline key provisioning remains future work. | Isolated PostgreSQL and HTTP tests pass for publication, stale/invalid content and admin-only access. QA deployment/grants and selected-release publication passed; broader catalog and operational acceptance remain under A5/A8. |
| A3 | **CLI suite selection — implemented.** Normal first run uses operator enrollment and a keyboard suite menu; prepared JSON is an explicit advanced/offline option. | Automated guide tests cover user paths, selection, invalid access, empty catalog, cancellation and resume. Real installed-app acceptance remains A9. Keys remain outside IPC, manifests and emulator environments. |
| A4 | **Installation orchestration — implemented; live acceptance partly complete.** Exact emulator preparation and firmware gates precede remove-first switching. Stable operation keys recover lost replies; new attempts refresh tickets without changing the release. | Synthetic tests verify installation, retention, failure/retry and final active-release/package/content checks. The Drive handoff records real downloads, extraction, preservation and resume checks. Populated-suite replacement, failure/reboot and four-cabinet acceptance remain A6/A8/A9. |
| A5 | **Publish an installable alpha catalog.** Review every suite offered in the alpha for complete sources or explicit import requirements, compatible image formats, exact emulator/firmware requirements, usable controls and measured disk use. | Every entry advertised as playable has exact-edition launch/input/exit evidence on a declared hardware profile. Unavailable content is explained before installation. PS3 folder references and unsupported multi-file archives are handled explicitly. A draft 100-title list is not reported as 100 working games. |
| A6 | **Storage and failure acceptance.** Define the cabinet game budget and OS reserve; measure or conservatively bound archive expansion before promising capacity. Exercise interrupted removal, download, extraction and activation. | Old NCade-owned games are removed first as requested. Saves, settings, firmware, emulators and original imports survive. Full disk, corrupt downloads, oversized/unsafe archives and power loss leave a recoverable maintenance state. The guide explains that the previous suite is not restored automatically. |
| A7 | **Finish the player and operator handoff.** Validate game launch, return, focus, fullscreen protection, input and graceful exit on the shipping build. Resolve native prompts or explicitly limit affected titles in the alpha. | Each offered game can be selected, launched and changed using its declared cabinet/controller controls. The Drive QA test found missing PCSX2 controller bindings and a native shutdown prompt on a fresh profile; the previously observed Eden exit prompt also remains open. Resolve these or document operator-assisted limits before player acceptance. Running/configuration sessions block conflicting installation. Same-cabinet play works offline. |
| A8 | **Azure and support readiness.** Verify the existing App Service's operator token, permissions, HTTPS/network rules, database grants/schema, Drive folder access, relay limits and logging configuration. Provide key replacement/revocation and redacted diagnostic instructions. | A new pilot machine reaches the approved API without admin/database credentials. Signed URLs and keys do not appear in application, IIS, proxy or diagnostic output. Large transfers and four-cabinet contention are tested. Health failures are actionable. Deploy/rollback and backup-restore procedures are exercised without altering the separate Sengoku service. |
| A9 | **Clean-machine end-to-end acceptance.** Run the operator journey using the actual signed installer and hosted API, then repeat on the four pilot cabinets. | Record build, catalog release, machine/controls, duration, storage and outcome. Reboot, offline launch, key replacement, interrupted install/retry and a second-suite remove-first switch pass with retained saves/settings. No developer-only JSON or database access is needed. |

For a controlled alpha, the supplied shared operator key can remain the authentication mechanism. Document its scope: revoking it affects every cabinet using it, and it cannot attribute actions to an individual operator. Individually revocable operator keys are the next improvement when the pilot needs separation; OIDC and a complete fleet identity service are not prerequisites for proving this installation journey. The trusted Windows account remains the local operator boundary until separate local authorization is implemented.

The API should keep authoritative catalog planning on the server while execution, progress and file ownership remain in the cabinet core. Do not reintroduce the removed remote installation tables just to connect first-run setup. A future fleet service needs an explicit command/status contract of its own.

## Suggested vertical implementation order

1. Preserve the completed local startup integration and reproducible feed-backed builds while preparing the signed release package.
2. A2/A3 and the A4 coordinator are implemented; QA deployment, scoped grants and selected-suite publication passed. Use those releases for the remaining acceptance checks; cloud onboarding requires no new migration.
3. Finish A5/A6 acceptance using a small, fully supported validation set, then populate and validate every suite that the alpha will offer. The validation set does not reduce the final five-by-20 catalog requirement.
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
