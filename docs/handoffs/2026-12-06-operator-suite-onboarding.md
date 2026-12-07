# Operator API-key and backend suite onboarding

December 6, 2026. Implementation baseline: `1168bf167eb8890c09be42575db0088041e91ffb` on `main`. These changes are local working-tree changes at handoff creation; no live API deployment or suite publication was performed.

## Delivered behavior

The default desktop-owned `admin --onboard` / standalone `onboard` flow verifies or enrolls the operator API connection, collects a root or individual storage paths, lists eligible backend suites, collects import-only game paths and reviews prerequisites. It installs the exact emulator packages, guides native BIOS/firmware setup, reviews the remove-first plan and installs the chosen suite through durable core operations. Prepared JSON is now explicit advanced input with `onboard --config PATH`.

The backend adds authenticated `GET /v1/catalog/installable-suites`, `GET /v1/catalog/suite-releases/{id}/plan`, and admin-only `POST /v1/admin/suite-releases/{id}/publish`. Publication freezes exact editions, artifact/source identities and hashes, emulator packages and prerequisites using existing catalog columns. It does not select a different release for a suite. Drafts, withdrawn releases, ambiguous artifacts and changed/revoked sources cannot be silently installed. Unsupported or unavailable game content becomes an explicit local-import requirement where applicable; RPCS3 folder games require the complete external folder and referenced EBOOT.BIN.

`internal/suiteplan` is the shared SQL-free contract. Ed25519 signatures use a domain-separated key derived from the existing configured download signing secret; frozen envelopes retain their public key across secret rotation. The operator initially trusts that key through authenticated HTTPS, then pins the release digest/key and API origin for resume. This is not independently provisioned offline publisher trust. See [API documentation](../catalog-admin-api.md) for exact runtime publication grants and eligibility rules.

`suite-onboarding.json` stores the signed plan, local choices and stable operation keys before submission, without operator keys or game tickets. A cabinet lock serializes guides. `operations.byKey` reconciles a lost reply without repeating accepted work. `onboard --resume` obtains fresh tickets after a failed transfer under a new operation key and current local plan, keeping the original release and reusing verified artifacts. Tickets are minted after the removal confirmation. Existing core journals still contain short-lived download URLs; do not export them unredacted.

Cloud manifests opt into exact emulator package pins. The core checks package/profile and prerequisite readiness before removing old managed games and again before activation. `library.verify` checks the exact active release, completed switch operation, game inventory and strict prerequisite readiness when finishing or resuming a completed checkpoint. It checks recorded fingerprints, paths and sizes, not a synchronous rehash of every game. Installation and launch retain their integrity checks. Cloud Eden requires keys and firmware even for NRO; the legacy local NRO exception is unchanged.

## Validation

- Shared plan, API and catalog-client unit tests and vet passed. The initial combined API run exposed a synthetic client fixture missing its platform; the fixture was corrected and the complete API Go package set passed on rerun. Build/migration-feed/snapshot contract checks had already passed in that run.
- `TestPostgresSuitePublication` passed against a fresh, owned PostgreSQL 17 cluster with canonical migrations. It covers real publication/readback, immutable snapshots, idempotence, signing-key rotation, changed/revoked artifacts, older-release resume, ambiguous sources, cross-genre rejection and tampering. The owned server stopped successfully. Latest local proof: `.cache/suite-publication-pg/0d2ae795310b4c3fa48e3fbe21cbae37`.
- Library/IPC vet and tests passed, including synthetic download/install from an empty cabinet, remove-first replacement preserving persistent data and originals, firmware/pin gates, interruption/retry, lost-response recovery and completed-resume drift checks.
- The Azure Windows package built successfully and contains only `ncade-api.exe` and `web.config`. API dependency inspection found no private migration package. The existing App Service deployment scripts/configuration remain unchanged.
- Docker build passed as `ncade-api:alpha-onboarding` (image `3bc54a4b6d9d80d41ced230c2bc76691778c831c26b85f03404d42cb9faf9032`), including the new SQL-free shared package through the allowlisted context.

- `scripts/Test.ps1 -Target Desktop` passed: locked restore/build (zero warnings/errors), Go vet/tests, migration/feed/snapshot/launcher contracts and all 24 .NET desktop/IPC integration tests. The final CLI refinement then passed its own test/vet run, including completed-switch recovery without original copied-import media. A final Desktop rebuild captures those last CLI changes in the binaries.

## Preservation and deployment boundary

No private SQL/schema changes, QA/production connections, live catalog writes or changes to `C:\.ncade` / `D:\ROMS.bk` were made. Tests use synthetic content and disposable databases. Saves, settings, firmware, emulator distributions and original imports remain outside managed suite deletion. Failures after remove-first deletion can leave maintenance state; recovery does not restore the previous suite automatically. Established paths are not relocated, and portable-emulator version conflicts are preserved for deliberate operator resolution.

The API Docker allowlist/COPY and CI test package lists were extended for `internal/suiteplan`. Windows App Service packaging remains the existing two-file ZIP and needs no new migration. Local snapshot mode remains metadata-only and rejects installable-suite/plan routes as well as delivery/writes. No PostgreSQL credentials or private migration tools belong in a cabinet install.

## Remaining release work

Deploy the compatible API through the existing reviewed workflow, verify runtime publication grants and signing/delivery configuration, and publish a reviewed selected alpha suite. An existing draft 100-title catalog is not automatically a playable menu. Produce the signed desktop installer and execute clean-machine acceptance with actual native firmware steps, real game launch/input/exit, interrupted downloads, reboot and second-suite preservation. Four-cabinet throughput, hardware/peripheral profiles, prompt-free player transitions and support/rollback remain acceptance work. See [alpha readiness](../alpha-readiness.md) for the remaining gates. LAN multiplayer remains the final MVP feature milestone.
