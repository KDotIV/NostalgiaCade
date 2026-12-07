# Canonical migration recovery — December 6, 2026

The user located `C:\Users\Brwnber\source\repos\ArtifactBckUps`. Its
`database\migrations` directory contains all twelve canonical migration files,
each matching the current `build/migrations.lock.json` after the existing line-ending
normalization. No backed-up Go source was copied into the active checkout.

The source directory was checked and exported with `Private-Migrations.ps1
-DestinationRoot`, then the verified ZIP was imported into the active checkout at
`C:\Users\Brwnber\source\repos\NostalgiaCade`. The reusable complete archive is
`artifacts/private/ncade-migrations-v3-recovered-2026-12-06.zip` (ignored by Git).
SQLite 006 and PostgreSQL 005/006 are now restored. All nine previously present
SQL files remain byte-identical, and all twelve SQL files remain ignored.

`Test.ps1 -Target Desktop` passed after restoring the pinned Go dependency blocked
by the network sandbox: desktop build had zero warnings/errors, selected Go
vet/tests passed, scoped migration/launcher/workflow checks passed, and all twenty
C#/IPC tests passed. Tests used disposable directories and a fixture emulator.
No real cabinet was launched or migrated; `C:\.ncade`, source ROMs, QA/production
databases and Azure deployment resources were not touched.

This resolves the missing-file blockers in the earlier December 6 integration and
snapshot handoffs. The user clarified that backup recovery is only bootstrap:
the intended solution is versioned private artifact feed publication and automatic
retrieval for future checkouts. Azure Artifacts Universal Packages was selected;
feed integration is being implemented separately from the recovered local assets.
Do not describe recovery alone as completing artifact distribution.
