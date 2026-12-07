# QA onboarding rollout and operator test

December 6, 2026 (America/New_York). Code commit `0f1c371c84588a20064f3e8ffbfc128d2d0fca0c` was pushed to `main`. All five jobs passed in [Foundation checks 47739775133](https://github.com/KDotIV/NostalgiaCade/actions/runs/47739775133), including private-feed restoration, Windows desktop/IPC tests, Linux API/container checks and PostgreSQL/race tests. The existing required-reviewer environment was approved for this exact commit; its protections were retained. GitHub accepted the user-requested direct main push with the existing administrator bypass, reporting the repository's PR/private-build rules; those rules were not changed.

## Deployed and verified

The reviewed Windows API ZIP was deployed to the existing `ncade-catalog-api-qa` App Service in `Alexandria`, using its existing subscription and hosting arrangement. Deployment `546b0031e27e4873916f491b35bd230e` completed successfully. Only the two application files (`ncade-api.exe`, `web.config`) were deployed. Existing application settings, networking and the separate Sengoku application were not changed. A private copy of the previous deployed two-file application is retained at `.cache/qa-rollout/previous-wwwroot.zip` for rollback.

The dedicated QA role `ncade_api_qa` received only the additional `UPDATE(manifest, manifest_sha256, signature, status, published_at)` privileges on `catalog.suite_releases`. Each was absent before and verified after. No migration, broad table-update privilege, catalog DELETE or selection privilege was granted to the runtime. Credentials were read from existing user/Azure configuration in memory, never committed or printed.

The user selected a two-game local-import Platform test instead of a homebrew download test. A separate suite preserves all five existing 20-game drafts and their selections:

- **Menu name:** `QA Alpha Platform - Jak II and Sly 2 (local imports)`
- **Suite ID:** `a0e71562-ae4c-532b-a9c1-73be491c791c`
- **Selected release:** `a6141712-9821-5337-b5cf-33ff6e46511b`, version 1
- **Plan SHA-256:** `2b199dfef8bf6780ea62bc7b45b5474012f642ea39851e2a93ea8d02df23a50e`
- **Emulator:** PCSX2 `v2.8.2`, package SHA-256 `7dfc829ca1994cc1045ac49f05e39b6cf968b72e6a374c40e05c2a2b4ac200b4`, matching `C:\.ncade`. Its official download returned HTTP 200 and the expected 25,670,075 bytes.
- **Games:** Jak II and Sly 2: Band of Thieves, both USA PS2 editions and local imports. Their existing source/permission records were preserved. There are no game download tickets in this release.

Publication used the deployed Sengoku-Admin HTTP endpoint with its restricted runtime database role. The operator SDK verified the signed plan and menu counts (2 games, 2 imports). Anonymous catalog access returned 401, operator publication returned 403, authenticated operator reads succeeded, repeated admin publication retained the same signature/digest, and QA readiness returned 200. This proves backend delivery and authorization, not the pending cabinet gameplay test.

## Test in C:\.ncade

From the active repository's PowerShell terminal:

```powershell
./scripts/Run.ps1 -DataDir 'C:\.ncade'
```

If the onboarding terminal does not open automatically, press **Ctrl+Shift+F10**. At the NCade prompt, run `onboard`. Use the QA origin `https://ncade-catalog-api-qa.azurewebsites.net` and your supplied **operator** API key at the hidden prompt; do not use a PostgreSQL connection or admin key. `api configure` replaces an old connection. This workstation had no saved operator credential at rollout inspection, so enrollment may be prompted unless explicit environment overrides are present.

Choose **QA Alpha Platform - Jak II and Sly 2 (local imports)**. Supply these paths without surrounding quotes when the guide prompts:

```text
D:\ROMS.bk\PS2\Jak II (USA) (En,Ja,Fr,De,Es,It,Ko) (v2.01).iso
D:\ROMS.bk\PS2\Sly 2 - Band of Thieves (USA).iso
```

Both files were checked read-only and matched their catalog byte counts and SHA-256 values. Combined game bytes are **7,294,812,160** (approximately 6.79 GiB), plus the core's free-space reserve and any needed emulator/cache space. The final guide calculates actual acquisition and reclaim needs, including retained artifacts.

The existing `C:\.ncade` already has storage paths and PCSX2 `v2.8.2`; those should be reused. Its `Firmware\pcsx2\bios\bios.bin` is present with the expected 4 MiB structural size. BIOS contents and gameplay compatibility were not certified by that existence check. Complete any reported firmware/native-configuration step, review the plan, and confirm preparation and game replacement when ready. Replacement removes old NCade-owned suite games first while preserving source ISOs, local imports, saves, settings, firmware and emulators. Interrupted installation resumes with `onboard --resume`.

After completion, return to the player view and test each game, controls, `Ctrl+Alt+Home`, and game switching/exit. No game installation, suite switch, emulator launch or cabinet reset was performed during rollout. Existing-root testing reuses setup; a genuinely fresh installation and signed installer remain separate acceptance checks. This local-import release exercises backend planning, emulator preparation and managed installation, but does not exercise remote game transfer/ticket refresh.

## Recovery and follow-up

The previous application ZIP can be redeployed to this same QA app through the documented App Service command if application rollback is needed. The five additional column grants are backward-compatible; do not revoke existing privileges while recovering. The alpha release is immutable after publication; revise it by creating a new reviewed release, not by editing its frozen manifest. Catalog rollback can withdraw/deselect only this dedicated alpha release through trusted administration, preserving the original five suites.

Private rollout evidence is in `.cache/qa-rollout/`: `inspect.json`, `grant.json`, `prepare.json`, `publish.json`, `local-source-review.json` and the rollback ZIP. These local files are not a durable artifact feed and are intentionally untracked. The tracked handoff contains only nonsecret rollout facts. Packaging/signing, current-build gameplay acceptance, a downloadable authorized test suite, four-cabinet operation and the other [alpha gates](../alpha-readiness.md) remain open.
