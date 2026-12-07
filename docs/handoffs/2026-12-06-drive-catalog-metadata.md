# Drive library and QA catalog reconciliation

Reviewed December 6, 2026, on `main` at
`869fa39b578f3bdfab42528b4aa61979a9120552`. This was an authorized QA data
operation, not a schema migration, API deployment or cabinet installation.

This note records the metadata-only operation. The subsequent [Drive suite
validation](2026-12-06-drive-suite-onboarding.md) supersedes its installation
status: 19 reviewed downloads were enabled and a separate QA Racing suite was
published and installed. Counts and preservation statements below describe the
earlier metadata operation, not the final QA catalog state.

## Verified outcome

- Reconciled 89 catalog entries: 34 console/handheld titles and 55 arcade
  titles or named content editions. Added 82 games and editions and enriched
  seven existing edition metadata objects. QA now has 182 games, 182 editions
  and ten platforms.
- Indexed two arcade collection ZIP central directories with bounded HTTP
  Range requests: 32,039 bytes total, without opening ROM payloads. All 84
  nested ROM-set names matched primary emulator definitions. Model 2 sets
  form 31 title families; Model 3 includes 24 named content editions. Technical
  clone parents are not always equivalent to the same commercial title/version.
- Added metadata-only platforms `nds`, `3ds`, `switch`, `sega-model-2` and
  `sega-model-3`. DS, 3DS and both arcade platforms have no NCade launch adapter;
  their edition emulator bindings remain null. Switch records use Eden.
- Preserved all 100 original canonical game rows and all original edition
  fields except the seven reviewed additive metadata updates. The five genres,
  nine linked artifacts and six suite releases remain unchanged. Protected-table
  fingerprints also cover sources, emulator releases, suite selection,
  memberships, manifests, signatures and artifact permissions.
- The user identified three `swg-disk` ISOs as Star Wars Galaxies and explicitly
  requested exclusion. Firmware, BIOS, keys, saves, cheats, update/DLC files,
  tools, backups and loose executable fragments were not registered as games.

## Metadata contract and limits

`catalog.game_editions.metadata.presentation` contains researched display
fields and HTTPS citations. Existing values were preserved. The catalog API
exposes this presentation object, not the additional private inventory fields.

Sibling `driveLibrary` metadata records Drive file identities, file sizes,
archive member names, variant relationships and identity confidence.
`metadataResearch` retains source evidence, release-year caveats and player-count
scope. These references are **not** `artifact_sources`; no artifact registration,
approval, download enablement or suite publication occurred. Existing Jak II /
Sly 2 onboarding sources remain local imports.

Names and archive indexes do not verify binary identity, payload completeness,
hashes, regional revisions, compatibility or commercial-use permission. ROM-set
years may be copyright/development years. Only eight of the 55 new arcade entries
have separately researched canonical release years; the remaining 47 use SQL
NULL. Arcade edition dates/years remain unset. Reference years are retained
separately, including documented disagreements. Local player counts refer to one
emulated board/screen; linked cabinets are not same-instance co-op or evidence
that NCade multiplayer is implemented.

Some non-arcade titles are outside the original 1990–2015 curation range.
Research marks that distinction; no existing 20-game suite was expanded.
Missing artwork, uncertain edition details, unsupported platforms, multi-disc
payloads, PS3 ISO archives (confirmed by the later inspection), split archives and arcade clone dependencies still
need separate work before installation or alpha gameplay acceptance.

## Verification and private evidence

Both batches passed a full transactional dry run followed by rollback,
independent plan review, committed readback and protected-table comparison.
A final separate read-only snapshot verified both batches and preservation of
the original catalog. No saves, settings, source ROMs, emulator installations or
cabinet state were changed. No application behavior or Azure workflow changed.

Private plans, research, before/after snapshots and transactional audit reports
are under ignored `.cache/drive-reconcile/`; never add them or their helper
scripts/executables to Git or public build artifacts. The final verification is
`reconciliation-summary.json`. The reviewed entry lists are
`reviewed-metadata.json` and `reviewed-arcade-metadata.json`. These local audit
files are not a durable feed-delivered catalog snapshot or a replacement for
the planned trusted snapshot producer.

Authentication used the existing trusted process environment
`NCADE_POSTGRES_DSN`, with exact QA target and verified TLS guards. No connection
string, password, service-account credential or signed URL was added to source.
